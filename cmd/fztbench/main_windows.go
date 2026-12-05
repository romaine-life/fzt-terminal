// fztbench times an fzt menu in process: fzt's engine already running, as the resident
// fzt-automate holds it. Opening a menu and each key are calls into it, timed around the call
// (FT-18, for FT-17's resident-helper design).
//
// Its other half, timing a fresh fzt in a new pane through a tmux control-mode client, is gone
// with the world (ATT-55): it is to be written again as a world test, timing a menu to the cells
// the window holds.
//
// It prints every sample as it is taken, then each measurement's median, fastest and slowest.
// It passes or fails nothing: timings vary with the machine's load, so a threshold would be a
// flaky test.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"forgejo.romaine.life/ordos/fzt-terminal/host"
)

// version is the release the suite stamps into main; a local build leaves it empty.
var version string

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	qpcProc  = kernel32.NewProc("QueryPerformanceCounter")
	qpfProc  = kernel32.NewProc("QueryPerformanceFrequency")
)

// qpc reads the performance counter, which every process on the machine shares, so a time the
// pane's program takes and one this process takes compare directly.
func qpc() int64 {
	var n int64
	qpcProc.Call(uintptr(unsafe.Pointer(&n)))
	return n
}

var qpcFreq = func() float64 {
	var f int64
	qpfProc.Call(uintptr(unsafe.Pointer(&f)))
	return float64(f)
}()

func ms(from, to int64) float64 { return float64(to-from) * 1000 / qpcFreq }

func main() {
	entries := flag.Int("entries", 300, "entries in the menu")
	runs := flag.Int("runs", 10, "samples of each measurement")
	keys := flag.String("keys", "item 1", "keys typed after opening, one sample each")
	flag.Parse()
	if err := run(*entries, *runs, *keys); err != nil {
		fmt.Fprintln(os.Stderr, "fztbench:", err)
		os.Exit(1)
	}
}

func menuYAML(entries int) string {
	var b strings.Builder
	for i := 0; i < entries; i++ {
		fmt.Fprintf(&b, "- name: fztbench-%03d item %d\n  description: entry %d of the bench menu\n", i, i, i)
	}
	return b.String()
}

// firstRow is text only the menu's first entry draws.
const firstRow = "fztbench-000"

func run(entries, runs int, keys string) error {
	menu := menuYAML(entries)
	v := version
	if v == "" {
		v = "local build"
	}
	fmt.Printf("fztbench %s: %d entries, %d runs\n\n", v, entries, runs)

	inProc, err := inProcess(menu, runs, keys)
	if err != nil {
		return fmt.Errorf("in process: %w", err)
	}

	fmt.Println("\nsummary (ms: median, fastest, slowest)")
	for _, s := range inProc {
		fmt.Println(s.summary())
	}
	return nil
}

type series struct {
	name    string
	samples []float64
}

func (s *series) add(v float64) {
	s.samples = append(s.samples, v)
	fmt.Printf("  %-44s %8.2f ms\n", s.name, v)
}

func (s series) summary() string {
	if len(s.samples) == 0 {
		return fmt.Sprintf("  %-44s no samples", s.name)
	}
	v := append([]float64(nil), s.samples...)
	sort.Float64s(v)
	return fmt.Sprintf("  %-44s %8.2f %8.2f %8.2f", s.name, v[len(v)/2], v[0], v[len(v)-1])
}

// ---- in process ----

// inProcess times fzt's engine already in this process, as a running program holds it (the
// resident fzt-automate the at menu draws from): opening a menu to its first frame, and each key
// to the next frame, timed around the call.
func inProcess(menu string, runs int, keys string) ([]series, error) {
	fmt.Println("in process: fzt's engine linked into fztbench")
	open := series{name: "in process: open menu, first frame"}
	key := series{name: "in process: key, next frame"}
	opts := host.Options{Title: "fztbench", Width: 120, Height: 40}
	for i := 0; i < runs; i++ {
		a := qpc()
		s, err := host.Open(menu, opts)
		if err != nil {
			return nil, err
		}
		_ = s.Frame()
		b := qpc()
		open.add(ms(a, b))
		for _, c := range keys {
			a := qpc()
			if _, err := s.Key(host.KeyEvent{Key: "char", Char: string(c)}); err != nil {
				return nil, fmt.Errorf("key %q: %w", c, err)
			}
			b := qpc()
			key.add(ms(a, b))
		}
	}
	return []series{open, key}, nil
}
