// Package picker is fzt's command-line picker: its flags, the rows it reads from
// standard input or a YAML menu, and the pick it writes back. Shell scripts pipe
// a list in and read the selection back:
//
//	$entries | fzt --layout reverse --border --header "Remove which repo?"
//	fzt --yaml menu.yaml --title "What would you like to do?"
//	ls | fzt --filter "query"          # non-interactive: ranked matches
//	$rows | fzt --input-col 3          # rows with a 3rd field ask for text
//
// fzt.exe runs it in the terminal it was started in. fzt-automate --serve runs it
// on a screen the sessions role draws, so a script's picker opens in a program already
// running (FZTA-25).
//
// Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130 cancelled.
package picker

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"forgejo.romaine.life/ordos/fzt-terminal/internal/faillog"
	"forgejo.romaine.life/ordos/fzt-terminal/tui"
	"forgejo.romaine.life/ordos/fzt/core"
	"forgejo.romaine.life/ordos/fzt/render"
	"github.com/gdamore/tcell/v2"
)

// IO is where a picker reads its rows, writes its pick and its errors, and draws.
type IO struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Screen is the screen to draw on, not yet started; nil is the terminal this
	// process runs in.
	Screen tcell.Screen
	// Dir is the folder a row's relative path is read from (a folder gets its
	// icon); empty is this process's.
	Dir string
}

// run is one picker's arguments and IO, for its failures to name.
type run struct {
	flags *flag.FlagSet
	io    IO
}

