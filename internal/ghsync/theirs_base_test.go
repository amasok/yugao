package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/github"
)

// #191: another person's pull request is fetched and diffed against the base branch's
// head now, not baseRefOid (the base when it was last pushed to).
func TestTheirsBaseIsTheBaseBranchsHeadNow(t *testing.T) {
	old, now := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, c := range []struct {
		name      string
		pr        github.PRDetail
		want      string
		wantError bool
	}{
		{"the head now", github.PRDetail{BaseRefOID: old, BaseHeadOID: now}, now, false},
		{"the branch is gone", github.PRDetail{BaseRefOID: old}, old, false},
		{"a head not an oid", github.PRDetail{BaseRefOID: old, BaseHeadOID: "main"}, "", true},
		{"neither", github.PRDetail{}, "", true},
	} {
		tr, err := theirsOf(c.pr, "me")
		if c.wantError {
			if err == nil {
				t.Errorf("%s: no error (base %q)", c.name, tr.BaseOID)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		} else if tr.BaseOID != c.want {
			t.Errorf("%s: base %s, want %s", c.name, tr.BaseOID, c.want)
		}
	}
}
