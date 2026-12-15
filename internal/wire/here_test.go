package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The cross-repo view of the TUI opened in a repository (openspec/changes/archive/2026-12-15-cross-repo-first
// design-inrepo.md): the temporary entry, the gap's file, the syncs left to the screen.

// openHere is the view of the TUI opened in dir, on s (opened in dir).
func (f *pubFixture) openHere(t *testing.T, dir string, s *Services) *CrossServices {
	t.Helper()
	t.Cleanup(func() { removeReposTOML(t) })
	cs, err := OpenCrossHere(ctx, dir, s, append([]Option{WithEnv(tenv(t)), f.client(), func(o *options) { o.stateDir = f.stateDir }}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func realDir(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func hereRepo(t *testing.T, cs *CrossServices) app.RegisteredRepo {
	t.Helper()
	reg, err := cs.Here.Registration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reg.Repos {
		if r.RepoKey() == cs.HereKey() {
			return r
		}
	}
	t.Fatalf("no %s in %+v", cs.HereKey(), reg.Repos)
	return app.RegisteredRepo{}
}

func TestHereTemporaryEntry(t *testing.T) {
	t.Parallel()
	f := published(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	key := cs.HereKey()
	if key != realDir(t, f.repo.Dir) || cs.HereRegistered() {
		t.Fatalf("key %q registered %v", key, cs.HereRegistered())
	}
	reg, err := cs.Here.Registration(ctx)
	if err != nil || len(reg.Repos) != 1 || reg.Repos[0].RepoKey() != key || reg.Repos[0].GitHub != "octo/hello" {
		t.Fatalf("registration %+v, %v", reg.Repos, err)
	}
	if r := cs.Here.Peek(ctx, key); r.Status != readmodel.CrossOK || len(r.Rows) != 1 || r.Key != key {
		t.Errorf("peek %+v", r)
	}
	if cs.Stamp(key) == "" {
		t.Error("no stamp")
	}
	// Written nowhere.
	if _, err := os.Lstat(cs.ConfigFile()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml: %v", err)
	}
	// a: registered by its folder, the same key.
	if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: key, Name: "hello", GitHub: "octo/hello", Path: key}}); err != nil {
		t.Fatal(err)
	}
	if !cs.HereRegistered() || hereRepo(t, cs).Path != key {
		t.Errorf("not registered after a")
	}
}

// Opened in a worktree under the repository: the repository's key, not the worktree's.
func TestHereInAWorktree(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.repo.Git("worktree", "add", "-q", "-b", "feat/w", ".worktrees/feat-w", "main")
	wt := filepath.Join(f.repo.Dir, ".worktrees", "feat-w")
	s, err := Open(ctx, wt, append([]Option{WithEnv(tenv(t)), f.client()}, f.opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cs := f.openHere(t, wt, s)
	if cs.HereKey() != realDir(t, f.repo.Dir) {
		t.Errorf("key %q", cs.HereKey())
	}
}

// Registered already: its entry's key, and the registration whole.
func TestHereRegistered(t *testing.T) {
	t.Parallel()
	f := published(t)
	s := f.open(t)
	key := realDir(t, f.repo.Dir)
	plain := f.openCross(t)
	if err := plain.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "hello", GitHub: "octo/hello", Path: key}}); err != nil {
		t.Fatal(err)
	}
	cs := f.openHere(t, f.repo.Dir, s)
	if cs.HereKey() != key || !cs.HereRegistered() {
		t.Errorf("key %q registered %v", cs.HereKey(), cs.HereRegistered())
	}
}

// The folder that the registration would not take is not a temporary entry either.
func TestHereRefusesAFolderNotTheUsers(t *testing.T) {
	t.Parallel()
	f := published(t)
	s := f.open(t)
	git := filepath.Join(f.repo.Dir, ".git")
	if err := os.Chmod(git, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(git, 0o755) })
	if _, err := OpenCrossHere(ctx, f.repo.Dir, s, WithEnv(tenv(t)), f.client()); err == nil {
		t.Error("a .git others may write was taken")
	}
}

// Swapped for a link after opening: neither read nor registered.
func TestHereFolderSwappedForALink(t *testing.T) {
	t.Parallel()
	f := published(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	key := cs.HereKey()
	moved := key + "-moved"
	if err := os.Rename(key, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(key)
		_ = os.Rename(moved, key)
	})
	if r := cs.Here.Peek(ctx, key); r.Status != readmodel.CrossUnreadable {
		t.Errorf("peek %+v", r)
	}
	if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: key, Name: "hello", GitHub: "octo/hello", Path: key}}); err == nil {
		t.Error("the link was registered")
	}
	if cs.HereRegistered() {
		t.Error("registered")
	}
}

// The others' pull requests: this repository only, at most once a minute across
// processes, with the queries of the cross-repo view reading it alone.
func TestHereOthersGap(t *testing.T) {
	t.Parallel()
	f := published(t)
	others := f.fake.ServeOthers("me")
	others.Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Title: "見て", Author: "alice", Users: []string{"me"}})
	s := f.open(t)
	first := f.openHere(t, f.repo.Dir, s)
	n0 := len(f.fake.Queries())
	got, err := first.Here.Others(ctx)
	if err != nil || len(got.PRs) != 1 || got.PRs[0].Number != 7 || got.PRs[0].Key != first.HereKey() {
		t.Fatalf("others %+v, %v", got, err)
	}
	n1 := len(f.fake.Queries())
	// Another process within the minute: not read.
	second := f.openHere(t, f.repo.Dir, s)
	var w *app.WaitError
	if _, err := second.Here.Others(ctx); !errors.As(err, &w) || len(f.fake.Queries()) != n1 {
		t.Errorf("again: %v, %d queries", err, len(f.fake.Queries())-n1)
	}
	// The cross-repo view reading this repository alone asks as many.
	if err := first.Here.Register(ctx, user, []app.RegisteredRepo{{Key: first.HereKey(), Name: "hello", GitHub: "octo/hello", Path: first.HereKey()}}); err != nil {
		t.Fatal(err)
	}
	plain := f.openCross(t)
	if _, err := plain.Cross.Others(ctx); err != nil {
		t.Fatal(err)
	}
	if here, cross := n1-n0, len(f.fake.Queries())-n1; here != cross {
		t.Errorf("%d queries here, %d in the cross-repo view", here, cross)
	}
}

// The syncs of the user's own pull requests leave this repository to its screen.
func TestHereSyncOwnLeavesIt(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	cs := f.openHere(t, f.repo.Dir, f.open(t))
	if res, err := cs.Here.SyncOwn(ctx, user, true); err != nil || res.Tried != 0 {
		t.Errorf("not registered: %+v, %v", res, err)
	}
	if err := cs.Here.Register(ctx, user, []app.RegisteredRepo{{Key: cs.HereKey(), Name: "hello", GitHub: "octo/hello", Path: cs.HereKey()}}); err != nil {
		t.Fatal(err)
	}
	if res, err := cs.Here.SyncOwn(ctx, user, true); err != nil || res.Tried != 0 {
		t.Errorf("registered: %+v, %v", res, err)
	}
	// The view of the folder syncs it (what is left out above is this repository alone).
	if res, err := cs.Cross.SyncOwn(ctx, user, true); err != nil || res.Tried != 1 {
		t.Errorf("the view's own: %+v, %v", res, err)
	}
}
