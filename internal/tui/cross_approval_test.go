package tui

import "testing"

// Every approval kind a row may carry has a word; only an unknown one is "?" (#61).
func TestApprovalWordKinds(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"publish_pr", "respond_pr", "merge_pr", "review_pr"} {
		if got := approvalWord(k); got == "?" || got == "" {
			t.Errorf("approvalWord(%q) = %q", k, got)
		}
	}
	if got := approvalWord("other"); got != "?" {
		t.Errorf("approvalWord(other) = %q, want ?", got)
	}
}
