package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A worktree found at an absolute path (form 3's place, name.git) is shown and printed by
// its name only: the JSON of status --planned and get_status {planned}, and the worktree a
// pull request of one's own is given (reviews.mine[].worktree), never hold the absolute
// path (it may hold the home folder's path). The TUI still opens it at that path.
func TestPlannedAttackAbsoluteWorktreeIsNotPrinted(t *testing.T) {
	t.Parallel()
	const abs = "/home/someone/src/proj-worktrees/plan"
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{Dir: abs, Branch: "plan-x"}, {Dir: ".w/a", Branch: "a"}}}}}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossNoData}}
	for name, p := range map[string]readmodel.StatusPlanned{
		"Read": new(PlannedReads).Read(context.Background(), f, h),
		"Of":   new(PlannedReads).Of(context.Background(), f, h, "api"),
	} {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "/home/someone") {
			t.Errorf("%s: the JSON holds the absolute path: %s", name, b)
		}
		if len(p.Rows) != 2 {
			t.Fatalf("%s: rows = %+v", name, p.Rows)
		}
		if got := p.Rows[0]; got.Worktree != "plan" || got.OpenDir() != abs {
			t.Errorf("%s: worktree %q, opened at %q", name, got.Worktree, got.OpenDir())
		}
		if got := p.Rows[1]; got.Worktree != ".w/a" || got.OpenDir() != ".w/a" {
			t.Errorf("%s: worktree %q, opened at %q", name, got.Worktree, got.OpenDir())
		}

		mine, _ := readmodel.ApplyMinePlanned([]readmodel.MinePR{{Repo: "api", Head: termsafe.VisibleText("plan-x")}}, p)
		b, err = json.Marshal(mine)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "/home/someone") || len(mine) != 1 || mine[0].Worktree != "plan" {
			t.Errorf("%s: reviews.mine = %s", name, b)
		}
	}
}
