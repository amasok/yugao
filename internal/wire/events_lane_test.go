package wire

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// agent-watch (#250) design.md 14.3: asked from a TUI of a lane on a change without one, the
// request's lines (agent_request and the threads handed) carry that lane, read through the
// events' reader (OpenEvents) of the repository; the lane changed later is read on them too.
func TestEventsLaneOfRequestFromLaneTUI(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	if err := f.openCross(t).Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	ev, err := OpenEvents(ctx, f.repo.Dir, append([]Option{WithEnv(tenv(t))}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ev.Read(ctx, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	cur := p.Cursor
	line := f.lineThread(t)
	if _, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Lane: "prj-a"}); err != nil {
		t.Fatalf("request: %v", err)
	}
	p, err = ev.Read(ctx, cur, 100)
	if err != nil {
		t.Fatal(err)
	}
	asked := false
	for _, l := range p.Lines {
		if l.Kind == string(review.EventAgentRequest) {
			asked = true
		}
		if l.Lane != "prj-a" {
			t.Errorf("%s lane = %q", l.Kind, l.Lane)
		}
	}
	if !asked {
		t.Fatalf("no agent_request: %+v", p.Lines)
	}

	// The lane changed: the lines before show the new one.
	s, err := store.Open(ctx, store.Path(filepath.Join(f.repo.Dir, ".git")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var id review.ChangeID
	if err := s.View(ctx, func(tx *store.Tx) error {
		cs, err := tx.Changes()
		if err != nil || len(cs) != 1 {
			t.Fatalf("changes %v: %v", cs, err)
		}
		id = cs[0].ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *store.Tx) error { return tx.SetChangeLane(id, "prj-b") }); err != nil {
		t.Fatal(err)
	}
	p, err = ev.Read(ctx, cur, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Lines {
		if l.Lane != "prj-b" {
			t.Errorf("%s after the change = %q", l.Kind, l.Lane)
		}
	}
}
