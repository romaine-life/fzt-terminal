// fzt: the interactive fuzzy picker over standard input or a YAML tree (Go: app/fzt). The picker
// itself is fzterm_picker_main, which fzt-automate's resident also runs on a screen the sessions
// role draws; fzterm_run is the fzt role, which runs it in its terminal and adds --pane:
//
//     $rows | fzt --tiered --checklist-col 3 --pane  # a menu holding a checklist, in a split of its pane
//
// Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130 cancelled.
#include "internal.h"

#include <language.h>

// ---- where this fzt reads and writes

// Its own standard streams, or a --pane split's folder, whose exit code it also writes there for
// the fzt that opened the split. What it prints is held until it ends, then written out.
struct streams {
    struct fzterm_reader in;
    bool in_terminal;
    struct buf out;
    struct buf errout;
    // Under --pane-io: the folder, and its input.
    bool pane_io;
    struct buf dir;
    struct buf input;
    struct fzterm_text_reader input_reader;
    // Under --pane-io on Windows: the asking fzt's watch, and the thread waiting on it.
    struct watch *watch;
    struct platform_thread *watcher;
};

STATUS static enum status stdin_read(void *self, void *buffer, size_t cap, size_t *got, struct error *err) {
    (void)self;
    return platform_tty_read_stdin(buffer, cap, got, err);
}

static void streams_standard(struct streams *s) {
    *s = (struct streams){
        .in = {nullptr, stdin_read},
        .in_terminal = platform_tty_is_terminal(),
        .out = FZTERM_BUF,
        .errout = FZTERM_BUF,
        .dir = FZTERM_BUF,
        .input = FZTERM_BUF,
    };
}

// The asking fzt's end: nobody can read an answer now, so the split's menu closes (130) and the
// split takes the folder with it as it ends. A closed queue is this fzt ending first. Never the
// process's exit: in the world the split is an app on a thread of the world's one process, and
// an exit there ended the world (ORD-985). Each split has its own.
struct watch {
    struct platform_queue *ended;
    bool gone;
    struct fzterm_stop stop;
};

static void watch_caller(void *arg) {
    struct watch *w = arg;
    if (!w->gone) {
        struct platform_input in;
        if (!platform_queue_recv(w->ended, &in)) return;
    }
    fzterm_stop_now(&w->stop);
}

// The caller file's process ID: Rust's str::parse::<u32>.
static bool parse_pid(str s, uint32_t *out) {
    size_t i = s.len > 0 && s.ptr[0] == '+' ? 1 : 0;
    if (i >= s.len) return false;
    uint64_t n = 0;
    for (; i < s.len; i++) {
        if (s.ptr[i] < '0' || s.ptr[i] > '9') return false;
        n = n * 10 + (uint64_t)(s.ptr[i] - '0');
        if (n > UINT32_MAX) return false;
    }
    *out = (uint32_t)n;
    return true;
}

