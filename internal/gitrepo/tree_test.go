package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

const (
	ModeFile      = review.ModeFile
	ModeSymlink   = review.ModeSymlink
	ModeSubmodule = review.ModeSubmodule
	ModeTree      = review.ModeTree
)

// Tree lists what a commit has under a folder from git's objects: the modes tell a
// symbolic link and a submodule apart, the depth and the limit hold, and a path that goes
// out of the folder or an oid that is not here is refused.
func TestTreeListsTheFolderOfACommit(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("openspec/changes/add-x/proposal.md", "p\n")
	r.Write("openspec/changes/add-x/specs/auth/spec.md", "s\n")
	r.Write("openspec/changes/add-x/a/b/c/d/deep.md", "d\n")
	r.Write("openspec/changes/add-xy/other.md", "o\n")
	if err := os.Symlink("../../../etc/passwd", filepath.Join(r.Dir, "openspec/changes/add-x/design.md")); err != nil {
		t.Fatal(err)
	}
	first := r.Commit("first")
	r.Git("update-index", "--add", "--cacheinfo", "160000,"+first+",openspec/changes/add-x/sub.md")
	r.Git("commit", "-q", "-m", "sub")
	oid := r.Head()
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	got, more, err := repo.Tree(ctx, oid, "openspec/changes/add-x", 4, 100)
	if err != nil || more {
		t.Fatalf("Tree = %v, %v", more, err)
	}
	modes := map[string]string{}
	for _, e := range got {
		modes[strings.TrimPrefix(e.Path, "openspec/changes/add-x/")] = e.Mode
	}
	want := map[string]string{"proposal.md": ModeFile, "specs/auth/spec.md": ModeFile, "design.md": ModeSymlink, "sub.md": ModeSubmodule}
	if len(modes) != len(want) {
		t.Errorf("Tree = %v; want %v (deep.md is 5 levels down, add-xy is another folder)", modes, want)
	}
	for p, m := range want {
		if modes[p] != m {
			t.Errorf("%s: mode %q; want %q", p, modes[p], m)
		}
	}
	for _, e := range got {
		if (e.Mode == ModeFile) != e.Regular() {
			t.Errorf("%s: Regular = %v", e.Path, e.Regular())
		}
	}

	// Depth 1 lists the folder's own entries, its subtrees too.
	top, _, err := repo.Tree(ctx, oid, "openspec/changes", 1, 100)
	if err != nil || len(top) != 2 || top[0].Mode != ModeTree || top[0].Path != "openspec/changes/add-x" {
		t.Errorf("Tree depth 1 = %+v, %v", top, err)
	}
	// The limit.
	if got, more, err := repo.Tree(ctx, oid, "openspec/changes/add-x", 4, 2); err != nil || !more || len(got) != 2 {
		t.Errorf("Tree limit 2 = %d entries, more %v, %v", len(got), more, err)
	}
	// A folder that is not there has nothing.
	if got, _, err := repo.Tree(ctx, oid, "openspec/changes/none", 4, 10); err != nil || len(got) != 0 {
		t.Errorf("Tree of no folder = %+v, %v", got, err)
	}
	for _, dir := range []string{"../x", "openspec/../..", "/etc", "", "a//b", "a\nb", "openspec/changes/."} {
		if _, _, err := repo.Tree(ctx, oid, dir, 4, 10); err == nil {
			t.Errorf("Tree(%q) was read", dir)
		}
	}
	if _, _, err := repo.Tree(ctx, "--output=/tmp/x", "openspec", 1, 10); err == nil {
		t.Error("Tree took an option as the oid")
	}
	if _, _, err := repo.Tree(ctx, strings.Repeat("e", 40), "openspec", 1, 10); err == nil {
		t.Error("Tree of an oid that is not here gave no error")
	}
}
