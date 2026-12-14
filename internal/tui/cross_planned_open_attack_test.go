package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Two worktrees of form 3 (absolute places) can have the same name in different folders:
// the rows of the planned section still have their own key, or the cursor would follow
// the wrong one when the rows are read again.
func TestCrossPlannedAttackSameNameWorktreesHaveOwnKeys(t *testing.T) {
	t.Parallel()
	a := crossItem{kind: itemPlanned, repo: "api", plan: &readmodel.PlannedRow{Repo: "api", Branch: "a", Worktree: "plan", Open: "/x/one/plan"}}
	b := crossItem{kind: itemPlanned, repo: "api", plan: &readmodel.PlannedRow{Repo: "api", Branch: "b", Worktree: "plan", Open: "/x/two/plan"}}
	if a.key() == b.key() {
		t.Errorf("two different worktrees share the key %q", a.key())
	}
}
