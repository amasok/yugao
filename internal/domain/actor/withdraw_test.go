package actor

import "testing"

// Who may withdraw a line draft and who may put it back (#316, ADR 0121): the two never
// meet in one writer, and a browser does neither.
func TestWithdrawAndRestoreTable(t *testing.T) {
	for _, tc := range []struct {
		by                Actor
		withdraw, restore bool
	}{
		{UserTUI, false, true},
		{UserWeb, false, false},
		{UserChrome, false, false},
		{UserAuto, false, false},
		{AgentCLI, true, false},
		{AgentMCP("claude-code"), true, false},
		{"github:octocat", false, false},
		{"", false, false},
	} {
		if got := tc.by.Can(OpWithdrawDraft); got != tc.withdraw {
			t.Errorf("%q withdraws: %v", tc.by, got)
		}
		if got := tc.by.Can(OpRestoreDraft); got != tc.restore {
			t.Errorf("%q restores: %v", tc.by, got)
		}
	}
}