// The split's fzt reads its input from dir and writes its answer, errors and exit code there. The
// question belongs to the fzt that asked it: once that one has ended, nobody can read an answer.
STATUS static enum status streams_pane_io(struct streams *s, str dir, struct error *err) {
    struct buf path = FZTERM_BUF;
    platform_path_join(&path, dir, STR(FZTERM_PANE_IN));
    struct buf input = FZTERM_BUF;
    enum status result = platform_file_read(buf_str(&path), &input, err);
    static const char *const made[] = {FZTERM_PANE_OUT, FZTERM_PANE_ERR};
    for (size_t i = 0; i < 2 && result == status_ok; i++) {
        buf_clear(&path);
        platform_path_join(&path, dir, str_from(made[i]));
        result = platform_file_write(buf_str(&path), STR(""), err);
    }
    if (result != status_ok) {
        buf_drop(&input);
        buf_drop(&path);
        return status_failed;
    }
    buf_drop(&s->input);
    s->input = input;
    s->input_reader = (struct fzterm_text_reader){buf_str(&s->input), 0};
    s->in = fzterm_text_reader(&s->input_reader);
    s->in_terminal = false;
    s->pane_io = true;
    buf_clear(&s->dir);
    buf_put(&s->dir, dir);
#ifdef _WIN32
    // Only Windows lets fzt wait on a process that isn't its child.
    struct buf text = FZTERM_BUF;
    uint32_t pid;
    buf_clear(&path);
    platform_path_join(&path, dir, STR(FZTERM_PANE_CALLER));
    struct error ignored;
    if (platform_file_read(buf_str(&path), &text, &ignored) == status_ok && parse_pid(buf_str(&text), &pid)) {
        struct watch *w = ALLOC(alloc_heap(), struct watch, 1);
        *w = (struct watch){.ended = platform_queue_new(alloc_heap(), sizeof(struct platform_input))};
        fzterm_stop_init(&w->stop);
        // A process that can't be watched has already gone.
        w->gone = platform_watch(pid, platform_queue_ref(w->ended), &ignored) != status_ok;
        s->watch = w;
        if (platform_thread_start(watch_caller, w, 0, "fzt-caller", &s->watcher, &ignored) != status_ok) {
            s->watcher = nullptr;
            // Unwatched, a caller already gone still closes the split.
            if (w->gone) fzterm_stop_now(&w->stop);
        }
    }
    buf_drop(&text);
#else
    (void)parse_pid;
    (void)watch_caller;
#endif
    buf_drop(&path);
    return status_ok;
}

// Ends this fzt with code: what it printed is written out, and under --pane-io the code is
// recorded for the fzt that opened the split.
static int streams_exit(struct streams *s, int code) {
    struct error err;
    // The watch ends first, so the caller's end is settled: gone, the folder goes with nothing
    // written into it.
    bool caller_gone = false;
    if (s->watch != nullptr) {
        platform_queue_close(s->watch->ended);
        if (s->watcher != nullptr) platform_thread_join(s->watcher);
        platform_queue_unref(s->watch->ended);
        caller_gone = fzterm_stop_stopped(&s->watch->stop);
        fzterm_stop_drop(&s->watch->stop);
        ALLOC_DROP(alloc_heap(), s->watch, 1);
        s->watch = nullptr;
    }
    if (caller_gone) {
        fzterm_remove_folder(buf_str(&s->dir));
    } else if (s->pane_io) {
        struct buf path = FZTERM_BUF;
        platform_path_join(&path, buf_str(&s->dir), STR(FZTERM_PANE_OUT));
        (void)platform_file_write(buf_str(&path), buf_str(&s->out), &err);
        buf_clear(&path);
        platform_path_join(&path, buf_str(&s->dir), STR(FZTERM_PANE_ERR));
        (void)platform_file_write(buf_str(&path), buf_str(&s->errout), &err);
        buf_clear(&path);
        platform_path_join(&path, buf_str(&s->dir), STR(FZTERM_PANE_CODE));
        struct buf text = FZTERM_BUF;
        buf_format(&text, "%d", code);
        (void)platform_file_write(buf_str(&path), buf_str(&text), &err);
        buf_drop(&text);
        buf_drop(&path);
    } else {
        if (s->out.len > 0) (void)platform_stdout_write(buf_str(&s->out), &err);
        if (s->errout.len > 0) (void)platform_stderr_write(buf_str(&s->errout), &err);
    }
    buf_drop(&s->out);
    buf_drop(&s->errout);
    buf_drop(&s->dir);
    buf_drop(&s->input);
    return code;
}

// Ends a --pane run on exit 2. shown goes to whoever ran fzt and can name anything; msg (fixed
// wording) and fields go to the pile.
static int streams_fail(struct streams *s, str shown, str msg, const struct logline_field *fields, size_t count) {
    buf_put(&s->errout, STR("fzt: "));
    buf_put(&s->errout, shown);
    buf_put_byte(&s->errout, '\n');
    struct logline_field all[2];
    if (count + 1 > 2) fault("a --pane failure with %zu fields", count);
    for (size_t i = 0; i < count; i++) all[i] = fields[i];
    all[count] = (struct logline_field){STR("flags"), STR("pane")};
    fzterm_log_failure(msg, all, count + 1);
    return streams_exit(s, 2);
}

