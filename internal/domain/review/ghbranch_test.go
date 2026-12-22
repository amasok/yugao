package review

import (
	"strings"
	"testing"
)

// GitHub's branch may be deleted only when everything about it is as it must be: each thing
// that is not, or was not read, keeps it (#258).
func TestGHBranchKept(t *testing.T) {
	t.Parallel()
	head, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ok := GHBranch{Found: true, State: "MERGED", HeadOID: head, Head: "feat/a", Base: "main", Repo: "Acme/T", RepoID: "R_1",
		Default: "main", There: true, OID: head}
	for name, c := range map[string]struct {
		edit func(b *GHBranch)
		want CleanupReason
	}{
		"as it must be":              {func(*GHBranch) {}, ""},
		"gone already":               {func(b *GHBranch) { b.There, b.OID = false, "" }, ""},
		"no pull request":            {func(b *GHBranch) { b.Found = false }, KeptMoved},
		"another repository":         {func(b *GHBranch) { b.Repo = "acme/u" }, KeptMoved},
		"another head branch":        {func(b *GHBranch) { b.Head = "feat/b" }, KeptMoved},
		"merged at another head":     {func(b *GHBranch) { b.HeadOID = other }, KeptMoved},
		"the head not read":          {func(b *GHBranch) { b.HeadOID = "" }, KeptMoved},
		"pushed to since":            {func(b *GHBranch) { b.OID = other }, KeptMoved},
		"the branch's oid not read":  {func(b *GHBranch) { b.OID = "" }, KeptMoved},
		"a fork's":                   {func(b *GHBranch) { b.Fork = true }, KeptFork},
		"a fork's, gone here":        {func(b *GHBranch) { b.Fork, b.There = true, false }, KeptFork},
		"the default":                {func(b *GHBranch) { b.Default = "feat/a" }, KeptBaseBranch},
		"the default not read":       {func(b *GHBranch) { b.Default = "" }, KeptBaseBranch},
		"the pull request's base":    {func(b *GHBranch) { b.Base = "feat/a" }, KeptBaseBranch},
		"another pull request's":     {func(b *GHBranch) { b.Used = true }, KeptOtherPR},
		"protected":                  {func(b *GHBranch) { b.Protected = true }, KeptProtected},
		"protected, and moved since": {func(b *GHBranch) { b.Protected, b.OID = true, other }, KeptMoved},
	} {
		b := ok
		c.edit(&b)
		if got := b.Kept("acme/t", "feat/a", "main", head); got != c.want {
			t.Errorf("%s: kept %q, want %q", name, got, c.want)
		}
	}
	if got := ok.Kept("acme/t", "feat/a", "feat/a", head); got != KeptBaseBranch {
		t.Errorf("approved with itself as the base: %q", got)
	}
	empty := ok
	empty.HeadOID, empty.OID = "", ""
	if got := empty.Kept("acme/t", "feat/a", "main", ""); got != KeptMoved {
		t.Errorf("no head at all: %q", got)
	}
}
