//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// CrossSummary with heads (openspec/changes/cross-planned design.md 3 章): which of them
// one's own changes, in any state, have as their head, read in the same transaction;
// theirs changes and heads not asked for are not.
func TestCrossSummaryMineHeads(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('c1','mine','main','open-b','o','o','o','user',1,'open','A','agent:cli','1','1')`,
		change+`('c2','mine','main','merged-c','o','o','o','user',1,'closed','C','agent:cli','1','1')`,
		change+`('c3','theirs','main','theirs-d','o','o','o','user',1,'open','D','agent:cli','1','1')`,
		change+`('c4','mine','main','not-asked','o','o','o','user',1,'closed','E','agent:cli','1','1')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg, "a", "open-b", "merged-c", "theirs-d", "open-b")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(s.MineHeads); got != "map[merged-c:true open-b:true]" {
		t.Errorf("mine heads = %s", got)
	}
	if len(s.Changes) != 1 || s.Changes[0].ID != "c1" {
		t.Errorf("changes = %+v", s.Changes)
	}
	s, err = r.CrossSummary(bg)
	if err != nil || s.MineHeads != nil {
		t.Errorf("no heads: %v, %v", s.MineHeads, err)
	}
	many := make([]string, review.MaxCrossHeads+1)
	for i := range many {
		many[i] = strings.Repeat("x", i+1)
	}
	if _, err := r.CrossSummary(bg, many...); err == nil {
		t.Error("too many heads were read")
	}
}
