// fzt's command line: the interactive fuzzy picker over standard input or a YAML tree, on ix/fzt's
// engine. Shell scripts pipe a list in and read the selection back:
//
//     $entries | fzt --layout reverse --border --header "Remove which repo?"
//     fzt --yaml menu.yaml --title "What would you like to do?"
//     ls | fzt --filter "query"          # non-interactive: ranked matches
//     $rows | fzt --input-col 3          # rows with a 3rd field ask for text
//     $rows | fzt --tiered --checklist-col 3 --pane  # a menu holding a checklist, in a split of its pane
//
// fzterm_run is the world's fzt role; src/main.c is fzt as its own program, for this repo's tests.
// fzterm_picker_main is the picker alone, which fzt-automate's resident also runs on a screen the
// sessions role draws (struct fzt_served). fzterm_bench_main is fztbench, the in-process timings.
//
// Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130 cancelled.
#ifndef FZTERM_H
#define FZTERM_H

#include <stddef.h>

#include <base.h>
#include <fzt.h>
#include <language.h>

// fzt's role in the world: the name the world starts it by.
#define FZTERM_ROLE "fzt"

// The fzt role: args are the count words that follow the role's name; the exit code. --pane's split is fzt's own run,
// typed (FztPane), never fzt's name and words.
int fzterm_run(const str *args, size_t count);
// fzt started typed (an AppRun; kb ix-names-concepts-not-words): FztPane, --pane's split, the picker with the flags it
// was given reading its input from, and writing its answer, errors and exit code to, the folder; the exit code.
int fzterm_typed(const struct lang_app_run *run);
// A pane a build before split --pane's picker off in by its words (args after fzt's name: the flags and
// --pane-io <dir>; cwd unread): its run (FztPane), read once, as a new run from a; nullptr for any other words, a
// person's, which stay words.
struct lang_app_run *fzterm_carry(struct allocator *a, const str *args, size_t count, str cwd);
// fzt as its own program, for this repo's tests: args follow the program's name, and --pane's split
// starts this program's own file.
int fzterm_main_args(const str *args, size_t count);

// Where a picker reads its rows: up to cap bytes into buffer, *got 0 at the end.
struct fzterm_reader {
    void *self;
    enum status (*read)(void *self, void *buffer, size_t cap, size_t *got, struct error *err);
};

// A stop another thread ends a running picker's menu with (fzterm_stop_now, src/internal.h).
struct fzterm_stop;

// Where a picker reads its rows, writes its pick and its errors, and draws.
struct fzterm_io {
    struct fzterm_reader in;
    // Standard input is a terminal: there is no list piped in.
    bool in_terminal;
    // What it prints (the pick, or --filter's matches) and its errors, appended; the caller writes
    // them out.
    struct buf *out;
    struct buf *errout;
    // The terminal to draw on (taken, even when the picker draws nothing); nullptr is the one this
    // process runs in.
    struct fzt_served *screen;
    // The folder a row's relative path is read from (a folder gets its icon); empty is this
    // process's.
    str dir;
    // What another thread may end the menu with, which then ends as cancelled (130); nullptr for
    // none. A --pane split's: its caller ending closes it (ORD-985).
    struct fzterm_stop *stop;
};

// Runs the picker with args (fzt's flags) and returns its exit code.
int fzterm_picker_main(const str *args, size_t count, struct fzterm_io *io);

// The rows read to in's end, without blank lines or a line's trailing carriage returns, appended
// to lines (each its own). A terminal is no input: an error. A line over 1 MiB is an error, in Go's
// bufio.Scanner's words.
STATUS enum status fzterm_read_lines(const struct fzterm_reader *in, bool terminal, struct fzt_strings *lines,
                                     struct error *err);

// The non-interactive ranking (Go: tui.FilterTo): every item matching query, best first (ties in
// their order), printed as fzt prints a pick, a line each, appended to out. With show_scores each
// line starts with its score on each tier.
void fzterm_filter_to(struct buf *out, const struct fzt_items *items, str query, const struct fzt_config *cfg,
                      bool show_scores);

// The file fzt's failures are logged to, which the world hands its roles (kb world-owns-every-log):
// until then, %LOCALAPPDATA%\fzt\fzt.log (the cache folder's fzt/fzt.log elsewhere) unless a
// caller names another here first. Tests name a throwaway one.
void fzterm_log_use(str path);
// Gives back what the log holds, for a test's leak count.
void fzterm_log_close(void);

// fztbench: times an fzt menu in process, fzt's engine already running, as a resident holds it.
// args follow the program's name (-entries, -runs, -keys); the exit code.
int fzterm_bench_main(const str *args, size_t count);

#endif
