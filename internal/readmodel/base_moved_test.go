package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// base_moved (#367): there only for a change not closed whose open pull request GitHub has
// on another base; a row whose base did not move has the JSON it had; the names, which the
// pull request's side wrote, are made safe and cut.
func TestBaseMovedOf(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		state, pr, recorded, github string
		moved                       bool
	}{
		"moved":            {"published", review.PROpen, "feat/lower", "main", true},
		"theirs, open":     {"open", review.PROpen, "feat/lower", "main", true},
		"same":             {"published", review.PROpen, "main", "main", false},
		"not read":         {"published", review.PROpen, "main", "", false},
		"not synced":       {"published", "", "main", "", false},
		"merged":           {"published", review.PRMerged, "feat/lower", "main", false},
		"closed on GitHub": {"published", review.PRClosed, "feat/lower", "main", false},
		"a closed change":  {"closed", review.PROpen, "feat/lower", "main", false},
	} {
		got := BaseMovedOf(tc.state, tc.pr, tc.recorded, tc.github)
		if (got != nil) != tc.moved {
			t.Errorf("%s: %+v", name, got)
		}
		if got != nil && (got.From != "feat/lower" || got.To != "main") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	bm := BaseMovedOf("published", review.PROpen, "main", "re\x1b[31mlease\u202e"+strings.Repeat("x", 600))
	if bm == nil || strings.ContainsAny(bm.To.String(), "\x1b\u202e") || len([]rune(bm.To.String())) > 256 {
		t.Errorf("a hostile name: %+v", bm)
	}
}

func TestBaseMovedInRows(t *testing.T) {
	t.Parallel()
	c := review.CrossChange{ID: "chg_01J00000000000000000000001", State: "published", PRState: review.PROpen, Base: "main", PRBase: "main"}
	same, err := json.Marshal(CrossRowOf("r", c))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(same), "base_moved") {
		t.Errorf("a row whose base did not move: %s", same)
	}
	c.PRBase = "release"
	moved, err := json.Marshal(CrossRowOf("r", c))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(moved), `"base_moved":{"from":"main","to":"release"}`) {
		t.Errorf("row = %s", moved)
	}
	sum, err := json.Marshal(FromChange(review.Change{State: review.StatePublished, BaseBranch: "main"}, "octo/hello", ThreadCounts{}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sum), "base_moved") {
		t.Errorf("summary = %s", sum)
	}
}
