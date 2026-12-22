package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The user's word and a plan accepted from a TUI of a lane, read through the events' reader
// (`yugao events`, list_events): one line each with the message's id and the lane, and
// nothing of the text, the path or the thread (#263).
func TestEventsOfMessageAndPlan(t *testing.T) {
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
	th, m, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: f.change, Body: "token は xxx", Lane: "prj-a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.DraftReplyFor(ctx, agent, string(th.ID), "", "こう直す xxx", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.AcceptPlan(ctx, user, "prj-b", string(th.ID), "こう直す xxx", 1); err != nil {
		t.Fatal(err)
	}
	ms, err := f.s.Query.Messages(ctx, agent, f.change, m.ID)
	if err != nil || len(ms.Messages) != 1 {
		t.Fatalf("messages after the first: %+v %v", ms.Messages, err)
	}
	if p, err = ev.Read(ctx, cur, 100); err != nil {
		t.Fatal(err)
	}
	if len(p.Lines) != 2 {
		t.Fatalf("lines: %+v", p.Lines)
	}
	for i, want := range []struct{ kind, message string }{{"user_message", m.ID}, {"plan_accepted", ms.Messages[0].ID}} {
		l := p.Lines[i]
		if l.V != 1 || l.Kind != want.kind || l.Message != want.message || l.By != "user" || l.Lane != "prj-a" || l.Repo != "octo/hello" || l.Count != nil {
			t.Errorf("line %d: %+v, want %+v", i, l, want)
		}
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s", b)
		for _, w := range []string{"xxx", string(th.ID), "thread", f.repo.Dir} {
			if strings.Contains(string(b), w) {
				t.Errorf("%q is in %s", w, b)
			}
		}
	}
}
