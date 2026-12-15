package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the temporary entry of the TUI opened in a repository (openspec/changes/
// cross-repo-first design-inrepo.md 4 章): a .git that is a link, a folder swapped after the
// check, a key that is not its own, a repository registered already by another way in.

// A .git that is a link (to a folder elsewhere) is not an entry: the view is not opened.
func TestHereAttackGitIsALink(t *testing.T) {
	t.Parallel()
	f := published(t)
	s := f.open(t)
	git := filepath.Join(f.repo.Dir, ".git")
	real := git + "-real"
	if err := os.Rename(git, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, git); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(git)
		_ = os.Rename(real, git)
	})
	t.Cleanup(func() { removeReposTOML(t) })
	if cs, err := OpenCrossHere(ctx, f.repo.Dir, s, WithEnv(tenv(t)), f.client()); err == nil {
		t.Errorf("a .git that is a link was taken: key %q", cs.HereKey())
	}
}

// The folder is swapped for another repository (not a link) after opening: not registered,
// and not read as the repository it was.
func TestHereAttackFolderSwappedForAnotherRepo(t *testing.T) {
	t.Parallel()
	f := published(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	key := cs.HereKey()
	git := filepath.Join(key, ".git")
	real := git + "-real"
	if err := os.Rename(git, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, git); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(git)
		_ = os.Rename(real, git)
	})
	if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: key, Name: "hello", GitHub: "octo/hello", Path: key}}); err == nil {
		t.Error("a folder whose .git became a link was registered")
	}
	if cs.HereRegistered() {
		t.Error("registered")
	}
	if r := cs.Here.Peek(ctx, key); r.Status == readmodel.CrossOK {
		t.Errorf("read through a .git that became a link: %+v", r)
	}
}

// Another key is not the temporary entry: nothing of this repository is read by it.
func TestHereAttackOtherKeyIsNotTheEntry(t *testing.T) {
	t.Parallel()
	f := published(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	for _, k := range []string{"", "/", "/nonexistent", cs.HereKey() + "/", cs.HereKey() + "/.git", filepath.Join(cs.HereKey(), "..")} {
		if r := cs.Here.Peek(ctx, k); r.Status == readmodel.CrossOK && len(r.Rows) > 0 {
			t.Errorf("key %q read rows: %+v", k, r)
		}
	}
}

// Opened in a worktree of a repository registered already: the registered key, registered,
// and the registration is the whole one (the other repositories are in it).
func TestHereAttackRegisteredFromAWorktree(t *testing.T) {
	t.Parallel()
	f := published(t)
	key := realDir(t, f.repo.Dir)
	sib := f.sibling(t, "other")
	plain := f.openCross(t)
	if err := plain.Cross.Register(ctx, user, []app.RegisteredRepo{
		{Name: "hello", GitHub: "octo/hello", Path: key},
		{Name: "other", GitHub: "octo/other", Path: realDir(t, sib)},
	}); err != nil {
		t.Fatal(err)
	}
	f.repo.Git("worktree", "add", "-q", "-b", "feat/w2", ".worktrees/feat-w2", "main")
	wt := filepath.Join(f.repo.Dir, ".worktrees", "feat-w2")
	s, err := Open(ctx, wt, append([]Option{WithEnv(tenv(t)), f.client()}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cs := f.openHere(t, wt, s)
	if cs.HereKey() != key || !cs.HereRegistered() {
		t.Errorf("key %q registered %v", cs.HereKey(), cs.HereRegistered())
	}
	reg, err := cs.Here.Registration(ctx)
	if err != nil || len(reg.Repos) != 2 {
		t.Errorf("registration %+v, %v", reg.Repos, err)
	}
}

// A copy of the repository registered (another common directory) is its own repository,
// not the registered one: unregistered, with its own key.
func TestHereAttackCopyOfARegisteredRepoIsAnother(t *testing.T) {
	t.Parallel()
	f := published(t)
	key := realDir(t, f.repo.Dir)
	sib := realDir(t, f.sibling(t, "copy"))
	plain := f.openCross(t)
	if err := plain.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "hello", GitHub: "octo/hello", Path: key}}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, sib, append([]Option{WithEnv(tenv(t)), f.client()}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cs := f.openHere(t, sib, s)
	if cs.HereKey() != sib || cs.HereRegistered() {
		t.Errorf("key %q registered %v", cs.HereKey(), cs.HereRegistered())
	}
}

// Not registered, started in the repository: a (Register) of a path that is not its own
// folder goes through the registration's checks, not the temporary entry's, and the
// temporary entry never writes repos.toml by being read.
func TestHereAttackReadingWritesNothing(t *testing.T) {
	t.Parallel()
	f := published(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	key := cs.HereKey()
	cs.Here.Peek(ctx, key)
	cs.Stamp(key)
	if _, err := os.Lstat(cs.ConfigFile()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml written by reading: %v", err)
	}
	if cs.HereRegistered() {
		t.Error("registered by reading")
	}
}
