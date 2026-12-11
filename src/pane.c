// fzt --pane (Go: app/fzt's pane.go and world.go): the picker put in front of the person from a
// program with no terminal of its own, such as a Claude session's shell. fzt asks the world for a
// split under the pane it runs in (the request's caller, which the world finds from fzt's
// process), runs itself there with the same flags, waits for that process to end, and prints its
// answer and returns its exit code as if it had run here. The split reads the input and writes its
// answer, errors and exit code in a folder of its own (--pane-io). It runs no command program and
// reads no TMUX variable.
#include "internal.h"

#include <language.h>
#include <stdio.h>

// ---- the arguments

bool fzterm_is_pane_flag(str a) {
    str rest;
    if (str_starts_with(a, STR("--pane"))) rest = str_slice(a, 6, SIZE_MAX);
    else if (str_starts_with(a, STR("-pane"))) rest = str_slice(a, 5, SIZE_MAX);
    else return false;
    return rest.len == 0 || rest.ptr[0] == '=';
}

static str *args_new(size_t count) { return ALLOC(alloc_heap(), str, count > 0 ? count : 1); }

void fzterm_args_drop(str *args, size_t count) { ALLOC_DROP(alloc_heap(), args, count > 0 ? count : 1); }

// args without the count words from at on.
static void args_without(const str *args, size_t count, size_t at, size_t cut, str **rest, size_t *rest_count) {
    *rest_count = count - cut;
    *rest = args_new(*rest_count);
    size_t n = 0;
    for (size_t i = 0; i < count; i++) {
        if (i < at || i >= at + cut) (*rest)[n++] = args[i];
    }
}

bool fzterm_pane_io_arg(const str *args, size_t count, str *dir, str **rest, size_t *rest_count) {
    static const str names[] = {{"--pane-io", 9}, {"-pane-io", 8}};
    for (size_t i = 0; i < count; i++) {
        if (str_eq(args[i], STR("--"))) break;
        for (size_t k = 0; k < 2; k++) {
            if (str_eq(args[i], names[k]) && i + 1 < count) {
                *dir = args[i + 1];
                args_without(args, count, i, 2, rest, rest_count);
                return true;
            }
            if (str_starts_with(args[i], names[k]) && args[i].len > names[k].len && args[i].ptr[names[k].len] == '=') {
                *dir = str_slice(args[i], names[k].len + 1, SIZE_MAX);
                args_without(args, count, i, 1, rest, rest_count);
                return true;
            }
        }
    }
    return false;
}

bool fzterm_has_pane(const str *args, size_t count) {
    for (size_t i = 0; i < count && !str_eq(args[i], STR("--")); i++) {
        if (fzterm_is_pane_flag(args[i]) && !str_ends_with(args[i], STR("=false"))) return true;
    }
    return false;
}

bool fzterm_has_yaml(const str *args, size_t count) {
    for (size_t i = 0; i < count && !str_eq(args[i], STR("--")); i++) {
        str a = args[i];
        if (str_eq(a, STR("--yaml")) || str_eq(a, STR("-yaml")) || str_starts_with(a, STR("--yaml=")) ||
            str_starts_with(a, STR("-yaml="))) {
            return true;
        }
    }
    return false;
}

void fzterm_pane_args(const str *args, size_t count, str **out, size_t *out_count) {
    size_t kept = 0;
    for (size_t i = 0; i < count && !str_eq(args[i], STR("--")); i++) {
        if (!fzterm_is_pane_flag(args[i])) kept++;
    }
    *out = args_new(kept);
    *out_count = 0;
    for (size_t i = 0; i < count && !str_eq(args[i], STR("--")); i++) {
        if (!fzterm_is_pane_flag(args[i])) (*out)[(*out_count)++] = args[i];
    }
}

int64_t fzterm_pane_height(int64_t total, size_t rows) {
    int64_t h = (int64_t)rows + 7; // border, search box, padding
    if (total <= 0) return h > 8 ? h : 8;
    if (h > total / 2) h = total / 2;
    return h > 8 ? h : 8;
}

// ---- processes and the folder

void fzterm_wait_for_process(uint32_t pid) {
    // Windows lets any process wait on another's handle, so the split's end is an event, never a
    // poll. A process already gone can't be opened, and counts as ended.
    struct platform_queue *q = platform_queue_new(alloc_heap(), sizeof(struct platform_input));
    struct error err;
    if (platform_watch(pid, platform_queue_ref(q), &err) == status_ok) {
        struct platform_input in;
        (void)platform_queue_recv(q, &in);
    }
    platform_queue_unref(q);
}

