package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The folder is a literal path: magic pathspecs and globs match nothing and read nothing
// outside it; a file named as the folder has no entries; names with control characters
// come through whole.
func TestAttackTreeLiteralPaths(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("openspec/changes/a/one.md", "1\n")
	r.Write("openspec/changes/b/two.md", "2\n")
	r.Write("openspec/changes/a/we\nird\x1b[31m.md", "3\n")
	r.Write("plain.md", "p\n")
	oid := r.Commit("c")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"openspec/changes/*", "openspec/*/a", ":(top)openspec", ":!openspec", ":(glob)**", "openspec/changes/[ab]", "plain.md", "openspec/changes/a/one.md", "openspec/changes/a/one.md/x"} {
		got, _, err := repo.Tree(ctx, oid, dir, 4, 100)
		if err == nil && len(got) != 0 {
			t.Errorf("Tree(%q) = %+v; want nothing", dir, got)
		}
	}
	got, _, err := repo.Tree(ctx, oid, "openspec/changes/a", 4, 100)
	if err != nil || len(got) != 2 {
		t.Fatalf("Tree a = %+v, %v", got, err)
	}
	var odd bool
	for _, e := range got {
		if strings.Contains(e.Path, "\n") && strings.Contains(e.Path, "\x1b") {
			odd = true
		}
	}
	if !odd {
		t.Errorf("a name with a line break and an escape was not given whole: %+v", got)
	}
	// Odd limits and depths never panic or give more than asked.
	for _, tc := range []struct{ depth, limit int }{{0, 1}, {-3, 1}, {1, 0}, {99, 1}, {4, -1}, {4, 1 << 30}} {
		got, more, err := repo.Tree(ctx, oid, "openspec/changes", tc.depth, tc.limit)
		if err != nil {
			t.Errorf("depth %d limit %d: %v", tc.depth, tc.limit, err)
		}
		if tc.limit >= 0 && len(got) > tc.limit {
			t.Errorf("depth %d limit %d: %d entries, more %v", tc.depth, tc.limit, len(got), more)
		}
	}
}

// A folder listed with a depth gives no entry below the depth, however it is nested; a
// symbolic link to a folder is listed as a link, not followed.
func TestAttackTreeDepthAndLinks(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("d/a.md", "a\n")
	r.Write("d/x/b.md", "b\n")
	r.Write("d/x/y/c.md", "c\n")
	r.Write("d/x/y/z/e.md", "e\n")
	r.Write("secret/s.md", "s\n")
	if err := os.Symlink("../secret", filepath.Join(r.Dir, "d/link")); err != nil {
		t.Fatal(err)
	}
	oid := r.Commit("c")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []int{1, 2, 3, 4} {
		got, _, err := repo.Tree(ctx, oid, "d", depth, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range got {
			if strings.Count(strings.TrimPrefix(e.Path, "d/"), "/") >= depth {
				t.Errorf("depth %d: %s is too deep", depth, e.Path)
			}
			if strings.HasPrefix(e.Path, "d/link/") || strings.HasPrefix(e.Path, "d/../") {
				t.Errorf("a symlink was followed: %s", e.Path)
			}
		}
	}
}

// A commit whose trees were left out of a partial clone is not read by fetching them.
func TestAttackTreeNotFetched(t *testing.T) {
	t.Parallel()
	src := gitfixture.New(t)
	src.Write("openspec/changes/a/p.md", "p\n")
	oid := src.Commit("a")
	src.Git("config", "uploadpack.allowFilter", "true")
	src.Git("config", "uploadpack.allowAnySHA1InWant", "true")
	dst := filepath.Join(t.TempDir(), "clone")
	src.Git("clone", "-q", "--no-checkout", "--filter=tree:0", "file://"+src.Dir, dst)
	repo, err := Open(ctx, osEnv, dst)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := repo.Tree(ctx, oid, "openspec/changes/a", 4, 10)
	if err == nil {
		t.Fatalf("Tree fetched the trees: %+v", got)
	}
	if !errors.Is(err, ErrNotFetched) {
		t.Errorf("Tree of a commit whose trees are not here: %v; want ErrNotFetched", err)
	}
	missing, err := run(ctx, osEnv, dst, maxOutput, "rev-list", "--objects", "--missing=print", oid)
	if err != nil || !strings.Contains(string(missing), "?") {
		t.Errorf("the trees were fetched: %q, %v", missing, err)
	}
}
