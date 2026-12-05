package tui

// The menu loop's recorded cases (ATT-139): menus driven through sessionLoop, the loop
// fzt-automate's menus and fzt run in, by keys as a terminal sends them, with the
// screen drawn after every key and every pick the loop hands over. They cover what
// the loop does on top of the engine: the item editor (the `:` palette's edit
// commands, Shift+Enter in their modes, inspect, rename and property edits), rows in
// their own colours from ANSI input, and the palette's own commands without a
// config folder. The Rust fzt replays them (its rust/tests/loop_cases.rs) on its
// own loop.
//
//	FZT_LOOP_RECORD=<fzt checkout> go test ./tui -run TestLoopCases
//
// writes <fzt checkout>/testdata/loop/cases.json. Without it the test is skipped.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	frontend "forgejo.romaine.life/ordos/fzt-frontend"
	"forgejo.romaine.life/ordos/fzt/core"
	"forgejo.romaine.life/ordos/fzt/render"
	"github.com/gdamore/tcell/v2"
)

// loopCase is one recorded menu: its rows (a YAML menu, or lines as fzt reads them
// from a pipe), how it is set up, the keys pressed, and what the loop answered.
type loopCase struct {
	Name     string             `json:"name"`
	YAML     string             `json:"yaml,omitempty"`
	Lines    []string           `json:"lines,omitempty"`
	Tiered   bool               `json:"tiered,omitempty"`
	ANSI     bool               `json:"ansi,omitempty"`
	Border   bool               `json:"border,omitempty"`
	App      bool               `json:"app,omitempty"` // a frontend name, version and the edit commands
	W        int                `json:"w"`
	H        int                `json:"h"`
	Steps    []string           `json:"steps"`
	Commands []core.CommandItem `json:"commands,omitempty"`
	Screens  []string           `json:"screens"`
	Picks    [][]string         `json:"picks"` // per step: each pick's kind and output
}

const loopEngine = "v0.0.0-loop"

const loopMenu = `
- name: lights
  description: the house's lights
  children:
    - name: on
      action: lights on
    - name: off
      action: lights off
      quick: true
- name: repos
  children:
    - name: fzt
      url: https://forgejo.romaine.life/ordos/fzt
      tags: [code, menu]
    - name: tuner
      action: tuner
      input: which string
- name: shell
  action: pwsh
`

