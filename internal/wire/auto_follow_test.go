package wire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The new base is fetched by git (app looks for it on its Git: without it nothing is
// fetched and no error says so).
var _ app.BaseFetcher = (*gitrepo.Repo)(nil)

// Following GitHub with no one asked (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md),
// through the real store, git and reader of GitHub. The rules are tested in internal/app.

// followed is mergeable, registered, once GitHub changed the pull request's base to
// release, which is on GitHub one commit past main and not here at all: what the way under
// a merge leaves. It returns release's head there.
func followed(t *testing.T) (*pubFixture, string) {
	t.Helper()
	f := mergeable(t)
	f.register(t, "octo/hello")
	main := gitRun(t, f.bare, "rev-parse", "refs/heads/main")
	tip := gitRun(t, f.bare, "commit-tree", "-p", main, "-m", "Merged below", main+"^{tree}")
	gitRun(t, f.bare, "update-ref", "refs/heads/release", tip)
	f.toBase("release", tip)
	return f, tip
}

func (f *pubFixture) toBase(base, tip string) {
	f.pulls.SetBase(1, base)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseOID = tip })
}

// here is what of the repository the user has: every branch, HEAD and the work tree.
func (f *pubFixture) here(t *testing.T) string {
	t.Helper()
	return gitRun(t, f.repo.Dir, "for-each-ref", "refs/heads") + "\n" + gitRun(t, f.repo.Dir, "rev-parse", "HEAD") + "\n" +
		gitRun(t, f.repo.Dir, "symbolic-ref", "HEAD") + "\n" + gitRun(t, f.repo.Dir, "status", "--porcelain")
}

func (f *pubFixture) autoFollow(t *testing.T) []app.AutoFollowed {
	t.Helper()
	got, err := f.s.Sync.AutoFollow(ctx, user, []string{f.change})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The whole way: the base is fetched with no hook of the repository run, the change is
// aligned, and the record comes to the overview and to the screen to merge.
func TestAutoFollowThroughTheAdapters(t *testing.T) {
	t.Parallel()
	f, tip := followed(t)
	marker := filepath.Join(t.TempDir(), "ran")
	for _, h := range []string{"reference-transaction", "post-merge", "post-checkout"} {
		p := filepath.Join(f.repo.Dir, ".git", "hooks", h)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if res := f.sync(t); res.BaseMoved == nil {
		t.Fatalf("sync = %+v", res)
	}
	here, from := f.here(t), len(f.fake.Queries())
	os.Remove(marker) // (of the refs a sync keeps, if any: what is looked at is the alignment's)
	got := f.autoFollow(t)
	if len(got) != 1 || !got[0].Aligned || got[0].From != "main" || got[0].To != "release" || got[0].Mixed {
		t.Fatalf("followed = %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook of the repository ran")
	}
	if now := f.here(t); now != here {
		t.Errorf("the user's branches or work tree moved:\n%s\n---\n%s", here, now)
	}
	noMutations(t, f, from)
	if got := gitRun(t, f.repo.Dir, "rev-parse", "refs/remotes/origin/release"); got != tip {
		t.Errorf("origin/release = %s, want %s", got, tip)
	}
	// Another process: signed, nothing moved, and the record on both screens.
	if res := f.sync(t); res.BaseMoved != nil || res.PR == nil {
		t.Errorf("the next sync = %+v", res)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil || ov.Base != "release" || len(ov.Followed) != 1 || ov.Followed[0].From != "main" || ov.Followed[0].To != "release" || ov.Followed[0].At.IsZero() {
		t.Errorf("overview = %s %+v, %v", ov.Base, ov.Followed, err)
	}
	if pv := f.prepareMerge(t); pv.Base != "release" || pv.BaseFollowed == nil || pv.BaseFollowed.From != "main" || pv.BaseFollowed.ID != ov.Followed[0].ID {
		t.Errorf("merge = %s %+v", pv.Base, pv.BaseFollowed)
	}
}

// A setting of the repository's for the connection is not used with no one asked: nothing
// is fetched, nothing aligned, and why is said.
func TestAutoFollowUsesNoSettingOfTheRepository(t *testing.T) {
	t.Parallel()
	f, _ := followed(t)
	f.sync(t)
	marker := filepath.Join(t.TempDir(), "ran")
	gitRun(t, f.repo.Dir, "config", "core.sshCommand", "touch '"+marker+"' #")
	refs := gitRun(t, f.repo.Dir, "for-each-ref")
	got := f.autoFollow(t)
	if len(got) != 1 || got[0].Aligned || got[0].Err == nil {
		t.Fatalf("followed = %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the repository's command ran")
	}
	if now := gitRun(t, f.repo.Dir, "for-each-ref"); now != refs {
		t.Errorf("refs moved:\n%s\n---\n%s", refs, now)
	}
	if c, err := f.s.Query.Summary(ctx, user, f.change); err != nil || c.Base != "main" {
		t.Errorf("base = %s, %v", c.Base, err)
	}
}

// Not registered, or registered as another: nothing is signed. The agents' process has no
// key, and no way in.
func TestAutoFollowNeedsTheRegistration(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.register(t, "octo/other")
	f.toBase("release", gitRun(t, f.bare, "rev-parse", "refs/heads/main"))
	f.sync(t)
	if got := f.autoFollow(t); len(got) != 1 || got[0].Aligned || got[0].Err == nil {
		t.Errorf("followed = %+v", got)
	}
	if _, err := f.openMCP(t).Sync.AutoFollow(ctx, user, []string{f.change}); err == nil {
		t.Error("the agents' process may")
	}
	if _, err := f.s.Sync.AutoFollow(ctx, mcp, []string{f.change}); err == nil {
		t.Error("an agent may")
	}
	if c, err := f.s.Query.Summary(ctx, user, f.change); err != nil || c.Base != "main" {
		t.Errorf("base = %s, %v", c.Base, err)
	}
}

// As GitHub does with a stack once its lower layer went in: the base changes first, and the
// head is stacked again a few seconds later. Read in between, the base is aligned with the
// earlier head; the next sync has GitHub's new head and says the heads went apart, and the
// user's branch is as it was throughout.
func TestAutoFollowReadBetweenBaseAndHead(t *testing.T) {
	t.Parallel()
	f, tip := followed(t)
	here := f.here(t)
	f.sync(t)
	if got := f.autoFollow(t); len(got) != 1 || !got[0].Aligned {
		t.Fatalf("followed = %+v", got)
	}
	old := f.repo.OID("feat/x")
	again := gitRun(t, f.bare, "commit-tree", "-p", tip, "-m", "Stacked again", old+"^{tree}")
	gitRun(t, f.bare, "update-ref", "refs/heads/feat/x", again)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = again })
	if res := f.sync(t); res.BaseMoved != nil || res.PR == nil || res.PR.GitHubHeadOID != again {
		t.Errorf("the next sync = %+v", res)
	}
	h, err := f.s.Sync.HeadRelation(ctx, f.change)
	if err != nil || h.GitHubOID != again || h.LocalOID != old {
		t.Errorf("heads = %+v, %v", h, err)
	}
	if got := f.autoFollow(t); len(got) != 0 {
		t.Errorf("followed again = %+v", got)
	}
	if now := f.here(t); now != here {
		t.Errorf("the user's branches or work tree moved:\n%s\n---\n%s", here, now)
	}
}
