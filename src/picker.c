// fzt's command-line picker (Go: the picker package): its flags, the rows it reads from standard
// input or a YAML menu, and the pick it writes back. The fzt role runs it in the terminal it was
// started in; fzt-automate's resident runs it on a screen the sessions role draws
// (struct fzterm_io's screen).
//
// Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130 cancelled.
#include "internal.h"

#include <decl.h>
#include <stdlib.h>
#include <string.h>

// ---- flags
//
// Go's flag package's, through ix/decl's Go style, so usage and errors read as before. A flag's
// given bool says it was set, for the log's flags field (Go's Visit). -d is delimiter's shorthand:
// in Go both wrote one variable, so the one given last wins.

// Values first, then the bools, so the struct packs (clang-tidy's Padding check).
struct picker_flags {
    int64_t checklist_col;
    int64_t depth_penalty;
    int64_t header_lines;
    int64_t input_col;
    int64_t search_depth;
    int64_t tags_col;
    int64_t ticked_col;
    str accept_nth;
    str d;
    str delimiter;
    str filter;
    str header;
    str height;
    str layout;
    str nth;
    str prompt;
    str search_cols;
    str title;
    str title_pos;
    str yaml;
    bool accept_nth_given;
    bool ansi;
    bool ansi_given;
    bool border;
    bool border_given;
    bool checklist_col_given;
    bool d_given;
    bool delimiter_given;
    bool depth_penalty_given;
    bool filter_given;
    bool header_given;
    bool header_lines_given;
    bool height_given;
    bool input_col_given;
    bool layout_given;
    bool nth_given;
    bool prompt_given;
    bool search_cols_given;
    bool search_depth_given;
    bool show_scores;
    bool show_scores_given;
    bool tags_col_given;
    bool ticked_col_given;
    bool tiered;
    bool tiered_given;
    bool title_given;
    bool title_pos_given;
    bool version;
    bool version_given;
    bool yaml_given;
};

