package wire

import (
	"os"
	"path/filepath"
	"testing"
)

// A layer whose branch moves while the one below is sent does not go: each is compared
// again right before it is sent, not only all of them at the start.
func TestPublishLayersChangedWhileSending(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 2, nil)
	// GitHub taking feat/x is when feat/y moves, to a commit not approved.
	hook := "#!/bin/sh\nunset $(git rev-parse --local-env-vars)\n" +
		"[ \"$1\" != refs/heads/feat/x ] || git -C '" + f.repo.Dir + "' update-ref refs/heads/feat/y " + f.repo.OID("feat/z") + "\n"
	if err := os.WriteFile(filepath.Join(f.bare, "hooks", "post-update"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if f.repo.OID("feat/y") != f.repo.OID("feat/z") {
		t.Fatal("feat/y did not move during the send")
	}
	if o := f.opOf(t, 2); o.State != "held" {
		t.Errorf("op = %+v", o)
	}
	if _, ok := f.remoteOID("feat/y"); ok || f.made() != "#1 x>main" {
		t.Errorf("the layer above went: %s", f.made())
	}
}

// A layer whose review was asked for is not asked again when the send goes on after a stop
// above it.
func TestPublishLayersReviewAskedOnce(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.knows("octocat")
	f.pulls.Collaborators("octocat")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.ids[0], []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	f.approveLayers(t, 2, nil)
	f.refusePush(t, "feat/y")
	f.send(t)
	if n := len(f.pulls.Writes()); n != 1 || f.made() != "#1 x>main" {
		t.Fatalf("before going on: asked %d times, made %s", n, f.made())
	}
	f.allowPush(t)
	if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); res.Stopped != "" || f.made() != "#1 x>main #2 y>x" {
		t.Fatalf("send = %+v, made %s", res, f.made())
	}
	if w := f.pulls.Writes(); len(w) != 1 {
		t.Errorf("asked %d times: %v", len(w), w)
	}
}
