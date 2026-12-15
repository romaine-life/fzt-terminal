# Local testing

fzt-terminal is C, built by anvil/builder. Build and test from the feature worktree as README's
Build and verify says: the builder builds the program and the tests under ASan and UBSan and runs
them. The C suite also runs LeakSanitizer and ThreadSanitizer on Linux, clang-tidy and c-checker;
run those too before pushing. Check each command's exit code, and keep local builds and tests to
four cores.

| Test | Behavior covered |
| --- | --- |
| `test/picker_test.c` | Flags, help and their errors as Go wrote them; rows from a pipe (blank lines, carriage returns, invalid UTF-8, Go's 1 MiB line limit); a tree's links, checklists, tags, input rows and folders; `--filter`'s ranking; `--yaml`; and the failure log's lines |
| `test/pane_test.c` | `--pane`'s arguments and the split's height; the split's side (`--pane-io`), answering through its folder; fztbench on a small menu |

A test never opens a split: that needs the world's sessions role, and on a home PC would split
Nelson's pane. A split's watch of a live caller isn't tested either: platform's watch is a thread
that lasts until the watched process ends, which would be the test itself.

## Manual checks

Point `LOCALAPPDATA` at a temporary folder first, so a failure's line goes there and not to the
real log (which is sent to the NAS):

```powershell
$fztQa = Join-Path ([IO.Path]::GetTempPath()) ('fzt-qa-' + [guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $fztQa
$fztLocal = $env:LOCALAPPDATA
$env:LOCALAPPDATA = $fztQa
$fzt = (Resolve-Path .\out\debug\bin\ix.fzt-terminal.exe).Path
'grape', 'apple pie', 'banana' | & $fzt --filter ap --show-scores
& $fzt --bogus; $LASTEXITCODE                      # 2, and a line in $fztQa\fzt\fzt.log
Get-Content (Join-Path $fztQa 'fzt\fzt.log')
$env:LOCALAPPDATA = $fztLocal
```

The interactive picker needs a terminal: run it in a throwaway server's pane
(`tmux-throwaway start <name>`), never in Nelson's, and end the server by its exact name when done.
Remove only this run's `fzt-qa-*` folder.