func writtenLoopCases() []loopCase {
	edit := func(name string, steps ...string) loopCase {
		return loopCase{Name: name, YAML: loopMenu, App: true, Border: true, W: 70, H: 22, Steps: steps}
	}
	ansiLines := []string{
		"\x1b[32mgreen\x1b[0m\tthe first row",
		"\x1b[1;31mbold red\x1b[0m\t\x1b[33myellow description\x1b[0m",
		"plain\t\x1b[38;5;208m256 colour\x1b[0m and plain",
		"\x1b[38;2;10;200;30mtrue colour\x1b[0m\t\x1b[4munderlined\x1b[0m",
	}
	return []loopCase{
		edit("add-after", "t:add-after", "k:enter", "k:down", "k:shift-enter", "t:x", "k:bs", "t:lamp", "k:enter", "t::save", "k:enter"),
		edit("add-after-escape", "t:add-after", "k:enter", "k:shift-enter", "t:zz", "k:esc", "k:esc"),
		edit("add-folder", "t:add-folder", "k:enter", "k:down", "k:down", "k:shift-enter", "k:ctrl-u", "t:tools", "k:enter", "k:right"),
		edit("delete", "t:delete", "k:enter", "k:down", "k:shift-enter", "k:up", "k:shift-enter"),
		edit("delete-in-scope", "k:enter", "t:delete", "k:enter", "k:shift-enter"),
		edit("edit-mode-escape", "t:delete", "k:enter", "k:esc", "k:down", "k:enter"),
		edit("inspect", "t:edit-item", "k:enter", "k:shift-enter", "k:down", "k:shift-enter", "t: room", "k:enter", "k:down"),
		edit("inspect-url", "k:down", "k:enter", "t:edit-item", "k:enter", "k:down", "k:down", "k:shift-enter", "k:down", "k:down", "k:shift-enter", "k:esc", "k:esc"),
		edit("inspect-action", "k:down", "k:right", "k:down", "k:down", "t:edit-item", "k:enter", "k:shift-enter"),
		edit("property-quick-bad", "k:down", "k:down", "k:down", "t:inspect", "k:enter", "k:shift-enter", "k:down", "k:down", "k:shift-enter", "k:ctrl-u", "t:maybe", "k:enter", "k:ctrl-u", "t:yes", "k:enter"),
		edit("property-tags", "k:down", "k:enter", "t:inspect", "k:enter", "k:shift-enter", "k:down", "k:down", "k:down", "k:shift-enter", "t:, menu work  code", "k:enter"),
		edit("property-description-empty", "t:inspect", "k:enter", "k:down", "k:down", "k:down", "k:down", "k:down", "k:down", "k:down", "k:shift-enter", "k:down", "k:shift-enter", "t:a shell", "k:enter", "k:shift-enter", "k:down", "k:shift-enter"),
		edit("inspect-shift-backspace", "t:inspect", "k:enter", "k:shift-enter", "k:shift-bs", "k:down"),
		edit("rename-ctrl-c", "t:add-after", "k:enter", "k:shift-enter", "t:abc", "k:ctrl-c"),
		edit("save-no-folder", "t::save", "k:enter", "t:sync", "k:enter", "t:unload", "k:enter"),
		edit("inspect-twice", "t:inspect", "k:enter", "k:shift-enter", "k:down", "k:down", "k:down", "t:inspect", "k:enter", "k:shift-enter"),
		edit("rename-slash", "t:add-after", "k:enter", "k:shift-enter", "t:a/b", "k:enter", "t:/"),
		{Name: "ansi-rows", Lines: ansiLines, ANSI: true, Border: true, W: 60, H: 12, Steps: []string{"k:down", "t:red", "k:esc", "k:down", "k:enter"}},
		{Name: "ansi-rows-no-flag", Lines: ansiLines, Border: true, W: 60, H: 12, Steps: []string{"k:down"}},
		{Name: "ansi-tiered", Lines: []string{"0\t\x1b[36mfolder\x1b[0m", "1\t\x1b[35minside\x1b[0m\tdesc", "0\tleaf"}, ANSI: true, Tiered: true, W: 50, H: 10, Steps: []string{"k:enter", "k:down"}},
	}
}

// loopKey presses one step: k:<key> or t:<text>. press injects one key and waits for
// the loop to take it, since the simulated screen drops events past a short queue.
func loopKey(press func(tcell.Key, rune, tcell.ModMask), step string) {
	kind, arg, _ := strings.Cut(step, ":")
	if kind == "t" {
		for _, r := range arg {
			press(tcell.KeyRune, r, tcell.ModNone)
		}
		return
	}
	keys := map[string]struct {
		k tcell.Key
		m tcell.ModMask
	}{
		"enter": {tcell.KeyEnter, 0}, "shift-enter": {tcell.KeyEnter, tcell.ModShift},
		"esc": {tcell.KeyEscape, 0}, "up": {tcell.KeyUp, 0}, "down": {tcell.KeyDown, 0},
		"left": {tcell.KeyLeft, 0}, "right": {tcell.KeyRight, 0},
		"bs": {tcell.KeyBackspace2, 0}, "shift-bs": {tcell.KeyBackspace2, tcell.ModShift},
		"tab": {tcell.KeyTab, 0}, "ctrl-u": {tcell.KeyCtrlU, 0}, "ctrl-c": {tcell.KeyCtrlC, 0},
	}
	k, ok := keys[arg]
	if !ok {
		panic("no key " + arg)
	}
	press(k.k, 0, k.m)
}

