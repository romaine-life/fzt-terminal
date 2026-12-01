package picker

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// shows reports whether the screen shows text on any row.
func shows(s tcell.SimulationScreen, text string) bool {
	cells, w, h := s.GetContents()
	// Before the menu starts the screen it holds no cells.
	if len(cells) < w*h {
		return false
	}
	for y := 0; y < h; y++ {
		var row strings.Builder
		for x := 0; x < w; x++ {
			if r := cells[y*w+x].Runes; len(r) > 0 {
				row.WriteRune(r[0])
			} else {
				row.WriteByte(' ')
			}
		}
		if strings.Contains(row.String(), text) {
			return true
		}
	}
	return false
}

// A picker run by a program that stays running reads its rows and writes its pick
// through the IO it is given, draws on the screen it is given, and reads a row's
// relative path from the caller's folder, not this process's.
func TestMainOnAScreenItIsGiven(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	screen := tcell.NewSimulationScreen("")
	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Main([]string{"--layout", "reverse", "--title", "Which?"}, IO{
			Stdin: strings.NewReader("sub\nfile\n"), Stdout: &out, Stderr: &errOut, Screen: screen, Dir: dir,
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !shows(screen, "file") {
		if time.Now().After(deadline) {
			t.Fatal("the picker never drew on its screen")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !shows(screen, "\U000F024B") {
		t.Fatal("sub, a folder in the caller's folder, has no folder icon")
	}
	screen.InjectKey(tcell.KeyRune, 'f', tcell.ModNone)
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
	select {
	case code := <-done:
		if code != 0 || strings.TrimSpace(out.String()) != "file" {
			t.Fatalf("exit %d, output %q, errors %q", code, out.String(), errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the picker didn't end on Enter")
	}
}

// --filter's matches go to the IO's output.
func TestFilterWritesToItsOutput(t *testing.T) {
	var out bytes.Buffer
	code := Main([]string{"--filter", "li"}, IO{Stdin: strings.NewReader("lights\njournal\n"), Stdout: &out, Stderr: &out})
	if code != 0 || strings.TrimSpace(out.String()) != "lights" {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
}

// No rows is exit 1, as fzf.
func TestNoRowsIsExitOne(t *testing.T) {
	var out bytes.Buffer
	if code := Main(nil, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out}); code != 1 {
		t.Fatalf("exit %d", code)
	}
}