void fzterm_remove_folder(str dir) {
    struct platform_buf_list names;
    platform_buf_list_init(&names, alloc_heap());
    struct error err;
    if (platform_dir_list(dir, &names, &err) == status_ok) {
        struct buf path = FZTERM_BUF;
        for (size_t i = 0; i < names.len; i++) {
            buf_clear(&path);
            platform_path_join(&path, dir, buf_str(&names.items[i]));
            (void)platform_file_remove(buf_str(&path), &err);
        }
        buf_drop(&path);
    }
    platform_buf_list_drop(&names);
    (void)platform_dir_remove(dir, &err);
}

// Sets why --pane failed: shown (formatted) for whoever ran fzt, logged (fixed wording) for the log.
[[gnu::format(printf, 3, 4)]] static void failed_set(struct fzterm_pane_failed *f, const char *logged, const char *format, ...) {
    va_list args;
    va_start(args, format);
    buf_vformat(&f->shown, format, args);
    va_end(args);
    f->logged = logged;
}

// The split itself, Windows only (fzterm_run_in_pane).
#ifdef _WIN32

// A new folder fzt-pane-<n> in the temporary folder (Go: os.MkdirTemp), its path in out.
STATUS static enum status make_temp_dir(struct buf *out, struct error *err) {
    struct buf base = FZTERM_BUF;
    platform_temp_dir(&base);
    enum status result = status_failed;
    error_set(err, "no free name for the --pane folder");
    for (int tries = 0; tries < 10000; tries++) {
        uint64_t n;
        if (platform_random(&n, sizeof n, err) != status_ok) break;
        char name[32];
        int len = snprintf(name, sizeof name, "fzt-pane-%llu", (unsigned long long)(n % 10000000000ULL));
        buf_clear(out);
        platform_path_join(out, buf_str(&base), (str){name, (size_t)len});
        if (platform_file_exists(buf_str(out))) continue;
        result = platform_dir_create_all(buf_str(out), err);
        break;
    }
    buf_drop(&base);
    return result;
}

// ---- the world

// The world this runs in: in the world's own process, which is no world's caller, the World this
// app was handed on its run thread (ORD-1004), borrowed and let go of by let_go without a close.
STATUS static enum status connect_caller(struct lang_mine *out, struct error *err) {
    *out = (struct lang_mine){0};
    struct lang_world *app = lang_world_current();
    if (app != nullptr) {
        out->world = app;
        return status_ok;
    }
    struct platform_caller_facts f;
    platform_caller_facts(alloc_heap(), &f);
    struct lang_caller_facts facts = {
        .tty = buf_str(&f.tty),
        .working_directory = buf_str(&f.working_directory),
        .parent_pids = {f.parent_pids.items, f.parent_pids.len},
        .pid = f.pid,
    };
    struct lang_world_error werr;
    enum status st = lang_world_connect_caller(alloc_heap(), buf_str(&f.ix), &facts, out, &werr);
    platform_caller_facts_drop(&f);
    if (st != status_ok) *err = werr.text;
    return st;
}

static void let_go(struct lang_mine *mine) {
    if (mine->world == lang_world_current()) {
        mine->world = nullptr;
    } else {
        lang_world_close(mine->world);
    }
    lang_mine_drop(mine);
}

static struct lang_target pane_target(struct lang_pane_id *id) {
    struct lang_target t = {0};
    lang_target_set_pane(&t, id);
    return t;
}

// A field's value in a record, or nullptr.
static const struct lang_value *record_value(const struct lang_record *r, enum lang_field f) {
    for (size_t i = 0; i < r->values.len; i++) {
        const struct lang_field_value *fv = &r->values.items[i];
        if (fv->field == nullptr || fv->value == nullptr) continue;
        const enum lang_field *known = lang_field_ref_get_known(fv->field);
        if (known != nullptr && *known == f) return fv->value;
    }
    return nullptr;
}

static int64_t record_number(const struct lang_record *r, enum lang_field f) {
    const struct lang_value *v = record_value(r, f);
    const int64_t *n = v != nullptr ? lang_value_get_number(v) : nullptr;
    return n != nullptr ? *n : 0;
}

