package review

import (
	"strings"
	"testing"
)

// The very values of the fingerprint of an approval to link (openspec/changes/archive/2026-12-25-approval-flow
// design.md 3 章の 1): the approvals recorded for the browser have them.
//
// These are values the code gave on 2026-12-25. Do not write them again to make the test pass.
func TestGoldenLinkFingerprint(t *testing.T) {
	s := LinkSeen{Repo: "Octo/App", Number: 42, NodeID: "PR_kwDOabc", HeadBranch: "fix/<cache>", BaseBranch: "main",
		HeadOID: strings.Repeat("a", 40), ViewerDidAuthor: true, ViewerID: "U_me", ChangeID: linkChange}
	if got, want := LinkFingerprint(s), "ae08b245df6262f4b58c821bd85d6172c11f0c187e3f299339ce8f95a73d5529"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	s.ViewerDidAuthor = false
	if got, want := LinkFingerprint(s), "3ddb197b555e75adc2c6528ff1a58e95ba3ffb587a20c845175043bfe357c3e9"; got != want {
		t.Errorf("of another author's: %s, want %s", got, want)
	}
}
