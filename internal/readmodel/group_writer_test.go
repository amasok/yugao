package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// A group is shown only in an agent's name (#213, design.md 3 章), and whether it has a
// rationale is judged once, on the text made safe.
func TestGroupWriterAndRationale(t *testing.T) {
	t.Parallel()
	waiting := []review.GroupItemState{review.GroupWaiting}
	for _, by := range []string{"user:tui", "user:web", "github:octo", "agent:", "agent:mcp:a b", "", "unknown"} {
		if _, ok := ApprovalGroupSummaryOf(ApprovalGroupIn{ID: "grp_aaaaaaaaaaaaaaaaaaaa", CreatedBy: by, States: waiting}); ok {
			t.Errorf("summary in %q's name", by)
		}
		if g := ApprovalScreenGroupOf(ApprovalScreenGroupIn{ID: "grp_aaaaaaaaaaaaaaaaaaaa", CreatedBy: by}); g != nil {
			t.Errorf("screen group in %q's name", by)
		}
	}
	for _, by := range []string{"agent:cli", "agent:mcp:claude"} {
		if _, ok := ApprovalGroupSummaryOf(ApprovalGroupIn{ID: "grp_aaaaaaaaaaaaaaaaaaaa", CreatedBy: by, States: waiting}); !ok {
			t.Errorf("summary of %q refused", by)
		}
		if g := ApprovalScreenGroupOf(ApprovalScreenGroupIn{ID: "grp_aaaaaaaaaaaaaaaaaaaa", CreatedBy: by}); g == nil {
			t.Errorf("screen group of %q refused", by)
		}
	}
	for r, want := range map[string]bool{"": false, "  \n ": false, "\x1b‮": false, "x": true, " a ": true} {
		if HasRationale(r) != want {
			t.Errorf("HasRationale(%q) = %v", r, !want)
		}
		g, _ := ApprovalGroupSummaryOf(ApprovalGroupIn{ID: "grp_aaaaaaaaaaaaaaaaaaaa", CreatedBy: "agent:cli", Reason: r, States: waiting})
		if g.HasRationale != want {
			t.Errorf("summary of %q: %v", r, g.HasRationale)
		}
	}
}
