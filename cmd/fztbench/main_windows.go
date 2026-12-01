// fztbench times an fzt menu two ways, to compare them whenever fzt.dll or the way tmux opens
// fzt changes (FT-18, for FT-17's resident-helper design):
//
//   - in process: fzt.dll already loaded, as a running program would hold it. Opening a menu
//     and each key are DLL calls, timed around the call.
//   - in a new tmux pane, as the at menu's popup opens fzt today: a fresh program started
//     directly, with no shell, on a throwaway tmux server, timed from the command reaching
//     tmux to the program running (a stamp program) and to fzt.exe's menu reaching tmux (its
//     first row in the pane's output, read by a control-mode client, which sends the commands
//     too, so no tmux client start is counted, as a key binding counts none). Drawing that
//     output on screen isn't counted, so a real popup is a little slower.
//
// It prints every sample as it is taken, then each measurement's median, fastest and slowest.
// It passes or fails nothing: timings vary with the machine's load, so a threshold would be a
// flaky test.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// stampEnv names the file the stamp program writes its start time to; set, this binary is the
// stamp program.
const stampEnv = "FZTBENCH_STAMP"

const installDir = `C:\Program Files\at-home\fzt\current`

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
	if path := os.Getenv(stampEnv); path != "" {
		os.Exit(stamp(path))
	}
	dll := flag.String("dll", filepath.Join(installDir, "fzt.dll"), "fzt.dll to time in process")
	exe := flag.String("exe", filepath.Join(installDir, "fzt.exe"), "fzt.exe to time in a new pane")
	entries := flag.Int("entries", 300, "entries in the menu")
	runs := flag.Int("runs", 10, "samples of each measurement")
	keys := flag.String("keys", "item 1", "keys typed after opening, one sample each")
	flag.Parse()
	if err := run(*dll, *exe, *entries, *runs, *keys); err != nil {
		fmt.Fprintln(os.Stderr, "fztbench:", err)
		os.Exit(1)
	}
}

// stamp is the program a pane starts: it writes the counter as it starts, whole or not at all.
func stamp(path string) int {
	t := qpc()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.FormatInt(t, 10)), 0o644); err != nil {
		return 1
	}
	if err := os.Rename(tmp, path); err != nil {
		return 1
	}
	return 0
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

