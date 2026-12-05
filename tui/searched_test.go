package tui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"forgejo.romaine.life/ordos/fzt/core"
	"github.com/gdamore/tcell/v2"
)

// windowsProvider fills alt-tab with the open windows, as fzt-automate's
// command folders do, and says a search from the top finds them.
type windowsProvider struct {
	loads atomic.Int32
	lists [][]string // what each load lists, the last one repeating
}

func (p *windowsProvider) LoadChildren(path string) []core.Item {
	if path != "alt-tab" {
		return nil
	}
	n := int(p.loads.Add(1)) - 1
	if n >= len(p.lists) {
		n = len(p.lists) - 1
	}
	var rows []core.Item
	for _, name := range p.lists[n] {
		rows = append(rows, core.Item{Fields: []string{name, name + " window"}, PropertyOf: -1})
	}
	return rows
}

func (p *windowsProvider) SearchedFolders() []string { return []string{"alt-tab"} }

const searchedYAML = `
- name: alt-tab
  description: Switch to an open window
- name: open
  description: Open a program
  children:
    - name: discord
      description: Discord
`

func startSearchedLoop(t *testing.T, p *windowsProvider) *loopHarness {
	t.Helper()
	items, err := core.LoadYAMLFromString(searchedYAML)
	if err != nil {
		t.Fatal(err)
	}
	items[0].HasChildren = true
	cfg := loopCfg()
	cfg.Provider = p
	return startLoopItems(t, items, cfg)
}

// waitScreen waits for text anywhere on screen.
func (h *loopHarness) waitScreen(want string) {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cells, w, _ := h.screen.GetContents()
		var b strings.Builder
		for i, c := range cells {
			if i%w == 0 {
				b.WriteByte('\n')
			}
			if len(c.Runes) > 0 {
				b.WriteRune(c.Runes[0])
			}
		}
		if strings.Contains(b.String(), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("%q never showed", want)
}

func (h *loopHarness) waitLoads(p *windowsProvider, want int32) {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for p.loads.Load() < want && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := p.loads.Load(); got != want {
		h.t.Fatalf("the windows were listed %d times, want %d", got, want)
	}
}

// Typing a program's name at the top finds its open window, which the menu
// lists as the search starts, and the window wins the tie with the program's
// entry lower in the menu (FT-19).
func TestSearchFindsAFolderNoOneOpened(t *testing.T) {
	p := &windowsProvider{lists: [][]string{{"chrome", "discord"}}}
	h := startSearchedLoop(t, p)
	h.keys("discord")
	h.waitScreen("discord window")
	h.key(tcell.KeyEnter)
	if got := h.pick(); got.Kind != "select" || len(got.Item.Fields) < 2 || got.Item.Fields[1] != "discord window" {
		t.Fatalf("pick = %+v, want the discord window", got)
	}
	// Each key after the first is the same search: the list isn't read again.
	h.waitLoads(p, 1)
}

// Each new search lists the windows again, so one opened since the last
// search is found (the engine's FillFolder tests hold that a closed one is
// gone): chrome, closed by the second search, is open again by the third.
func TestEachSearchListsTheFolderAgain(t *testing.T) {
	p := &windowsProvider{lists: [][]string{{"chrome"}, {"slack"}, {"chrome"}}}
	h := startSearchedLoop(t, p)
	h.keys("chrome")
	h.waitScreen("chrome window")
	h.key(tcell.KeyCtrlU)
	h.keys("slack")
	h.waitScreen("slack window")
	h.waitLoads(p, 2)
	h.key(tcell.KeyCtrlU)
	h.keys("chrome")
	h.waitScreen("chrome window")
	h.waitLoads(p, 3)
}
