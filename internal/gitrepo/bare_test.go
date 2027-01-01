package gitrepo

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The forms of openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 0 章.
var bareForms = map[string]int{
	"P/.git":   gitfixture.FormDotGit,
	"P/.bare":  gitfixture.FormDotBare,
	"name.git": gitfixture.FormNameGit,
}

// A worktree of a bare repository opens, whatever the form, and reads the bare
// repository as its common directory; the bare repository itself is refused (ErrBare),
// and a plain repository's .git is refused without saying bare (design-bare.md 4.1).
func TestOpenBareForms(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			for _, wt := range []*gitfixture.Repo{b.Main, b.Feature} {
				r, err := Open(ctx, osEnv, wt.Dir)
				if err != nil {
					t.Fatalf("Open(%s) = %v", wt.Dir, err)
				}
				if r.CommonDir().String() != b.Common || !r.Bare() {
					t.Errorf("Open(%s): common %s bare %v, want %s", wt.Dir, r.CommonDir().String(), r.Bare(), b.Common)
				}
			}
			if br, err := Open(ctx, osEnv, b.Feature.Dir); err == nil {
				if got, err := br.CurrentBranch(ctx); err != nil || got != "feat/x" {
					t.Errorf("CurrentBranch = %q, %v", got, err)
				}
			}
			if _, err := Open(ctx, osEnv, b.Common); !errors.Is(err, ErrBare) {
				t.Errorf("Open(bare) = %v, want ErrBare", err)
			}
			if loc, err := Locate(ctx, osEnv, b.Common); err != nil || !loc.Bare || loc.Common.String() != b.Common {
				t.Errorf("Locate(bare) = %+v, %v", loc, err)
			}
			if loc, err := Locate(ctx, osEnv, b.Main.Dir); err != nil || loc.Bare || loc.Top.String() != b.Main.Dir || loc.Common.String() != b.Common {
				t.Errorf("Locate(worktree) = %+v, %v", loc, err)
			}
		})
	}
	r := gitfixture.New(t)
	if _, err := Open(ctx, osEnv, filepath.Join(r.Dir, ".git")); errors.Is(err, ErrBare) {
		t.Errorf("Open(.git) = %v, want no ErrBare", err)
	}
	if o, err := Open(ctx, osEnv, r.Dir); err != nil || o.Bare() {
		t.Errorf("Open(plain) = %v, %v", o, err)
	}
}

// Another person's pull request is fetched from a worktree of a bare repository of forms 2
// and 3 (form 1 is wire's TestMCPRegisteredBareWorktreesAndMatching): its refs are in the
// bare repository, read alike from the other worktree, and no worktree moves.
func TestFetchPRBareForms(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]int{"P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, form)
			gh := filepath.Join(t.TempDir(), "gh.git")
			gitIn(t, filepath.Dir(gh), "init", "-q", "--bare", gh)
			gitIn(t, b.Main.Dir, "push", "-q", gh, "main")
			other := filepath.Join(t.TempDir(), "other")
			gitIn(t, filepath.Dir(other), "clone", "-q", gh, other)
			gitIn(t, other, "switch", "-q", "-c", "fix")
			writeFile(t, filepath.Join(other, "pr.txt"), "pr\n")
			gitIn(t, other, "add", "pr.txt")
			head := commit(t, other, "PR commit")
			gitIn(t, other, "push", "-q", "origin", "fix:refs/pull/7/head")
			base := b.Main.OID("main")
			for _, dir := range []string{b.Common, b.Feature.Dir} {
				RedirectRepoForTests(t, dir, ffURL, gh)
			}
			feat, main := b.Feature.Head(), b.Main.Head()
			r, err := Open(ctx, osEnv, b.Feature.Dir)
			if err != nil {
				t.Fatal(err)
			}
			req := outbox.PRFetchRequest{Number: 7, URL: ffURL, Allowed: ffAllowed, HeadOID: head, BaseOID: base, BaseRef: "main"}
			if err := r.FetchPR(ctx, req); err != nil {
				t.Fatalf("FetchPR = %v", err)
			}
			if got := strings.TrimSpace(b.Git("rev-parse", "refs/yugao/pr/7/head")); got != head {
				t.Errorf("head ref = %s, want %s", got, head)
			}
			if got := strings.TrimSpace(b.Main.Git("rev-parse", "refs/yugao/pr/7/base")); got != base {
				t.Errorf("base ref from the other worktree = %s, want %s", got, base)
			}
			if b.Feature.Head() != feat || b.Main.Head() != main {
				t.Error("a worktree moved")
			}
		})
	}
}

