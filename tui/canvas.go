package tui

import (
	"slices"

	"forgejo.romaine.life/ordos/fzt/render"
	"github.com/gdamore/tcell/v2"
)

// tcellCanvas wraps a real tcell.Screen to satisfy render.Canvas. It keeps
// what each frame drew, so the menu writes to its terminal only a frame that
// differs from the last one shown (changed): tcell writes cursor and
// synchronised-output sequences on every Show, even with no cell changed, and
// a served menu's every write is a frame the sessions role redraws (ATT-55).
type tcellCanvas struct {
	screen tcell.Screen

	cur, last frameDrawn
	shown     bool // last has been shown
}

// frameDrawn is what one frame drew: the screen's size, every cell set in
// order, and the cursor.
type frameDrawn struct {
	w, h   int
	cells  []cellDrawn
	cursor cursorDrawn
}

type cellDrawn struct {
	x, y      int
	primary   rune
	combining string
	style     tcell.Style
}

type cursorDrawn struct {
	shown bool
	x, y  int
}

// begin starts a frame of the given size.
func (c *tcellCanvas) begin(w, h int) {
	c.cur.w, c.cur.h = w, h
	c.cur.cells = c.cur.cells[:0]
	c.cur.cursor = cursorDrawn{}
}

// changed reports whether the frame just drawn differs from the last one
// shown, and makes it the last one.
func (c *tcellCanvas) changed() bool {
	same := c.shown && c.cur.w == c.last.w && c.cur.h == c.last.h &&
		c.cur.cursor == c.last.cursor && slices.Equal(c.cur.cells, c.last.cells)
	c.cur, c.last = c.last, c.cur
	c.shown = true
	return !same
}

func (c *tcellCanvas) SetContent(x, y int, primary rune, combining []rune, style tcell.Style) {
	c.cur.cells = append(c.cur.cells, cellDrawn{x: x, y: y, primary: primary, combining: string(combining), style: style})
	c.screen.SetContent(x, y, primary, combining, style)
}

func (c *tcellCanvas) Size() (int, int) {
	return c.screen.Size()
}

func (c *tcellCanvas) ShowCursor(x, y int) {
	c.cur.cursor = cursorDrawn{shown: true, x: x, y: y}
	c.screen.ShowCursor(x, y)
}

func (c *tcellCanvas) HideCursor() {
	c.cur.cursor = cursorDrawn{}
	c.screen.HideCursor()
}

// Ensure tcellCanvas satisfies render.Canvas at compile time.
var _ render.Canvas = (*tcellCanvas)(nil)