// ---- fzt

static int run_fzt(const str *given, size_t given_count, const str *program, size_t program_count) {
    struct streams s;
    streams_standard(&s);
    const str *args = given;
    size_t count = given_count;
    str dir;
    str *rest = nullptr;
    size_t rest_count = 0;
    int code;
    if (fzterm_pane_io_arg(given, given_count, &dir, &rest, &rest_count)) {
        struct error err;
        if (streams_pane_io(&s, dir, &err) != status_ok) {
            code = streams_fail(&s, error_text(&err), STR("couldn't open the --pane folder"), nullptr, 0);
            fzterm_args_drop(rest, rest_count);
            return code;
        }
        args = rest;
        count = rest_count;
    }
    if (fzterm_has_pane(args, count)) {
        struct fzt_strings lines = {0};
        bool piped = !fzterm_has_yaml(args, count);
        struct error err;
        if (piped && fzterm_read_lines(&s.in, s.in_terminal, &lines, &err) != status_ok) {
            struct logline_field f = {STR("error"), error_text(&err)};
            code = streams_fail(&s, error_text(&err), STR("couldn't read input"), &f, 1);
        } else if (piped && lines.len == 0) {
            code = streams_exit(&s, 1);
        } else {
            str *pane_args;
            size_t pane_count;
            fzterm_pane_args(args, count, &pane_args, &pane_count);
            struct fzterm_pane_failed failed;
            int answer = 0;
            if (fzterm_run_in_pane(program, program_count, pane_args, pane_count, piped ? &lines : nullptr, &s.out,
                                   &s.errout, &answer, &failed) == status_ok) {
                code = streams_exit(&s, answer);
            } else {
                code = streams_fail(&s, buf_str(&failed.shown), str_from(failed.logged), nullptr, 0);
            }
            buf_drop(&failed.shown);
            fzterm_args_drop(pane_args, pane_count);
        }
        fzt_strings_drop(&lines);
    } else {
        struct fzterm_io io = {
            .in = s.in,
            .in_terminal = s.in_terminal,
            .out = &s.out,
            .errout = &s.errout,
            .stop = s.watch != nullptr ? &s.watch->stop : nullptr,
        };
        code = streams_exit(&s, fzterm_picker_main(args, count, &io));
    }
    if (rest != nullptr) fzterm_args_drop(rest, rest_count);
    return code;
}

int fzterm_run(const str *args, size_t count) {
    struct buf exe = FZTERM_BUF;
    struct buf file = FZTERM_BUF;
    struct error err;
    if (platform_current_exe(&exe, &err) != status_ok || lang_self_file(buf_str(&exe), &file, &err) != status_ok) {
        struct buf line = FZTERM_BUF;
        buf_format(&line, "fzt: %s\n", err.text);
        (void)platform_stderr_write(buf_str(&line), &err);
        buf_drop(&line);
        buf_drop(&file);
        buf_drop(&exe);
        return 1;
    }
    str program[] = {buf_str(&file), STR(FZTERM_ROLE)};
    int code = run_fzt(args, count, program, 2);
    buf_drop(&file);
    buf_drop(&exe);
    return code;
}

int fzterm_main_args(const str *args, size_t count) {
    struct buf exe = FZTERM_BUF;
    struct error err;
    if (platform_current_exe(&exe, &err) != status_ok) {
        buf_clear(&exe);
        buf_put(&exe, STR("fzt"));
    }
    str program[] = {buf_str(&exe)};
    int code = run_fzt(args, count, program, 1);
    buf_drop(&exe);
    return code;
}
