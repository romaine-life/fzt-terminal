package host

// The shared cases: menus, key presses and the frames this host session answers with,
// kept in the fzt module's testdata/host. The Rust fzt (the fzt repository's rust/)
// replays them and must answer every step with the same frame, byte for byte, so the
// two fzts stay identical (FZT2-10).
//
// TestSharedCases checks that this session still answers as recorded, for the fzt
// version go.mod requires. To record them again, after a change to how fzt behaves:
//
//	FZT_SUITE_RECORD=<fzt checkout> go test ./host -run TestSharedCases
//
// with go.mod replacing github.com/romaine-life/fzt by that checkout, then make the Rust
// fzt answer the same. To look for differences beyond the recorded cases, write
// FZT_SUITE_FUZZ fresh random cases to FZT_SUITE_OUT and replay that file in the Rust
// fzt (FZT_SUITE_FILE=<file> cargo test --test host_cases). FZT_SUITE_DUMP=<case name>
// prints that case's frames, to compare with the Rust fzt's when they differ.
//
// Each answer also records the screen the session draws then (Screens): the hash of its
// ANSI text and cursor, drawn again with the title's flash left out, since the flash lasts
// a set time after a key. The Rust fzt's renderer must draw every one identically (ATT-68).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	frontend "github.com/romaine-life/fzt-frontend"
	"github.com/romaine-life/fzt/core"
	"gopkg.in/yaml.v3"
)

// suiteVersion is the fzt version every case's menu names, whatever built it.
const suiteVersion = "v0.0.0-suite"

// randomCases is how many random cases are recorded with the written ones.
const randomCases = 120

type suiteFile struct {
	// What the file is, for someone who opens it.
	About         string      `json:"about"`
	EngineVersion string      `json:"engineVersion"`
	Seed          uint64      `json:"seed,omitempty"`
	Cases         []suiteCase `json:"cases"`
}

type suiteCase struct {
	Name    string      `json:"name"`
	Menu    string      `json:"menu"`
	Options Options     `json:"options"`
	Steps   []suiteStep `json:"steps"`
	// Files, when set, is the case's menu instead: folders loaded as they are entered, as a
	// file picker's are, from these slash paths (a trailing slash marks a folder; a path's
	// first part is a top row). See folderFixture.
	Files []string `json:"files,omitempty"`
	// OS, when set, is the only system the case is played on: a file picker draws paths with
	// the system's separator.
	OS string `json:"os,omitempty"`
	// Want is the answer to opening the menu, then to each step: the first 16 hex
	// digits of the SHA-256 of the frame's JSON as encoding/json writes it, or "error" where
	// fzt refused.
	Want []string `json:"want"`
	// Screens is the screen drawn with each answer (screenHash), or "error" where fzt
	// refused to open the menu. Cases recorded before the renderer was shared have none.
	Screens []string `json:"screens,omitempty"`
}

type suiteStep struct {
	Key    *KeyEvent `json:"key,omitempty"`
	Resize *[2]int   `json:"resize,omitempty"`
	Prompt *Prompt   `json:"prompt,omitempty"`
	// Click is a click on that row of the drawn frame.
	Click *int `json:"click,omitempty"`
}

const refused = "error"

// screenHash is the screen the session draws now, its title's flash left out: the first 16
// hex digits of the SHA-256 of "<cursor x> <cursor y>\n" and the screen's ANSI text.
func screenHash(s *Session) string {
	s.sess.State().PulseUntil = 0
	f := s.sess.Render()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d %d\n%s", f.CursorX, f.CursorY, f.ANSI)))
	return hex.EncodeToString(sum[:8])
}

// play opens the case's menu and takes its steps, answering each as the Rust fzt must, and
// with dump prints each frame's JSON. It returns the frames' hashes and the screens'.
func play(c suiteCase, dump func(string)) ([]string, []string) {
	answer := func(f Frame) string {
		data, err := json.Marshal(f)
		if err != nil {
			panic(err)
		}
		if dump != nil {
			dump(string(data))
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:8])
	}
	var s *Session
	if len(c.Files) > 0 {
		f := folderFixture(c.Files)
		s = openItems(f.roots(), c.Options, f)
	} else {
		var err error
		if s, err = Open(c.Menu, c.Options); err != nil {
			return []string{refused}, []string{refused}
		}
	}
	wants := []string{answer(s.Frame())}
	screens := []string{screenHash(s)}
	for _, st := range c.Steps {
		switch {
		case st.Key != nil:
			f, err := s.Key(*st.Key)
			if err != nil {
				wants = append(wants, refused)
			} else {
				wants = append(wants, answer(f))
			}
		case st.Resize != nil:
			wants = append(wants, answer(s.Resize(st.Resize[0], st.Resize[1])))
		case st.Prompt != nil:
			wants = append(wants, answer(s.Prompt(*st.Prompt)))
		case st.Click != nil:
			wants = append(wants, answer(s.Click(*st.Click)))
		default:
			continue
		}
		screens = append(screens, screenHash(s))
	}
	return wants, screens
}

func readSuite(t *testing.T, path string) suiteFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f suiteFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return f
}

