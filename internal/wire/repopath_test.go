package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/repopath"
)

// foundCommon is the git folder p as the cross-repo view hands it (workspace.FindRepo's,
// its links not resolved), "" the zero Common.
func foundCommon(p string) repopath.Common {
	c, _ := repopath.FoundCommon(p)
	return c
}

// resolvedCommon and resolvedTop are p with its links resolved, as gitrepo hands them.
func resolvedCommon(t *testing.T, p string) repopath.Common {
	t.Helper()
	c, err := repopath.ResolveCommon(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func resolvedTop(t *testing.T, p string) repopath.Top {
	t.Helper()
	top, err := repopath.ResolveTop(p)
	if err != nil {
		t.Fatal(err)
	}
	return top
}
