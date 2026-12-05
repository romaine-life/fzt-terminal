// Records the Go fzt's picker (fzt-terminal v0.1.249, the last Go release of it) for the
// Rust fzt to replay (ATT-139): rows and flags in, what it prints, what it says on stderr
// and its exit code out, with keys pressed where the picker is interactive.
//
//	cd testdata/compare && go run . ../../tests/data/picker.json
//
// The Rust crate's tests/picker.rs replays the file through fzt_terminal::picker::main.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forgejo.romaine.life/ordos/fzt-terminal/picker"
	"github.com/gdamore/tcell/v2"
)

type pickerCase struct {
	Name   string   `json:"name"`
	Args   []string `json:"args"`
	Stdin  string   `json:"stdin"`
	Keys   []string `json:"keys,omitempty"` // interactive: the keys pressed, then the pick
	Files  []string `json:"files,omitempty"`
	Stdout string   `json:"stdout"`
	Stderr string   `json:"stderr"`
	Code   int      `json:"code"`
}

const rows = "alpha\tthe first\napple\tfruit\nbeta\tsecond row\nbanana split\tdessert\ngamma\t\ndelta\tfourth thing\n"

const tree = "0\tfruit\tfolder of fruit\n1\tapple\tred\n1\tpear\tgreen\n0\ttools\tthings\n1\thammer\tnails\n2\tclaw\tpart of it\n0\tleaf\talone\n"

const checklist = "0\tsenders\tpick some\tx\t\n1\tnews@a\tdaily\t\tx\n1\tdeals@b\tweekly\t\t\n1\tme@c\tme\t\tx\n0\tunsubscribe\tdo it\t\t\n0\tnot now\tlater\t\t\n"

const ansiRows = "\x1b[32mgreen\x1b[0m\tthe first\n\x1b[1;31mbold red\x1b[0m\t\x1b[33mdesc\x1b[0m\nplain\tplain desc\n"

const menuYAML = `- name: lights
  description: the house's lights
  children:
    - name: on
      action: lights on
    - name: off
      action: lights off
- name: repos
  url: https://forgejo.romaine.life
- name: shell
  action: pwsh
`

func cases() []pickerCase {
	var c []pickerCase
	f := func(name, stdin string, args ...string) {
		c = append(c, pickerCase{Name: name, Args: args, Stdin: stdin})
	}
	// --filter: the ranking printed, best first.
	for _, q := range []string{"a", "an", "be", "ap fr", "first", "zzz", "b s", "ALPHA", "e"} {
		f("filter "+q, rows, "--filter", q)
		f("filter scores "+q, rows, "--filter", q, "--show-scores")
		f("filter tiered "+q, tree, "--filter", q, "--tiered", "--show-scores")
		f("filter nth "+q, rows, "--filter", q, "--nth", "2", "--accept-nth", "1")
		f("filter search-cols "+q, rows, "--filter", q, "--search-cols", "1", "--accept-nth", "2,1")
		f("filter header "+q, rows, "--filter", q, "--header", "Name\tWhat")
		f("filter header-lines "+q, rows, "--filter", q, "--header-lines", "2", "--show-scores")
		f("filter ansi "+q, ansiRows, "--filter", q, "--ansi")
		f("filter tiered depth "+q, tree, "--filter", q, "--tiered", "--depth-penalty", "0", "--show-scores")
		f("filter delimiter "+q, strings.ReplaceAll(rows, "\t", ","), "--filter", q, "-d", ",", "--accept-nth", "2")
	}
	f("filter yaml", "", "--filter", "o", "--yaml", "menu.yaml", "--show-scores")
	// No input, bad flags, help.
	f("empty input", "")
	f("blank lines", "\n\n\r\n")
	f("bad flag", rows, "--nope")
	f("flag needs an argument", rows, "--filter")
	f("bad int", rows, "--header-lines", "many")
	f("help", rows, "-h")
	f("help long", rows, "--help")
	f("missing yaml", "", "--yaml", "missing.yaml")
	f("bad yaml", "", "--yaml", "bad.yaml")
	// Interactive: keys, then the pick.
	k := func(name, stdin string, keys []string, args ...string) {
		c = append(c, pickerCase{Name: name, Args: args, Stdin: stdin, Keys: keys})
	}
	k("pick first", rows, []string{"k:enter"})
	k("pick typed", rows, []string{"t:ban", "k:enter"})
	k("pick down", rows, []string{"k:down", "k:down", "k:enter"})
	k("cancel", rows, []string{"k:esc"})
	k("ctrl-c", rows, []string{"t:al", "k:ctrl-c"})
	k("accept-nth", rows, []string{"t:beta", "k:enter"}, "--accept-nth", "2")
	k("tiered into folder", tree, []string{"k:down", "k:down", "k:down", "k:enter", "k:enter"}, "--tiered")
	k("tiered search", tree, []string{"t:claw", "k:enter"}, "--tiered", "--border", "--title", "Tools")
	k("input col", "run\tstart it\twhat to run\nstop\tend it\t\n", []string{"k:enter", "t:make tea", "k:enter"}, "--input-col", "3")
	k("input col escape", "run\tstart it\twhat to run\n", []string{"k:enter", "t:x", "k:esc", "k:esc"}, "--input-col", "3")
	k("checklist", checklist, []string{"k:enter", "k:down", "k:enter", "k:enter", "k:esc", "k:down", "k:enter"}, "--tiered", "--checklist-col", "3", "--ticked-col", "4")
	k("checklist untouched", checklist, []string{"t:unsub", "k:enter"}, "--tiered", "--checklist-col", "3", "--ticked-col", "4")
	k("tags", "a\tone\tred blue\nb\ttwo\tgreen\n", []string{"t:b", "k:enter"}, "--tags-col", "3")
	k("ansi pick", ansiRows, []string{"t:bold", "k:enter"}, "--ansi")
	k("yaml pick", "", []string{"t:off", "k:enter"}, "--yaml", "menu.yaml")
	k("header pick", rows, []string{"k:down", "k:enter"}, "--header", "Name\tWhat", "--border")
	k("folder rows", "sub\nfile.txt\n", []string{"k:enter"}, "--show-scores")
	return c
}

