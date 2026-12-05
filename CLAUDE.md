# fzt-terminal

Terminal renderer for fzt. Provides the tcell-based full-screen TUI that's consumed as a Go library by `fzt-automate`, `fzt-picker`, and `fzt-browser`'s headless session. Imports the fzt engine (`forgejo.romaine.life/ordos/fzt`) for state and scoring, and `forgejo.romaine.life/ordos/fzt-frontend` for the command palette and shared interaction behavior.

The other half of the old fzt-terminal — the browser renderer and the WASM bridge — now lives at `github.com/romaine-life/fzt-browser`. The shell-automation CLI lives at `forgejo.romaine.life/ordos/fzt-automate`. The command palette + credential + API sync live at `forgejo.romaine.life/ordos/fzt-frontend`. See the 2026-04-16 split history at the bottom.

## Rust (ATT-139)

The `fzt` command and `fztbench` are Rust: the crate `fzt-terminal` at the repo root (`src/`), on the Rust fzt (ordos/fzt `rust/`), whose loop holds the item editor, ANSI colours, the menu check and a served terminal. `fzt_terminal::run` is ordos's `fzt` role (`ordos.toml`); `src/main.rs` is fzt as its own program; `src/picker.rs` is the picker (its flags through goflag, the Go flag package's port, so usage and errors read as before), `--filter`, and the rows read from a pipe; `src/pane.rs` is `--pane` in the world's language (the at-language crate); `src/faillog.rs` the failure log (logline); `src/bin/fztbench.rs` the in-process timings. fzt-automate's resident runs `fzt_terminal::picker::main` on a served terminal.