// Asks the world for fields of target's.
STATUS static enum status query(struct lang_world *w, struct lang_target *target, const enum lang_field *fields,
                                size_t count, struct lang_record **record, struct error *err) {
    struct lang_field_ref refs[2] = {0};
    for (size_t i = 0; i < count; i++) lang_field_ref_set_known(&refs[i], fields[i]);
    struct lang_query q = {.target = target, .fields = {refs, count}};
    struct lang_world_error werr;
    *record = nullptr;
    if (lang_world_query(w, &q, record, &werr) != status_ok) {
        *err = werr.text;
        return status_failed;
    }
    return status_ok;
}

// The pane this fzt runs in and its height in rows.
STATUS static enum status caller_pane(struct lang_world *w, uint32_t *pane, int64_t *height, struct error *err) {
    struct lang_caller caller = {0};
    struct lang_target target = {0};
    lang_target_set_caller(&target, &caller);
    static const enum lang_field fields[] = {lang_field_pane_id, lang_field_pane_height};
    struct lang_record *r;
    if (query(w, &target, fields, 2, &r, err) != status_ok) return status_failed;
    const struct lang_value *v = record_value(r, lang_field_pane_id);
    const struct lang_pane_id *p = v != nullptr ? lang_value_get_pane(v) : nullptr;
    enum status result = status_ok;
    if (p == nullptr) {
        error_set(err, "the world gave no pane");
        result = status_failed;
    } else {
        *pane = p->id;
        *height = record_number(r, lang_field_pane_height);
    }
    lang_free(alloc_heap(), &lang_record_desc, r);
    return result;
}

// Rust's str::parse::<i32>.
static bool parse_code(str s, int *out) {
    size_t i = 0;
    bool negative = false;
    if (s.len > 0 && (s.ptr[0] == '+' || s.ptr[0] == '-')) negative = s.ptr[i++] == '-';
    if (i >= s.len) return false;
    int64_t n = 0;
    for (; i < s.len; i++) {
        if (s.ptr[i] < '0' || s.ptr[i] > '9') return false;
        n = n * 10 + (s.ptr[i] - '0');
        if (n > (int64_t)INT32_MAX + 1) return false;
    }
    if (negative) n = -n;
    if (n > INT32_MAX || n < INT32_MIN) return false;
    *out = (int)n;
    return true;
}

// A file in dir, its path in out.
static void in_folder(struct buf *out, str dir, const char *name) {
    buf_clear(out);
    platform_path_join(out, dir, str_from(name));
}

