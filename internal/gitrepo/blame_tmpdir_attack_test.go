package gitrepo

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The temporary git directory is gone after a call, one that failed too.
func TestAttackBlameLeavesNoTempDir(t *testing.T) {
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	r.Commits(gitfixture.Change{Msg: "next", Files: []gitfixture.File{{Path: "a.go", Content: "two\n"}}})
	head := r.Head()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if _, err := repo.Blame(ctx, base, head, "a.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Blame(ctx, base, head, "none"); err == nil {
		t.Fatal("a file that is not there was read")
	}
	if left, err := filepath.Glob(filepath.Join(tmp, "yugao-blame-*")); err != nil || len(left) != 0 {
		t.Errorf("left: %v, %v", left, err)
	}
}
