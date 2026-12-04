package fzt

// fzt --pane asks the world (ordos) for its split in the world's own language:
// typed requests to the sessions role, answered with typed values (ATT-55). It
// runs no command program and reads no TMUX variable: the sessions role finds the pane
// a request comes from by the caller's process (Target.caller).

import (
	"context"
	"errors"
	"time"

	at "forgejo.romaine.life/romaine-life/at-protocol/gen/go"
)

// askTimeout bounds a request that answers at once.
const askTimeout = 10 * time.Second

// connect connects to the world this fzt runs in, which the world finds from
// the process; tests replace it.
var connect = func() (*at.World, error) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	mine, err := at.ConnectCaller(ctx)
	if err != nil {
		return nil, err
	}
	return mine.World, nil
}

// callerPane is the pane this fzt runs in and its height in rows.
func callerPane(w *at.World) (pane uint32, height int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	r, err := w.Query(ctx, &at.Query{Target: at.CallerTarget(), Fields: at.Fields(at.Field_FIELD_PANE_ID, at.Field_FIELD_PANE_HEIGHT)})
	if err != nil {
		return 0, 0, err
	}
	p := r.Get(at.Field_FIELD_PANE_ID).GetPane()
	if p == nil {
		return 0, 0, errors.New("the world gave no pane")
	}
	return p.GetId(), int(r.Get(at.Field_FIELD_PANE_HEIGHT).GetNumber()), nil
}
