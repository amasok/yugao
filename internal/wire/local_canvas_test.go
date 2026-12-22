package wire

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What a change's overview says of the talk with the agent is what the dashboard's row says
// of it, from one store (openspec/changes/local-canvas design-dash.md 2.4, design-review.md
// 1.2・2.3): the plans, where the newest word not read is, since when the agent is awaited.
func TestOverviewTalkAsTheDashboard(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	both := func(step string) (readmodel.Overview, readmodel.DashRow) {
		t.Helper()
		ov, err := f.s.Query.Overview(ctx, user, f.change)
		if err != nil {
			t.Fatal(err)
		}
		repos := f.crossRepos(t, cs)
		for i := range repos {
			repos[i].ReadAt = time.Now()
		}
		rows := readmodel.DashRows(repos, nil, nil, nil)[readmodel.DashLocal]
		if len(rows) != 1 {
			t.Fatalf("%s: rows %+v", step, rows)
		}
		r := rows[0]
		plans := 0
		for _, th := range ov.Threads {
			if th.Plan != nil && th.Plan.State == string(review.PlanWaiting) {
				plans++
			}
		}
		if plans != r.Plans || ov.Unread != r.Unread || ov.UnreadAt != r.UnreadAt {
			t.Errorf("%s: overview %d plans, %d unread at %+v; dashboard %d, %d at %+v", step, plans, ov.Unread, ov.UnreadAt, r.Plans, r.Unread, r.UnreadAt)
		}
		if a, b := ov.LocalAwaiting, r.LocalAwaiting; (a == nil) != (b == nil) || a != nil && !a.Equal(*b) {
			t.Errorf("%s: awaiting %v, dashboard %v", step, a, b)
		}
		return ov, r
	}
	both("nothing")

	th, _, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: f.change, Body: "ここは?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if ov, _ := both("the user's thread"); ov.LocalAwaiting == nil || ov.UnreadAt.Kind != "" {
		t.Errorf("not awaiting: %+v", ov.UnreadAt)
	}
	if _, err := f.s.Review.Say(ctx, agent, app.SayInput{Change: f.change, Thread: string(th.ID), Body: "見ました"}); err != nil {
		t.Fatal(err)
	}
	ov, _ := both("the agent's answer")
	if ov.LocalAwaiting != nil || ov.UnreadAt.Path != "a.go" || ov.UnreadAt.Line != 2 || ov.Threads[0].Unread != 1 {
		t.Errorf("answered: %+v, %+v", ov.UnreadAt, ov.Threads[0])
	}
	if _, err := f.s.Review.DraftReplyFor(ctx, agent, string(th.ID), "", "こう直します", ""); err != nil {
		t.Fatal(err)
	}
	if _, r := both("a plan"); r.Plans != 1 {
		t.Errorf("plans %d", r.Plans)
	}
	if _, err := f.s.Review.Say(ctx, agent, app.SayInput{Change: f.change, Body: "全体では"}); err != nil {
		t.Fatal(err)
	}
	if ov, _ = both("a word on the whole"); ov.UnreadAt.Kind != review.PlaceWhole || ov.Unread != 2 {
		t.Errorf("whole: %d at %+v", ov.Unread, ov.UnreadAt)
	}

	// Accepting the plan leaves when it was written.
	before := ov.Threads[0].Plan
	if _, err := f.s.Review.AcceptPlan(ctx, user, "", string(th.ID), "こう直します", 1); err != nil {
		t.Fatal(err)
	}
	ov, _ = both("accepted")
	if p := ov.Threads[0].Plan; !p.At.Equal(before.At) || p.AcceptedAt == nil {
		t.Errorf("accepted: at %v, was %v; accepted %v", p.At, before.At, p.AcceptedAt)
	}

	// What the user has not read is on the user's screens only.
	b, err := json.Marshal(ov)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"nread", "waiting_since", "Awaiting"} {
		if strings.Contains(string(b), key) {
			t.Errorf("%q is in the JSON: %s", key, b)
		}
	}

	if _, err := f.s.Review.ReadConversation(ctx, user, f.change, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ov, _ = both("read"); ov.Unread != 0 || ov.Threads[0].Unread != 0 || ov.UnreadAt.Kind != "" {
		t.Errorf("read: %+v", ov.UnreadAt)
	}
}
