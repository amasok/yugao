package gitrepo

import (
	"context"
	"testing"
)

func TestTrackingAndAhead(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	first := gitIn(t, work, "rev-parse", "main")
	r, err := Open(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := r.TrackingOID(ctx, "origin", "main"); err != nil || ok {
		t.Errorf("no tracking ref: ok=%v err=%v", ok, err)
	}
	gitIn(t, work, "update-ref", "refs/remotes/origin/main", first)
	if oid, ok, err := r.TrackingOID(ctx, "origin", "main"); err != nil || !ok || oid != first {
		t.Errorf("TrackingOID = %s %v %v", oid, ok, err)
	}
	gitIn(t, work, "checkout", "-q", "main")
	commit(t, work, "second")
	commit(t, work, "third")
	if a, b, ok, err := r.Ahead(ctx, "main", first); err != nil || !ok || a != 2 || b != 0 {
		t.Errorf("Ahead = %d %d %v %v", a, b, ok, err)
	}
	if _, _, ok, err := r.Ahead(ctx, "none", first); err != nil || ok {
		t.Errorf("no such branch: %v %v", ok, err)
	}
	if _, _, err := r.TrackingOID(ctx, "-x", "main"); err == nil {
		t.Error("a remote starting with '-'")
	}
}

// A test's redirect makes a github.com URL push to a folder; without it the same URL
// would be the real GitHub's.
func TestRedirectForTests(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	localRemotes = false // only the redirect lets the folder be used
	const u = "https://github.com/octo/hello.git"
	RedirectForTests(t, u, bare)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	if err := Push(ctx, work, u, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got, found, err := LsRemote(ctx, work, u, "feat/x"); err != nil || !found || got != oid {
		t.Errorf("LsRemote = %s %v %v", got, found, err)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != oid {
		t.Errorf("the bare repository has %s", got)
	}
	if testTarget("https://github.com/octo/other.git") != "https://github.com/octo/other.git" {
		t.Error("another URL was redirected")
	}
}
