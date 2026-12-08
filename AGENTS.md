# fzt-terminal

The `fzt` picker of the ix world, in C (ported from Rust in ORD-233; the Rust was converted from Go
in ATT-139). Read README.md for its flags, `--pane`, the failure log and fztbench, and
[TESTING.md](TESTING.md) before local verification.

- The picker's flags read and fail as Go's flag package did (`Usage of fzt:`, `flag provided but
  not defined: -x`, exit 2): shell scripts and tools across the estate call fzt by name and read its
  output and exit codes. Keep its output, exit codes and messages as they are.
- Menus are drawn by the fzt engine (ix/fzt). The engine owns state, keys, scoring and drawing;
  this repo reads rows and flags and hands them over. A change to how menus look or what keys do
  belongs in ix/fzt.
- A plain picker keeps the `:` palette out (`hide_palette`).
- Log failures only, to the failure log (README's The failure log), never a query, a pick, an item,
  a path or a flag's value. stderr gets the full text.
- Under `--pane` nothing is started outside the world: the split is a request to the sessions role
  through ix/language.

## Development

- Point `LOCALAPPDATA` (`XDG_CACHE_HOME` on Linux) at a temporary folder for any manual run: the
  real log is sent to the NAS, and a test line must never reach it. The tests use `fzterm_log_use`.
- Never run `--pane` from a test or a manual check on Nelson's server: it splits his pane.
- Keep local builds to four cores. Before handing over changes, build and test with Ammon (`-j 4`,
  README's Build and verify) under ASan and UBSan, and run clang-tidy with the C suite's checks and
  c-checker, the house checker. The C suite runs all of them.
- getenv only through platform; no escape sequences outside ix/tui.
