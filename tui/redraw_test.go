package tui

import (
	"testing"
	"time"

	"forgejo.romaine.life/ordos/fzt/core"
	"github.com/gdamore/tcell/v2"
)

// showCounter is a screen that reports each Show, the menu's write to its
// terminal.
type showCounter struct {
	tcell.SimulationScreen
	shown chan struct{}
}

func (s *showCounter) Show() {
	s.SimulationScreen.Show()
	s.shown <- struct{}{}
}

// A menu writes to its terminal only a frame that changed, and arms no timer
// while nothing on it moves with time: a key that changes nothing writes
// nothing, and the next key that changes the menu writes the next frame (a
// served menu's every write is a frame the sessions role redraws, ATT-55).
func TestMenuShowsOnlyChangedFrames(t *testing.T) {
	armed := make(chan time.Duration, 16)
	afterFunc = func(d time.Duration, f func()) *time.Timer {
		armed <- d
		return time.AfterFunc(d, f)
	}
	t.Cleanup(func() { afterFunc = time.AfterFunc })

	items, err := core.LoadYAMLFromString(loopYAML)
	if err != nil {
		t.Fatal(err)
	}
	screen := &showCounter{SimulationScreen: tcell.NewSimulationScreen(""), shown: make(chan struct{}, 16)}
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 20)
	live := &Live{screen: screen}
	done := make(chan struct{})
	go func() {
		defer close(done)
		sessionLoop(screen, items, loopCfg(), live, func(Pick) bool { return false })
	}()

	<-screen.shown                                   // the menu as it opens
	screen.InjectKey(tcell.KeyF12, 0, tcell.ModNone) // changes nothing
	screen.InjectKey(tcell.KeyRune, 'q', tcell.ModNone)
	<-screen.shown // the search showing q, or F12's frame were it written
	live.Close()
	<-done
	if n := len(screen.shown); n > 0 {
		t.Fatalf("%d more frames written after the search's, want none", n)
	}
	if len(armed) > 0 {
		t.Fatalf("the menu armed a timer (%v) with nothing on it moving", <-armed)
	}
}

// The menu wakes with no event only for what changes with time: a title
// pulse's end, and the sync countdown's next second.
func TestNextRedraw(t *testing.T) {
	now := time.UnixMilli(1_000_000_500)
	s := &core.State{}
	if at := nextRedraw(s, now); !at.IsZero() {
		t.Fatalf("a still menu wakes at %v, want never", at)
	}
	s.PulseUntil = now.UnixMilli() + 350
	if at := nextRedraw(s, now); !at.Equal(time.UnixMilli(s.PulseUntil)) {
		t.Fatalf("a pulsing title wakes at %v, want its end", at)
	}
	s.PulseUntil = 0
	s.SyncTimerShown, s.SyncNextCheck = true, now.Unix()+60
	if at := nextRedraw(s, now); !at.Equal(time.Unix(now.Unix()+1, 0)) {
		t.Fatalf("a countdown wakes at %v, want the next second", at)
	}
	s.SyncNextCheck = now.Unix()
	if at := nextRedraw(s, now); !at.IsZero() {
		t.Fatalf("a countdown at zero wakes at %v, want never", at)
	}
}
