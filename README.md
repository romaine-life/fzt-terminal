# fzt-terminal

The `fzt` command: an fzf-style picker over piped lines or a YAML menu, drawn by the fzt engine
([ix/fzt](https://forgejo.romaine.life/ix/fzt)), which holds the menu's state, scoring, drawing and
terminal. In C (ported from Rust in ORD-233; the Rust was converted from Go in ATT-139), it is the
world's `fzt` role (`fzterm_run`), and fzt-automate's resident runs the same picker
(`fzterm_picker_main`) on a screen the sessions role draws.

| File | What it is |
| --- | --- |
| `src/picker.c` | The picker: its flags (Go's flag package, through ix/decl, so usage and errors read as they always have), the rows read from a pipe, `--yaml`, `--filter` and the pick |
| `src/fzt_terminal.c` | The `fzt` role: the picker in its own terminal, plus `--pane` and the split's side of it (`--pane-io`) |
| `src/pane.c` | `--pane` in the world's language (ix/language) |
| `src/faillog.c` | The failure log (ix/logline) |
| `src/bench.c` | `fztbench`, the in-process timings |
| `src/main.c` | fzt as its own program, for this repo's tests |

## Use

Pipe lines in, or pass `--yaml`, and get the pick on stdout:

```powershell
'apple', 'banana', 'cherry' | fzt --border --title Fruit
fzt --yaml menu.yaml --header "Name`tWhat"
```

Exit codes follow fzf: 0 picked, 1 no input (every line blank), 2 failed (its message on stderr,
and a line in the failure log), 130 cancelled (Escape at the top, or Ctrl+C anywhere).

- `--filter "query"` prints the matches best first, without a UI, and exits; `--show-scores`
  puts each one's score before it (`[score=N:7 D:0 A:0] apple pie`). Ties keep the input's order.
- Lines are split on `--delimiter` (or `-d`; the one given last wins), a tab by default. `--nth`,
  `--search-cols` and `--accept-nth` name fields by 1-based index; `--accept-nth` picks what is
  printed, the whole line otherwise.
- `--header` adds a header line; `--header-lines N` pins the first N lines as one. Neither is
  filtered or picked.
- `--tiered` makes the rows a tree: the first column is the depth, a row holds the deeper rows after
  it, Enter opens it in place and Escape or Backspace backs up. Parent indices count from the first
  row after the header. `--depth-penalty` (5) lowers a deeper row's score in `--filter`.
- `--input-col N`: a row whose field N is set asks for text on Enter, that field as the hint, and
  prints the pick, a tab and the text.
- `--tags-col N` reads a row's tags (separated by spaces or commas) from field N for tag search.
- Checklists, with `--tiered`: `--checklist-col N` makes a folder whose field N is set a folder of
  checkboxes, and `--ticked-col N` ticks a row whose field N is set as the menu opens (fields count
  after the depth). Inside the folder Enter or a click ticks a row; picking any other row prints the
  pick, then each ticked row, a line each.
- A row naming a folder (relative to the working folder; PowerShell's quotes are stripped) is drawn
  as one.
- `--height`, `--layout` and `--prompt` are accepted and ignored (fzf compatibility). The `:` palette is off: a
  plain picker has no commands.
- `--version` prints the release (ix/buildinfo); `-h` prints the flags.

Every list draws with the menu's tree renderer, so every fzt picker looks alike. The keys are the
fzt engine's (its README has them; `/` shows them in the menu).

A session hands Nelson a checklist through the picker fzt-automate keeps running, since home PCs
install no `fzt.exe` (FT-17):

```powershell
$rows | picker open -t $env:ORDOS_PANE -b none '#{@fzt-automate}' pick --tiered --checklist-col 3 --ticked-col 4 --border --title "Unsubscribe from which senders?"
```

where `$rows` is tab-separated `depth name description checklist ticked`: a depth-0 folder with `x`
in its checklist field, its depth-1 rows (an `x` in ticked suggests a tick), and depth-0 answer rows
beside it.

## --pane

`--pane` is for a caller with no terminal of its own, such as a Claude session's shell: fzt opens a
split under the pane it runs in (the world finds that pane from fzt's process), runs itself there
with the same flags plus `--pane-io <folder>`, waits for that process to end, then prints its answer
and returns its exit code as if it had run in place. The split's height fits the list (a row a line
plus the frame), between 8 rows and half the pane.

The split reads its input from the folder (`in`) and writes its answer (`out`), errors (`err`) and
exit code (`code`) there. The asking fzt writes its process ID to `caller`; the split closes itself,
removing the folder, if that process ends first, since nobody could read an answer then. The split
is marked `@session-set-shell`, so a session restore never reruns it.

Windows only: the asking fzt waits on the split's process handle, which only Windows allows for a
process that isn't its child, so the split's end is an event, not a poll.

## The failure log

fzt writes failures, and nothing else, to `%LOCALAPPDATA%\fzt\fzt.log` (on Linux
`$XDG_CACHE_HOME/fzt/fzt.log`, else `~/.cache/fzt/fzt.log`), which log-ship sends to the app log
pile (FT-1). Every exit 2 writes a line: an unknown or bad flag, a `--yaml` that won't load, input
that can't be read, a terminal that won't open, a `--pane` that fails. A pick, a cancel, an empty
list and `--filter` write nothing.

Any everyday NAS sign-in can read the pile, so a line never holds a query, a pick, an item, a path
or a flag's value: stderr gets the full text, and the log a reduced one. The flags that were set
are logged by name, since they say which tool called fzt. Lines are the estate's standard, written
by ix/logline: an `error` line whose message is fixed wording, then `error` (the reduced cause),
`flags`, `exe` and `version`:

    2026-12-08T03:22:40.138-08:00 pid=72320 error couldn't read input error="no input: pipe a list in or pass --yaml" flags=border exe=fzt.exe version=v0.1.140

A line is one write, so fzts failing at once keep their lines whole, and the file rolls to
`fzt.log.old` past 1 MiB.

## fztbench

`ix.fzt-terminal fztbench` times a menu in process, fzt's engine already running as the resident
fzt-automate holds it: opening a menu to its first frame, and each key to its next frame (FT-18). It
prints every sample as it is taken, then each measurement's median, fastest and slowest, and never
passes or fails: a timing threshold would be a flaky test.

```powershell
.\out\debug\bin\ix.fzt-terminal.exe fztbench -entries 300 -runs 20 -keys "item 1"
```

Its other half, timing a fresh fzt in a new pane, went with the world's move (ATT-55), to be
written again as a world test.

## Build and verify

C, built by [Ammon](https://forgejo.romaine.life/romaine-life/ammon) with its pinned toolchain.
fzt-terminal uses the world's components listed in `uses` (ix/base, ix/buildinfo, ix/decl, ix/fzt,
ix/language, ix/logline and ix/platform, with what those use in turn) and the outside libraries on
the world's list (ix/ix `release/outside.pin`). Beside checkouts of each, one `--with` apiece:

    ammon . --name ix/fzt-terminal --with ix/base=<ix/base> --with ix/fzt=<ix/fzt> ... --outside <release/outside.pin> -j 4

That builds the program (`out/debug/bin/ix.fzt-terminal`) and the tests under ASan and UBSan, and
runs them. Keep local builds to four cores (`-j 4`). TESTING.md has the tests and the manual checks.

## How it ships

As a component of the world: every pull request runs the C suite (pipeline-templates `suites/c`,
topic `ci-c`): the build and tests under ASan and UBSan on Windows and Linux, LeakSanitizer and
ThreadSanitizer on Linux, clang-tidy and the house checker. It ships inside ix.exe once the world is
born (kb c-world-birth-playbook), not as a release of its own.
