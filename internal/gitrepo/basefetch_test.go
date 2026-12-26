package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Fetching a pull request's new base with no one asked (openspec/changes/archive/2026-12-26-send-all
// design-follow.md 2・8 章), on prFixture: GitHub's main is one commit ahead.

const baseRef = "refs/remotes/origin/main"

func (f *prFixture) baseReq() outbox.BaseFetchRequest {
	return outbox.BaseFetchRequest{Remote: "origin", Branch: "main", URL: ffURL, Allowed: ffAllowed, OID: f.base}
}

// newBase is prFixture with a remote origin and its main as last fetched (behind).
func newBase(t *testing.T) *prFixture {
	t.Helper()
	f := newPR(t)
	gitIn(t, f.work, "config", "remote.origin.url", ffURL)
	gitIn(t, f.work, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	gitIn(t, f.work, "update-ref", baseRef, "refs/heads/main")
	return f
}

// quiet is what fetching the base must not change: everything of state but the
// remote-tracking refs.
func (f *prFixture) quiet(t *testing.T) string {
	t.Helper()
	return gitIn(t, f.work, "symbolic-ref", "HEAD") + "\n" + gitIn(t, f.work, "for-each-ref", "refs/heads/", "refs/tags/", "refs/yugao/") +
		"\n" + gitIn(t, f.work, "ls-files", "-s") + "\n" + gitIn(t, f.work, "status", "--porcelain", "--ignored")
}

func TestFetchBaseMovesTheTrackingRefOnly(t *testing.T) {
	ctx := context.Background()
	f := newBase(t)
	// The repository's hooks do not run.
	marker := filepath.Join(f.root, "ran")
	for _, h := range []string{"reference-transaction", "post-merge", "post-checkout", "pre-auto-gc"} {
		hook(t, filepath.Join(f.work, ".git"), h, "touch "+marker)
	}
	before := f.quiet(t)
	if err := f.repo.FetchBase(ctx, f.baseReq()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", baseRef); got != f.base {
		t.Errorf("the tracking ref = %s, want %s", got, f.base)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook of the repository ran")
	}
	if got := f.quiet(t); got != before {
		t.Errorf("the repository changed:\n%s\n---\n%s", before, got)
	}
	// Again, and with the ref past it: left as it is.
	if err := f.repo.FetchBase(ctx, f.baseReq()); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	gitIn(t, f.work, "update-ref", baseRef, f.head)
	if err := f.repo.FetchBase(ctx, f.baseReq()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", baseRef); got != f.head {
		t.Errorf("a ref past GitHub's moved to %s", got)
	}
	// None there: it is made.
	gitIn(t, f.work, "update-ref", "-d", baseRef)
	if err := f.repo.FetchBase(ctx, f.baseReq()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", baseRef); got != f.base {
		t.Errorf("made at %s, want %s", got, f.base)
	}
}

// What stops it writes nothing.
func TestFetchBaseStops(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *prFixture, r *outbox.BaseFetchRequest)
		want outbox.FFReason
	}{
		"a connection's setting in the repository": {func(t *testing.T, f *prFixture, _ *outbox.BaseFetchRequest) {
			gitIn(t, f.work, "config", "core.sshCommand", "touch "+filepath.Join(f.root, "ran")+" #")
		}, outbox.FFNeedsConfirm},
		"a hook in the repository's settings": {func(t *testing.T, f *prFixture, _ *outbox.BaseFetchRequest) {
			gitIn(t, f.work, "config", "hook.x.command", "touch "+filepath.Join(f.root, "ran"))
		}, outbox.FFSettings},
		"GitHub's branch moved": {func(_ *testing.T, f *prFixture, r *outbox.BaseFetchRequest) { r.OID = f.head }, outbox.FFRemoteMoved},
		"the ref went apart": {func(t *testing.T, f *prFixture, _ *outbox.BaseFetchRequest) {
			tree := gitIn(t, f.work, "rev-parse", "HEAD^{tree}")
			gitIn(t, f.work, "update-ref", baseRef, gitIn(t, f.work, "commit-tree", "-m", "apart", tree))
		}, outbox.FFDiverged},
		"the ref names another": {func(t *testing.T, f *prFixture, _ *outbox.BaseFetchRequest) {
			gitIn(t, f.work, "symbolic-ref", baseRef, "refs/heads/main")
		}, outbox.FFUnsafeWorktree},
		"the ref's folder is a link": {func(t *testing.T, f *prFixture, _ *outbox.BaseFetchRequest) {
			dir, out := filepath.Join(f.work, ".git", "refs", "remotes", "origin"), filepath.Join(f.root, "elsewhere")
			if err := os.Rename(dir, out); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(out, dir); err != nil {
				t.Skip("no links here")
			}
		}, outbox.FFUnsafeWorktree},
		"another repository": {func(_ *testing.T, _ *prFixture, r *outbox.BaseFetchRequest) {
			r.Allowed = []string{"https://github.com/octo/other.git"}
		}, outbox.FFNotTheRepository},
	} {
		t.Run(name, func(t *testing.T) {
			f := newBase(t)
			r := f.baseReq()
			tc.set(t, f, &r)
			refs := gitIn(t, f.work, "for-each-ref")
			var s *outbox.FFStop
			if err := f.repo.FetchBase(context.Background(), r); !errors.As(err, &s) || s.Reason != tc.want {
				t.Errorf("err = %v, want %s", err, tc.want)
			}
			if got := gitIn(t, f.work, "for-each-ref"); got != refs {
				t.Errorf("refs moved:\n%s\n---\n%s", refs, got)
			}
			if _, err := os.Stat(filepath.Join(f.root, "ran")); err == nil {
				t.Error("a command of the repository ran")
			}
		})
	}
}

func TestFetchBaseRefusesValuesOfNoForm(t *testing.T) {
	f := newBase(t)
	for name, edit := range map[string]func(*outbox.BaseFetchRequest){
		"remote option":  func(r *outbox.BaseFetchRequest) { r.Remote = "--upload-pack=x" },
		"remote dotdot":  func(r *outbox.BaseFetchRequest) { r.Remote = "../heads" },
		"no remote":      func(r *outbox.BaseFetchRequest) { r.Remote = "" },
		"branch refspec": func(r *outbox.BaseFetchRequest) { r.Branch = "main:refs/heads/main" },
		"branch dotdot":  func(r *outbox.BaseFetchRequest) { r.Branch = "a/../../../heads/main" },
		"not an oid":     func(r *outbox.BaseFetchRequest) { r.OID = "HEAD" },
		"url ext":        func(r *outbox.BaseFetchRequest) { r.URL = "ext::sh -c touch% /tmp/x" },
	} {
		r := f.baseReq()
		edit(&r)
		if err := f.repo.FetchBase(context.Background(), r); err == nil {
			t.Errorf("%s: fetched", name)
		}
	}
}