// NOLINTBEGIN(bugprone-macro-parentheses): a member name can't be parenthesized in offsetof.
#define PICKER_FLAG(name, k, member, fallback, usage)                                                              \
    {.long_name = (name),                                                                                          \
     .help = (usage),                                                                                              \
     .offset = offsetof(struct picker_flags, member),                                                              \
     .given = offsetof(struct picker_flags, member##_given) + 1,                                                   \
     .default_value = (fallback),                                                                                  \
     .kind = (k)}
// NOLINTEND(bugprone-macro-parentheses)

// In Go's sorted order, which the log's flags field follows. The delimiter's default is in its
// usage, as Go quotes it ("\t"), and applied after parsing, since -d shares it.
static const struct decl_arg picker_args[] = {
    PICKER_FLAG("accept-nth", decl_arg_str, accept_nth, "", "Comma-separated field indices to output (1-based)"),
    PICKER_FLAG("ansi", decl_arg_switch, ansi, nullptr, "Parse and preserve ANSI color codes from input"),
    PICKER_FLAG("border", decl_arg_switch, border, nullptr, "Draw border around the finder"),
    PICKER_FLAG("checklist-col", decl_arg_i64, checklist_col, "0",
                "Field index (1-based) that makes a folder a checklist (with --tiered): when set, Enter or a click "
                "on one of its rows ticks it, and a pick elsewhere prints the pick and then each ticked row, a "
                "line each"),
    PICKER_FLAG("d", decl_arg_str, d, nullptr, "Field delimiter (shorthand) (default \"\\t\")"),
    PICKER_FLAG("delimiter", decl_arg_str, delimiter, nullptr, "Field delimiter (default \"\\t\")"),
    PICKER_FLAG("depth-penalty", decl_arg_i64, depth_penalty, "5", "Score penalty per depth level (with --tiered)"),
    PICKER_FLAG("filter", decl_arg_str, filter, "",
                "Non-interactive: print matches for this query, best first, and exit"),
    PICKER_FLAG("header", decl_arg_str, header, "", "Header line (delimiter-separated for columns)"),
    PICKER_FLAG("header-lines", decl_arg_i64, header_lines, "0",
                "Number of leading input lines pinned as a header (not filtered)"),
    PICKER_FLAG("height", decl_arg_str, height, "", "Ignored (fzf compatibility)"),
    PICKER_FLAG("input-col", decl_arg_i64, input_col, "0",
                "Field index (1-based) that makes a row ask for text: a row with this field set prompts for text "
                "on Enter, the field as its hint, and prints the selection, a tab and the text"),
    PICKER_FLAG("layout", decl_arg_str, layout, "default",
                "Layout: 'default' (prompt at bottom) or 'reverse' (prompt at top)"),
    PICKER_FLAG("nth", decl_arg_str, nth, "", "Comma-separated field indices to search (1-based)"),
    PICKER_FLAG("prompt", decl_arg_str, prompt, "> ", "Prompt string"),
    PICKER_FLAG("search-cols", decl_arg_str, search_cols, "",
                "Comma-separated field indices qualifying for the name tier (overrides --nth)"),
    PICKER_FLAG("search-depth", decl_arg_i64, search_depth, "0",
                "Limit search to N levels below the current scope (0 = unlimited)"),
    PICKER_FLAG("show-scores", decl_arg_switch, show_scores, nullptr, "Annotate --filter output with scores"),
    PICKER_FLAG("tags-col", decl_arg_i64, tags_col, "0",
                "Field index (1-based) holding a row's tags, separated by spaces or commas, for tag search (the : "
                "palette's tags toggle)"),
    PICKER_FLAG("ticked-col", decl_arg_i64, ticked_col, "0",
                "Field index (1-based) that ticks a checklist's row as the menu opens when it is set"),
    PICKER_FLAG("tiered", decl_arg_switch, tiered, nullptr,
                "Input is a tree: the first column is depth, and a row holds the deeper rows after it (Enter opens "
                "it, Esc or Backspace goes back)"),
    PICKER_FLAG("title", decl_arg_str, title, "", "Title shown on the border"),
    PICKER_FLAG("title-pos", decl_arg_str, title_pos, "left", "Title position: 'left', 'center' or 'right'"),
    PICKER_FLAG("version", decl_arg_switch, version, nullptr, "Print version and exit"),
    PICKER_FLAG("yaml", decl_arg_str, yaml, "", "Load a hierarchical tree from a YAML file (implies tree mode)"),
};

static const struct decl_command picker_command = {
    .name = "fzt",
    .style = decl_style_go,
    .args = picker_args,
    .arg_count = sizeof picker_args / sizeof picker_args[0],
};

// A str flag's text: empty when it was neither given nor defaulted.
static str flag_text(str s) { return s.ptr != nullptr ? s : STR(""); }

// The flags that were set, by name, comma separated: fzt runs inside other tools, and those names
// say which one called it.
static void flags_set(const struct picker_flags *v, struct buf *out) {
    for (size_t i = 0; i < picker_command.arg_count; i++) {
        const struct decl_arg *a = &picker_args[i];
        bool given = false;
        memcpy(&given, &((const char *)v)[a->given - 1], sizeof given);
        if (!given) continue;
        if (out->len > 0) buf_put_byte(out, ',');
        buf_put(out, str_from(a->long_name));
    }
}

// The flag an argument names, when it is one: its name without dashes or value.
static str flag_named(str a) {
    if (a.len < 2 || a.ptr[0] != '-') return STR("");
    size_t dashes = a.ptr[1] == '-' ? 2 : 1;
    str body = str_slice(a, dashes, SIZE_MAX);
    return str_slice(body, 0, str_find(body, STR("=")));
}

// The field delimiter: -delimiter's or -d's, whichever was given last, else a tab.
static str delimiter_of(const struct picker_flags *v, const str *args, size_t flags_end) {
    if (v->delimiter_given && v->d_given) {
        for (size_t i = flags_end; i-- > 0;) {
            str name = flag_named(args[i]);
            if (str_eq(name, STR("d"))) return flag_text(v->d);
            if (str_eq(name, STR("delimiter"))) return flag_text(v->delimiter);
        }
    }
    if (v->delimiter_given) return flag_text(v->delimiter);
    if (v->d_given) return flag_text(v->d);
    return STR("\t");
}

str fzterm_flag_error(str text) {
    static const str prefixes[] = {
        {"flag provided but not defined: -", sizeof "flag provided but not defined: -" - 1},
        {"flag needs an argument: -", sizeof "flag needs an argument: -" - 1},
    };
    for (size_t p = 0; p < sizeof prefixes / sizeof prefixes[0]; p++) {
        if (!str_starts_with(text, prefixes[p])) continue;
        str name = str_slice(text, prefixes[p].len, SIZE_MAX);
        bool plain = name.len > 0;
        for (size_t i = 0; i < name.len && plain; i++) {
            char c = name.ptr[i];
            plain = (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-';
        }
        if (plain) return text;
    }
    return STR("a flag has a bad value");
}

// ---- one run's failures

// One picker's flags that were set and its error output, for its failures to name.
struct picker_run {
    struct buf flags;
    struct buf *errout;
};

// Adds the flags that were set, without their values.
static void log_failure(const struct picker_run *r, str msg, const struct logline_field *fields, size_t count) {
    struct logline_field all[4];
    if (count + 1 > sizeof all / sizeof all[0]) fault("a picker failure with %zu fields", count);
    for (size_t i = 0; i < count; i++) all[i] = fields[i];
    all[count] = (struct logline_field){STR("flags"), buf_str(&r->flags)};
    fzterm_log_failure(msg, all, count + 1);
}

// Returns exit 2. shown goes to whoever ran fzt and can name anything; msg (fixed wording) and
// fields go to the pile, so they hold no path, item or text from the caller.
static int fail(const struct picker_run *r, str shown, str msg, const struct logline_field *fields, size_t count) {
    buf_put(r->errout, STR("fzt: "));
    buf_put(r->errout, shown);
    buf_put_byte(r->errout, '\n');
    log_failure(r, msg, fields, count);
    return 2;
}

// ---- rows

str fzterm_os_cause(str text, str path) {
    struct buf prefix = FZTERM_BUF;
    buf_put(&prefix, STR("can't open "));
    buf_put(&prefix, path);
    buf_put(&prefix, STR(": "));
    if (str_starts_with(text, buf_str(&prefix))) text = str_slice(text, prefix.len, SIZE_MAX);
    buf_drop(&prefix);
    return str_slice(text, 0, str_find(text, STR(" (os error")));
}

void fzterm_utf8_lossy(str bytes, struct buf *out) {
    const unsigned char *b = (const unsigned char *)bytes.ptr;
    size_t i = 0;
    while (i < bytes.len) {
        unsigned char c = b[i];
        if (c < 0x80) {
            buf_put_byte(out, (char)c);
            i++;
            continue;
        }
        // How many continuation bytes the lead byte wants, and the range its first one must be in.
        size_t need = c >= 0xC2 && c <= 0xDF ? 1 : c >= 0xE0 && c <= 0xEF ? 2 : c >= 0xF0 && c <= 0xF4 ? 3 : 0;
        unsigned char lo = c == 0xE0 ? 0xA0 : c == 0xF0 ? 0x90 : 0x80;
        unsigned char hi = c == 0xED ? 0x9F : c == 0xF4 ? 0x8F : 0xBF;
        size_t j = 1;
        while (need > 0 && j <= need && i + j < bytes.len) {
            unsigned char d = b[i + j];
            bool fits = j == 1 ? d >= lo && d <= hi : d >= 0x80 && d <= 0xBF;
            if (!fits) break;
            j++;
        }
        if (need > 0 && j == need + 1) buf_put(out, str_slice(bytes, i, j));
        else buf_put(out, STR("\xEF\xBF\xBD"));
        i += j;
    }
}

STATUS static enum status text_read(void *self, void *buffer, size_t cap, size_t *got, struct error *err) {
    (void)err;
    struct fzterm_text_reader *r = self;
    size_t n = r->text.len - r->at < cap ? r->text.len - r->at : cap;
    if (n > 0) memcpy(buffer, &r->text.ptr[r->at], n);
    r->at += n;
    *got = n;
    return status_ok;
}

struct fzterm_reader fzterm_text_reader(struct fzterm_text_reader *r) { return (struct fzterm_reader){r, text_read}; }

enum : size_t {
    READ_CHUNK = (size_t)64 * 1024,
    // Go's bufio.Scanner's longest line, as fzt set it.
    LINE_LIMIT = (size_t)1024 * 1024,
};

// A line read, as a row: its bytes as text, without trailing carriage returns; a blank one is
// skipped.
static void add_line(str bytes, struct fzt_strings *lines) {
    struct buf text = FZTERM_BUF;
    fzterm_utf8_lossy(bytes, &text);
    str line = buf_str(&text);
    while (line.len > 0 && line.ptr[line.len - 1] == '\r') line.len--;
    if (line.len > 0) fzt_strings_push(lines, line);
    buf_drop(&text);
}

enum status fzterm_read_lines(const struct fzterm_reader *in, bool terminal, struct fzt_strings *lines,
                              struct error *err) {
    if (terminal) {
        error_set(err, "no input: pipe a list in or pass --yaml");
        return status_failed;
    }
    char *chunk = ALLOC(alloc_heap(), char, READ_CHUNK);
    struct buf line = FZTERM_BUF;
    enum status result = status_ok;
    for (bool more = true; more && result == status_ok;) {
        size_t got = 0;
        if (in->read(in->self, chunk, READ_CHUNK, &got, err) != status_ok) {
            result = status_failed;
            break;
        }
        more = got > 0;
        for (size_t i = 0; i < got && result == status_ok;) {
            size_t end = i;
            while (end < got && chunk[end] != '\n') end++;
            buf_put(&line, (str){&chunk[i], end - i});
            if (line.len > LINE_LIMIT) {
                error_set(err, "bufio.Scanner: token too long");
                result = status_failed;
                break;
            }
            if (end == got) break;
            add_line(buf_str(&line), lines);
            buf_clear(&line);
            i = end + 1;
        }
    }
    if (result == status_ok && line.len > 0) add_line(buf_str(&line), lines);
    buf_drop(&line);
    ALLOC_DROP(alloc_heap(), chunk, READ_CHUNK);
    return result;
}

// Rust's str::parse::<i64>: an optional sign, then decimal digits, in range.
static bool parse_i64(str s, int64_t *out) {
    size_t i = 0;
    bool negative = false;
    if (s.len > 0 && (s.ptr[0] == '+' || s.ptr[0] == '-')) negative = s.ptr[i++] == '-';
    if (i >= s.len) return false;
    uint64_t n = 0;
    uint64_t limit = negative ? (uint64_t)INT64_MAX + 1 : (uint64_t)INT64_MAX;
    for (; i < s.len; i++) {
        if (s.ptr[i] < '0' || s.ptr[i] > '9') return false;
        uint64_t d = (uint64_t)(s.ptr[i] - '0');
        if (n > (limit - d) / 10) return false;
        n = n * 10 + d;
    }
    *out = negative ? (n == (uint64_t)INT64_MAX + 1 ? INT64_MIN : -(int64_t)n) : (int64_t)n;
    return true;
}

// Comma-separated numbers; one that isn't a number is left out.
static void parse_int_list(str s, struct fzt_ints *out) {
    if (s.len == 0) return;
    for (;;) {
        size_t comma = str_find(s, STR(","));
        int64_t n;
        if (parse_i64(fzt_trim_space(str_slice(s, 0, comma)), &n)) *FZT_PUSH(out) = n;
        if (comma == s.len) break;
        s = str_slice(s, comma + 1, SIZE_MAX);
    }
}

// Rust's str::split: the parts between each delimiter; an empty one splits around every character.
static void split_fields(str s, str delimiter, struct fzt_strings *out) {
    if (delimiter.len == 0) {
        fzt_strings_push(out, STR(""));
        for (size_t at = 0; at < s.len;) {
            size_t from = at;
            (void)fzt_utf8_next(s, &at);
            fzt_strings_push(out, str_slice(s, from, at - from));
        }
        fzt_strings_push(out, STR(""));
        return;
    }
    for (;;) {
        size_t at = str_find(s, delimiter);
        fzt_strings_push(out, str_slice(s, 0, at));
        if (at == s.len) break;
        s = str_slice(s, at + delimiter.len, SIZE_MAX);
    }
}

// first, then items' own, moved into a list of their own.
static void items_prepend(struct fzt_items *items, struct fzt_item *first) {
    struct fzt_items all = {0};
    *fzt_items_push(&all) = *first;
    *first = (struct fzt_item){0};
    for (size_t i = 0; i < items->len; i++) {
        *fzt_items_push(&all) = items->items[i];
        items->items[i] = (struct fzt_item){0};
    }
    FZT_LIST_DROP(items);
    *items = all;
}

static str item_name(const struct fzt_item *it) {
    return it->fields.len > 0 ? fzt_str(&it->fields.items[0]) : STR("");
}

// Whether a line names a directory, relative to dir (this process's when empty). Surrounding quotes
// are stripped: PowerShell quotes completions that contain spaces ('.\My Folder').
static bool is_dir(str s, str dir) {
    s = fzt_trim_space(s);
    if (s.len >= 2 && (s.ptr[0] == '\'' || s.ptr[0] == '"') && s.ptr[s.len - 1] == s.ptr[0]) {
        s = str_slice(s, 1, s.len - 2);
    }
    if (s.len == 0) return false;
    if (dir.len == 0 || platform_path_is_absolute(s)) return platform_is_dir(s);
    struct buf path = FZTERM_BUF;
    platform_path_join(&path, dir, s);
    bool found = platform_is_dir(buf_str(&path));
    buf_drop(&path);
    return found;
}

// Whether a row's col-th field (1-based) is set.
static bool field_set(const struct fzt_item *it, int64_t col) {
    return col > 0 && (int64_t)it->fields.len >= col && it->fields.items[col - 1].len > 0;
}

// Depth-prefixed rows linked as a tree, as a YAML menu is: a row's parent is the nearest earlier
// row one level shallower.
static void link_tree(struct fzt_item *rows, size_t count) {
    if (count == 0) return;
    size_t *stack = ALLOC(alloc_heap(), size_t, count);
    size_t depth = 0;
    for (size_t i = 0; i < count; i++) {
        while (depth > 0 && rows[stack[depth - 1]].depth >= rows[i].depth) depth--;
        rows[i].parent_idx = -1;
        fzt_set(&rows[i].path, item_name(&rows[i]));
        if (depth > 0) {
            size_t p = stack[depth - 1];
            rows[i].parent_idx = (int64_t)p;
            fzt_set(&rows[i].path, fzt_str(&rows[p].path));
            fzt_add(&rows[i].path, STR(" \xE2\x80\xBA "));
            fzt_add(&rows[i].path, item_name(&rows[i]));
            *FZT_PUSH(&rows[p].children) = i;
            rows[p].has_children = true;
        }
        stack[depth++] = i;
    }
    ALLOC_DROP(alloc_heap(), stack, count);
}

void fzterm_stdin_items(const struct fzt_strings *read, struct fzt_config *cfg, str delimiter, bool ansi, str header,
                        struct fzterm_columns cols, str dir, struct fzt_items *items) {
    bool tiered = cfg->tiered;
    struct fzt_strings lines = {0};
    if (header.len > 0) {
        // The header has no depth column of its own.
        struct buf h = FZTERM_BUF;
        if (tiered) {
            buf_put_byte(&h, '0');
            buf_put(&h, delimiter);
        }
        buf_put(&h, header);
        fzt_strings_push(&lines, buf_str(&h));
        buf_drop(&h);
        if (cfg->header_lines == 0) cfg->header_lines = 1;
    }
    for (size_t i = 0; i < read->len; i++) fzt_strings_push(&lines, fzt_str(&read->items[i]));
    fzt_parse_lines(&lines, delimiter, tiered, ansi, items);
    fzt_strings_drop(&lines);
    // Lists draw with the menu's tree renderer, so every fzt picker looks the same.
    cfg->tiered = true;
    size_t start = cfg->header_lines < items->len ? cfg->header_lines : items->len;
    if (header.len > 0 && items->len > 0) items->items[0].depth = -1;
    // The state sets header lines apart, so a parent index counts from the first row after them.
    if (tiered) link_tree(&items->items[start], items->len - start);
    for (size_t i = start; i < items->len; i++) {
        struct fzt_item *it = &items->items[i];
        it->is_dir = is_dir(item_name(it), dir);
        if (cols.tags >= 1 && (int64_t)it->fields.len >= cols.tags) {
            fzt_strings_drop(&it->tags);
            fzt_parse_tags(fzt_str(&it->fields.items[cols.tags - 1]), &it->tags);
            it->has_tags = it->tags.len > 0;
        }
        it->checklist = it->has_children && field_set(it, cols.checklist);
        it->ticked = field_set(it, cols.ticked);
        if (!it->has_children && field_set(it, cols.input)) {
            fzt_item_set_action(it, STR("input"), fzt_str(&it->fields.items[cols.input - 1]));
        }
    }
}

// The menu in --yaml's file, path relative to dir: false with the exit code in *code once it
// failed.
static bool yaml_items(const struct picker_run *r, str yaml, str dir, struct fzt_items *items, int *code) {
    struct buf path = FZTERM_BUF;
    if (dir.len > 0 && !platform_path_is_absolute(yaml)) platform_path_join(&path, dir, yaml);
    else buf_put(&path, yaml);
    struct buf text = FZTERM_BUF;
    struct buf shown = FZTERM_BUF;
    struct buf cause = FZTERM_BUF;
    struct error err;
    bool loaded = false;
    if (platform_file_read(buf_str(&path), &text, &err) != status_ok) {
        str why = fzterm_os_cause(error_text(&err), buf_str(&path));
        buf_format(&shown, "open %.*s: %.*s", (int)path.len, path.ptr, (int)why.len, why.ptr);
        buf_put(&cause, why);
    } else if (fzt_load_yaml(buf_str(&text), items, &err) != status_ok) {
        fzt_items_drop(items);
        buf_format(&shown, "parsing %.*s: %s", (int)path.len, path.ptr, err.text);
        buf_put(&cause, STR("not a valid menu"));
    } else {
        loaded = true;
    }
    if (!loaded) {
        struct buf whole = FZTERM_BUF;
        buf_format(&whole, "loading yaml: loading %.*s: %.*s", (int)path.len, path.ptr, (int)shown.len, shown.ptr);
        struct logline_field f = {STR("error"), buf_str(&cause)};
        *code = fail(r, buf_str(&whole), STR("couldn't load --yaml"), &f, 1);
        buf_drop(&whole);
    }
    buf_drop(&cause);
    buf_drop(&shown);
    buf_drop(&text);
    buf_drop(&path);
    return loaded;
}

// ---- the ranking

struct ranked {
    struct fzt_score score;
    size_t at;
};

// Best first; ties keep their order.
static int ranked_compare(const void *x, const void *y) {
    const struct ranked *a = x, *b = y;
    int c = fzt_score_compare(b->score, a->score);
    if (c != 0) return c;
    return a->at < b->at ? -1 : a->at > b->at ? 1 : 0;
}

void fzterm_filter_to(struct buf *out, const struct fzt_items *items, str query, const struct fzt_config *cfg,
                      bool show_scores) {
    const struct fzt_ints *search_cols = cfg->search_cols.len == 0 ? &cfg->nth : &cfg->search_cols;
    struct ranked *matched = ALLOC(alloc_heap(), struct ranked, items->len > 0 ? items->len : 1);
    size_t n = 0;
    for (size_t i = 0; i < items->len; i++) {
        const struct fzt_item *it = &items->items[i];
        struct fzt_strings ancestors = {0};
        fzt_ancestor_names(items, it, &ancestors);
        struct fzt_score score = {0};
        struct fzt_index_lists indices = {0};
        if (fzt_score_item(&it->fields, query, search_cols, &ancestors, &score, &indices)) {
            if (cfg->tiered) score.name -= it->depth * cfg->depth_penalty;
            matched[n++] = (struct ranked){score, i};
        }
        fzt_index_lists_drop(&indices);
        fzt_strings_drop(&ancestors);
    }
    qsort(matched, n, sizeof matched[0], ranked_compare);
    struct buf line = FZTERM_BUF;
    for (size_t i = 0; i < n; i++) {
        buf_clear(&line);
        fzt_format_output(&items->items[matched[i].at], cfg, &line);
        if (show_scores) {
            buf_format(out, "[score=N:%lld D:%lld A:%lld] ", (long long)matched[i].score.name,
                       (long long)matched[i].score.desc, (long long)matched[i].score.ancestor);
        }
        buf_put(out, buf_str(&line));
        buf_put_byte(out, '\n');
    }
    buf_drop(&line);
    ALLOC_DROP(alloc_heap(), matched, items->len > 0 ? items->len : 1);
}

// ---- the picker

// The first line of text.
static str first_line(str text) { return str_slice(text, 0, str_find(text, STR("\n"))); }

// ---- a stop

void fzterm_stop_init(struct fzterm_stop *s) {
    *s = (struct fzterm_stop){0};
    platform_mutex_init(&s->lock);
}

void fzterm_stop_drop(struct fzterm_stop *s) {
    if (s->has_live) fzt_live_drop(&s->live);
    s->has_live = false;
    platform_mutex_finish(&s->lock);
}

void fzterm_stop_menu(struct fzterm_stop *s, const struct fzt_live *live) {
    platform_mutex_lock(&s->lock);
    if (s->has_live) fzt_live_drop(&s->live);
    fzt_live_clone(live, &s->live);
    s->has_live = true;
    if (s->stopped) fzt_live_close(&s->live);
    platform_mutex_unlock(&s->lock);
}

void fzterm_stop_now(struct fzterm_stop *s) {
    platform_mutex_lock(&s->lock);
    s->stopped = true;
    if (s->has_live) fzt_live_close(&s->live);
    platform_mutex_unlock(&s->lock);
}

bool fzterm_stop_stopped(struct fzterm_stop *s) {
    platform_mutex_lock(&s->lock);
    bool stopped = s->stopped;
    platform_mutex_unlock(&s->lock);
    return stopped;
}

// A stop's menu, which runs as a loop (fzt_terminal_run_loop) so the stop can close it: its first
// pick (a cancel included) is the answer, and closes it, as fzt_terminal_run's would.
struct first_pick {
    struct fzt_terminal_pick *picked;
    struct fzterm_stop *stop;
};

static void first_setup(void *self, struct fzt_live *live) {
    struct first_pick *f = self;
    fzterm_stop_menu(f->stop, live);
}

static void first_take(void *self, struct fzt_terminal_pick *pick, struct fzt_live *live) {
    struct first_pick *f = self;
    fzt_terminal_pick_drop(f->picked);
    *f->picked = *pick;
    *pick = (struct fzt_terminal_pick){0};
    fzt_live_close(live);
}

// What follows the flags: the rows, then the ranking or the menu. cfg and items are taken.
static int pick(const struct picker_run *r, const struct picker_flags *v, str delimiter, struct fzterm_io *io,
                struct fzt_config *cfg) {
    struct fzt_items items = {0};
    str yaml = flag_text(v->yaml);
    str header = flag_text(v->header);
    if (yaml.len > 0) {
        int code = 0;
        if (!yaml_items(r, yaml, io->dir, &items, &code)) {
            fzt_config_drop(cfg);
            return code;
        }
        cfg->tiered = true;
        if (header.len > 0) {
            struct fzt_item h = {.depth = -1};
            split_fields(header, delimiter, &h.fields);
            items_prepend(&items, &h);
            if (cfg->header_lines == 0) cfg->header_lines = 1;
        }
    } else {
        struct fzt_strings lines = {0};
        struct error err;
        if (fzterm_read_lines(&io->in, io->in_terminal, &lines, &err) != status_ok) {
            fzt_strings_drop(&lines);
            fzt_config_drop(cfg);
            struct logline_field f = {STR("error"), error_text(&err)};
            return fail(r, error_text(&err), STR("couldn't read input"), &f, 1);
        }
        if (lines.len == 0) {
            fzt_strings_drop(&lines);
            fzt_config_drop(cfg);
            return 1;
        }
        struct fzterm_columns cols = {v->input_col, v->tags_col, v->checklist_col, v->ticked_col};
        fzterm_stdin_items(&lines, cfg, delimiter, v->ansi, header, cols, io->dir, &items);
        fzt_strings_drop(&lines);
    }

    str filter = flag_text(v->filter);
    if (filter.len > 0) {
        struct fzt_items data = items;
        if (cfg->header_lines > 0 && cfg->header_lines <= items.len) {
            data.items = &items.items[cfg->header_lines];
            data.len -= cfg->header_lines;
        }
        fzterm_filter_to(io->out, &data, filter, cfg, v->show_scores);
        fzt_items_drop(&items);
        fzt_config_drop(cfg);
        return 0;
    }

    struct fzt_terminal_pick picked = {0};
    struct error err;
    struct fzt_served *screen = io->screen;
    io->screen = nullptr;
    enum status opened;
    if (io->stop != nullptr) {
        struct first_pick first = {.picked = &picked, .stop = io->stop};
        struct fzt_terminal_app app = {.self = &first, .setup = first_setup, .on_pick = first_take};
        opened = screen != nullptr
                     ? fzt_terminal_run_loop_on(screen, &items, cfg, buildinfo_version(), &app, &err)
                     : fzt_terminal_run_loop(&items, cfg, buildinfo_version(), &app, &err);
    } else {
        opened = screen != nullptr ? fzt_terminal_run_on(screen, &items, cfg, buildinfo_version(), &picked, &err)
                                   : fzt_terminal_run(&items, cfg, buildinfo_version(), &picked, &err);
    }
    int code = 0;
    if (opened != status_ok) {
        struct logline_field f = {STR("error"), error_text(&err)};
        code = fail(r, error_text(&err), STR("couldn't open the terminal"), &f, 1);
    } else if (str_eq(buf_str(&picked.kind), STR("cancel")) ||
               (io->stop != nullptr && fzterm_stop_stopped(io->stop))) {
        code = 130;
    } else {
        buf_put(io->out, buf_str(&picked.output));
        buf_put_byte(io->out, '\n');
    }
    fzt_terminal_pick_drop(&picked);
    return code;
}

int fzterm_picker_main(const str *args, size_t count, struct fzterm_io *io) {
    struct picker_flags v = {0};
    struct decl_parsed parsed;
    struct error err;
    if (decl_args_parse(&picker_command, count, args, &v, alloc_heap(), &parsed, &err) != status_ok) {
        fault("fzt's flags: %s", err.text);
    }
    struct picker_run r = {.flags = FZTERM_BUF, .errout = io->errout};
    flags_set(&v, &r.flags);
    int code = -1;
    if (parsed.exit) {
        // The flag package has already told whoever ran fzt.
        buf_put(parsed.stream == decl_stdout ? io->out : io->errout, buf_str(&parsed.text));
        code = parsed.code;
        if (code != 0) {
            struct logline_field f = {STR("error"), fzterm_flag_error(first_line(buf_str(&parsed.text)))};
            log_failure(&r, STR("bad flag"), &f, 1);
            code = 2;
        }
    } else if (v.version) {
        buf_put(io->out, buildinfo_version());
        buf_put_byte(io->out, '\n');
        code = 0;
    }
    if (code < 0) {
        struct fzt_config cfg = {
            .border = v.border,
            .header_lines = v.header_lines > 0 ? (size_t)v.header_lines : 0,
            .tiered = v.tiered,
            .depth_penalty = v.depth_penalty,
            .search_depth = v.search_depth,
            // A plain picker has no commands to offer; keep the `:` palette out.
            .hide_palette = true,
        };
        parse_int_list(flag_text(v.nth), &cfg.nth);
        parse_int_list(flag_text(v.accept_nth), &cfg.accept_nth);
        parse_int_list(flag_text(v.search_cols), &cfg.search_cols);
        fzt_set(&cfg.title, flag_text(v.title));
        fzt_set(&cfg.title_pos, flag_text(v.title_pos));
        fzt_strings_push(&cfg.env_tags, STR("terminal"));
        code = pick(&r, &v, delimiter_of(&v, args, parsed.rest), io, &cfg);
    }
    if (io->screen != nullptr) {
        fzt_served_drop(io->screen);
        io->screen = nullptr;
    }
    buf_drop(&r.flags);
    decl_parsed_drop(&parsed);
    return code;
}
