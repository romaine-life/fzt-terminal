// fztbench times an fzt menu in process: fzt's engine already running, as the resident
// fzt-automate holds it. Opening a menu and each key are calls into it, timed around the call
// (FT-18, for FT-17's resident-helper design).
//
// Its other half, timing a fresh fzt in a new pane, went with the world's move (ATT-55): it is to
// be written again as a world test, timing a menu to the cells the window holds.
//
// It prints every sample as it is taken, then each measurement's median, fastest and slowest. It
// passes or fails nothing: timings vary with the machine's load, so a threshold would be a flaky
// test.
#include "internal.h"
#include "platform/core.h"
#include "platform/tty.h"

#include <decl.h>
#include <stdlib.h>

struct bench_flags {
    int64_t entries;
    int64_t runs;
    str keys;
};

static const struct decl_arg bench_args[] = {
    {.long_name = "entries", .help = "entries in the menu", .offset = offsetof(struct bench_flags, entries),
     .default_value = "300", .kind = decl_arg_i64},
    {.long_name = "runs", .help = "samples of each measurement", .offset = offsetof(struct bench_flags, runs),
     .default_value = "10", .kind = decl_arg_i64},
    {.long_name = "keys", .help = "keys typed after opening, one sample each",
     .offset = offsetof(struct bench_flags, keys), .default_value = "item 1", .kind = decl_arg_str},
};

static const struct decl_command bench_command = {
    .name = "fztbench",
    .style = decl_style_go,
    .args = bench_args,
    .arg_count = sizeof bench_args / sizeof bench_args[0],
};

static void menu_yaml(int64_t entries, struct buf *out) {
    for (int64_t i = 0; i < entries; i++) {
        buf_format(out, "- name: fztbench-%03lld item %lld\n  description: entry %lld of the bench menu\n",
                   (long long)i, (long long)i, (long long)i);
    }
}

// One measurement's samples, in milliseconds.
struct series {
    const char *name;
    double *samples;
    size_t len;
    size_t cap;
};

static void series_add(struct series *s, double v, struct buf *out) {
    if (s->len == s->cap) {
        size_t cap = s->cap > 0 ? s->cap * 2 : 16;
        s->samples = s->cap > 0 ? ALLOC_RESIZE(alloc_heap(), s->samples, s->cap, cap) : ALLOC(alloc_heap(), double, cap);
        s->cap = cap;
    }
    s->samples[s->len++] = v;
    buf_format(out, "  %-44s %8.2f ms\n", s->name, v);
}

static int double_compare(const void *x, const void *y) {
    double a = *(const double *)x, b = *(const double *)y;
    return a < b ? -1 : a > b ? 1 : 0;
}

static void series_summary(struct series *s, struct buf *out) {
    if (s->len == 0) {
        buf_format(out, "  %-44s no samples\n", s->name);
        return;
    }
    qsort(s->samples, s->len, sizeof s->samples[0], double_compare);
    buf_format(out, "  %-44s %8.2f %8.2f %8.2f\n", s->name, s->samples[s->len / 2], s->samples[0],
               s->samples[s->len - 1]);
}

static void series_drop(struct series *s) {
    if (s->cap > 0) ALLOC_DROP(alloc_heap(), s->samples, s->cap);
    *s = (struct series){0};
}

// Milliseconds since from, in the wall clock's finest ticks: platform's monotonic clock counts whole
// milliseconds, and a key takes about one.
static double ms_since(int64_t from) { return (double)(platform_unix_ns() - from) / 1e6; }

// Writes what was printed so far: samples show as they are taken.
static void flush(struct buf *out) {
    struct error err;
    if (out->len > 0) (void)platform_stdout_write(buf_str(out), &err);
    buf_clear(out);
}

// fzt's engine already in this process, as a running program holds it: opening a menu to its
// first frame, and each key to the next frame.
STATUS static enum status in_process(str menu, int64_t runs, str keys, struct series *open, struct series *key,
                                     struct buf *out, struct error *err) {
    buf_put(out, STR("in process: fzt's engine linked into fztbench\n"));
    flush(out);
    struct fzt_host_options opts = {.width = 120, .height = 40};
    fzt_set(&opts.title, STR("fztbench"));
    enum status result = status_ok;
    for (int64_t run = 0; run < runs && result == status_ok; run++) {
        int64_t a = platform_unix_ns();
        // Opening answers with the first frame.
        struct fzt_host h;
        struct fzt_host_frame f = {0};
        if (fzt_host_open(&h, menu, &opts, buildinfo_version(), &f, err) != status_ok) {
            fzt_host_frame_drop(&f);
            result = status_failed;
            break;
        }
        series_add(open, ms_since(a), out);
        flush(out);
        for (size_t at = 0; at < keys.len && result == status_ok;) {
            size_t from = at;
            (void)fzt_utf8_next(keys, &at);
            str ch = str_slice(keys, from, at - from);
            struct fzt_key_event ev = {0};
            fzt_set(&ev.key, STR("char"));
            fzt_set(&ev.ch, ch);
            a = platform_unix_ns();
            struct error key_err;
            if (fzt_host_key(&h, &ev, &f, &key_err) != status_ok) {
                struct buf quoted = FZTERM_BUF;
                fzt_quote(&quoted, ch);
                error_set(err, "key %.*s: %s", (int)quoted.len, quoted.ptr, key_err.text);
                buf_drop(&quoted);
                result = status_failed;
            } else {
                series_add(key, ms_since(a), out);
                flush(out);
            }
            fzt_text_drop(&ev.key);
            fzt_text_drop(&ev.ch);
        }
        fzt_host_frame_drop(&f);
        fzt_host_drop(&h);
    }
    fzt_host_options_drop(&opts);
    return result;
}

int fzterm_bench_main(const str *args, size_t count) {
    struct bench_flags v = {0};
    struct decl_parsed parsed;
    struct error err;
    if (decl_args_parse(&bench_command, count, args, &v, alloc_heap(), &parsed, &err) != status_ok) {
        fault("fztbench's flags: %s", err.text);
    }
    if (parsed.exit) {
        int code = parsed.code;
        if (parsed.stream == decl_stdout) (void)platform_stdout_write(buf_str(&parsed.text), &err);
        else (void)platform_stderr_write(buf_str(&parsed.text), &err);
        decl_parsed_drop(&parsed);
        return code;
    }
    decl_parsed_drop(&parsed);
    str keys = v.keys.ptr != nullptr ? v.keys : STR("");
    struct buf menu = FZTERM_BUF;
    menu_yaml(v.entries, &menu);
    struct buf out = FZTERM_BUF;
    str tag = buildinfo_tag();
    if (tag.len == 0) tag = STR("local build");
    buf_format(&out, "fztbench %.*s: %lld entries, %lld runs\n\n", (int)tag.len, tag.ptr, (long long)v.entries,
               (long long)v.runs);
    flush(&out);
    struct series open = {.name = "in process: open menu, first frame"};
    struct series key = {.name = "in process: key, next frame"};
    int code = 0;
    if (in_process(buf_str(&menu), v.runs, keys, &open, &key, &out, &err) != status_ok) {
        struct buf line = FZTERM_BUF;
        buf_format(&line, "fztbench: in process: %s\n", err.text);
        (void)platform_stderr_write(buf_str(&line), &err);
        buf_drop(&line);
        code = 1;
    } else {
        buf_put(&out, STR("\nsummary (ms: median, fastest, slowest)\n"));
        series_summary(&open, &out);
        series_summary(&key, &out);
        flush(&out);
    }
    series_drop(&open);
    series_drop(&key);
    buf_drop(&out);
    buf_drop(&menu);
    return code;
}