// The default branch of a bare repository without refs/remotes/origin/HEAD is the one its
// own HEAD points at, not "main" (design-bare.md 4.4); a plain repository without
// remote-tracking refs still says "main".
func TestDefaultBranchBare(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	b.Git("branch", "trunk", "main")
	b.Git("symbolic-ref", "HEAD", "refs/heads/trunk")
	r, err := Open(ctx, osEnv, b.Feature.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.DefaultBranch(ctx, "origin"); got != "trunk" {
		t.Errorf("DefaultBranch = %q, want trunk", got)
	}
	// The worktree's own HEAD (feat/x) is not read.
	if got := r.DefaultBranch(ctx, ""); got != "trunk" {
		t.Errorf("DefaultBranch(no remote) = %q, want trunk", got)
	}
	// refs/remotes/origin/HEAD, when there is one, is still first.
	b.Git("update-ref", "refs/remotes/origin/dev", "main")
	b.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/dev")
	if got := r.DefaultBranch(ctx, "origin"); got != "dev" {
		t.Errorf("DefaultBranch(origin/HEAD) = %q, want dev", got)
	}
	// A HEAD that names no safe branch is not taken.
	b.Git("symbolic-ref", "-d", "refs/remotes/origin/HEAD")
	b.Git("symbolic-ref", "HEAD", "refs/tags/x")
	if got := r.DefaultBranch(ctx, "origin"); got != "main" {
		t.Errorf("DefaultBranch(HEAD a tag) = %q, want main", got)
	}

	p := gitfixture.New(t)
	p.Git("branch", "-m", "main", "trunk")
	pr, err := Open(ctx, osEnv, p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := pr.DefaultBranch(ctx, "origin"); got != "main" {
		t.Errorf("DefaultBranch(plain) = %q, want main", got)
	}
}

// LocalBase is true for a bare repository cloned as git clone --bare clones (no fetch
// refspec), false once one is added and for a plain repository (design-bare.md 4.4).
func TestLocalBase(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	r, err := Open(ctx, osEnv, b.Main.Dir)
	if err != nil {
		t.Fatal(err)
	}
	is := func(r *Repo, what, remote string, want bool) {
		t.Helper()
		if got, err := r.LocalBase(ctx, remote); err != nil || got != want {
			t.Errorf("LocalBase(%s) = %v, %v, want %v", what, got, err, want)
		}
	}
	is(r, "clone --bare", "origin", true)
	is(r, "no remote", "", false)
	is(r, "a remote of no form", "-x", false)
	b.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	is(r, "with refspec", "origin", false)
	p := gitfixture.New(t)
	pr, err := Open(ctx, osEnv, p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	is(pr, "plain", "origin", false)
}

// The base of a bare repository without remote-tracking refs is read from the local
// branch (design-bare.md 4.4).
func TestMergeBaseBareLocal(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	b.Feature.Write("f.txt", "f\n")
	head := b.Feature.Commit("feature")
	r, err := Open(ctx, osEnv, b.Feature.Dir)
	if err != nil {
		t.Fatal(err)
	}
	mb, err := r.MergeBase(ctx, "origin", "main", head)
	if err != nil || mb != b.Origin.OID("main") {
		t.Errorf("MergeBase = %s, %v, want %s", mb, err, b.Origin.OID("main"))
	}
}

// In a bare repository without remote-tracking refs, the base a pull request is made on
// (TrackingOID) and the review's merge-base read the local branch, also when a push left
// a refs/remotes/origin/<base> behind that no fetch moves (design-bare.md 4.4).
func TestTrackingOIDBareLocal(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	r, err := Open(ctx, osEnv, b.Feature.Dir)
	if err != nil {
		t.Fatal(err)
	}
	main := b.Origin.OID("main")
	if oid, ok, err := r.TrackingOID(ctx, "origin", "main"); err != nil || !ok || oid != main {
		t.Errorf("TrackingOID = %s, %v, %v, want %s", oid, ok, err, main)
	}
	b.Feature.Write("f.txt", "f\n")
	head := b.Feature.Commit("feature")
	b.Git("update-ref", "refs/remotes/origin/main", head) // stale, left by a push
	if oid, _, _ := r.TrackingOID(ctx, "origin", "main"); oid != main {
		t.Errorf("TrackingOID read the stale remote-tracking ref: %s", oid)
	}
	if mb, err := r.MergeBase(ctx, "origin", "main", head); err != nil || mb != main {
		t.Errorf("MergeBase = %s, %v, want %s", mb, err, main)
	}
	// With a fetch refspec, the remote-tracking ref is read again.
	b.Git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if oid, ok, _ := r.TrackingOID(ctx, "origin", "main"); !ok || oid != head {
		t.Errorf("TrackingOID(refspec) = %s, %v, want %s", oid, ok, head)
	}
}

// git worktree list of a bare repository has the bare repository's own entry (no branch):
// it is passed over, and each branch is found in its worktree (design-bare.md 4.3).
func TestBranchWorktreeBare(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	r, err := Open(ctx, osEnv, b.Main.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for branch, want := range map[string]string{"main": b.Main.Dir, "feat/x": b.Feature.Dir} {
		wt, err := r.BranchWorktree(ctx, branch)
		if err != nil || !wt.CheckedOut || wt.Path != want {
			t.Errorf("BranchWorktree(%s) = %+v, %v, want %s", branch, wt, err, want)
		}
	}
	b.Git("branch", "other", "main")
	if wt, err := r.BranchWorktree(ctx, "other"); err != nil || wt.CheckedOut {
		t.Errorf("BranchWorktree(other) = %+v, %v", wt, err)
	}
}