func run(dll, exe string, entries, runs int, keys string) error {
	menu := menuYAML(entries)
	v := version
	if v == "" {
		v = "local build"
	}
	fmt.Printf("fztbench %s: %d entries, %d runs\n\n", v, entries, runs)

	inProc, err := inProcess(dll, menu, runs, keys)
	if err != nil {
		return fmt.Errorf("in process: %w", err)
	}
	fmt.Println()
	pane, err := newPane(exe, menu, runs)
	if err != nil {
		return fmt.Errorf("new pane: %w", err)
	}

	fmt.Println("\nsummary (ms: median, fastest, slowest)")
	for _, s := range append(inProc, pane...) {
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

type lib struct {
	open, key, close, free, version *syscall.Proc
}

func cstr(s string) (uintptr, []byte) {
	b := append([]byte(s), 0)
	return uintptr(unsafe.Pointer(&b[0])), b
}

// take copies a string the DLL returned and frees it.
func (l lib) take(p uintptr) string {
	if p == 0 {
		return ""
	}
	// read the address as a pointer without converting the integer, which vet rightly flags
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for *(*byte)(unsafe.Add(ptr, n)) != 0 {
		n++
	}
	s := string(unsafe.Slice((*byte)(ptr), n))
	l.free.Call(p)
	return s
}

type reply struct {
	Session int    `json:"session"`
	Error   string `json:"error"`
}

func inProcess(path, menu string, runs int, keys string) ([]series, error) {
	t0 := qpc()
	d, err := syscall.LoadDLL(path)
	if err != nil {
		return nil, err
	}
	t1 := qpc()
	var l lib
	for name, p := range map[string]**syscall.Proc{"fzt_open": &l.open, "fzt_key": &l.key, "fzt_close": &l.close, "fzt_free": &l.free, "fzt_version": &l.version} {
		if *p, err = d.FindProc(name); err != nil {
			return nil, err
		}
	}
	v, _, _ := l.version.Call()
	fmt.Printf("in process: %s, fzt %s\n", path, l.take(v))
	load := series{name: "in process: load fzt.dll (once)"}
	load.add(ms(t0, t1))

	open := series{name: "in process: open menu, first frame"}
	key := series{name: "in process: key, next frame"}
	menuArg, menuBuf := cstr(menu)
	optArg, optBuf := cstr(`{"title":"fztbench","width":120,"height":40}`)
	for i := 0; i < runs; i++ {
		a := qpc()
		r, _, _ := l.open.Call(menuArg, optArg)
		b := qpc()
		var rep reply
		if err := json.Unmarshal([]byte(l.take(r)), &rep); err != nil {
			return nil, err
		}
		if rep.Error != "" {
			return nil, errors.New(rep.Error)
		}
		open.add(ms(a, b))
		for _, c := range keys {
			ev, evBuf := cstr(fmt.Sprintf(`{"key":"char","char":%q}`, string(c)))
			a := qpc()
			r, _, _ := l.key.Call(uintptr(rep.Session), ev)
			b := qpc()
			if err := json.Unmarshal([]byte(l.take(r)), &rep); err != nil || rep.Error != "" {
				return nil, fmt.Errorf("key %q: %v %s", c, err, rep.Error)
			}
			_ = evBuf
			key.add(ms(a, b))
		}
		l.close.Call(uintptr(rep.Session))
	}
	_, _ = menuBuf, optBuf
	return []series{load, open, key}, nil
}

// ---- new pane ----

// control is a tmux control-mode client: commands go in on stdin and every reply and pane
// output comes back as a line, stamped with the counter as it is read.
type control struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan line
	early []line // notifications read while waiting for a reply
}

type line struct {
	text string
	at   int64
}

func startControl(server string) (*control, error) {
	cmd := exec.Command("tmux", "-L", server, "-C", "attach")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &control{cmd: cmd, in: in, lines: make(chan line, 4096)}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			c.lines <- line{sc.Text(), qpc()}
		}
		close(c.lines)
	}()
	// tmux answers the attach itself first; taken here, each later reply is its own command's
	if _, _, err := c.reply("attach"); err != nil {
		return nil, err
	}
	return c, nil
}

// send runs one command and returns its output, with the counter just before it was sent and
// as its reply ended.
func (c *control) send(command string) (out []string, sent, done int64, err error) {
	sent = qpc()
	if _, err = io.WriteString(c.in, command+"\n"); err != nil {
		return
	}
	out, done, err = c.reply(command)
	return out, sent, done, err
}

// reply reads the next command reply, keeping the notifications that come before it for
// waitFor.
func (c *control) reply(command string) (out []string, done int64, err error) {
	in := false
	timeout := time.After(10 * time.Second)
	for {
		select {
		case l, ok := <-c.lines:
			if !ok {
				return out, 0, errors.New("tmux control client ended")
			}
			switch {
			case strings.HasPrefix(l.text, "%begin"):
				in = true
			case strings.HasPrefix(l.text, "%end") && in:
				return out, l.at, nil
			case strings.HasPrefix(l.text, "%error") && in:
				return out, l.at, fmt.Errorf("%s: %s", command, strings.Join(out, " "))
			case in:
				out = append(out, l.text)
			default:
				c.early = append(c.early, l)
			}
		case <-timeout:
			return out, 0, fmt.Errorf("%s: no reply in 10s", command)
		}
	}
}

// waitFor returns when pane output holding text arrives, as read.
func (c *control) waitFor(text string, limit time.Duration) (int64, error) {
	for _, l := range c.early {
		if strings.HasPrefix(l.text, "%output") && strings.Contains(l.text, text) {
			return l.at, nil
		}
	}
	timeout := time.After(limit)
	for {
		select {
		case l, ok := <-c.lines:
			if !ok {
				return 0, errors.New("tmux control client ended")
			}
			if strings.HasPrefix(l.text, "%output") && strings.Contains(l.text, text) {
				return l.at, nil
			}
		case <-timeout:
			return 0, fmt.Errorf("%q never reached the pane in %v", text, limit)
		}
	}
}

