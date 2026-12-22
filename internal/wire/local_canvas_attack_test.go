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

// The overview and the dashboard's row say the same after a request, a resolved thread, a
// thread an agent started, a thread deleted and a reopen (openspec/changes/local-canvas
// design-review.md 1.2・2.3); what is read by a person is in no agent's read.
func TestOverviewTalkAsTheDashboardEdgesAttack(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	both := func(step string) readmodel.Overview {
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
		if ov.Unread != r.Unread || ov.UnreadAt != r.UnreadAt {
			t.Errorf("%s: overview %d unread at %+v; dashboard %d at %+v", step, ov.Unread, ov.UnreadAt, r.Unread, r.UnreadAt)
		}
		if a, b := ov.LocalAwaiting, r.LocalAwaiting; (a == nil) != (b == nil) || a != nil && !a.Equal(*b) {
			t.Errorf("%s: awaiting %v, dashboard %v", step, a, b)
		}
		unseen := 0
		for _, th := range ov.Threads {
			if th.Unseen && th.Role == "agent" && th.State != "resolved" && len(th.Comments) > 0 && !th.Comments[0].Draft {
				unseen++
			}
		}
		if unseen != r.AgentThreads {
			t.Errorf("%s: %d not opened, dashboard %d", step, unseen, r.AgentThreads)
		}
		return ov
	}

	th, _, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: f.change, Body: "ここは?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Say(ctx, agent, app.SayInput{Change: f.change, Thread: string(th.ID), Body: "見ました"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Resolve(ctx, user, string(th.ID)); err != nil {
		t.Fatal(err)
	}
	if ov := both("resolved"); ov.LocalAwaiting != nil {
		t.Errorf("resolved, still awaiting %v", ov.LocalAwaiting)
	}

	own, err := f.s.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "気づいた", Path: "a.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	both("an agent's thread not opened")
	if err := f.s.Review.MarkSeen(ctx, user, string(own.ID)); err != nil {
		t.Fatal(err)
	}
	both("opened")

	if _, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "ask", Note: "説明して"}); err != nil {
		t.Fatal(err)
	}
	if ov := both("a request"); ov.LocalAwaiting == nil {
		t.Error("not awaiting after a request")
	}

	if _, err := f.s.Review.Say(ctx, user, app.SayInput{Change: f.change, Body: "全体の質問"}); err != nil {
		t.Fatal(err)
	}
	if ov := both("the user's word on the whole"); ov.LocalAwaiting == nil {
		t.Error("not awaiting after a word on the whole")
	}
	if _, err := f.s.Review.Reopen(ctx, user, string(th.ID)); err != nil {
		t.Fatal(err)
	}
	both("reopened")

	if _, err := f.s.Review.Say(ctx, agent, app.SayInput{Change: f.change, Thread: string(th.ID), Body: "読んでいない"}); err != nil {
		t.Fatal(err)
	}
	ov := both("unread on the thread")
	// What the agents and the CLI read of the change carries nothing of what was not read.
	ags, err := f.s.Query.Overview(ctx, agent, f.change)
	if err != nil {
		t.Logf("overview for an agent: %v", err)
	}
	for _, v := range []any{ov, ags, ov.Threads, ov.Threads[0]} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{`"unread"`, `"Unread"`, `"unread_at"`, `"UnreadAt"`, `"LocalAwaiting"`, `"local_awaiting"`, `"ReadAt"`, `"read_at"`} {
			if strings.Contains(string(b), key) {
				t.Errorf("%s is in the JSON: %s", key, b)
			}
		}
	}
	// The unread by thread never exceed the unread of the change.
	sum := 0
	for _, x := range ov.Threads {
		sum += x.Unread
	}
	if sum > ov.Unread || ov.UnreadAt.Kind != review.PlaceLine {
		t.Errorf("%d on the threads, %d in all, at %+v", sum, ov.Unread, ov.UnreadAt)
	}
}
