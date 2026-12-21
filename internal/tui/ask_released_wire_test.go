package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The overview's field of asking the agent says a request was released, with the agent's
// word (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 4.2).
func TestAskBoxShowsReleased(t *testing.T) {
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
	r.key("tab")
	r.key("ctrl+s")
	r.waitFor("頼みました")

	ctx := context.Background()
	reqs, err := f.other.Query.Requests(ctx, agent, f.change)
	if err != nil || len(reqs.Requests) != 1 {
		t.Fatalf("requests = %+v, %v", reqs, err)
	}
	id := reqs.Requests[0].ID
	if _, err := f.other.Review.Take(ctx, agent, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.other.Review.Finish(ctx, agent, app.FinishInput{Request: id, Result: "release", Note: "prj-b の担当です"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("戻されました (agent の申告: prj-b の担当です)")
}
