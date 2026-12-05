package tui

import (
	"strings"
	"testing"
	"time"

	"forgejo.romaine.life/ordos/fzt/core"
	"github.com/gdamore/tcell/v2"
)

// A menu runs on a screen its caller made, not the process's terminal: a
// program that stays running draws each menu the sessions role asks for on one of its own.
func TestRunOnSuppliedScreen(t *testing.T) {
	items, err := core.LoadYAMLFromString(loopYAML)
	if err != nil {
		t.Fatal(err)
	}
	screen := tcell.NewSimulationScreen("")
	type result struct {
		pick Pick
		err  error
	}
	done := make(chan result, 1)
	go func() {
		p, err := RunOn(screen, items, Config{TreeMode: true, Tiered: true})
		done <- result{p, err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for !screenShows(screen, "lightson") {
		if time.Now().After(deadline) {
			t.Fatal("the menu never drew on the supplied screen")
		}
		time.Sleep(5 * time.Millisecond)
	}
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)

	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.pick.Kind != "select" || len(r.pick.Item.Fields) == 0 || r.pick.Item.Fields[0] != "lightson" {
			t.Fatalf("pick = %+v, want lightson selected", r.pick)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunOn didn't return after Enter")
	}
}

func screenShows(s tcell.SimulationScreen, text string) bool {
	cells, w, h := s.GetContents()
	// Before the menu starts the screen it holds no cells.
	if len(cells) < w*h {
		return false
	}
	for y := 0; y < h; y++ {
		var row []rune
		for x := 0; x < w; x++ {
			if r := cells[y*w+x].Runes; len(r) > 0 {
				row = append(row, r[0])
			} else {
				row = append(row, ' ')
			}
		}
		if strings.Contains(string(row), text) {
			return true
		}
	}
	return false
}
