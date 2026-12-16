package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attack on #53: a diff over the limit is told to the user on the overview, with the
// sentence that says what to do, not swallowed or shown as an empty diff.
func TestAttackBigDiffTold(t *testing.T) {
	t.Parallel()
	r0 := gitfixture.New(t)
	r0.Write("a.go", "1\n2\n3\n4\n5\n")
	r0.Commit("base")
	r0.Feature("feat/x", "a.go", strings.Repeat("x\n", 200_001))
	f := openFixture(t, r0)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	// The overview's right column folds the line (overviewLines).
	r.waitFor("git を読めません: 差分が大きすぎるので読みません (16 MiB・20")
	r.waitFor("git diff で見てください")
}