// loopScreen is the menu's screen as the host cases hold one: the cursor, then the
// ANSI text, drawn with the title's flash left out.
func loopScreen(s *core.State, cfg Config, w, h int) string {
	pulse := s.PulseUntil
	s.PulseUntil = 0
	m := render.NewMemScreen(w, h)
	drawUnified(m, s, cfg, w, 0, h)
	s.PulseUntil = pulse
	return fmt.Sprintf("%d %d\n%s", m.CursorX, m.CursorY, m.ToANSI())
}

func playLoopCase(t *testing.T, c *loopCase) {
	var items []core.Item
	cfg := Config{Tiered: true, TreeMode: true, DepthPenalty: 5, Border: c.Border, EnvTags: []string{"terminal"}}
	if c.YAML != "" {
		var err error
		if items, err = core.LoadYAMLFromString(c.YAML); err != nil {
			t.Fatal(err)
		}
	} else {
		items = core.ParseLines(c.Lines, "\t", c.Tiered, c.ANSI)
		if c.Tiered {
			linkLoopTree(items)
		}
	}
	if c.App {
		cfg.FrontendName = "automate"
		cfg.FrontendVersion = "v0.0.0-app"
		cfg.FrontendCommands = []core.CommandItem{frontend.EditCommands()}
		c.Commands = cfg.FrontendCommands
	} else {
		cfg.HidePalette = true
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(c.W, c.H)
	live := &Live{screen: screen}
	picks := make(chan Pick, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sessionLoop(screen, items, cfg, live, func(p Pick) bool {
			picks <- p
			return false
		})
	}()
	barrier := func() string {
		got := make(chan string, 1)
		live.Update(func(s *core.State) { got <- loopScreen(s, cfg, c.W, c.H) })
		select {
		case text := <-got:
			return text
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the loop didn't answer after %d screens", c.Name, len(c.Screens))
			return ""
		}
	}
	press := func(k tcell.Key, r rune, m tcell.ModMask) {
		screen.InjectKey(k, r, m)
		taken := make(chan struct{})
		live.Update(func(*core.State) { close(taken) })
		select {
		case <-taken:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the loop didn't take a key", c.Name)
		}
	}
	c.Screens = []string{barrier()}
	c.Picks = [][]string{nil}
	for _, step := range c.Steps {
		loopKey(press, step)
		c.Screens = append(c.Screens, barrier())
		var got []string
		for drained := false; !drained; {
			select {
			case p := <-picks:
				got = append(got, p.Kind, p.Output)
			default:
				drained = true
			}
		}
		c.Picks = append(c.Picks, got)
	}
	live.Close()
	<-done
	screen.Fini()
}

// linkLoopTree links depth-prefixed rows as fzt's picker does (picker.linkTree).
func linkLoopTree(rows []core.Item) {
	var stack []int
	for i := range rows {
		for len(stack) > 0 && rows[stack[len(stack)-1]].Depth >= rows[i].Depth {
			stack = stack[:len(stack)-1]
		}
		rows[i].ParentIdx = -1
		rows[i].Path = rows[i].Fields[0]
		if len(stack) > 0 {
			p := stack[len(stack)-1]
			rows[i].ParentIdx = p
			rows[i].Path = rows[p].Path + " › " + rows[i].Fields[0]
			rows[p].Children = append(rows[p].Children, i)
			rows[p].HasChildren = true
		}
		stack = append(stack, i)
	}
}

func TestLoopCases(t *testing.T) {
	out := os.Getenv("FZT_LOOP_RECORD")
	if out == "" {
		t.Skip("FZT_LOOP_RECORD names the fzt checkout to record into")
	}
	saved := frontend.EngineVersion
	frontend.EngineVersion = loopEngine
	defer func() { frontend.EngineVersion = saved }()
	cases := writtenLoopCases()
	for i := range cases {
		playLoopCase(t, &cases[i])
	}
	data, err := json.MarshalIndent(map[string]any{"engine_version": loopEngine, "cases": cases}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(out, "testdata", "loop", "cases.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("recorded %d cases into %s", len(cases), path)
}
