package wire

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/testenv"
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
	testenv.WriteScript(t, filepath.Join(f.bare, "hooks", "post-update"), hook)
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

// The account of gh is another than the one approved with: not even the branch is pushed,
// which GitHub's API has no say in.
func TestPublishLayersAnotherAccount(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 2, nil)
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	if o := f.opOf(t, 1); o.State != "held" {
		t.Errorf("op = %+v", o)
	}
	if _, ok := f.remoteOID("feat/x"); ok || f.made() != "" {
		t.Errorf("sent as another account: made %q", f.made())
	}
}

// The operation's row written after the push of a layer, while GitHub makes its pull
// request: the layer is not linked, and none above it goes.
func TestPublishLayersRowWrittenWhileSending(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]string{
		"signature": `signature = '` + strings.Repeat("0", 64) + `'`,
		"state":     `state = 'held'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			db := f.rawDB(t)
			var wrote atomic.Bool
			// Asked by GitHub's create, of the branch pushed for it.
			f.pulls.Branches(func(head string) bool {
				if _, ok := f.remoteOID(head); !ok {
					return false
				}
				if head == "feat/x" && !wrote.Swap(true) {
					if _, err := db.ExecContext(ctx, `UPDATE outbox SET `+set+` WHERE kind = 'publish_stack'`); err != nil {
						t.Error(err)
					}
				}
				return true
			})
			res, err := f.s.Publish.Send(ctx)
			if !wrote.Load() {
				t.Fatalf("nothing was written after the push: %+v, %v", res, err)
			}
			if len(res.Published) != 0 {
				t.Errorf("published %+v", res.Published)
			}
			if got := f.changeStates(t); got != "open,open,open" {
				t.Errorf("changes = %s", got)
			}
			if _, ok := f.remoteOID("feat/y"); ok {
				t.Error("the layer above was pushed")
			}
		})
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
