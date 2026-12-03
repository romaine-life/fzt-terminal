package fzt

// fzt --pane asks the world (ordos) for its split in the world's own language:
// typed requests to the sessions role, answered with typed values (ATT-55). It
// never runs tmux and reads no TMUX variable: the sessions role finds the pane
// a request comes from by the caller's process (Target.caller).

import (
	"context"
	"errors"
	"time"

	at "forgejo.romaine.life/romaine-life/at-protocol/gen/go"
)

// worldName is the world fzt's requests go to: Nelson's.
const worldName = "at"

// askTimeout bounds a request that answers at once.
const askTimeout = 10 * time.Second

// world is what --pane asks of the sessions role; tests stand in for it.
type world interface {
	Query(context.Context, *at.Query) (*at.Record, error)
	SplitWindow(context.Context, *at.SplitWindow) (*at.NewPaneAnswer, error)
	SetOption(context.Context, *at.SetOption) error
	Close() error
}

// connect connects to the world.
var connect = func() (world, error) { return at.Connect(worldName) }

func paneTarget(id uint32) *at.Target {
	return &at.Target{Target: &at.Target_Pane{Pane: &at.PaneId{Id: id}}}
}

// recordValue is f's value in r, nil when r doesn't have it.
func recordValue(r *at.Record, f *at.FieldRef) *at.Value {
	for _, fv := range r.GetValues() {
		g := fv.GetField()
		if g.GetKnown() == f.GetKnown() && g.GetUserOption() == f.GetUserOption() {
			return fv.GetValue()
		}
	}
	return nil
}

// callerPane is the pane this fzt runs in and its height in rows.
func callerPane(w world) (pane uint32, height int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	id := &at.FieldRef{Field: &at.FieldRef_Known{Known: at.Field_FIELD_PANE_ID}}
	h := &at.FieldRef{Field: &at.FieldRef_Known{Known: at.Field_FIELD_PANE_HEIGHT}}
	caller := &at.Target{Target: &at.Target_Caller{Caller: &at.Caller{}}}
	r, err := w.Query(ctx, &at.Query{Target: caller, Fields: []*at.FieldRef{id, h}})
	if err != nil {
		return 0, 0, err
	}
	p := recordValue(r, id).GetPane()
	if p == nil {
		return 0, 0, errors.New("the world gave no pane")
	}
	return p.GetId(), int(recordValue(r, h).GetNumber()), nil
}