func writeSuite(t *testing.T, path string, f suiteFile) {
	t.Helper()
	data, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fztDir is the fzt module this package is built against.
func fztDir(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/romaine-life/fzt").Output()
	if err != nil {
		t.Fatalf("finding the fzt module: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func withSuiteVersion(t *testing.T) {
	t.Helper()
	was := frontend.EngineVersion
	frontend.EngineVersion = suiteVersion
	t.Cleanup(func() { frontend.EngineVersion = was })
}

func TestSharedCases(t *testing.T) {
	withSuiteVersion(t)
	if n := os.Getenv("FZT_SUITE_FUZZ"); n != "" {
		count, err := strconv.Atoi(n)
		if err != nil {
			t.Fatalf("FZT_SUITE_FUZZ: %v", err)
		}
		out := os.Getenv("FZT_SUITE_OUT")
		if out == "" {
			t.Fatal("FZT_SUITE_FUZZ needs FZT_SUITE_OUT, the file to write")
		}
		seed := rand.Uint64()
		writeSuite(t, out, recordRandom(seed, count))
		t.Logf("wrote %d random cases (seed %d) to %s", count, seed, out)
		return
	}
	if dir := os.Getenv("FZT_SUITE_RECORD"); dir != "" {
		if got := fztDir(t); !sameDir(got, dir) {
			t.Fatalf("go.mod builds against fzt at %s, not %s: replace it first", got, dir)
		}
		written := suiteFile{About: aboutWritten, EngineVersion: suiteVersion, Cases: writtenCases()}
		for i := range written.Cases {
			if c := written.Cases[i]; c.OS != "" && c.OS != runtime.GOOS {
				t.Fatalf("%q is recorded on %s only", c.Name, c.OS)
			}
			written.Cases[i].Want, written.Cases[i].Screens = play(written.Cases[i], nil)
		}
		writeSuite(t, filepath.Join(dir, "testdata", "host", "cases.json"), written)
		writeSuite(t, filepath.Join(dir, "testdata", "host", "random.json"), recordRandom(1, randomCases))
		return
	}
	dir := filepath.Join(fztDir(t), "testdata", "host")
	for _, name := range []string{"cases.json", "random.json"} {
		suite := readSuite(t, filepath.Join(dir, name))
		for _, c := range suite.Cases {
			if c.OS != "" && c.OS != runtime.GOOS {
				continue
			}
			var dump func(string)
			if c.Name == os.Getenv("FZT_SUITE_DUMP") {
				dump = func(frame string) { t.Log(frame) }
			}
			got, screens := play(c, dump)
			if len(got) != len(c.Want) {
				t.Errorf("%s: %q answered %d times, recorded %d", name, c.Name, len(got), len(c.Want))
				continue
			}
			for i := range got {
				if got[i] != c.Want[i] {
					t.Errorf("%s: %q, %s: answered %s, recorded %s", name, c.Name, stepName(c, i), got[i], c.Want[i])
					break
				}
			}
			if len(c.Screens) == 0 {
				continue
			}
			for i := range screens {
				if i >= len(c.Screens) || screens[i] != c.Screens[i] {
					t.Errorf("%s: %q, %s: drew screen %s, recorded %v", name, c.Name, stepName(c, i), screens[i], c.Screens)
					break
				}
			}
		}
	}
}

func sameDir(a, b string) bool {
	ca, _ := filepath.Abs(a)
	cb, _ := filepath.Abs(b)
	return strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

func stepName(c suiteCase, i int) string {
	if i == 0 {
		return "opening"
	}
	data, _ := json.Marshal(c.Steps[i-1])
	return fmt.Sprintf("step %d %s", i, data)
}

const aboutWritten = "Shared cases for the Go and Rust fzt (FZT2-10): menus, key presses, and the frame fzt answers each with. Written in fzt-terminal's host/suite_test.go and recorded from it; the Rust fzt replays them (rust/tests/host_cases.rs). Generated: record again rather than edit."

const aboutRandom = "Random shared cases for the Go and Rust fzt (FZT2-10), each answer as a hash of the frame. Generated by fzt-terminal's host/suite_test.go: record again rather than edit."

// -- Written cases --

func keys(text string) []suiteStep {
	var steps []suiteStep
	for _, r := range text {
		steps = append(steps, suiteStep{Key: &KeyEvent{Key: "char", Char: string(r)}})
	}
	return steps
}

func k(names ...string) []suiteStep {
	var steps []suiteStep
	for _, n := range names {
		shift := strings.HasPrefix(n, "shift+")
		steps = append(steps, suiteStep{Key: &KeyEvent{Key: strings.TrimPrefix(n, "shift+"), Shift: shift}})
	}
	return steps
}

func steps(parts ...[]suiteStep) []suiteStep {
	var out []suiteStep
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// folderFixture is a filesystem for the cases, as slash paths: each path's folders, and the
// path itself when it ends in a slash, are folders; the rest are files. Its top rows are
// the paths' first parts in the order they first appear, and it loads a folder's entries
// as DirProvider does: folders, then files with their full path as a second field, each
// in name order. The Rust fzt's cases build the same (rust/tests/host_cases.rs).
type folderFixture []string

// entries is every folder and file the fixture holds, by slash path, true for a folder.
func (f folderFixture) entries() map[string]bool {
	out := map[string]bool{}
	for _, p := range f {
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")
		for i := range parts {
			path := strings.Join(parts[:i+1], "/")
			out[path] = out[path] || i < len(parts)-1 || strings.HasSuffix(p, "/")
		}
	}
	return out
}

func (f folderFixture) roots() []core.Item {
	var items []core.Item
	var seen []string
	for _, p := range f {
		root, _, _ := strings.Cut(p, "/")
		if !slices.Contains(seen, root) {
			seen = append(seen, root)
			items = append(items, core.Item{Fields: []string{root}, HasChildren: true, ParentIdx: -1})
		}
	}
	return items
}

func (f folderFixture) LoadChildren(parentPath string) []core.Item {
	parent := strings.TrimSuffix(filepath.ToSlash(parentPath), "/")
	var dirs, files []core.Item
	for path, isDir := range f.entries() {
		i := strings.LastIndex(path, "/")
		if i < 0 || path[:i] != parent {
			continue
		}
		name := path[i+1:]
		item := core.Item{Fields: []string{name}, HasChildren: isDir, ParentIdx: -1}
		if isDir {
			dirs = append(dirs, item)
		} else {
			item.Fields = append(item.Fields, filepath.Join(parentPath, name))
			files = append(files, item)
		}
	}
	byName := func(a, b core.Item) int { return strings.Compare(a.Fields[0], b.Fields[0]) }
	slices.SortFunc(dirs, byName)
	slices.SortFunc(files, byName)
	return append(dirs, files...)
}

// pickerFiles is a filesystem as the file picker sees one.
var pickerFiles = []string{
	"C:/Users/nelson/Documents/notes.txt",
	"C:/Users/nelson/Documents/taxes 2025.pdf",
	"C:/Users/nelson/Documents/drafts/",
	"C:/Users/nelson/Downloads/setup.exe",
	"C:/Users/nelson/AppData/Local/",
	"C:/Program Files/at-home/",
	"D:/repos/fzt/core/tree.go",
	"D:/repos/fzt/README.md",
	"D:/repos/fzt-picker/",
	"D:/repos/my-homepage/index.html",
	"D:/music/",
}

// picker is the file picker's options (fzt-picker's NewConfig), the mode in the title.
func picker(foldersOnly bool, focusedDir string) Options {
	title := " File picker"
	if foldersOnly {
		title = "󰉋 Folder picker"
	}
	return Options{
		Title: title, Width: 70, Height: 14, Border: true, Header: []string{"Name"}, HidePalette: true,
		ScopedView: true, FoldersOnly: foldersOnly, FocusedDir: focusedDir, Frontend: "picker",
	}
}

func resize(w, h int) []suiteStep { return []suiteStep{{Resize: &[2]int{w, h}}} }

func prompt(p Prompt) []suiteStep { return []suiteStep{{Prompt: &p}} }

func click(rows ...int) []suiteStep {
	var out []suiteStep
	for _, r := range rows {
		out = append(out, suiteStep{Click: &r})
	}
	return out
}

const spotifyMenu = `
- name: "radio"
  description: "Radios"
  children:
    - name: "ambient electronic"
      description: "Radio from a random song in ambient electronic"
      action: "radio-random:ambient"
    - name: "from this song"
      description: "Radio from the song playing now"
      action: "radio-current"
- name: "search"
  description: "Search Spotify"
  action: "search"
- name: "playlists"
  description: "Your playlists"
  children:
    - name: "liked"
      action: "playlist:liked"
    - name: "focus"
      description: "Deep focus"
      action: "playlist:focus"
    - name: "more"
      children:
        - name: "rare"
          action: "playlist:rare"
- name: "docs"
  description: "A folder with a link"
  url: "https://example.com/docs"
  children:
    - name: "readme"
      url: "https://example.com/readme"
`

const mailMenu = `
- {name: "reply", description: "r: reply", action: "reply"}
- {name: "reply all", description: "R: reply to everyone", action: "reply-all"}
- {name: "forward", description: "f: forward", action: "forward"}
- name: "message"
  children:
    - {name: "reply", description: "reply from the message view", action: "message-reply"}
    - {name: "archive", action: "archive"}
- name: "whoami"
  children:
    - {name: "on", action: "whoami-on"}
    - {name: "off", action: "whoami-off"}
- name: "version"
  children:
    - {name: "on", action: "version-on"}
    - {name: "off", action: "version-off"}
- {name: "string lab", description: "program string-lab", action: "string-lab"}
`

const taggedMenu = `
- {name: "switch-client", tags: [session, client], action: "switch-client"}
- {name: "new-session", tags: [session, new], action: "new-session"}
- {name: "kill-session", tags: [session, kill], action: "kill-session"}
- {name: "split-window", tags: [window, pane, split], action: "split-window"}
- {name: "Rename window", tags: [window, rename], action: "rename-window"}
- name: "repos"
  tags: [repo]
  children:
    - {name: "fzt", tags: [repo, go], action: "repo:fzt"}
    - {name: "tuimail", tags: [repo, rust, mail], action: "repo:tuimail"}
`

const checklistMenu = `
- name: "senders"
  checklist: true
  children:
    - {name: "news@example.com", action: "news"}
    - {name: "deals@example.com", action: "deals", ticked: true}
    - {name: "alerts@example.com", action: "alerts"}
- {name: "unsubscribe", description: "from the ticked senders", action: "unsubscribe"}
- {name: "not now", action: "not-now"}
`

func longMenu() string {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "- {name: \"item %02d\", action: \"a%d\"}\n", i, i)
	}
	b.WriteString("- name: \"deep\"\n  children:\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&b, "    - {name: \"leaf %02d\", action: \"l%d\"}\n", i, i)
	}
	return b.String()
}

func spt() Options {
	return Options{
		Title: "spt", Width: 80, Height: 20, Frontend: "spt", Version: "v0.25.1-126",
		Commands: []Command{{Name: "reload menu", Description: "Read the menu file again", Action: "reload-menu"}},
	}
}

func mail() Options {
	return Options{
		Title: "tuimail", Width: 60, Height: 14, Frontend: "tuimail",
		Commands: []Command{{Name: "info", Description: "where this build came from", Action: "info"}},
	}
}

func plain(h int) Options { return Options{Title: "fzt", Width: 50, Height: h} }

// boxed is a menu drawn in a border with its title, as fzt-emoji and fzt-browser draw it.
func boxed(title string, w, h int, header ...string) Options {
	return Options{Title: title, Width: w, Height: h, Border: true, Header: header}
}

const emojiMenu = `
- name: "Smileys & Emotion"
  children:
    - name: "face smiling"
      children:
        - {name: "😀 grinning face", description: "face | grin | grinning face"}
        - {name: "😄 grinning face with smiling eyes", description: "eye | face | mouth | open | smile"}
        - {name: "🙂 slightly smiling face", description: "face | smile"}
    - name: "face affection"
      children:
        - {name: "😍 smiling face with heart-eyes", description: "eye | face | love | smile"}
- name: "People & Body"
  children:
    - name: "hand fingers open"
      children:
        - {name: "👋 waving hand", description: "hand | wave | waving"}
        - {name: "👍🏽 thumbs up: medium skin tone", description: "+1 | hand | thumb | up"}
    - name: "family"
      children:
        - {name: "👨‍👩‍👧 family: man, woman, girl", description: "family | man | woman | girl"}
- name: "Flags"
  children:
    - name: "country flag"
      children:
        - {name: "🇺🇸 flag: United States", description: "flag"}
        - {name: "🇯🇵 flag: Japan", description: "flag | 日本"}
`

const iconTitle = "\U000F024B Folder picker  pick a folder"

func writtenCases() []suiteCase {
	return []suiteCase{
		{Name: "open", Menu: spotifyMenu, Options: spt()},
		{Name: "open with no app name", Menu: spotifyMenu, Options: plain(20)},
		{Name: "search and pick", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("amb"), k("enter"))},
		{Name: "pick the first row at rest", Menu: mailMenu, Options: mail(), Steps: k("enter")},
		{Name: "folder by Enter, Space and Right", Menu: spotifyMenu, Options: spt(), Steps: steps(k("enter", "esc", "down", "down"), keys(" "), k("backspace", "right", "right", "down", "enter"))},
		{Name: "escape unwinds to cancel", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("pla"), k("enter"), keys("fo"), k("esc", "esc", "esc", "esc", "esc"))},
		{Name: "backspace through a search and out of folders", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("more"), k("enter", "backspace", "backspace", "backspace"), keys("ra"), k("backspace", "backspace", "backspace"))},
		{Name: "arrows make the search follow the cursor", Menu: mailMenu, Options: mail(), Steps: steps(keys("re"), k("down", "down", "up", "up", "up", "backspace"))},
		{Name: "normal mode and h j k l", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("`jjlkhq"), k("backspace"), keys("fo"), k("esc"), keys("jjkh"), k("esc"))},
		{Name: "tab completes then steps", Menu: mailMenu, Options: mail(), Steps: steps(keys("rep"), k("tab", "tab", "tab", "backtab", "backtab", "backtab"), keys("x"), k("backtab"))},
		{Name: "shift+enter picks a folder itself", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("radio"), k("shift+enter"))},
		{Name: "shift+enter with no cursor", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("zzz"), k("shift+enter", "enter"))},
		{Name: "ancestors tell same names apart", Menu: mailMenu, Options: mail(), Steps: steps(keys("whoami on"), k("enter"))},
		{Name: "a hyphen matches a space", Menu: mailMenu, Options: mail(), Steps: steps(keys("string-lab"), k("enter"))},
		{Name: "description matches rank below names", Menu: mailMenu, Options: mail(), Steps: steps(keys("everyone"), k("enter"))},
		{Name: "a folder with a link", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("docs"), k("enter", "up", "enter"), keys("docs"), k("enter"))},
		{Name: "host command from the palette", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("reload menu"), k("enter"))},
		{Name: "palette folders", Menu: mailMenu, Options: mail(), Steps: steps(keys(":"), k("enter", "down", "down", "down", "enter", "down", "enter", "esc", "esc", "esc"))},
		{Name: "palette version row", Menu: mailMenu, Options: mail(), Steps: steps(keys("version"), k("down", "down", "down", "down", "enter"))},
		{Name: "tag mode from the palette", Menu: taggedMenu, Options: mail(), Steps: steps(keys(":tags"), k("enter"), keys("ses"), k("tab"), keys("n"), k("tab", "enter"))},
		{Name: "tag search narrows and resolves", Menu: taggedMenu, Options: mail(), Steps: steps(keys(":tags"), k("enter"), keys("win re"), k("backspace", "backspace", "backspace"), keys("zz"), k("esc", "esc"), keys("repo rust"), k("enter"))},
		{Name: "tag mode off again", Menu: taggedMenu, Options: mail(), Steps: steps(keys(":tags"), k("enter"), keys(":tags"), k("enter"), keys("ses"))},
		{Name: "checklist ticks and picks", Menu: checklistMenu, Options: plain(12), Steps: steps(k("enter", "enter", "enter", "enter"), keys("unsub"), k("enter"))},
		{Name: "checklist while searching", Menu: checklistMenu, Options: plain(12), Steps: steps(keys("example"), k("enter", "enter", "enter", "esc", "esc"), keys("not now"), k("enter"))},
		{Name: "prompt takes free text", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("search"), k("enter"), prompt(Prompt{Mode: "search", Action: "spotify-search", Icon: "♪", Placeholder: "search Spotify…"}), keys("boards of canada"), k("left", "left", "delete", "backspace", "home", "right", "end"), keys("/x"), k("enter"))},
		{Name: "prompt with nothing typed", Menu: spotifyMenu, Options: spt(), Steps: steps(prompt(Prompt{Mode: "search", Action: "go"}), keys("  "), k("enter"), prompt(Prompt{Mode: "x"}), k("esc"))},
		{Name: "the / pop-up at rest", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("/"), k("down", "down", "up"), keys("/"))},
		{Name: "the / pop-up runs a row", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("amb/"), keys("run"), k("enter"))},
		{Name: "the / pop-up in a folder", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("pla"), k("enter"), keys("/leave"), k("enter"), keys("`/"), k("esc", "esc"))},
		{Name: "the / pop-up goes to the top", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("more"), k("enter"), keys("/go to top"), k("enter"))},
		{Name: "the / pop-up in a short frame", Menu: spotifyMenu, Options: Options{Title: "s", Width: 40, Height: 7}, Steps: steps(k("down", "down"), keys("/"), k("down", "down", "down", "down", "down", "down", "down", "down"), resize(40, 30), k("up"))},
		{Name: "shift+backspace", Menu: spotifyMenu, Options: spt(), Steps: steps(keys("more"), k("enter", "shift+backspace", "shift+enter"))},
		{Name: "a long list scrolls", Menu: longMenu(), Options: plain(8), Steps: steps(k("up", "up", "down", "down"), keys("leaf 0"), k("enter", "esc"), keys("deep"), k("enter", "up", "up", "pgdn", "home", "end"))},
		{Name: "resizing", Menu: longMenu(), Options: plain(30), Steps: steps(k("up"), resize(50, 6), resize(50, 0), k("down"), resize(10, 3), k("up"))},
		{Name: "an empty menu", Menu: "", Options: plain(10), Steps: steps(k("enter", "down"), keys("x"), k("enter", "esc", "esc"))},
		{Name: "an empty folder", Menu: "- {name: empty, children: []}\n- {name: full, children: [{name: one, action: one}]}\n", Options: plain(10), Steps: steps(k("enter", "esc", "down", "enter", "enter"))},
		{Name: "hidden rows are still searched", Menu: "- {name: shown, action: s}\n- {name: secret, hidden: true, action: h}\n- name: vault\n  hidden: true\n  children:\n    - {name: inner, action: i}\n", Options: plain(10), Steps: steps(keys("secr"), k("enter"), keys("inner"), k("esc", "esc", "esc"), keys("inn"), k("enter"))},
		{Name: "a stale palette in the menu is dropped", Menu: "- {name: keep, action: k}\n- name: \":\"\n  hidden: true\n  children:\n    - {name: old, action: old}\n- {name: after, action: a}\n", Options: mail(), Steps: steps(keys("old"), k("esc", "esc", "down", "enter"))},
		{Name: "a menu that isn't a list", Menu: "name: x\n", Options: plain(10)},
		{Name: "a menu fzt can't read", Menu: "- name: [x\n", Options: plain(10)},
		{Name: "keys fzt doesn't know", Menu: mailMenu, Options: mail(), Steps: []suiteStep{{Key: &KeyEvent{Key: "f13"}}, {Key: &KeyEvent{Key: "char", Char: "ab"}}, {Key: &KeyEvent{Key: "char"}}, {Key: &KeyEvent{Key: "char", Char: "r"}}}},
		{Name: "values spelled as yaml reads them", Menu: "- {name: 0x1F, description: True, children: [{name: 0x1F, description: True}, {name: 1e6}, {name: 010}, {name: ~}, {name: '7'}]}\n- {name: yes, hidden: no}\n", Options: plain(12), Steps: steps(k("enter"))},
		{Name: "unicode names", Menu: "- {name: Ünïcode, action: u}\n- {name: ſtar, action: s}\n- {name: İstanbul, action: i}\n- {name: Straße, action: st}\n- {name: \"emoji 🎵 song\", action: e}\n", Options: plain(12), Steps: steps(keys("ünï"), k("esc", "esc"), keys("star"), k("esc", "esc"), keys("ist"), k("tab", "esc", "esc"), keys("STRASSE"), k("esc", "esc"), keys("🎵"), k("enter"))},
		{Name: "control characters in a query", Menu: mailMenu, Options: mail(), Steps: steps(keys("r\t<&> "), k("enter"))},
		{Name: "space starts a search at the top", Menu: mailMenu, Options: mail(), Steps: steps(k("down", "down", "down"), keys(" "), k("backspace"), keys(" re"))},

		// Drawn: the border, title, headers and the rest of the screen, as the apps on the
		// Rust fzt's renderer draw them (ATT-68).
		{Name: "drawn: the emoji picker", Menu: emojiMenu, Options: Options{Title: "Emoji", Width: 70, Height: 18, Border: true, Header: []string{"Emoji", "Keywords"}, HidePalette: true}, Steps: steps(keys("smil"), k("down", "down", "tab"), resize(30, 10), k("esc", "esc", "enter", "enter"), keys("thumbs"), k("enter"))},
		{Name: "drawn: wide clusters at the right edge", Menu: emojiMenu, Options: Options{Title: "Emoji", Width: 24, Height: 14, Border: true, HidePalette: true}, Steps: steps(keys("flag"), k("down", "down"), resize(23, 14), resize(22, 14), keys(" japan"), resize(9, 5))},
		{Name: "drawn: the browser's frame", Menu: spotifyMenu, Options: Options{Title: "fzh", Width: 80, Height: 20, Border: true, Header: []string{"Name", "Description"}, Label: "nelson", Frontend: "homepage", Version: "v1.2.3"}, Steps: steps(keys("ver"), k("down", "down"), keys(":"), k("enter", "down", "enter", "esc", "esc", "esc"), keys("whoami"), k("enter"))},
		{Name: "drawn: titles left, center and right", Menu: mailMenu, Options: Options{Title: iconTitle, TitlePos: "center", Width: 50, Height: 12, Border: true, HidePalette: true}, Steps: steps(k("down", "shift+backspace", "shift+backspace"), resize(20, 12), resize(11, 12), resize(7, 12))},
		{Name: "drawn: a title on the right with a label", Menu: mailMenu, Options: Options{Title: "tuimail", TitlePos: "right", Label: "work account with a long name", Width: 46, Height: 12, Border: true, HidePalette: true}, Steps: steps(keys("fo"), k("esc"), resize(30, 12), resize(12, 12))},
		{Name: "drawn: clicks", Menu: spotifyMenu, Options: boxed("spt", 70, 20, "Name", "Description"), Steps: steps(click(6, 6, 7, 0, 3, 4, 40, 9), keys("/"), click(10, 2, 40), keys("/"), click(1))},
		{Name: "drawn: clicks without a border", Menu: spotifyMenu, Options: spt(), Steps: steps(click(3, 3, 5, 4, 2, 100), keys("pla"), click(3), keys("/"), click(30, 3))},
		{Name: "drawn: clicks in a checklist", Menu: checklistMenu, Options: boxed("fzt", 50, 14), Steps: steps(click(4, 5, 6, 7), k("enter"), click(8))},
		{Name: "drawn: only as tall as the rows", Menu: spotifyMenu, Options: Options{Title: "fit", Width: 60, Height: 30, Border: true, FitHeight: true, Frontend: "spt"}, Steps: steps(k("down"), keys("/"), k("esc", "enter", "down"), keys("/"), k("esc"), resize(60, 6), keys("ra"))},
		{Name: "drawn: no search box", Menu: spotifyMenu, Options: Options{Title: "nudge", Width: 60, Height: 12, HidePromptBar: true}, Steps: steps(keys("pla"), k("enter"), keys("/"), click(2), k("esc", "down"), click(1, 2))},
		{Name: "drawn: a long list scrolls in a border", Menu: longMenu(), Options: boxed("long", 40, 12, "Item", "What"), Steps: steps(k("up", "up", "pgdn", "down"), keys("deep"), k("enter", "end", "home"), keys("leaf 1"), k("esc", "esc", "esc"), resize(40, 5), k("up"))},
		{Name: "drawn: names cut outside the folder you entered", Menu: "- name: \"a folder with a rather long name\"\n  description: \"its description\"\n  children:\n    - {name: \"x\", description: \"short\", action: x}\n    - {name: \"a leaf whose name runs far past the column\", description: \"pushed right\", action: y}\n- {name: top, description: \"a top row\", action: t}\n", Options: boxed("cut", 60, 14, "Name", "Description"), Steps: steps(k("enter"), resize(40, 14), k("down"), keys("leaf"), k("esc", "esc", "esc"))},
		{Name: "drawn: tags in a border", Menu: taggedMenu, Options: Options{Title: "tags", Width: 60, Height: 16, Border: true, Header: []string{"Name", "Description"}, Frontend: "tuimail"}, Steps: steps(keys(":tags"), k("enter"), keys("ses"), k("tab"), keys("zz"), k("backspace", "backspace", "backspace"), keys("n"), k("down"))},
		{Name: "drawn: a checklist's count", Menu: checklistMenu, Options: boxed("fzt", 50, 12), Steps: steps(k("enter", "enter", "enter"), keys("unsub"), resize(24, 12))},
		{Name: "drawn: a prompt with selected text", Menu: spotifyMenu, Options: boxed("spt", 40, 12), Steps: steps(prompt(Prompt{Mode: "rename", Action: "go", Icon: "♪", Placeholder: "new name…"}), keys("a very long name that runs past the box 🎵 end"), k("left", "left", "home", "end"), resize(20, 12))},
		{Name: "drawn: the / pop-up in a border", Menu: spotifyMenu, Options: Options{Title: "spt", Width: 70, Height: 24, Border: true, Header: []string{"Name", "Description"}, Frontend: "spt"}, Steps: steps(k("down", "down"), keys("/"), keys("open"), k("backspace", "backspace", "backspace", "backspace", "down", "down"), resize(30, 24), resize(70, 9), keys("/"), keys("`/"))},
		{Name: "drawn: a tiny frame", Menu: spotifyMenu, Options: Options{Title: "t", Width: 4, Height: 3, Border: true}, Steps: steps(k("down"), resize(1, 1), resize(0, 0), resize(2, 9), keys("/"), resize(3, 2))},
		{Name: "drawn: unicode in every column", Menu: "- {name: \"İstanbul\", description: \"日本語の説明 with ⸺ dashes\", action: i}\n- {name: \"e\u0301clair\", description: \"combining\", action: e}\n- {name: \"한국어\", description: \"🇰🇷 flag\", action: k}\n- {name: \"©\uFE0F and ©\", description: \"⌚\uFE0E watch\", action: c}\n", Options: boxed("ünï", 44, 12, "Name", "Description"), Steps: steps(keys("ist"), k("esc", "esc"), keys("han"), k("down", "down"), resize(21, 12))},
		{Name: "drawn: titles the keys set", Menu: spotifyMenu, Options: Options{Title: "spt", Width: 60, Height: 16, Border: true, HidePalette: true}, Steps: steps(keys("ra"), k("esc"), keys("/search"), k("enter"), keys("j"), k("backspace"), keys("/go to top"), k("enter", "shift+backspace", "down"), keys("`hl"))},
		{Name: "drawn: the / pop-up's search row titles its glyph", Menu: "- {name: session, tags: [br, session]}", Options: Options{Title: "fzt", Width: 54, Height: 5, Border: true, TitlePos: "center", HidePalette: true}, Steps: steps(k("end"), click(7), keys("cts"), k("left"), keys("r"), k("home", "end"), keys("e"), k("shift+down", "esc"), keys("u/r`j"), k("enter", "enter"), keys("a/j"))},
		{Name: "picker: a file picker opens at its start folder", Files: pickerFiles, OS: "windows", Options: picker(false, "C:/Users/nelson/Documents"), Steps: steps(k("down", "down", "enter", "left", "left"), keys("dow"), k("enter", "down", "enter", "left"), keys(" "), k("right", "backspace", "backspace", "esc", "esc"))},
		{Name: "picker: a folder picker picks with Enter", Files: pickerFiles, OS: "windows", Options: picker(true, "D:/repos"), Steps: steps(k("enter"), keys("pick"), k("enter", "tab", "enter", "left", "down", "right", "esc"), keys("my"), k("shift+enter"))},
		{Name: "picker: a start folder that isn't there", Files: pickerFiles, OS: "windows", Options: picker(true, "D:/repos/gone/deeper"), Steps: steps(k("down", "up"), keys("f"), click(4, 3))},
		{Name: "picker: from the drive roots", Files: pickerFiles, OS: "windows", Options: picker(false, ""), Steps: steps(k("right", "down", "right"), keys("nel"), k("tab", "enter", "down", "down", "down", "enter", "left", "left", "left", "left"), keys("d"), k("enter"), click(3), resize(30, 8), k("down"))},
		{Name: "picker: lazy folders in the tree view", Files: pickerFiles, OS: "windows", Options: Options{Title: "fzt", Width: 60, Height: 16, Border: true, HidePalette: true, FocusedDir: "D:/repos/fzt"}, Steps: steps(k("down", "enter", "down", "right"), keys("tree"), k("enter", "esc", "esc", "esc", "up", "up", "enter"), keys("set"), k("enter"))},
	}
}