The Go `tui` and `host` packages stay: at-claude, guitar-tabs, gvoice-tui, ozzy-mari-extravaganza and recorder still draw their menus through `tui`, and `host/suite_test.go` records the Rust fzt's shared cases. `tui/loopcases_test.go` records the menu loop's cases into an fzt checkout (fzt's `testdata/loop`). The Go programs (`app/fzt`, `cmd/fzt`, `cmd/fztbench`) are gone; the sections below that name them describe the Rust files that replace them. The Go `picker` package and `internal/faillog` stay only while the Go fzt-automate imports them, and go with it (ATT-139).

The Rust picker is held to the Go one by `tests/data/picker.json`, recorded by `testdata/compare` (its own Go module on fzt-terminal v0.1.249, the last Go picker: `cd testdata/compare && go run . ../../tests/data/picker.json`): rows and flags in, stdout, stderr and the exit code out, keys pressed for interactive cases; `tests/picker.rs` replays it. Recorded on Windows (paths in the messages).

## Architecture

```text
fzt (engine)                    fzt-terminal (this repo)
  core.State, core.HandleKey      tui/                -- terminal renderer (tcell + raw TTY)
  core.TreeContext, scoring
  render.Canvas, render.Session

fzt-frontend (interaction layer)
  frontend.InjectCommandFolder    consumed by tui/ for palette injection
  frontend.HandleCommandAction    consumed by tui/ for action routing
  frontend.CheckMenuStale          consumed by tui/sync.go for the background check (failures shown, not swallowed)

Consumers of this repo's tui package:
  fzt            (cmd/fzt)    -> picker.Main in its terminal: the fzf-style picker CLI, plus --pane
  picker         (picker/)    -> fzt's flags, rows and pick; fzt-automate --serve runs it on a screen the sessions role draws
  fzt-automate   (CLI)        -> tui.Run for the shell menu
  fzt-picker     (Windows)    -> tui.NewTreeSession headless, rendered via CGo/GDI
  fzt-browser    (WASM)       -> tui.NewTreeSession headless, rendered via ANSI in browser
```

## Package guide

### fzt-frontend (imported, not in this repo)

Shared frontend behavior lives in `forgejo.romaine.life/ordos/fzt-frontend`:

Shared frontend behavior imported by every fzt app:

- **`InjectCommandFolder`** -- appends the `:` command folder to the item tree. Single-level (`:` -> core commands) when no frontend is registered; two-level (`:` -> frontend commands + `::` -> core commands) when `FrontendName` is set. The `:` root is visible at root since 2026-04-19 (discoverability over stealth; was previously `Hidden: true`). Skips injection entirely if `Config.HidePalette` is set (e.g. unauthenticated homepage visitors) or if a `:` palette already exists in the loaded cache (data-driven mode).
- **`HandleCommandAction`** -- routes leaf selections in the command tree by `Item.Action.Target` (stable command identifier) with fallback to `Fields[0]`. Handles version toggle, validate, updatetimer, sync, edit modes (add-after, add-folder, rename, delete, inspect, save), and internalized shell commands (load-*, unload). Frontend commands matched by name or action string.
- **`EngineVersion`** -- the fzt engine version the binary was built against, read from its Go build info (fzt-frontend v0.1.73 on; it used to be stamped with `-X`).
- **`ApplyConfig`** -- sets frontend identity (name, version, commands) from Config onto State before command injection.
- **EnvTags / DisplayCondition** -- environment-based command filtering. `Config.EnvTags` declares the runtime capabilities (e.g. `["terminal"]` for automate, `["wasm", "browser"]` for the WASM bridge). During command tree construction (`buildCoreLevelCommandTree` / `buildTwoLevelCommandTree`), items with a non-empty `DisplayCondition` are skipped unless the condition string is present in `EnvTags`. Example: the `update` command has `DisplayCondition: "terminal"` so it only appears in the terminal palette, never in the browser. Tags are defined in `core.Config`, propagated to `core.State.EnvTags`, and checked via `hasEnvTag()`. The engine's `core.Item.DisplayCondition` field and `core.State.EnvTags` field are the underlying storage.
- **`HandleValidate` / `ReadJWTSecret`** (`credential.go`) -- credential store integration via go-keyring (Windows Credential Manager / KWallet / macOS Keychain). HandleValidate is invoked from the validate command in the `::` core palette.
- **`sync.go`** (root package) -- API-backed tree sync. Generic `FetchTree(token, treeID)` / `SaveTree(token, treeID, tree, baseVersion)` against `/fzt/tree/:id`. `SyncMenu` / `SaveMenu` are thin wrappers that call the generics with `MenuTreeID(claims.Sub)` (→ `"<sub>-menu"`). YAML serialization to `menu-cache.yaml`. Version number persisted to `.menu-version` for next launch.

### `tui.Live` -- a frontend that stays open

`RunLoop` hands every pick to a frontend with the menu still on screen; `Live` changes the menu from any goroutine. `Update` edits the state, `Reload` swaps the items, `Show` swaps the items and the `Config` (one screen for a command's several steps, so nothing flashes; Escape there clears the search, then sends a `cancel` from any folder, and fzt's letter navigation never takes over the title), and `Ask` takes over the text box for one answer, which returns as an `input` pick, with Escape as a `cancel`. fzt-picker's `fzt-files` walks a command through its steps this way.

### `host/` -- the shared cases the Rust fzt answers

`host.Session` wraps a headless tree session for a host app (first one: spotify_player's command palette). The host sends key events and gets back a `Frame` of data to draw (`render.VisibleRow`s, `PromptState`, `UIState`), plus a `Result` once the user picks: `select` with the entry's `action`, `prompt` with typed text after the host called `Prompt`, `command` for a host command from the `:` palette, or `cancel`. `:` palette commands run through `frontend.HandleCommandAction`, as in `tui.Run`; the host names itself with `frontend` and `version`, which the palette's version entry shows beside fzt's. It was exported as `fzt.dll` (`cmd/fztlib`) for the Rust apps until they took the Rust fzt; the DLL was retired 2026-12-01 (FT-17), and the package stays for the shared cases below.

The Rust fzt (the fzt repository's `rust/`, FZT2-10) is this session written again, with this package's palette and the scrolling `tui` does as it draws, and must answer identically. `host/suite_test.go` holds them to it: it writes the shared cases (a menu, options and steps, with the hash of each frame this session answers, as its JSON is written) into the fzt repository's `testdata/host`, and checks this session against the cases of the fzt version `go.mod` requires; the Rust crate replays the same cases. So a change here to what a frame holds, how keys act, the `:` palette (fzt-frontend) or `tui`'s scrolling changes the Rust fzt too: record the cases again into an fzt checkout (`FZT_SUITE_RECORD=<checkout> go test ./host -run TestSharedCases`, with `go.mod` replacing fzt by it) and make the Rust side match, as fzt's CLAUDE.md lays out.

Each case also records the screen this session draws at every step (`screens`: its ANSI text and cursor, drawn again with the title's flash left out), which the Rust fzt's renderer (ATT-68) must draw byte for byte, so `Options` carries how the menu is drawn (`border`, `titlePos`, `label`, `header`, `hidePalette`, `hidePromptBar`, `fitHeight`) and `Click` takes a click on a row; a change to `tui`'s drawing changes the Rust fzt's too. A file recorded before screens has none, and is checked by its frames alone.

### `cmd/fztbench/` -- how fast a menu opens, loaded or fresh

`fztbench` times an fzt menu two ways, so the comparison behind FT-17's resident helper can be rerun whenever fzt's engine or the way the sessions role opens fzt changes (FT-18). In process, with fzt's engine already running, as the resident fzt-automate holds it: opening a menu to its first frame, and each key to its next frame. In a new pane, as the at menu's `palette open` opens fzt today: a fresh program started directly (no shell) on a `tmux-throwaway` server, from the command reaching tmux to the program running and to `fzt.exe`'s first row reaching tmux, read through a control-mode client that also sends the commands, so no ordos client start is counted. Drawing on screen isn't counted, so a real popup is a little slower. It prints every sample, then each measurement's median, fastest and slowest, and never passes or fails: a timing threshold would be a flaky test. Windows only. Releases ship it and at-update installs it in `C:\Program Files\at-home\fzt\current`. Home PCs no longer install `fzt.exe` (FT-17, 2026-12-01), so the new-pane half runs only when `--exe` names an fzt.exe build.

```powershell
& "C:\Program Files\at-home\fzt\current\fztbench.exe"   # in process only
cargo run -j 4 --release --bin fztbench -- --runs 20
```

On nelsonpc, 2026-11-30, fzt v0.1.228, 300 entries: in process about 2 ms to open and 1 ms a key; in a new pane 20 to 75 ms to a running program and 30 to 175 ms (medians 60 to 75) to the menu in tmux.

### `internal/faillog` -- the failure log

`fzt` writes failures, and nothing else, to `%LOCALAPPDATA%\fzt\fzt.log` (or the file `FZT_LOG` names, which tests use), which `appLogs` in the home profile's `machine/state.json` sends to the app log pile (OpenProject FT-1, log-ship's `docs/app-logs.md`). Every exit 2 writes a line: an unknown or bad flag, a `--yaml` that won't load, input that can't be read, a terminal that won't open, a result that can't be written. So does a panic on the main goroutine, which then carries on and dies as before; a fatal runtime error (a concurrent map write) or a panic on another goroutine reaches stderr only. A pick, a cancel, an empty list and `--filter` write nothing.

The pile can be read by any everyday NAS sign-in, so a line never holds a query, a pick, an item, a path or a flag's value: stderr gets the full text, and the picker hands the log a reduced one (`fail`, `flagError`, `yamlCause` in `picker/`). The flags that were set are logged by name, since they say which tool called fzt. A panic is logged by its runtime error text, or only its type for any other value, plus function names and lines. Library callers of `tui` keep their own logs; nothing under `tui/` writes here. Lines are the estate's standard, written by `forgejo.romaine.life/ordos/logline` (OpenProject AHT-204): an `error` line whose message is fixed wording (`couldn't load --yaml`, `bad flag`, `crash`), then fields: `error` (the reduced cause, or a panic's text or type), `stack` for a crash, `flags`, `exe` and `version`, e.g. `2026-11-26T01:58:12.311-08:00 pid=54224 error couldn't read input error="no input: pipe a list in or pass --yaml" flags="" exe=fzt.exe version=v0.1.140`. A line is one write, so concurrent fzts keep it whole (`internal/faillog` tests this across processes), and the file rolls to `fzt.log.old` past 1 MiB.

### `tui/` -- Terminal renderer

Full-screen TUI rendering via tcell. Key files:

| File | Purpose |
| ------ | --------- |
| `tui.go` | Entry points: `Run` (full-screen), `NewTreeSession` (headless), `Simulate` (testing). Every list draws with `drawUnified` (`drawTree` draws the frame, `popup.go` the `/` pop-up over it), whatever `Config.TreeMode` says: there is one style, the menu's (ATC-195; the old fzf-style flat drawing, a bare prompt line over the rows, was removed once nothing but three forgotten pickers still used it). `drawBorderTopWithTitle` renders the title bar with titleStyleHint (0=default cyan, 1=green success, 2=red error, 3=neutral slate, 4=nav-mode NavModeFg, 5=search-mode SearchModeFg) and syncIcon parameters. |
| `tree.go` | Unified tree renderer: `drawUnified` draws prompt bar + tree as a single navigation surface. `drawTreeRow` renders individual rows with icons, indentation, match highlighting. Headers start at borderOffset+5 to match tree row layout (2 selection + 2 icon + 1 buffer). `descColumn` places the description column: it fits the entries of the folder you are in (the top level until one is entered), so it moves only when a folder is entered or left, never as the selection moves or a search or click opens folders in place; a longer name pushes only its own description right, except on a row outside the folder you entered (a level above it, or the folder's own row), where it is cut to the column with `…` (FT-15). Nelson asked for the columns to resize only as folder levels are entered; FT-7 and FT-9 had it follow the selection instead (FT-14). |
| `sync.go` | Background sync check: `initSyncCheck`, `checkBookmarkStaleness`. 1-second ticker goroutine posts `tcell.EventInterrupt` for live redraws. 20-minute sync interval with `.last-sync-check` file. SyncIcon rendering (yellow icon in top-right corner). |
| `style.go` | Semantic color constants (Catppuccin Mocha palette mapped to tcell colors). CSS equivalents documented in comments. Exports `PaletteRGB` (tcell color → RGB map), `ColorToRGB()` (any tcell color to RGB), `BaseBgRGB`/`TextFgRGB` (default bg/fg), `DefaultFontName`/`DefaultFontSize` (the GDI font, `CaskaydiaMono NF`), `NavModeFg`/`SearchModeFg` (mode-indicator colors). Used by GDI renderers (picker) to stay aligned with the terminal palette. |
| `canvas.go` | `tcellCanvas` wraps `tcell.Screen` to satisfy `render.Canvas`. |
| `commands.go` | Currently empty (placeholder). |

### Browser rendering — moved

The `web/` folder (JS/CSS shim) and `cmd/wasm/` (WASM bridge) both moved to `github.com/romaine-life/fzt-browser` on 2026-04-16. That repo publishes `fzt.wasm` + the four JS/CSS files as release assets; `my-homepage` and `fzt-showcase` download from there. See the fzt-browser CLAUDE.md for the WASM API reference.

### Build script — removed

`build/` was deleted post-split since this repo produces no binaries. Build helpers for consumers live in their own repos (e.g. `fzt-automate`'s `.github/workflows/build.yml`).

## Style system

- **Palette**: Catppuccin Mocha. Terminal uses tcell color constants mapped to the 16-color palette. Browser uses the same hex values via `fzt-web.js` DEFAULT_PALETTE and CSS custom properties.
- **Font**: Perfect DOS VGA 437 (primary), Cascadia Code / Fira Code / JetBrains Mono (fallbacks). Nerd Font Mono for icons.
- **CRT effects** (browser only): scanline overlay, vignette, border-radius, font-smoothing disabled.

## Command palette

The `:` item is a hidden folder injected into every fzt app's item tree.

- **No frontend registered** (`FrontendName == ""`): `:` -> core commands (version toggle, validate, updatetimer, sync, update).
- **Frontend registered**: `:` -> frontend commands + `::` subfolder -> core commands. The frontend registers commands via `State.FrontendCommands` or WASM `fzt.addCommands()`.

The prompt shows scope breadcrumbs when inside command folders.

### Disambiguation of on/off leaves

The command tree may contain multiple items named "on" and "off" (e.g. under `whoami`). These are NOT ambiguous -- fzt's ancestor matching lets users type "whoami on" to reach the exact item. Note: `version` is now a single toggle leaf (not a folder with on/off children); selecting it flips TitleOverride and its description shows the version string. See `fzt/core/scorer.go` ScoreItem comment for the design rationale. Never rename on/off items to be unique.

### FrontendCommands nesting

`CommandItem.Children` enables one level of nesting in the `:` palette. Parent commands with children appear as folders; selecting a child returns its `Action` string. In `buildTwoLevelCommandTree`, index math reserves contiguous ranges: `idx++` for the parent, then `idx += len(cmd.Children)` for children. Items must be appended in the same order indices were reserved.

### Startup flow (terminal -- `tui.Run`)

1. Items loaded from `menu-cache.yaml` (synced from `/fzt/tree/<sub>-menu` endpoint) instead of static root.yaml
2. `tui.Run(items, cfg)` -- creates tcell screen, delegates to `runWithSession`
3. `core.NewState(items, cfg)` -- creates root context with AllItems
4. `applyFrontendConfig(s, cfg)` -- copies FrontendName/Version/Commands + HidePalette to State
5. `terminal.InjectCommandFolder(s, EngineVersion)` -- appends the `:` palette folder (visible at root; skipped entirely when `HidePalette` is set)
6. `enterStartFolder` -- with `Config.StartFolder` set, opens the menu inside that folder as if the user had entered it (`core.EnterFolder`; Escape backs out to the root), or shows "no folder X in this menu" in the title when it isn't there. It runs after the palette is injected, which rebuilds the root.
7. `initSyncCheck` -- starts 1-second ticker goroutine that posts `tcell.EventInterrupt` for live redraws; checks bookmark staleness on a 20-minute interval
8. Render loop: `drawUnified` -> `PollEvent` -> `HandleUnifiedKeyResult` -> `processAction` -> repeat, until a pick ends it. `Run` returns a `Pick`: its kind (`select`, `input`, `command`, `cancel`), the picked item itself, and the pick as text (`Output`, what the `fzt` CLI prints). A frontend acts on `Pick.Item`, never by looking the name up: two items can share a name (HOMECFG-20). Title bar is a dynamic status area managed via `State.SetTitle`/`ClearTitle`.

### Long-lived menu (`tui.RunLoop`)

`RunLoop(items, cfg, setup, onPick)` is `Run` for a frontend that stays open (fzt-automate `--popup`, SHELL-247). Every pick goes to `onPick` on the menu's goroutine with the menu still drawn, and the menu then returns to rest (search cleared); Escape at the top hands `onPick` a cancel instead of ending, and the frontend ends the menu with `Live.Close()`. Work that takes time runs on another goroutine and reaches the menu through `*Live`: `Update(func(*core.State))`, `Reload(items)`, `Close()` (a fresh state that keeps the panel and overrun marks) and `OnAbort(f)` (what Escape does while the state is `Frozen`). `Run` and `RunLoop` share `sessionLoop`. With `Config.ShowPanel`, `drawUnified` reserves `core.PanelRows` rows above the prompt bar for `State.Panel`: a box titled "command output" around its `core.PanelLines` lines (border and text colored by `Panel.Style`, an ellipsis when `Clipped`; dimmed "nothing run yet" while empty), and rows in `State.Overruns` carry a red `!`. An entry with `Item.Input` asks for its text in the prompt box before it is picked, as an input leaf does, and `:inspect` shows and edits `quick` and `input` on command entries.

A search from the top also finds the folders a `core.SearchedProvider` names (fzt-automate's open windows) before anyone opens them: each time a search starts at the top (the query going from empty to typed, in the menu's own context), `sessionLoop` lists them on goroutines of their own (`searchedLoads`, one at a time per folder) and hands each folder's rows to `core.FillFolder` as they arrive, which re-runs the search on screen. So typing a program's name finds its open window, listed when that search began, and the window wins a tie with the program's entry lower in the menu (FT-19). `Run` does the same.

### Startup flow (WASM -- `cmd/wasm/main.go`)

1. JS calls `fzt.loadYAML(yaml)` -> stores parsed items
2. JS calls `fzt.setFrontend({name, version})` -> buffers in `pendingFrontend`
3. JS calls `fzt.addCommands([...])` -> buffers in `pendingCommands`
4. JS calls `fzt.init(cols, rows)` -> creates session, applies pending config, injects commands
5. Subsequent: `fzt.handleKey(key, ctrl, shift)` -> returns `{ansi, action}`

The pending* variables buffer config because InjectCommandFolder runs during init and needs FrontendName/Commands already set on State.

### Action string format

All key/click handlers return an action string:

- `""` -- handled internally (version toggle, validate, updatetimer, sync, scope change)
- `"cancel"` -- user quit (Escape from root)
- `"select:<output>"` -- leaf selected. Output is the formatted item fields per AcceptNth.
- `"loaded"` -- load-* command completed (auto-syncs and exits)
- `"unloaded"` -- unload command completed (clears cache and exits)
- Any other string -- frontend command action (e.g., `"edit"`, `"copy-yaml"`)

### Cross-repo references

- Scoring engine (TieredScore, FuzzyMatch, FilterItems, ancestor matching): `fzt/core/scorer.go`, `fzt/core/tree.go`
- Ancestor matching design doc: `fzt/CLAUDE.md` "Ancestor matching eliminates name collisions"
- Homepage bookmark integration: `my-homepage/frontend/fzh-terminal.js`
- Config field semantics: `fzt/CLAUDE.md` "Config field relationships"

## Keyboard model

Two explicit modes, search-as-default, Shift-is-Shift.

### States

fzt has two primary modes and several edit modes. The primary modes are mutually exclusive. Edit modes layer on top and disable most of the primary mode's keys until the edit is confirmed or canceled.

**Search mode** (default). Typing fills the query; Enter commits the top match or scopes into the top folder; arrows or backtick enter normal mode. Prompt icon: magnifying glass (`\uF002`, yellow).

**Normal mode** (cursor on tree). Typing is no longer input; lowercase `hjkl` navigates; Backspace returns to search (the `/` pop-up's "search" row returns with the query kept). Prompt icon: arrow (`\uF0A9`, teal).

**Edit modes** (`State.EditMode` non-empty). Entered from palette commands (`rename`, `add-after`, `add-folder`, `delete`, `inspect`). Under rename or property-edit, every printable key goes to `EditBuffer` via `handleRenameKey`; Enter confirms, Escape cancels. Under the other edit modes, the user navigates to a target and confirms with `Shift+Enter`.

Additional ambient flags: `StatesBannerOn` (action-preview inspector; suppresses leaf execution), `InspectTargetIdx >= 0` (inspection property rows visible under the target). Neither changes key meaning significantly but both affect rendering.

### Key table, by mode

Legend: ✓ = handled, ▸ = has side effect, — = unbound / silent, ↩ = transitions to another state.

| key | search | normal | rename / property-edit |
| --- | --- | --- | --- |
| printable rune (incl. capital, symbol) | ✓ append to query (except `/`) | — silent (except `h`/`j`/`k`/`l`) | ✓ append to `EditBuffer` |
| `h`/`j`/`k`/`l` (lowercase) | ✓ append to query | ✓ nav left/down/up/right | ✓ append to buffer |
| `/` | ↩ open the `/` pop-up | ↩ open the `/` pop-up | ✓ append `/` to buffer |
| `` ` `` (backtick) | ↩ enter normal mode | — | ✓ append backtick to buffer |
| `:` | ✓ append `:` to query (matches `:` folder at root via fuzzy) | — | ✓ append to buffer |
| Space | ▸ on folder at cursor: push scope; else append to query | ▸ push scope on cursor's folder | ✓ append space to buffer |
| Arrow keys | ↩ enter normal mode + move cursor | ✓ move cursor | — |
| Tab / Shift+Tab | ✓ complete to the top match; once locked in, step through the ranking from what was typed (a folder picker's Tab goes into a folder) | — | — |
| Enter | ✓ select top match or scoped leaf; push scope on folder | ✓ same | ✓ confirm edit |
| Shift+Enter | ✓ universal confirm-select (commits cursor's item, no scope push on folder) | ✓ same | ✓ confirm edit mode action (add / rename / delete / inspect) |
| Backspace | ✓ delete last query char; on empty query, pop scope | ↩ chop last query char + return to search | ✓ delete last char of buffer |
| Shift+Backspace | ▸ reset navigation to home (pop all scope) | ▸ same | ▸ same; preserves edit mode |
| Ctrl+U | ✓ clear the query, keep typing in this folder (no-op on an empty query) | ↩ clear the query + return to search | ✓ empty `EditBuffer` |
| Home / End | ✓ move query cursor to start / end | — | — |
| Escape | ↩ first press: exit to normal mode, query preserved; further presses unwind (see below) | ▸ unwind cascade | ↩ cancel edit, return to prior mode |

### Back-out / unwind cascade

Escape performs progressive unwind. Each press steps back one layer; reaching root exits the picker.

1. **Edit / inspect mode active** → cancel the edit, clear `EditMode`, clean up any property rows, return to the prior mode (search or normal).
2. **Search mode with non-empty query** → transition to normal mode, query preserved (Vim insert→normal analog). Second Escape continues the cascade.
3. **Non-empty query (normal mode)** → clear the query.
4. **Scope depth > 1** → pop one scope level.
5. **Context stack > 1** (e.g. scoped into `:` palette as a pushed context) → pop one context.
6. **At root with empty query, nothing to unwind** → `s.Cancelled = true`, picker returns "cancel".

Ctrl+C skips the cascade: it cancels in one press from any step (a rename in progress is put back first).

Ctrl+U, the terminal's line-erase, clears the query in one press without unwinding anything: it never leaves a folder, and from normal mode it returns to search. Where the box has a text cursor (a prompt box from `Live.Ask` or an input entry) it deletes only the text before the cursor, as a shell does.

Shift+Backspace collapses the query-clear and scope-pop steps into a single gesture — resets to home (`core.GoHome`: pop all scope, clear query, clear filtered). Preserves the active edit mode when one is set, so the user doesn't lose an in-progress add/rename while re-orienting.

Backspace on an empty query at scope > 1 does step 4 (pop scope) without needing Escape. Backspace on an empty query at root with context stack > 1 pops a context.

### Modifier policy

- **Shift**: keyboard modifier for capitals and shifted symbols. Passes through as the literal character. Not a shortcut namespace.
- **Ctrl**: Ctrl+C quits from anywhere (engine: fzt's `quit`); while a command runs (`Live.OnAbort`), it gives up the wait as Escape does. Nelson lifted the Ctrl ban of `my-homepage#24` for it on 2026-11-17: "that was before i had guarantees that i could 'own' control, like i do now" (OpenProject FZT2-7). Ctrl+U erases the line (engine: fzt's `clearQuery`), added 2026-11-20 because Nelson hadn't known it was the universal remove-line key when he started using fzt (OpenProject FT-13). The other retired bindings stay retired; see below.
- **Alt / Meta**: never used.

Why: search scoring is case-insensitive so capitals and lowercase produce identical matches, but users still need symbols and — when editing — actual capitals. Reserving Shift globally for a shortcut namespace cost more than it saved. `:` palette commands are fuzzy-matchable by name, so "save" + Enter substitutes for what used to be Shift+W.

### Capital letter input

Currently typeable in any edit buffer (rename / property-edit / add-*) because `handleRenameKey` accepts every rune. In search mode they also go into the query; case-insensitive scoring makes them behave identically to lowercase. CapsLock works as an OS-level workaround when the keyboard layout can't produce the character otherwise. A future chord or sticky-caps mode is tracked by [my-homepage#23](https://github.com/romaine-life/my-homepage/issues/23).

### Retired Ctrl bindings

These Ctrl bindings were removed from the engine and the picker (`my-homepage#24`). Ctrl+C has since come back as quit-from-anywhere, and Ctrl+U as line-erase; the rest keep these replacements:

| was | now |
| --- | --- |
| Ctrl+C (cancel) | back (FZT2-7): quits from any depth, not just from root |
| Ctrl+P / Ctrl+N (nav) | Arrow keys, or lowercase `k` / `j` in normal mode |
| Ctrl+A / Ctrl+E (line nav) | Home / End |
| Ctrl+U (clear query) | back (FT-13): clears the query; Escape twice and Shift+Backspace still work too |
| Ctrl+W (delete word) | Backspace repeatedly, or Escape-Escape / Shift+Backspace to clear and retype |

### The `/` pop-up

`/` opens fzt's key pop-up (`core.OpenKeyPopup`; fzt's CLAUDE.md has the contract): the actions the keys do at that moment, each a verb, a description and its keys. `tui/popup.go` draws it from `drawUnified` and `renderFrame` alike: the frame underneath is drawn into a `MemScreen` and copied faded (`UnderPopupFg`), then the pop-up is drawn as an fzt frame of its own (`drawTree` through an `inset` canvas) in the box `core.KeyPopupBox` places, titled with what it acts on. Rows with `Item.Keys` end in keycaps (`drawKeycaps`, `KeycapStyle`). Clicks map through the same box in core. This is the runtime reference for the keys; the `:` palette's old `help` table is gone.

New code adds no Alt or Meta binding, nor a Ctrl binding beyond Ctrl+C and Ctrl+U without Nelson's word.

## Dependencies

- `forgejo.romaine.life/ordos/fzt` -- engine (state, scoring, tree logic, YAML parsing, render abstractions)
- `forgejo.romaine.life/ordos/fzt-frontend` -- command palette, identity, action routing, credential store, API-backed menu sync
- `github.com/gdamore/tcell/v2` -- terminal screen library
- `golang.org/x/term` -- raw terminal mode
- `golang.org/x/sys` -- Windows console API

## Building

The `tui` package is a library; consumers (`fzt-automate`, `fzt-picker`, `fzt-browser`) import `forgejo.romaine.life/ordos/fzt-terminal/tui` and handle their own builds.

`cmd/fzt` is the `fzt` binary: an fzf-style picker. The picker is the `picker` package (`picker.Main(args, picker.IO)`), so fzt-automate `--serve` runs the same flags on a screen the sessions role draws, its rows and pick through the IO it is given and a row's relative path read from the caller's folder (`IO.Dir`, FZTA-25); `cmd/fzt` runs it in its terminal and adds `--pane`. Pipe lines in (or pass `--yaml`), get the selection on stdout; exit 130 on cancel, 1 on empty input. `--filter "query"` prints ranked matches without a UI (this replaces the engine repo's old scoring-only CLI). Piped lists render with the same tree renderer as fzt-automate (search box panel, icon column), so every fzt picker looks alike. `--height` is accepted and ignored for fzf compatibility. The `:` palette is off (`HidePalette`) — a plain picker has no commands. `--tiered` makes piped rows a tree: the first column is depth, a row holds the deeper rows after it, Enter opens it in place and Esc or Backspace backs up (`linkTree`; parent indices count from the first row after the header lines, which the state sets apart). `--input-col N` makes a row whose field N is set ask for text on Enter, that field as the hint, and print the selection, a tab and the text. `--tags-col N` reads a row's tags (separated by spaces or commas) from field N for tag search. All three serve the ordos command palette (at-tmux's `palette open`). Shell scripts across shell-config (`pop`, `ws-load`, `vcs`, the profile-5 Tab handler) call it by name.

Checklists (the engine's `Item.Checklist`): with `--tiered`, `--checklist-col N` makes a folder whose field N is set a folder of checkboxes, and `--ticked-col N` ticks a row whose field N is set as the menu opens (fields count after the depth column). Inside the folder Enter or a click ticks a row; picking any other row prints the pick, then each ticked row, a line each. The renderer draws a checkbox in place of a checklist row's icon (`TickedIcon`, `UntickedIcon`) and counts the ticked rows at the right of the search box (`drawTickCount`).

`--pane` is for a caller with no terminal of its own, such as a Claude session's shell: fzt opens a split under the pane it runs in (the request's caller, which the world finds from fzt's process), runs itself there with the same flags plus `--pane-io <folder>`, waits for that process to end, then prints its answer and returns its exit code as if it had run in place (`src/pane.rs`). The split reads its input from the folder and writes its answer, errors and exit code there. It closes itself, removing the folder, if the asking fzt ends first, since nobody could read an answer then, and it is marked `@session-set-shell` so a tmux restore never reruns it. The arguments are quoted for CreateProcess, as fzt-automate's `tmuxProgram` does, because the Windows tmux joins them into one command line. Windows only: it waits on the split's process handle, which only Windows allows for a process that isn't fzt's child, so the split's end is an event, not a poll.

Home PCs no longer install `fzt.exe` (Nelson, 2026-12-01, FT-17): every Windows caller opens the same picker (the `picker` package, these flags) through tmux, drawn by the fzt-automate tmux keeps running, so `--pane` has no home caller. A session hands Nelson a checklist that way:

```powershell
$rows | picker open -t $env:ORDOS_PANE -b none '#{@fzt-automate}' pick --tiered --checklist-col 3 --ticked-col 4 --border --title "Unsubscribe from which senders?"
```

where `$rows` is tab-separated `depth name description checklist ticked`: a depth-0 folder with `x` in its checklist field, its depth-1 rows (an `x` in ticked suggests a tick), and depth-0 answer rows beside it ("unsubscribe", "not now"). Exit 130 is Esc or Ctrl+C; 2 is a failure, its message on stderr.

```sh
cargo build -j 4 --release --bin fzt
cargo test -j 4
```

## CI

The repo lives on Forgejo (<https://forgejo.romaine.life/ordos/fzt-terminal>), which push-mirrors to GitHub, so Go module paths stay `github.com/...`. It keeps no workflows of its own: its CI is pipeline-templates' `go` and `release` suites, set by its entry in pipeline-templates' `fleet.json` (PIPT-12).

- **Pull requests:** gofmt, `go vet` and `go test` on the Windows runner, and the release build when packaging inputs change.
- **Merges:** each merge that changes the code releases the next `v0.1.N` (also the Go module tag consumers `go get`): `cmd/fzt` for windows/amd64, linux/amd64 and darwin/arm64 as `fzt-<os>-<arch>[.exe]` and `cmd/fztbench` as `fztbench-windows-amd64.exe`, signed, then the push mirror is synced and the release's delivery runs at-update, which installs `fztbench.exe` on every home PC under `C:\Program Files\at-home\fzt` (not `fzt.exe`, FT-17). The suite stamps `main.version`, which `cmd/fzt` hands to `render.Version` (`version.go`).
- **Take-ups:** `fleet.json` names `forgejo.romaine.life/ordos/fzt` and `forgejo.romaine.life/ordos/fzt-frontend` as this repo's `go.dependencies`; when either releases a change it is delivering, `strip-owner` starts the Go suite's take-up here. Downstream consumers (`fzt-picker`, `fzt-automate`, `fzt-browser`) take this repo up the same way.

Run `pull-request check` before a push; it runs the suites' checks locally.

Menu CRUD used to live in `packages/routes/` here (`@nelsong6/fzt-terminal-routes`, mounted at `/at`). Retired 2026-04-18 — all tree CRUD now runs through `@nelsong6/fzt-frontend-routes` at `/fzt/tree/:id` (flat ids like `nelson-menu`). The package directory and its publish workflow were deleted.

## Key patterns

- **Headless sessions**: `tui.NewTreeSession` creates sessions that render to `MemScreen` without a real terminal. Used by the WASM bridge, fzt-picker and at-claude. A plain picker sets `HidePalette`, or the `:` commands row joins its list.
- **Dual render paths**: ANSI-based (terminal + `fzt-terminal.js`) and structured data (DOM renderer via `getVisibleRows` etc.).
- **Type aliases**: `tui.Config`, `tui.Session`, `tui.SessionFrame` alias engine types so callers compile after refactors.
- **Title bar as status area**: `State.SetTitle` / `ClearTitle` manage the title bar as a dynamic status area. TitleOverride always takes priority over ambient displays (timer, sync status). `drawBorderTopWithTitle` accepts titleStyleHint and syncIcon parameters.
- **Background sync**: Ticker goroutine in tui/sync.go posts `tcell.EventInterrupt` for live redraws without blocking the event loop.
- **Internalized shell commands**: load-*, unload, sync handled internally in HandleCommandAction -- no PowerShell function dependencies. load auto-syncs and exits; unload clears cache and exits.

## Change log

### 2026-12-03

- A search from the top finds the folders a `core.SearchedProvider` names, listed afresh as each search starts and filled in with the fzt engine's `core.FillFolder`: fzt-automate's open windows, so typing a program's name in the at menu switches to its window. OpenProject FT-19.

### 2026-11-20

- Ctrl+U erases the line: the search query, a prompt box, a rename. The engine handles it (fzt's `clearQuery`); fzt-picker's window and fzt-browser pass the key through, and tcell already delivers it here. OpenProject FT-13.

### 2026-11-18

- Checklists and `--pane`: `fzt` draws the engine's checkbox folders, takes `--checklist-col` and `--ticked-col`, and with `--pane` opens in a pane split under its caller and returns the answer there, so any Claude session can hand Nelson a list of yes/no choices and get them back (the first: email senders to unsubscribe from, TUI-16). OpenProject FT-11.

### 2026-11-11

- `/` opens fzt's key pop-up, drawn as its own fzt over the faded menu, rows ending in keycaps. Tab steps through matches once locked in. Shift+Backspace runs `core.GoHome`, which the pop-up's "go to top" row shares. OpenProject FZT2-4.

### 2026-11-01

1. **Tags in the item editor** -- `: edit > edit-item` shows a `tags` row for every item (space separated; type spaces or commas), so a menu's tags (the at menu's, fzt v0.2.91) can be changed from inside it and saved with the menu. `--tags-col` parses through the engine's `ParseTags`. OpenProject FZT-67.

1. **Tag search** -- With the engine's tag search running (fzt v0.2.88), the description column shows each row's tags, the ones the query resolved to in green, the header's second column reads `tags`, the prompt's ghost completes the last term's tag, and terms that matched no tag follow the query as `no tag: …` in red. Every menu opens with tag search off; the `:` palette's `tags` toggle turns it on until the menu closes (Nelson chose reset over saving it, 2026-11-01). OpenProject FZT-67.

### 2026-10-29

1. **Scoped view rendering** -- With `Config.ScopedView` (fzt engine), `drawUnified` shows the current folder's full path in the prompt bar in place of the scope-word breadcrumb, cut from the left to half the bar, and rows are not indented. With `FoldersOnly` too, the hint reads "Enter picks this folder, or type to search…" while nothing is under the cursor. Built for fzt-picker, whose in-place expansion pushed a folder's contents off screen.
2. **Folder picker hint and icon titles** -- The scoped-view folder picker's hint reads "Enter picks this folder, Right opens one, or type to search…", matching fzt v0.2.77's Enter-picks-folders. `drawBorderTopWithTitle` gives a Nerd Font icon two cells (same rule as tree rows and the picker's GDI renderer), so a title can open with one, e.g. fzt-picker's "󰉋 Folder picker". OpenProject FZT-51.

### 2026-10-18

1. **Restored the interactive `fzt` CLI as `cmd/fzt`** -- The 2026-04-07 engine/terminal split moved the TUI here but dropped the CLI (`cmd/root.go` in the engine repo, last at `8b8d731^`), leaving the engine's scoring-only binary holding the `fzt` name. Every shell-config script that piped a list into `fzt` (`pop`, `ws-load`, `vcs`) silently stopped getting a picker. Ported the stdin/`--yaml`/`--filter` paths and the flags those scripts use onto today's `tui.Run`, using the stdlib `flag` package instead of cobra. Dropped flags with no current caller (`--simulate`, `--dir`, `--commands`, `--frontend-*`, `--update`). Motivation: Nelson wanted Tab completion to open his own picker and found the generic "pick from this list" mode he assumed existed was gone. Rejected homes: the engine (must stay TUI-free, and fzt-terminal already depends on it), fzt-automate (the `at` app with auth and sync, wrong tool for a generic picker), a new repo (another release pipeline for ~150 lines).

### 2026-04-20

1. **Escape in search exits to normal mode before clearing query** -- First Escape from search with a non-empty query now flips to normal mode with the query preserved (Vim insert→normal analog); second Escape resumes the old cascade and clears the query. Motivation: user reported the prior "clear query in one shot" behavior fought Vim muscle memory — Escape should leave the free-typing mode without wiping what was typed. Engine change in [ordos/fzt#12](https://forgejo.romaine.life/ordos/fzt/issues/12) (fzt v0.2.70); docs here rebased cascade step numbering (6 steps now, with a new step 2 for the normal-mode transition), updated the Escape row in the key table, and corrected the two retired-Ctrl replacement rows (Ctrl+U, Ctrl+W) to reflect that clearing the query now takes two presses (or Shift+Backspace). Shift+Backspace behavior unchanged — still resets to home in one gesture.

### 2026-04-15

1. **EnvTags / DisplayCondition documentation** -- Documented the environment-based command filtering system across three CLAUDE.md sections: root package (full mechanism), WASM bridge (tags set), automate (tags set). Previously undocumented despite being shipped in the prior session.
2. **setLabel WASM export documented** -- Added missing `fzt.setLabel(text)` to the WASM bridge API list. Was shipped in the 2026-04-05 session (border label + setLabel WASM export) but never added to the docs.

### 2026-04-09

1. **Header alignment fix** -- Headers now start at borderOffset+5 to match tree row layout (2 selection + 2 icon + 1 buffer). Removed Tiered-specific +2 compensation. Dynamic effectiveNameCol computed from visible items.
2. **Version rework** -- Version folder (with on/off children) replaced by single toggle leaf whose description shows the version string. Selecting toggles TitleOverride. EngineVersion now injected via ldflags in build script (no more "dev" fallback).
3. **Console output line** -- Title bar repurposed as dynamic status area. drawBorderTopWithTitle accepts titleStyleHint (0=default, 1=green, 2=red) and syncIcon parameters. TitleOverride always takes priority over ambient displays (timer etc).
4. **Background sync check** -- New tui/sync.go with initSyncCheck, checkBookmarkStaleness. 1-second ticker goroutine posts tcell.EventInterrupt for live redraws. 20-minute sync interval with .last-sync-check file.
5. **Credential store integration** -- New credential.go with HandleValidate and ReadJWTSecret using go-keyring (Windows Credential Manager / KWallet / macOS Keychain). Validate command in :: core palette.
6. **Internalized shell commands** -- load-*, unload, sync (formerly syncbookmarks) all handled internally in HandleCommandAction. No more PowerShell function dependencies. load auto-syncs and exits. unload clears cache and exits.
7. **API-backed menu** -- Menu tree now loaded from menu-cache.yaml (synced from /api/menu endpoint) instead of static root.yaml. New sync.go in root package with JWT minting, API fetching, YAML serialization. Menu API endpoints added to my-homepage routes.
8. **Build script EngineVersion injection** -- build/main.go now reads fzt engine version from go.mod (or git describe for local replace) and injects via ldflags alongside render.Version.
9. **updatetimer command** -- In :: core palette, toggles live countdown to next sync check in title bar.
10. **SyncIcon rendering** -- Yellow icon in top-right corner of border when sync is available.
11. **SetTitle/ClearTitle** -- All title bar writes now go through State.SetTitle/ClearTitle which evict ambient displays.

### 2026-04-10

1. **Shortcuts system** -- Shift as the single modifier namespace. Shift+HJKL (vim nav with arrow feedback), Shift+S (sync), Shift+W (save), Shift+A (add after), Shift+F (add folder), Shift+R/I (inspect/edit properties), Shift+D (delete). Shift+Enter confirms action modes. Shift+Backspace resets navigation to home. Unknown shortcuts show red `?` in title bar. Shortcuts folder in `:` palette for discoverability.
2. **Edit functionality** -- Add after, add folder, rename, delete, save via menu or shortcuts. Action mode pattern: enter mode, navigate, Shift+Enter confirms. Property inspection with gear icon items showing name/description/url/action. Inline text editing for property values. `●` dirty indicator in top-right when unsaved changes exist.
3. **Save to cloud** -- New SaveMenu function with PUT /api/menu. Conflict detection via baseVersion (409 on stale version). Menu version persisted to `.menu-version` sidecar file across restarts.
4. **Menu versioning** -- FetchMenu/SyncMenu now return version numbers. InitialMenuVersion plumbed from automate main.go through Config to State.MenuVersion.
5. **Data-driven command palette** -- InjectCommandFolder skips injection if `:` palette already exists in loaded cache. Action field on all command items for stable routing that survives renames. HandleCommandAction routes by Action with fallback to Fields[0].
6. **ItemAction refactor** -- All `Item.Action` string and `Item.URL` string references replaced with `*core.ItemAction{Type, Target}`. Command palette items use `cmdAction()` helper. Inspect properties decompose ItemAction into "url"/"action" display. Automate output collapses URL/Action check into single `item.Action.Target` print. Sync YAML marshaling preserves separate url/action keys for backwards compatibility.
