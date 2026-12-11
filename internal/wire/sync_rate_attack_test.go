package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The agents' syncs stop when GitHub has less than a fifth of its points left (design.md
// 2.1). The rate of the first reading must reach the sync.
func TestSyncAttackAgentRefusedWhenRateLow(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	first := f.change
	// A second published change (the agent's gap is per change; the rate is the process's).
	f.repo.Feature("feat/y", "a.go", "1\n2\nthree\n")
	c2, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/y", Title: "three", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = c2.ID
	f.approve(t)
	if r := f.send(t); r.PRNumber != 2 {
		t.Fatalf("send = %+v", r)
	}
	f.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/y") })
	f.pulls.SetRate(5000, 900)
	m := f.openMCP(t)
	if _, err := m.Sync.SyncPR(ctx, mcp, first, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	before := len(f.fake.Queries())
	_, err = m.Sync.SyncPR(ctx, mcp, c2.ID, app.SyncOptions{})
	var lim *app.AgentLimitError
	if !errors.As(err, &lim) {
		t.Fatalf("second change: %v", err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked with the points low")
	}
	if _, err := m.Sync.SyncPR(ctx, user, c2.ID, app.SyncOptions{}); err != nil {
		t.Errorf("user sync: %v", err)
	}
}