// -- Random cases --

var names = []string{
	"😀 grinning face", "日本", "👍🏽 thumbs up", "a name long enough to run past the description column",
	"reply", "Reply all", "forward", "string lab", "string-lab", "radio", "ambient electronic",
	"search", "git", "prune", "git prune", "on", "off", "whoami", "version", "Ünïcode", "ſtar",
	"KELVIN", "tags", "tmux", "session", "a", "ab", "abc", ":", "x-y z", "logs", "dark mode",
	"İstanbul", "Straße", "new-session", "kill-session", "split window", "repo", "rel", "br",
	"branch", "<tag> & co",
}

var words = []string{"mail", "music", "repo", "rel", "br", "branch", "session", "s", "window", "pane", "go", "rust"}

type genEntry struct {
	Name        string      `yaml:"name"`
	Description string      `yaml:"description,omitempty"`
	URL         string      `yaml:"url,omitempty"`
	Action      string      `yaml:"action,omitempty"`
	Hidden      bool        `yaml:"hidden,omitempty"`
	Tags        []string    `yaml:"tags,omitempty"`
	Checklist   bool        `yaml:"checklist,omitempty"`
	Ticked      bool        `yaml:"ticked,omitempty"`
	Children    *[]genEntry `yaml:"children,omitempty"`
}

