package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Attacks on fetching a new base with no one asked (#419): what of the user's repository
// could be moved or believed on the way.

// The user's own branch of the base's name, its work tree with changes and FETCH_HEAD stay
// as they were; a packed remote-tracking ref is moved forward all the same.
func TestAttackFetchBaseLeavesTheUsersOwn(t *testing.T) {
	ctx := context.Background()
	f := newBase(t)
	gitIn(t, f.work, "pack-refs", "--all")
	head := filepath.Join(f.work, ".git", "FETCH_HEAD")
	if err := os.WriteFile(head, []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.work, "unsaved"), []byte("work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := f.quiet(t)
	if err := f.repo.FetchBase(ctx, f.baseReq()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", baseRef); got != f.base {
		t.Errorf("the tracking ref = %s, want %s", got, f.base)
	}
	if got := f.quiet(t); got != before {
		t.Errorf("the repository changed:\n%s\n---\n%s", before, got)
	}
	if b, err := os.ReadFile(head); err != nil || string(b) != "kept\n" {
		t.Errorf("FETCH_HEAD = %q, %v", b, err)
	}
}

// A replace ref that would make a tracking ref gone apart look like it is behind GitHub's
// is not believed.
func TestAttackFetchBaseReplaceRef(t *testing.T) {
	ctx := context.Background()
	f := newBase(t)
	old := gitIn(t, f.work, "rev-parse", baseRef)
	tree := gitIn(t, f.work, "rev-parse", "HEAD^{tree}")
	apart := gitIn(t, f.work, "commit-tree", "-m", "apart", tree)
	gitIn(t, f.work, "update-ref", baseRef, apart)
	gitIn(t, f.work, "update-ref", "refs/replace/"+apart, old)
	var s *outbox.FFStop
	if err := f.repo.FetchBase(ctx, f.baseReq()); !errors.As(err, &s) || s.Reason != outbox.FFDiverged {
		t.Errorf("err = %v, want %s", err, outbox.FFDiverged)
	}
	if got := gitIn(t, f.work, "--no-replace-objects", "rev-parse", baseRef); got != apart {
		t.Errorf("the tracking ref moved to %s", got)
	}
}

// Hooks the repository's settings point at do not run.
func TestAttackFetchBaseHooksPath(t *testing.T) {
	ctx := context.Background()
	f := newBase(t)
	dir, marker := filepath.Join(f.root, "hooks-elsewhere"), filepath.Join(f.root, "ran")
	hook(t, dir, "reference-transaction", "touch "+marker)
	gitIn(t, f.work, "config", "core.hooksPath", filepath.Join(dir, "hooks"))
	err := f.repo.FetchBase(ctx, f.baseReq())
	var s *outbox.FFStop
	if err != nil && !errors.As(err, &s) {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook of the repository ran")
	}
}
