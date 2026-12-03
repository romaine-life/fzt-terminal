package fzt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	at "forgejo.romaine.life/romaine-life/at-protocol/gen/go"
)

// --pane puts the picker in front of the person from a program that has no
// terminal of its own, such as a Claude session's shell: fzt asks the world
// for a split under the pane it runs in (the request's caller), runs itself there with the
// same flags, waits for that process to end, and prints its answer and
// returns its exit code as if it had run here. The split reads the input and
// writes its answer, errors and exit code in a folder of its own (--pane-io).

// exit ends fzt. Under --pane-io it first records the code for the fzt that
// opened the split.
var exit = os.Exit

const (
	paneIn   = "in"
	paneOut  = "out"
	paneErr  = "err"
	paneCode = "code"
	// paneCaller holds the asking fzt's process ID.
	paneCaller = "caller"
)

// usePaneIO makes the split's fzt read its input from dir and write its
// answer, errors and exit code there.
func usePaneIO(dir string) error {
	in, err := os.Open(filepath.Join(dir, paneIn))
	if err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(dir, paneOut))
	if err != nil {
		return err
	}
	errFile, err := os.Create(filepath.Join(dir, paneErr))
	if err != nil {
		return err
	}
	os.Stdin, os.Stdout, os.Stderr = in, out, errFile
	exit = func(code int) {
		out.Close()
		errFile.Close()
		os.WriteFile(filepath.Join(dir, paneCode), []byte(strconv.Itoa(code)), 0o600)
		os.Exit(code)
	}
	// The question belongs to the fzt that asked it: once that one has ended
	// (its caller stopped, its session restarted), nobody can read an answer,
	// so the split closes and takes the folder with it.
	if text, err := os.ReadFile(filepath.Join(dir, paneCaller)); err == nil {
		if pid, err := strconv.Atoi(string(text)); err == nil {
			go func() {
				if waitForProcess(pid) == nil {
					in.Close()
					out.Close()
					errFile.Close()
					os.RemoveAll(dir)
					os.Exit(130)
				}
			}()
		}
	}
	return nil
}

var paneFlag = regexp.MustCompile(`^--?pane(=.*)?$`)

// paneArgs are the split's flags: these, without --pane.
func paneArgs(args []string) []string {
	var out []string
	for _, a := range args {
		if a == "--" {
			break
		}
		if !paneFlag.MatchString(a) {
			out = append(out, a)
		}
	}
	return out
}

// runInPane runs fzt with args in a split under the pane this fzt runs in,
// lines as its input (nil with --yaml, which the split loads from the same
// folder), and returns its exit code once the split's fzt has ended.
func runInPane(args []string, lines []string) int {
	if !paneSupported {
		fail("--pane works on Windows only", "--pane on an unsupported system")
	}
	w, err := connect()
	if err != nil {
		fail("--pane runs fzt in a split, and the world isn't there: "+err.Error(), "--pane outside the world")
	}
	defer w.Close()
	pane, height, err := callerPane(w)
	if err != nil {
		fail("--pane runs fzt in a split, and this isn't running in a pane of the world: "+err.Error(), "--pane outside a pane")
	}
	dir, err := os.MkdirTemp("", "fzt-pane-")
	if err != nil {
		fail("can't make the --pane folder: "+err.Error(), "--pane couldn't make its folder")
	}
	code, shown, logged := splitAndWait(w, pane, paneHeight(height, len(lines)), self(), dir, args, lines)
	os.RemoveAll(dir)
	if shown != "" {
		fail(shown, logged)
	}
	return code
}

// splitRequest is the split under pane that runs program in cwd.
func splitRequest(pane uint32, height int, cwd string, program []string) *at.SplitWindow {
	return &at.SplitWindow{
		Target:    paneTarget(pane),
		Direction: at.SplitDirection_SPLIT_BELOW,
		Size:      &at.Size{Size: &at.Size_Cells{Cells: uint32(height)}},
		Program:   &at.Program{Argv: program, WorkingDirectory: cwd},
	}
}

// splitAndWait does runInPane's work in dir, which the caller removes. A
// failure comes back as fail's two texts.
func splitAndWait(w world, pane uint32, height int, self []string, dir string, args, lines []string) (code int, shown, logged string) {
	input := strings.Join(lines, "\n")
	if err := os.WriteFile(filepath.Join(dir, paneIn), []byte(input), 0o600); err != nil {
		return 0, "can't write the --pane input: " + err.Error(), "--pane couldn't write its input"
	}
	if err := os.WriteFile(filepath.Join(dir, paneCaller), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return 0, "can't write the --pane input: " + err.Error(), "--pane couldn't write its input"
	}
	cwd, _ := os.Getwd()
	program := append(append(append([]string{}, self...), args...), "--pane-io", dir)
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	split, err := w.SplitWindow(ctx, splitRequest(pane, height, cwd, program))
	if err != nil {
		return 0, "the world couldn't open the split: " + err.Error(), "--pane: the world couldn't open the split"
	}
	id := split.GetPane().GetId()
	// A restore brings the split back as a shell, never as this checklist,
	// whose folder will be gone.
	mark := &at.SetOption{Scope: at.OptionScope_OPTION_SCOPE_PANE, Target: paneTarget(id), Name: "@session-set-shell", Value: &at.Value{Value: &at.Value_Text{Text: "1"}}}
	_ = w.SetOption(ctx, mark)
	pidField := &at.FieldRef{Field: &at.FieldRef_Known{Known: at.Field_FIELD_PANE_PID}}
	r, err := w.Query(ctx, &at.Query{Target: paneTarget(id), Fields: []*at.FieldRef{pidField}})
	if err != nil {
		return 0, "the world didn't say which process the split runs: " + err.Error(), "--pane: no process for the split"
	}
	pid := int(recordValue(r, pidField).GetNumber())

	if err := waitForProcess(pid); err != nil {
		return 0, "can't wait for the split's fzt: " + err.Error(), "--pane couldn't wait for its split"
	}

	answer, _ := os.ReadFile(filepath.Join(dir, paneOut))
	os.Stdout.Write(answer)
	errText, _ := os.ReadFile(filepath.Join(dir, paneErr))
	os.Stderr.Write(errText)
	text, err := os.ReadFile(filepath.Join(dir, paneCode))
	if err != nil {
		// Its pane was closed, or it died, before it could answer.
		return 0, "the split closed without an answer", "--pane: the split closed without an answer"
	}
	code, err = strconv.Atoi(string(text))
	if err != nil {
		return 0, fmt.Sprintf("the split's exit code %q isn't a number", text), "--pane: bad exit code"
	}
	return code, "", ""
}

// paneHeight fits the split to the list: a row per line plus the frame,
// between 8 rows and half the pane it splits, total rows high (0: unknown).
func paneHeight(total, rows int) int {
	h := rows + 7 // border, search box, padding
	if total <= 0 {
		return max(h, 8)
	}
	return max(min(h, total/2), 8)
}
