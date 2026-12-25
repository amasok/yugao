package actor

import (
	"errors"
	"testing"
)

// Who may hand another person's artifact to the agents (#387, openspec/changes/archive/2026-12-25-pr-artifacts
// design.md 5 章): the user in the TUI alone. An agent that could would show itself what
// the user has not chosen to show it.
// Who may put and withdraw the proposal of an artifact (design-write.md 3 章): the user in
// the TUI and the agents. The browser, the Chrome extension and the automatic writer may
// not; sending one is another operation, the user's approval.
func TestProposeArtifactTable(t *testing.T) {
	for _, tc := range []struct {
		by   Actor
		want error // nil: may
	}{
		{UserTUI, nil},
		{AgentCLI, nil},
		{AgentMCP("claude-code"), nil},
		{UserWeb, ErrTUIOnly},
		{UserChrome, ErrNotFromChrome},
		{UserAuto, ErrUnknownActor},
		{"github:octocat", ErrUnknownActor},
		{"user:tui ", ErrUnknownActor},
		{"agent:mcp:", ErrUnknownActor},
		{"", ErrUnknownActor},
	} {
		err := Check(tc.by, OpProposeArtifact)
		if tc.by.Can(OpProposeArtifact) != (tc.want == nil) || (err == nil) != (tc.want == nil) || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("%q proposes an artifact: Can %v, Check %v, want %v", tc.by, tc.by.Can(OpProposeArtifact), err, tc.want)
		}
	}
}

func TestHandArtifactTable(t *testing.T) {
	for _, tc := range []struct {
		by   Actor
		may  bool
		want error
	}{
		{UserTUI, true, nil},
		{UserWeb, false, ErrTUIOnly},
		{UserChrome, false, ErrNotFromChrome},
		{UserAuto, false, ErrUserOnly},
		{AgentCLI, false, ErrUserOnly},
		{AgentMCP("claude-code"), false, ErrUserOnly},
		{"github:octocat", false, nil},
		{"user:tui ", false, nil},
		{"", false, nil},
	} {
		if got := tc.by.Can(OpHandArtifact); got != tc.may {
			t.Errorf("%q hands an artifact: %v", tc.by, got)
		}
		err := Check(tc.by, OpHandArtifact)
		if (err == nil) != tc.may {
			t.Errorf("Check(%q) = %v", tc.by, err)
		}
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("Check(%q) = %v, want %v", tc.by, err, tc.want)
		}
	}
}