func pick[T any](r *rand.Rand, list []T) T { return list[r.IntN(len(list))] }

func genEntries(r *rand.Rand, depth int, checklist bool) []genEntry {
	n := 1 + r.IntN(6)
	if depth == 0 {
		n = 1 + r.IntN(9)
	}
	var out []genEntry
	for i := 0; i < n; i++ {
		e := genEntry{Name: pick(r, names)}
		if r.IntN(2) == 0 {
			e.Description = pick(r, names) + " " + pick(r, words)
		}
		if r.IntN(3) == 0 {
			for j := 0; j < 1+r.IntN(3); j++ {
				e.Tags = append(e.Tags, pick(r, words))
			}
		}
		if checklist {
			e.Ticked = r.IntN(3) == 0
			e.Action = fmt.Sprintf("tick-%d", i)
		} else if depth < 3 && r.IntN(4) == 0 {
			children := []genEntry{}
			e.Checklist = r.IntN(6) == 0
			if r.IntN(8) != 0 {
				children = genEntries(r, depth+1, e.Checklist)
			}
			e.Children = &children
			if r.IntN(6) == 0 {
				e.URL = "https://example.com/" + strconv.Itoa(i)
			}
		} else if r.IntN(8) == 0 {
			e.URL = "https://example.com/" + strconv.Itoa(i)
		} else if r.IntN(6) != 0 {
			e.Action = fmt.Sprintf("act-%d-%d", depth, i)
		}
		e.Hidden = r.IntN(14) == 0
		out = append(out, e)
	}
	return out
}