// Main runs the picker with args (fzt's flags) and returns its exit code.
func Main(args []string, pio IO) int {
	flags := flag.NewFlagSet("fzt", flag.ContinueOnError)
	flags.SetOutput(pio.Stderr)
	r := run{flags: flags, io: pio}
	var (
		layout       = flags.String("layout", "default", "Layout: 'default' (prompt at bottom) or 'reverse' (prompt at top)")
		border       = flags.Bool("border", false, "Draw border around the finder")
		headerLines  = flags.Int("header-lines", 0, "Number of leading input lines pinned as a header (not filtered)")
		header       = flags.String("header", "", "Header line (delimiter-separated for columns)")
		nth          = flags.String("nth", "", "Comma-separated field indices to search (1-based)")
		acceptNth    = flags.String("accept-nth", "", "Comma-separated field indices to output (1-based)")
		prompt       = flags.String("prompt", "> ", "Prompt string")
		delimiter    = flags.String("delimiter", "\t", "Field delimiter")
		tiered       = flags.Bool("tiered", false, "Input is a tree: the first column is depth, and a row holds the deeper rows after it (Enter opens it, Esc or Backspace goes back)")
		depthPenalty = flags.Int("depth-penalty", 5, "Score penalty per depth level (with --tiered)")
		searchCols   = flags.String("search-cols", "", "Comma-separated field indices qualifying for the name tier (overrides --nth)")
		searchDepth  = flags.Int("search-depth", 0, "Limit search to N levels below the current scope (0 = unlimited)")
		filter       = flags.String("filter", "", "Non-interactive: print matches for this query, best first, and exit")
		showScores   = flags.Bool("show-scores", false, "Annotate --filter output with scores")
		ansi         = flags.Bool("ansi", false, "Parse and preserve ANSI color codes from input")
		yamlPath     = flags.String("yaml", "", "Load a hierarchical tree from a YAML file (implies tree mode)")
		title        = flags.String("title", "", "Title shown on the border")
		titlePos     = flags.String("title-pos", "left", "Title position: 'left', 'center' or 'right'")
		tagsCol      = flags.Int("tags-col", 0, "Field index (1-based) holding a row's tags, separated by spaces or commas, for tag search (the : palette's tags toggle)")
		inputCol     = flags.Int("input-col", 0, "Field index (1-based) that makes a row ask for text: a row with this field set prompts for text on Enter, the field as its hint, and prints the selection, a tab and the text")
		checklistCol = flags.Int("checklist-col", 0, "Field index (1-based) that makes a folder a checklist (with --tiered): when set, Enter or a click on one of its rows ticks it, and a pick elsewhere prints the pick and then each ticked row, a line each")
		tickedCol    = flags.Int("ticked-col", 0, "Field index (1-based) that ticks a checklist's row as the menu opens when it is set")
		version      = flags.Bool("version", false, "Print version and exit")
	)
	flags.StringVar(delimiter, "d", "\t", "Field delimiter (shorthand)")
	// Accepted for fzf compatibility; the picker always takes the full screen.
	flags.String("height", "", "Ignored (fzf compatibility)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		r.logFailure("bad flag", "error", flagError(err)) // flag has already told stderr
		return 2
	}

	if *version {
		fmt.Fprintln(pio.Stdout, render.Version)
		return 0
	}

	cfg := tui.Config{
		Layout:       *layout,
		Border:       *border,
		HeaderLines:  *headerLines,
		Nth:          parseIntList(*nth),
		AcceptNth:    parseIntList(*acceptNth),
		Prompt:       *prompt,
		Delimiter:    *delimiter,
		Tiered:       *tiered,
		DepthPenalty: *depthPenalty,
		SearchCols:   parseIntList(*searchCols),
		SearchDepth:  *searchDepth,
		ShowScores:   *showScores,
		ANSI:         *ansi,
		Title:        *title,
		TitlePos:     *titlePos,
		// A plain picker has no commands to offer; keep the `:` palette out.
		HidePalette: true,
		EnvTags:     []string{"terminal"},
	}

	var items []core.Item
	if *yamlPath != "" {
		path := *yamlPath
		if pio.Dir != "" && !filepath.IsAbs(path) {
			path = filepath.Join(pio.Dir, path)
		}
		var err error
		items, err = core.LoadYAML(path)
		if err != nil {
			return r.fail(fmt.Sprintf("loading yaml: %v", err), "couldn't load --yaml", "error", yamlCause(err))
		}
		cfg.Tiered = true
		cfg.TreeMode = true
		if *header != "" {
			headerItem := core.Item{Fields: strings.Split(*header, *delimiter), Depth: -1}
			items = append([]core.Item{headerItem}, items...)
			if cfg.HeaderLines == 0 {
				cfg.HeaderLines = 1
			}
		}
	} else {
		lines, err := ReadLines(pio.Stdin)
		if err != nil {
			return r.fail(err.Error(), "couldn't read input", "error", err.Error())
		}
		if len(lines) == 0 {
			return 1
		}
		items = stdinItems(lines, &cfg, *header, columns{input: *inputCol, tags: *tagsCol, checklist: *checklistCol, ticked: *tickedCol}, pio.Dir)
	}

	if *filter != "" {
		data := items
		if cfg.HeaderLines > 0 && cfg.HeaderLines <= len(items) {
			data = items[cfg.HeaderLines:]
		}
		tui.FilterTo(pio.Stdout, data, *filter, cfg)
		return 0
	}

	var pick tui.Pick
	var err error
	if pio.Screen != nil {
		pick, err = tui.RunOn(pio.Screen, items, cfg)
	} else {
		pick, err = tui.Run(items, cfg)
	}
	if err != nil {
		return r.fail(err.Error(), "couldn't open the terminal", "error", err.Error())
	}
	if pick.Kind == "cancel" {
		return 130
	}
	if _, err := fmt.Fprintln(pio.Stdout, pick.Output); err != nil {
		return r.fail(err.Error(), "couldn't write the result", "error", err.Error())
	}
	return 0
}

// fail returns exit 2. shown goes to whoever ran fzt and can name anything; msg
// (fixed wording) and kv go to the pile, so they hold no path, item or text from
// the caller.
func (r run) fail(shown, msg string, kv ...any) int {
	fmt.Fprintln(r.io.Stderr, "fzt: "+shown)
	r.logFailure(msg, kv...)
	return 2
}

// logFailure adds the flags that were set, without their values: fzt runs inside
// other tools, and those names are what say which one called it.
func (r run) logFailure(msg string, kv ...any) {
	var set []string
	r.flags.Visit(func(f *flag.Flag) { set = append(set, f.Name) })
	faillog.Write(msg, append(kv, "flags", strings.Join(set, ","))...)
}

