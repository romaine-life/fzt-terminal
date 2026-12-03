// fzt — interactive fuzzy picker over stdin or a YAML tree.
//
// Restores the fzf-style CLI that lived in the engine repo until the
// 2026-04-07 engine/terminal split. The picker itself is the picker package,
// which fzt-automate --serve also runs; this program runs it in its terminal,
// and adds --pane:
//
//	$rows | fzt --tiered --checklist-col 3 --pane  # a menu holding a checklist, in a split of its pane
//
// Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130 cancelled.
package fzt

import (
	"fmt"
	"os"
	"slices"
	"strings"

	selfrole "forgejo.romaine.life/romaine-life/at-protocol/gen/go/self"
	"github.com/romaine-life/fzt-terminal/internal/faillog"
	"github.com/romaine-life/fzt-terminal/picker"
)

// Role is fzt's role in ordos: the name ordos starts it by.
const Role = "fzt"

// self is how fzt starts itself again (--pane's split): its own executable, or,
// as ordos's role, this build's ordos.exe with the role named.
var self = func() []string { return []string{executable()} }

func executable() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "fzt"
}

// Run is fzt as ordos's role, started as `ordos fzt ...`: args are what
// follows the role's name. It returns the exit code; a failure ends the
// process itself (the role is a process of its own).
func Run(args []string) int {
	// This build's ordos.exe with the role named (ordos.md 2.1), never the name this
	// process was started by.
	argv, err := selfrole.Role(Role)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fzt:", err)
		return 1
	}
	self = func() []string { return slices.Clone(argv) }
	return runFzt(args)
}

// Main is fzt as its own program, for the repo's tests and go run: argv is the
// whole command line.
func Main(argv []string) int {
	if len(argv) > 0 {
		argv = argv[1:]
	}
	return runFzt(argv)
}

func runFzt(args []string) int {
	setVersion()
	defer faillog.Crash()

	if dir, rest, ok := paneIOArg(args); ok {
		if err := usePaneIO(dir); err != nil {
			fail(err.Error(), "couldn't open the --pane folder")
		}
		args = rest
	}
	if hasPane(args) {
		var lines []string
		if !hasYAML(args) {
			var err error
			if lines, err = picker.ReadLines(os.Stdin); err != nil {
				fail(err.Error(), "couldn't read input", "error", err.Error())
			}
			if len(lines) == 0 {
				exit(1)
			}
		}
		exit(runInPane(paneArgs(args), lines))
	}

	exit(picker.Main(args, picker.IO{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}))
	return 0
}

// paneIOArg finds --pane-io <dir> (internal to --pane) and returns the folder and
// the other arguments.
func paneIOArg(args []string) (string, []string, bool) {
	for i, a := range args {
		if a == "--" {
			break
		}
		for _, name := range []string{"--pane-io", "-pane-io"} {
			if a == name && i+1 < len(args) {
				return args[i+1], append(append([]string{}, args[:i]...), args[i+2:]...), true
			}
			if strings.HasPrefix(a, name+"=") {
				return strings.TrimPrefix(a, name+"="), append(append([]string{}, args[:i]...), args[i+1:]...), true
			}
		}
	}
	return "", args, false
}

// hasPane reports whether --pane is among the flags.
func hasPane(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if paneFlag.MatchString(a) && !strings.HasSuffix(a, "=false") {
			return true
		}
	}
	return false
}

// hasYAML reports whether the menu comes from --yaml, which the split loads itself.
func hasYAML(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--yaml" || a == "-yaml" || strings.HasPrefix(a, "--yaml=") || strings.HasPrefix(a, "-yaml=") {
			return true
		}
	}
	return false
}

// fail ends a --pane run on exit 2. shown goes to whoever ran fzt and can name
// anything; msg (fixed wording) and kv go to the pile, so they hold no path, item
// or text from the caller.
func fail(shown, msg string, kv ...any) {
	fmt.Fprintln(os.Stderr, "fzt: "+shown)
	faillog.Write(msg, append(kv, "flags", "pane")...)
	exit(2)
}
