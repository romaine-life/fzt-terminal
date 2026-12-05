package tui

import (
	"fmt"
	"strings"
	"testing"

	"forgejo.romaine.life/ordos/fzt/core"
	"forgejo.romaine.life/ordos/fzt/render"
)

const barW, barH = 40, 20

// longItems is a flat list of n entries whose descriptions run past the
// right edge of a barW-wide frame.
func longItems(n int) []core.Item {
	var lines []string
	for i := 0; i < n; i++ {
		lines = append(lines, fmt.Sprintf("0\tcmd-%02d\t%s", i, strings.Repeat("description ", 6)))
	}
	items := core.ParseLines(lines, "\t", true, false)
	for i := range items {
		items[i].ParentIdx = -1
	}
	return items
}

// barColumn draws n entries scrolled to offset and returns the frame's right
// column beside the tree rows: below the search box, above the bottom border
// when there is one.
func barColumn(t *testing.T, n int, border bool, offset int) []rune {
	t.Helper()
	cfg := Config{Layout: "reverse", Tiered: true, TreeMode: true, HidePalette: true, Border: border}
	sess := NewTreeSession(longItems(n), cfg, barW, barH)
	s := sess.State()
	ctx := s.TopCtx()
	ctx.TreeOffset, ctx.TreeCursor = offset, offset // the selection on the top row shown
	mem := render.NewMemScreen(barW, barH)
	drawUnified(mem, s, cfg, barW, 0, barH)
	first, last := 3, barH // the search box's three rows
	if border {
		first, last = 4, barH-1
	}
	var col []rune
	for y := first; y < last; y++ {
		col = append(col, mem.Grid[y][barW-1])
	}
	return col
}

// thumbRows is where the thumb is in a bar column: its first row and how many.
func thumbRows(col []rune) (start, n int) {
	start = -1
	for i, r := range col {
		if r == '█' {
			if start < 0 {
				start = i
			}
			n++
		}
	}
	return start, n
}

// A long list shows a thumb as tall as its share on screen, at the top for
// the first rows, at the bottom for the last, and between them in the
// middle; the border is its track, and without a border the rows leave the
// column to it. A list that fits shows none (FT-16).
func TestScrollbarShowsWhereTheListIs(t *testing.T) {
	for _, border := range []bool{true, false} {
		t.Run(fmt.Sprintf("border=%v", border), func(t *testing.T) {
			top := barColumn(t, 60, border, 0)
			space := len(top)
			wantN := (space*space + 30) / 60
			if start, n := thumbRows(top); start != 0 || n != wantN {
				t.Errorf("at the top the thumb is rows %d+%d, want 0+%d: %q", start, n, wantN, string(top))
			}
			end := barColumn(t, 60, border, 60-space)
			if start, n := thumbRows(end); start+n != space || n != wantN {
				t.Errorf("at the end the thumb is rows %d+%d, want it to end at row %d: %q", start, n, space, string(end))
			}
			mid := barColumn(t, 60, border, (60-space)/2)
			if start, n := thumbRows(mid); start <= 0 || start+n >= space {
				t.Errorf("in the middle the thumb is rows %d+%d, want it off both ends: %q", start, n, string(mid))
			}
			track := ' '
			if border {
				track = '│'
			}
			for i, r := range top {
				if r != '█' && r != track {
					t.Errorf("row %d of the bar is %q, want the thumb or %q", i, r, track)
				}
			}
			if start, _ := thumbRows(barColumn(t, 5, border, 0)); start >= 0 {
				t.Errorf("a list that fits shows a thumb")
			}
		})
	}
}

// A borderless list that fits keeps its last column for its rows.
func TestBorderlessListThatFitsKeepsItsLastColumn(t *testing.T) {
	col := barColumn(t, 5, false, 0)
	for i, r := range col[:5] {
		if r == ' ' || r == '█' {
			t.Errorf("row %d's last column is %q, want its description", i, r)
		}
	}
}

// One row past what fits still moves the thumb from top to bottom: it never
// fills the whole column.
func TestScrollbarThumbMovesForOneExtraRow(t *testing.T) {
	space := len(barColumn(t, 60, true, 0))
	if s, n := thumbRows(barColumn(t, space+1, true, 0)); s != 0 || n != space-1 {
		t.Errorf("at the top the thumb is rows %d+%d, want 0+%d", s, n, space-1)
	}
	if s, n := thumbRows(barColumn(t, space+1, true, 1)); s != 1 || n != space-1 {
		t.Errorf("at the end the thumb is rows %d+%d, want 1+%d", s, n, space-1)
	}
}
