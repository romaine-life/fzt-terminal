package fzt

import (
	"context"
	"testing"

	at "forgejo.romaine.life/romaine-life/at-protocol/gen/go"
	"google.golang.org/protobuf/proto"
)

// fakeWorld answers a caller query with pane 7, 40 rows high, and records
// what it is sent; no test reaches a real world.
type fakeWorld struct{ sent []proto.Message }

func (f *fakeWorld) Query(_ context.Context, r *at.Query) (*at.Record, error) {
	f.sent = append(f.sent, r)
	rec := &at.Record{}
	for _, fr := range r.GetFields() {
		v := &at.Value{}
		switch fr.GetKnown() {
		case at.Field_FIELD_PANE_ID:
			v.Value = &at.Value_Pane{Pane: &at.PaneId{Id: 7}}
		case at.Field_FIELD_PANE_HEIGHT:
			v.Value = &at.Value_Number{Number: 40}
		}
		rec.Values = append(rec.Values, &at.FieldValue{Field: fr, Value: v})
	}
	return rec, nil
}

func (f *fakeWorld) SplitWindow(_ context.Context, r *at.SplitWindow) (*at.NewPaneAnswer, error) {
	f.sent = append(f.sent, r)
	return &at.NewPaneAnswer{Pane: &at.PaneId{Id: 8}}, nil
}

func (f *fakeWorld) SetOption(_ context.Context, r *at.SetOption) error {
	f.sent = append(f.sent, r)
	return nil
}

func (f *fakeWorld) Close() error { return nil }

func TestCallerPaneAsksForTheCaller(t *testing.T) {
	f := &fakeWorld{}
	pane, height, err := callerPane(f)
	if err != nil || pane != 7 || height != 40 {
		t.Fatalf("pane %d height %d err %v", pane, height, err)
	}
	if q := f.sent[0].(*at.Query); q.GetTarget().GetCaller() == nil {
		t.Fatalf("asked about %v, not the caller", q.GetTarget())
	}
}

// The split goes under the caller's pane, as tall as the list needs, running
// fzt as an argv in the caller's folder.
func TestSplitRequest(t *testing.T) {
	program := []string{`C:\Program Files\ordos\ordos.exe`, "fzt", "--tiered", "--pane-io", `C:\tmp\fzt-pane-1`}
	got := splitRequest(7, paneHeight(40, 3), `D:\repos\x`, program)
	want := &at.SplitWindow{
		Target:    paneTarget(7),
		Direction: at.SplitDirection_SPLIT_BELOW,
		Size:      &at.Size{Size: &at.Size_Cells{Cells: 10}},
		Program:   &at.Program{Argv: program, WorkingDirectory: `D:\repos\x`},
	}
	if !proto.Equal(got, want) {
		t.Fatalf("split = %v, want %v", got, want)
	}
}

func TestPaneHeight(t *testing.T) {
	for _, c := range []struct{ total, rows, want int }{
		{40, 3, 10},   // the list and its frame
		{40, 100, 20}, // at most half the pane
		{10, 100, 8},  // at least 8
		{0, 30, 37},   // the pane's height unknown
	} {
		if got := paneHeight(c.total, c.rows); got != c.want {
			t.Errorf("paneHeight(%d, %d) = %d, want %d", c.total, c.rows, got, c.want)
		}
	}
}
