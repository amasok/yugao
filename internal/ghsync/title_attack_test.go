package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/github"
)

// Another person's pull request's title is one line: newlines, tabs and runs of spaces
// become one space, so that it cannot make a fake line in a list (#52).
func TestAttackTitleOneLine(t *testing.T) {
	const in = "  fix\n\n● PR #9 (admin: approved)\r\n\tdone  "
	const want = "fix ● PR #9 (admin: approved) done"
	tr, err := theirsOf(github.PRDetail{BaseRefOID: strings.Repeat("a", 40), Title: in}, "me")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != want {
		t.Errorf("theirsOf title = %+q, want %+q", tr.Title, want)
	}
	pr, ok := otherOf("acme/api", github.OtherPull{Number: 1, Title: in})
	if !ok || pr.Title != want {
		t.Errorf("otherOf title = %+q %v, want %+q", pr.Title, ok, want)
	}
}
