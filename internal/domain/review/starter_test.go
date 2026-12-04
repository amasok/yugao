package review

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// Only the one who started a GitHub thread resolves it (openspec/changes/archive/2026-12-04-review-response
// design.md 5.3, Issue #23).

func TestStartedBy(t *testing.T) {
	local := Comment{ID: "cm_l", Author: actor.UserTUI, State: SentLocal, Origin: OriginLocal, CreatedAt: r0.Add(-time.Minute)}
	for name, tc := range map[string]struct {
		cs     []Comment
		viewer string
		want   bool
	}{
		"the viewer's first":            {[]Comment{ghc("me", 0, nil), ghc("rev", 1, nil)}, "me", true},
		"in another case":               {[]Comment{ghc("Me", 0, nil)}, "me", true},
		"another's first":               {[]Comment{ghc("rev", 0, nil), ghc("me", 1, nil)}, "me", false},
		"the oldest, not the first row": {[]Comment{ghc("me", 2, nil), ghc("rev", 1, nil)}, "me", false},
		"a local comment is not GitHub": {[]Comment{local, ghc("rev", 0, nil)}, "me", false},
		"no viewer read yet":            {[]Comment{ghc("me", 0, nil)}, "", false},
		"no comment":                    {nil, "me", false},
	} {
		if got := StartedBy(tc.cs, tc.viewer); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	read := GHThreadRead{Starter: actor.Actor("github:me")}
	if !read.StartedBy("ME") || read.StartedBy("rev") || read.StartedBy("") {
		t.Error("GHThreadRead.StartedBy")
	}
	if (GHThreadRead{}).StartedBy("me") {
		t.Error("a thread with no starter read is the viewer's")
	}
}

func TestResolveOnSendOnlyTheStarter(t *testing.T) {
	th := ghThread()
	if err := th.SetResolveOnSend(true, false, r0); err != ErrNotStarter {
		t.Fatalf("another's thread: %v", err)
	}
	if th.ResolveOnSend {
		t.Fatal("chosen on another's thread")
	}
	if err := th.SetResolveOnSend(true, true, r0); err != nil || !th.ResolveOnSend {
		t.Fatalf("the viewer's thread: %v %v", err, th.ResolveOnSend)
	}
	// Turning it off is always allowed (a choice written into the store is cleared).
	if err := th.SetResolveOnSend(false, false, r0); err != nil || th.ResolveOnSend {
		t.Fatalf("off: %v %v", err, th.ResolveOnSend)
	}
}

// A choice to resolve the store has for another's thread (one written into it) counts for
// nothing: the thread still waits for the agent.
func TestResolvesOnSendNeedsTheStarter(t *testing.T) {
	th := ghThread()
	th.ResolveOnSend = true
	others := []Comment{ghc("rev", 0, nil)}
	side := GHSide{Viewer: "me"}
	if ResolvesOnSend(th, others, "me") {
		t.Error("resolves another's thread")
	}
	if !NeedsAgentGH(th, others, side) {
		t.Error("another's thread with a written choice does not wait for the agent")
	}
	mine := []Comment{ghc("me", 0, nil), ghc("rev", 1, nil)}
	if !ResolvesOnSend(th, mine, "me") {
		t.Error("does not resolve the viewer's thread")
	}
	if NeedsAgentGH(th, mine, side) {
		t.Error("the viewer's thread chosen to resolve waits for the agent")
	}
}
