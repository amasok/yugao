package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The question before a group is discarded says a proposal is thrown away for the very
// kinds whose proposal is (openspec/changes/archive/2026-12-25-approval-flow design.md 2.2). The app's table is
// checked against the same, by hand there too (internal/app's TestScreenKindTables).
func TestDiscardTextKinds(t *testing.T) {
	t.Parallel()
	thrown := map[string]bool{
		"publish_pr": false,
		"respond_pr": false,
		"merge_pr":   false,
		"review_pr":  true,
		"edit_pr":    true,
		"link_pr":    true,
	}
	if len(review.GroupKinds) != len(thrown) {
		t.Errorf("%d kinds, want %d", len(review.GroupKinds), len(thrown))
	}
	for _, kind := range review.GroupKinds {
		props, ok := thrown[kind]
		if !ok {
			t.Errorf("%s is not in the table", kind)
			continue
		}
		scr, ok := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: groupTestID, CreatedBy: "agent:mcp:claude",
			Items: []readmodel.GroupItemIn{{N: 1, ChangeID: "chg_a", Kind: kind, State: review.GroupWaiting}}})
		if !ok {
			t.Fatalf("%s: no screen of the group", kind)
		}
		want := tGroupDiscardBack.F(i18n.Ja, "[1]")
		if props {
			want = tGroupDiscardProps.F(i18n.Ja, "[1]")
		}
		if got := (&groupView{scr: &scr}).discardText(i18n.Ja); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}