func press(screen tcell.SimulationScreen, step string) {
	kind, arg, _ := strings.Cut(step, ":")
	if kind == "t" {
		for _, r := range arg {
			screen.InjectKey(tcell.KeyRune, r, tcell.ModNone)
			time.Sleep(15 * time.Millisecond)
		}
		return
	}
	keys := map[string]tcell.Key{"enter": tcell.KeyEnter, "esc": tcell.KeyEscape, "down": tcell.KeyDown,
		"up": tcell.KeyUp, "right": tcell.KeyRight, "left": tcell.KeyLeft, "ctrl-c": tcell.KeyCtrlC, "bs": tcell.KeyBackspace2}
	screen.InjectKey(keys[arg], 0, tcell.ModNone)
	time.Sleep(15 * time.Millisecond)
}

func main() {
	out := os.Args[1]
	dir, err := os.MkdirTemp("", "fzt-compare-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "menu.yaml"), []byte(menuYAML), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("- name: [unclosed\n"), 0o644)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "file.txt"), nil, 0o644)
	os.Setenv("FZT_LOG", filepath.Join(dir, "fzt.log"))

	all := cases()
	for i := range all {
		c := &all[i]
		var stdout, stderr bytes.Buffer
		pio := picker.IO{Stdin: strings.NewReader(c.Stdin), Stdout: &stdout, Stderr: &stderr, Dir: dir}
		if c.Keys != nil {
			screen := tcell.NewSimulationScreen("")
			pio.Screen = screen
			go func() {
				// Wait for the menu to draw, then press the keys.
				for {
					time.Sleep(20 * time.Millisecond)
					if cells, w, _ := screen.GetContents(); w > 0 && len(cells) > 0 && cells[0].Runes != nil {
						break
					}
				}
				time.Sleep(50 * time.Millisecond)
				for _, k := range c.Keys {
					press(screen, k)
				}
			}()
		}
		c.Code = picker.Main(c.Args, pio)
		c.Stdout = stdout.String()
		c.Stderr = strings.ReplaceAll(stderr.String(), dir, "<dir>")
	}
	data, _ := json.MarshalIndent(map[string]any{"cases": all}, "", " ")
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("recorded %d cases into %s\n", len(all), out)
}
