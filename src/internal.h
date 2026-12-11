// fzt-terminal's own parts, shared by its files and its tests: the failure log, the picker's
// helpers and --pane's.
#ifndef FZTERM_INTERNAL_H
#define FZTERM_INTERNAL_H

#include <stddef.h>
#include <stdint.h>

#include <base.h>
#include <buildinfo.h>
#include <fzt.h>
#include <logline.h>
#include <platform.h>

#include "fzt_terminal.h"

// A buf from the heap, empty.
#define FZTERM_BUF ((struct buf){.a = alloc_heap()})

// ---- the failure log (faillog.c)
//
// fzt's failures in the file log-ship sends to the app log pile. Every home PC can read the pile,
// so no caller hands this a query, a pick, an item or a path. A line is one write, which keeps it
// whole when several fzts fail at once, and the file rolls to fzt.log.old past 1 MiB (logline's).

// Logs one failure as an error line: msg is fixed wording, fields its fields, then the program's
// file name (exe) and fzt's version (version).
void fzterm_log_failure(str msg, const struct logline_field *fields, size_t count);

// ---- the picker (picker.c)

// A parse error's text kept only when it holds nothing but a flag's name.
str fzterm_flag_error(str text);
// Why a file wouldn't load, without its path: the system's own words, from platform's error for
// path.
str fzterm_os_cause(str text, str path);
// Rust's String::from_utf8_lossy: each maximal invalid run of bytes becomes U+FFFD, appended to out.
void fzterm_utf8_lossy(str bytes, struct buf *out);
// The 1-based fields that carry a row's settings (0: none).
struct fzterm_columns {
    int64_t input;
    int64_t tags;
    int64_t checklist;
    int64_t ticked;
};
// The picker's items from piped lines (read), appended to items: the header first, then the rows,
// linked into a tree when cfg->tiered is set, which it then sets (every list draws as a tree). A
// row's fields set its settings by cols; a row naming a folder (relative to dir) is drawn as one.
void fzterm_stdin_items(const struct fzt_strings *read, struct fzt_config *cfg, str delimiter, bool ansi, str header,
                        struct fzterm_columns cols, str dir, struct fzt_items *items);
// A reader over text in memory.
struct fzterm_text_reader {
    str text;
    size_t at;
};
struct fzterm_reader fzterm_text_reader(struct fzterm_text_reader *r);

// ---- --pane (pane.c)
//
// The split's folder holds its input (in), its answer (out), its errors (err), its exit code (code)
// and the asking fzt's process ID (caller).
#define FZTERM_PANE_IN "in"
#define FZTERM_PANE_OUT "out"
#define FZTERM_PANE_ERR "err"
#define FZTERM_PANE_CODE "code"
#define FZTERM_PANE_CALLER "caller"

// Whether an argument is --pane or -pane, with or without a value.
bool fzterm_is_pane_flag(str a);
// --pane-io <dir> (internal to --pane): true with the folder in *dir (borrowed from args) and the
// other arguments in *rest (args' own strs in a new array of *rest_count, dropped with
// fzterm_args_drop).
bool fzterm_pane_io_arg(const str *args, size_t count, str *dir, str **rest, size_t *rest_count);
void fzterm_args_drop(str *args, size_t count);
// Whether --pane is among the flags (before --), and not --pane=false.
bool fzterm_has_pane(const str *args, size_t count);
// Whether the menu comes from --yaml, which the split loads itself.
bool fzterm_has_yaml(const str *args, size_t count);
// The split's flags: those before --, without --pane, in a new array (fzterm_args_drop).
void fzterm_pane_args(const str *args, size_t count, str **out, size_t *out_count);
// The split's height: a row per line plus the frame, between 8 rows and half the pane it splits,
// total rows high (0: unknown).
int64_t fzterm_pane_height(int64_t total, size_t rows);

// A failure of --pane: what whoever ran fzt is shown, and the fixed wording the log keeps.
struct fzterm_pane_failed {
    struct buf shown;
    const char *logged;
};

// Runs fzt (program, then args) in a split under the pane this fzt runs in, lines as its input
// (nullptr with --yaml, which the split loads from the same folder), and sets *code to its exit
// code once the split's fzt has ended. What the split printed is appended to out and errout. On
// failure, *failed says why (its shown text the caller's to drop).
STATUS enum status fzterm_run_in_pane(const str *program, size_t program_count, const str *args, size_t count,
                                      const struct fzt_strings *lines, struct buf *out, struct buf *errout,
                                      int *code, struct fzterm_pane_failed *failed);

// Removes a --pane folder and the files in it; what can't be removed stays.
void fzterm_remove_folder(str dir);
// Waits for process pid to end. A process that can't be watched (already gone) counts as ended.
void fzterm_wait_for_process(uint32_t pid);

// A running picker's stop. The picker hands its menu over as the menu opens, and fzterm_stop_now
// closes it from any thread: at once when it is open, else as it opens. It is never a process's
// exit: in the world a picker is an app on a thread of the world's one process (ORD-985).
struct fzterm_stop {
    struct platform_mutex lock;
    struct fzt_live live; // the menu's, while has_live
    bool has_live;
    bool stopped;
};

void fzterm_stop_init(struct fzterm_stop *s);
void fzterm_stop_drop(struct fzterm_stop *s);
// The menu that has opened (live is the menu's own; the stop keeps a handle of its own).
void fzterm_stop_menu(struct fzterm_stop *s, const struct fzt_live *live);
// Ends the menu: now if it is open, else as it opens.
void fzterm_stop_now(struct fzterm_stop *s);
bool fzterm_stop_stopped(struct fzterm_stop *s);

#endif
