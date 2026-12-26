package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// End to end through wire (the fake GitHub, a temporary repository and state): the user
// asks on the screen (@), an agent takes the request, drafts a reply tied to it and
// finishes, the user accepts it, and the screen to send shows it.
func TestAskAgentEndToEndOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	reviewedOnScreen(t, f, r)
	r.key("s")
	r.waitFor("GitHub の指摘 1 件を渡します")
	r.key("y")
	r.waitFor("T 取り戻す")

	r.key("@")
	r.waitFor("agent に頼む ・ #1")
	r.waitFor("a.go:3")
	if !strings.Contains(r.screen(), "[✓] a.go:3") {
		r.key("tab", "space")
	}
	r.waitFor("[✓] a.go:3")
	r.key("tab") // to the note (or the threads' next field)
	r.key("ctrl+s")
	r.waitFor("頼みました")

	ctx := context.Background()
	reqs, err := f.other.Query.Requests(ctx, agent, f.change)
	if err != nil || len(reqs.Requests) != 1 || reqs.Requests[0].State != "queued" || reqs.Requests[0].Kind != "reply" {
		t.Fatalf("requests = %+v, %v", reqs, err)
	}
	id := reqs.Requests[0].ID
	if len(reqs.Requests[0].Threads) != 1 {
		t.Fatalf("threads = %v", reqs.Requests[0].Threads)
	}
	th := reqs.Requests[0].Threads[0]
	// The overview's field says it is waiting.
	r.waitFor("前回")
	r.waitFor("待っている")

	if _, err := f.other.Review.Take(ctx, agent, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.other.Review.DraftReplyFor(ctx, agent, th, "3 にしました", "", id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.other.Review.Finish(ctx, agent, app.FinishInput{Request: id, Result: "done", Note: "終わりました"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("終わった")
	// The user accepts what the agent proposed, then the agent hands the turn back.
	if _, err := f.tui.Review.AcceptSeen(ctx, me, th, "3 にしました", 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "返信を書きました"); err != nil {
		t.Fatal(err)
	}
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	r.waitFor("s 渡す") // (the user's turn again)
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("3 にしました")
	if ws := f.pulls.Writes(); len(ws) != 0 {
		t.Errorf("something was sent before the user approved: %+v", ws)
	}
}