// flagError keeps a parse error only when it holds nothing but a flag's name.
func flagError(err error) string {
	text := err.Error()
	if ok, _ := regexp.MatchString(`^flag (provided but not defined|needs an argument): -[a-z0-9-]+$`, text); ok {
		return text
	}
	return "a flag has a bad value"
}

// yamlCause says why a file wouldn't load, without its path or the content a parse
// error quotes.
func yamlCause(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return "not a valid menu"
}

// ReadLines reads the rows piped in, without blank lines. A terminal is no input.
func ReadLines(in io.Reader) ([]string, error) {
	if f, ok := in.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return nil, fmt.Errorf("no input: pipe a list in or pass --yaml")
		}
	}

	var lines []string
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		if line := strings.TrimRight(scanner.Text(), "\r"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

// isDir reports whether a line names a directory, relative to dir (this process's
// when empty). Surrounding quotes are stripped: PowerShell quotes completions that
// contain spaces ('.\My Folder').
func isDir(s, dir string) bool {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	if s == "" {
		return false
	}
	if dir != "" && !filepath.IsAbs(s) {
		s = filepath.Join(dir, s)
	}
	info, err := os.Stat(s)
	return err == nil && info.IsDir()
}

func parseIntList(s string) []int {
	if s == "" {
		return nil
	}
	var result []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			result = append(result, n)
		}
	}
	return result
}

// markInput makes a row an input leaf when its col-th field (1-based) is set:
// picking it asks for text, hinted by that field. The renderer draws only the
// first two fields, so the hint stays out of the list.
func markInput(item *core.Item, col int) {
	if col < 1 || len(item.Fields) < col || item.Fields[col-1] == "" {
		return
	}
	item.Action = &core.ItemAction{Type: "input", Target: item.Fields[col-1]}
}

// setTags reads a row's tags from its col-th field (1-based). The renderer
// draws only the first two fields, so the tags show only during a tag search.
func setTags(item *core.Item, col int) {
	if col < 1 || len(item.Fields) < col {
		return
	}
	item.Tags = core.ParseTags(item.Fields[col-1])
}

// linkTree makes depth-prefixed rows a tree, as LoadYAML does for a YAML menu:
// a row's parent is the nearest earlier row one level shallower.
func linkTree(rows []core.Item) {
	var stack []int // indices into rows, shallowest first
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

// columns are the 1-based fields that carry a row's settings (0: none).
type columns struct {
	input, tags, checklist, ticked int
}

// set reports whether a row's col-th field (1-based) is set.
func set(item core.Item, col int) bool {
	return col > 0 && len(item.Fields) >= col && item.Fields[col-1] != ""
}

// stdinItems builds the picker's items from piped lines: header first, then the
// rows, linked into a tree when cfg.Tiered is set. dir is the folder a row's
// relative path is read from.
func stdinItems(lines []string, cfg *tui.Config, header string, cols columns, dir string) []core.Item {
	tiered := cfg.Tiered
	if header != "" {
		h := header
		if tiered {
			// the header has no depth column of its own
			h = "0" + cfg.Delimiter + h
		}
		lines = append([]string{h}, lines...)
		if cfg.HeaderLines == 0 {
			cfg.HeaderLines = 1
		}
	}
	items := core.ParseLines(lines, cfg.Delimiter, tiered, cfg.ANSI)
	// Render lists with the tree renderer fzt-automate uses (search box
	// panel, icon column), so every fzt picker looks the same.
	cfg.Tiered = true
	cfg.TreeMode = true
	start := cfg.HeaderLines
	if start > len(items) {
		start = len(items)
	}
	if header != "" {
		items[0].Depth = -1
	}
	if tiered {
		// The state sets header lines apart, so a parent index counts from the
		// first row after them.
		linkTree(items[start:])
	}
	for i := start; i < len(items); i++ {
		items[i].IsDir = isDir(items[i].Fields[0], dir)
		setTags(&items[i], cols.tags)
		items[i].Checklist = items[i].HasChildren && set(items[i], cols.checklist)
		items[i].Ticked = set(items[i], cols.ticked)
		if !items[i].HasChildren {
			markInput(&items[i], cols.input)
		}
	}
	return items
}