STATUS static enum status split_and_wait(struct lang_world *w, uint32_t pane, int64_t height, const str *program,
                                         size_t program_count, str dir, const str *args, size_t count,
                                         const struct fzt_strings *lines, struct buf *out, struct buf *errout,
                                         int *code, struct fzterm_pane_failed *failed) {
    struct buf input = FZTERM_BUF;
    if (lines != nullptr) fzt_strings_join(&input, lines, STR("\n"));
    struct buf path = FZTERM_BUF;
    struct buf pid = FZTERM_BUF;
    buf_format(&pid, "%u", (unsigned)platform_process_id());
    struct error err;
    in_folder(&path, dir, FZTERM_PANE_IN);
    enum status wrote = platform_file_write(buf_str(&path), buf_str(&input), &err);
    if (wrote == status_ok) {
        in_folder(&path, dir, FZTERM_PANE_CALLER);
        wrote = platform_file_write(buf_str(&path), buf_str(&pid), &err);
    }
    buf_drop(&pid);
    buf_drop(&input);
    if (wrote != status_ok) {
        failed_set(failed, "--pane couldn't write its input", "can't write the --pane input: %s", err.text);
        buf_drop(&path);
        return status_failed;
    }

    struct buf cwd = FZTERM_BUF;
    if (platform_current_dir(&cwd, &err) != status_ok) buf_clear(&cwd);
    size_t argc = program_count + count + 2;
    str *argv = ALLOC(alloc_heap(), str, argc);
    for (size_t i = 0; i < program_count; i++) argv[i] = program[i];
    for (size_t i = 0; i < count; i++) argv[program_count + i] = args[i];
    argv[program_count + count] = STR("--pane-io");
    argv[program_count + count + 1] = dir;

    struct lang_pane_id at = {pane};
    struct lang_target target = pane_target(&at);
    struct lang_size size = {0};
    lang_size_set_cells(&size, height > 0 ? (uint32_t)height : 0);
    struct lang_program prog = {.argv = {argv, argc}, .working_directory = buf_str(&cwd)};
    struct lang_pane_split split = {
        .target = &target, .direction = lang_split_below, .size = &size, .program = &prog};
    struct lang_new_pane_answer *answer = nullptr;
    struct lang_world_error werr;
    enum status opened = lang_world_pane_split(w, &split, &answer, &werr);
    ALLOC_DROP(alloc_heap(), argv, argc);
    buf_drop(&cwd);
    if (opened != status_ok) {
        failed_set(failed, "--pane: the world couldn't open the split", "the world couldn't open the split: %s",
                   werr.text.text);
        buf_drop(&path);
        return status_failed;
    }
    uint32_t id = answer != nullptr && answer->pane != nullptr ? answer->pane->id : 0;
    lang_free(alloc_heap(), &lang_new_pane_answer_desc, answer);

    // A restore brings the split back as a shell, never as this checklist, whose folder will be gone.
    struct lang_pane_id split_id = {id};
    struct lang_target split_target = pane_target(&split_id);
    struct lang_value one = {0};
    lang_value_set_text(&one, STR("1"));
    struct lang_option_set shell = {
        .target = &split_target, .name = STR("@session-set-shell"), .value = &one, .scope = lang_option_scope_pane};
    (void)lang_world_option_set(w, &shell, &werr);

    static const enum lang_field pid_field[] = {lang_field_pane_pid};
    struct lang_record *r;
    if (query(w, &split_target, pid_field, 1, &r, &err) != status_ok) {
        failed_set(failed, "--pane: no process for the split", "the world didn't say which process the split runs: %s",
                   err.text);
        buf_drop(&path);
        return status_failed;
    }
    uint32_t split_pid = (uint32_t)record_number(r, lang_field_pane_pid);
    lang_free(alloc_heap(), &lang_record_desc, r);
    fzterm_wait_for_process(split_pid);

    in_folder(&path, dir, FZTERM_PANE_OUT);
    (void)platform_file_read(buf_str(&path), out, &err);
    in_folder(&path, dir, FZTERM_PANE_ERR);
    (void)platform_file_read(buf_str(&path), errout, &err);
    struct buf text = FZTERM_BUF;
    in_folder(&path, dir, FZTERM_PANE_CODE);
    enum status result = status_ok;
    if (platform_file_read(buf_str(&path), &text, &err) != status_ok) {
        // Its pane was closed, or it died, before it could answer.
        failed_set(failed, "--pane: the split closed without an answer", "the split closed without an answer");
        result = status_failed;
    } else if (!parse_code(buf_str(&text), code)) {
        struct buf quoted = FZTERM_BUF;
        fzt_quote(&quoted, buf_str(&text));
        failed_set(failed, "--pane: bad exit code", "the split's exit code %.*s isn't a number", (int)quoted.len,
                   quoted.ptr);
        buf_drop(&quoted);
        result = status_failed;
    }
    buf_drop(&text);
    buf_drop(&path);
    return result;
}

#endif

enum status fzterm_run_in_pane(const str *program, size_t program_count, const str *args, size_t count,
                               const struct fzt_strings *lines, struct buf *out, struct buf *errout, int *code,
                               struct fzterm_pane_failed *failed) {
    failed->shown = FZTERM_BUF;
    failed->logged = "";
#ifndef _WIN32
    (void)program;
    (void)program_count;
    (void)args;
    (void)count;
    (void)lines;
    (void)out;
    (void)errout;
    (void)code;
    failed_set(failed, "--pane on an unsupported system", "--pane works on Windows only");
    return status_failed;
#else
    struct lang_mine mine;
    struct error err;
    if (connect_caller(&mine, &err) != status_ok) {
        failed_set(failed, "--pane outside the world", "--pane runs fzt in a split, and the world isn't there: %s",
                   err.text);
        return status_failed;
    }
    uint32_t pane = 0;
    int64_t height = 0;
    enum status result = status_failed;
    if (caller_pane(mine.world, &pane, &height, &err) != status_ok) {
        failed_set(failed, "--pane outside a pane",
                   "--pane runs fzt in a split, and this isn't running in a pane of the world: %s", err.text);
    } else {
        struct buf dir = FZTERM_BUF;
        if (make_temp_dir(&dir, &err) != status_ok) {
            failed_set(failed, "--pane couldn't make its folder", "can't make the --pane folder: %s", err.text);
        } else {
            size_t rows = lines != nullptr ? lines->len : 0;
            result = split_and_wait(mine.world, pane, fzterm_pane_height(height, rows), program, program_count,
                                    buf_str(&dir), args, count, lines, out, errout, code, failed);
            fzterm_remove_folder(buf_str(&dir));
        }
        buf_drop(&dir);
    }
    let_go(&mine);
    return result;
#endif
}