const typed = "abcdefghijklmnopqrstuvwxyz eilnorst-:/`hjklAŞſKé"

var named = []string{"enter", "enter", "esc", "up", "down", "left", "right", "tab", "backtab", "backspace", "backspace", "delete", "home", "end", "pgup"}

func genSteps(r *rand.Rand) []suiteStep {
	var out []suiteStep
	for n := 3 + r.IntN(38); len(out) < n; {
		switch x := r.IntN(100); {
		case x < 55:
			c := []rune(typed)[r.IntN(len([]rune(typed)))]
			out = append(out, suiteStep{Key: &KeyEvent{Key: "char", Char: string(c)}})
		case x < 62:
			out = append(out, keys(pick(r, names))...)
		case x < 92:
			out = append(out, suiteStep{Key: &KeyEvent{Key: pick(r, named), Shift: r.IntN(8) == 0}})
		case x < 94:
			out = append(out, keys(":tags")...)
			out = append(out, k("enter")...)
		case x < 96:
			out = append(out, resize(10+r.IntN(110), r.IntN(30))...)
		case x < 97:
			out = append(out, click(r.IntN(32)-1)...)
		case x < 98:
			out = append(out, prompt(Prompt{Mode: pick(r, []string{"search", "rename"}), Action: pick(r, []string{"go", ""}), Icon: pick(r, []string{"", "♪"}), Placeholder: pick(r, []string{"", "type…"})})...)
		default:
			out = append(out, suiteStep{Key: &KeyEvent{Key: pick(r, []string{"f13", "char"}), Char: pick(r, []string{"", "xy"})}})
		}
	}
	return out
}