// drain drops what the control client has said so far.
func (c *control) drain() {
	c.early = nil
	for {
		select {
		case <-c.lines:
		default:
			return
		}
	}
}

// tmuxQuote quotes one argument for tmux's command parser.
func tmuxQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`).Replace(s) + `"`
}

// program is new-window's arguments for starting argv directly, with no shell, as the at
// menu's display-palette starts its picker. Each argument is quoted for CreateProcess before
// tmux sees it, because the Windows tmux joins a pane's arguments unquoted (TMUX-77); when that
// is fixed, this drops the EscapeArg, as fzt --pane and tmux-throwaway show will.
func program(argv ...string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = tmuxQuote(syscall.EscapeArg(a))
	}
	return strings.Join(q, " ")
}

func newPane(exe, menu string, runs int) ([]series, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "fztbench")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	menuFile := filepath.Join(dir, "menu.yaml")
	if err := os.WriteFile(menuFile, []byte(menu), 0o644); err != nil {
		return nil, err
	}
	stampFile := filepath.Join(dir, "stamp")
	v, err := exec.Command(exe, "--version").Output()
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", exe, err)
	}
	fmt.Printf("new pane: %s %s\n", exe, strings.TrimSpace(string(v)))

	server := fmt.Sprintf("fztbench-%d", os.Getpid())
	if out, err := exec.Command("tmux-throwaway", "start", server, "--ttl", "15m").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("tmux-throwaway start: %v: %s", err, out)
	}
	defer exec.Command("tmux-throwaway", "end", server).Run()
	c, err := startControl(server)
	if err != nil {
		return nil, err
	}
	defer func() {
		c.in.Close()
		c.cmd.Wait()
	}()
	for _, cmd := range []string{"set -g remain-on-exit off", "refresh-client -C 120x40"} {
		if _, _, _, err := c.send(cmd); err != nil {
			return nil, err
		}
	}

	round := series{name: "tmux: a command's round trip"}
	running := series{name: "new pane: command to program running"}
	frame := series{name: "new pane: command to fzt.exe's menu in tmux"}
	for i := 0; i < runs; i++ {
		_, a, b, err := c.send("display -p x")
		if err != nil {
			return nil, err
		}
		round.add(ms(a, b))
	}

	// the stamp program takes an argument it ignores, since a single one goes through the shell
	stampCmd := "new-window -d -e " + tmuxQuote(stampEnv+"="+stampFile) + " " + program(self, "stamp")
	for i := 0; i < runs; i++ {
		os.Remove(stampFile)
		_, sent, _, err := c.send(stampCmd)
		if err != nil {
			return nil, err
		}
		t, err := readStamp(stampFile, 10*time.Second)
		if err != nil {
			return nil, err
		}
		running.add(ms(sent, t))
	}

	fztCmd := "new-window -d -P -F '#{window_id}' " + program(exe, "--yaml", menuFile, "--title", "fztbench")
	for i := 0; i < runs; i++ {
		c.drain()
		out, sent, _, err := c.send(fztCmd)
		if err != nil {
			return nil, err
		}
		t, err := c.waitFor(firstRow, 10*time.Second)
		if err != nil {
			return nil, err
		}
		frame.add(ms(sent, t))
		if len(out) == 1 {
			if _, _, _, err := c.send("kill-window -t " + out[0]); err != nil {
				return nil, err
			}
		}
	}
	return []series{round, running, frame}, nil
}

// readStamp waits for the stamp program's file and returns the counter it wrote.
func readStamp(path string, limit time.Duration) (int64, error) {
	deadline := time.Now().Add(limit)
	for {
		if b, err := os.ReadFile(path); err == nil {
			return strconv.ParseInt(string(b), 10, 64)
		}
		if time.Now().After(deadline) {
			return 0, fmt.Errorf("the stamp program didn't run in %v", limit)
		}
		time.Sleep(time.Millisecond)
	}
}
