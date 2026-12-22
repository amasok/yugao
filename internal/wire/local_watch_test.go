package wire

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// In a repository without a GitHub remote a wait is recorded too (#260): the change's agent
// tab and the dashboard find it by the store's own scope, and one given nothing is idle.
func TestWatchWithoutRemote(t *testing.T) {
	t.Parallel()
	open := func() (*Services, string, readmodel.CrossRepo) {
		r := gitfixture.New(t)
		r.Write("a.go", "1\n2\n3\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
		// (not newStore: its copies all have one epoch)
		s, err := OpenMCP(ctx, r.Dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Base: "main", Title: "x", Body: "x"})
		if err != nil {
			t.Fatal(err)
		}
		row, err := peekStore(ctx, readmodel.CrossRepo{}, resolvedCommon(t, s.common.String()))
		if err != nil {
			t.Fatal(err)
		}
		return s, string(c.ID), row
	}
	s, id, row := open()
	other, otherID, otherRow := open()
	if row.LocalWatch == "" || row.LocalWatch == otherRow.LocalWatch {
		t.Fatalf("the stores' own scopes: %q and %q", row.LocalWatch, otherRow.LocalWatch)
	}
	if _, err := s.Agent().Query.WaitRequests(ctx, actor.AgentMCP("claude-code"), app.RequestFilter{}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err := s.Query.ChangeWatchers(ctx, id)
	if err != nil || len(w.Watchers) != 1 || !w.Watchers[0].Idle || w.Watchers[0].Writer != "agent:mcp:claude-code" {
		t.Errorf("the change's watchers: %+v %v", w, err)
	}
	// As the dashboard finds it.
	watches := watchReaderOf(newOptions([]Option{WithEnv(tenv(t))})).Watches()
	if len(watches) != 1 || watches[0].Scope != row.LocalWatch || !watches[0].Idle {
		t.Errorf("no idle wait of the scope %q: %+v", row.LocalWatch, watches)
	}
	if w, err := other.Query.ChangeWatchers(ctx, otherID); err != nil || len(w.Watchers) != 0 {
		t.Errorf("another store's change is watched: %+v %v", w, err)
	}
}

// A store with GitHub's owner/name has no scope of its own.
func TestLocalWatchOnlyWithoutRemote(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	row, err := peekStore(ctx, readmodel.CrossRepo{}, resolvedCommon(t, f.s.common.String()))
	if err != nil || row.LocalWatch != "" {
		t.Errorf("LocalWatch = %q, %v", row.LocalWatch, err)
	}
}