func randomCase(r *rand.Rand, i int) suiteCase {
	menu, err := yaml.Marshal(genEntries(r, 0, false))
	if err != nil {
		panic(err)
	}
	opts := Options{Title: pick(r, []string{"fzt", "spt", "", "\U000F024B Folder picker", "👨‍👩‍👧 family title that runs long"}), Width: 10 + r.IntN(110), Height: r.IntN(30)}
	// How it's drawn. The border shows the title, which the palette's validate row sets
	// from this machine's sign-in, so a bordered menu has no palette.
	if r.IntN(2) == 0 {
		opts.Border, opts.HidePalette = true, true
		opts.TitlePos = pick(r, []string{"", "center", "right"})
		opts.Label = pick(r, []string{"", "", "nelson", "a label longer than most frames"})
	}
	if r.IntN(3) == 0 {
		opts.Header = pick(r, [][]string{{"Name", "Description"}, {"Emoji", "Keywords"}, {"Name"}})
	}
	opts.HidePromptBar = r.IntN(10) == 0
	opts.FitHeight = r.IntN(6) == 0
	if r.IntN(3) != 0 {
		opts.Frontend = pick(r, []string{"tuimail", "spt", "coach"})
		opts.Version = pick(r, []string{"", "v1.2.3", "UNSET"})
		for j := r.IntN(3); j > 0; j-- {
			opts.Commands = append(opts.Commands, Command{Name: pick(r, names), Description: pick(r, words), Action: pick(r, []string{"", "reload", "info", "update", "unload"})})
		}
	}
	return suiteCase{Name: fmt.Sprintf("random %d", i), Menu: string(menu), Options: opts, Steps: genSteps(r)}
}

func recordRandom(seed uint64, count int) suiteFile {
	r := rand.New(rand.NewPCG(seed, 0))
	f := suiteFile{About: aboutRandom, EngineVersion: suiteVersion, Seed: seed}
	for i := 0; i < count; i++ {
		c := randomCase(r, i)
		c.Want, c.Screens = play(c, nil)
		f.Cases = append(f.Cases, c)
	}
	return f
}
