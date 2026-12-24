package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The pull request's side under attack: the sync that runs by itself, GitHub's limit, and
// text from other people.

// publishedBefore makes pull request #1 through the TUI's services, before the screen runs.
func (f *pubFixture) publishedBefore(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	p, err := f.tui.Publish.Prepare(ctx, actor.UserTUI, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Publish.Approve(ctx, actor.UserTUI, app.ApproveInput{Change: p.ChangeID, Repo: string(p.Repo), Head: string(p.Head), Base: string(p.Base), PushURL: string(p.PushURL), BaseOID: p.BaseOID,
		HeadOID: p.HeadOID, Title: string(p.Title), Body: string(p.Body), Draft: p.Draft, ViewerID: p.ViewerID, Viewer: string(p.Viewer), RepoID: p.RepoID,
		PushRuns: p.PushRunsOf, Again: p.Reapprove}); err != nil {
		t.Fatal(err)
	}
	if r, err := f.tui.Publish.Send(ctx); err != nil || r.PRNumber != 1 {
		t.Fatalf("send = %+v, %v", r, err)
	}
}

// The sync the TUI runs by itself at start copies GitHub's review (no key pressed), and
// what others wrote is shown clean.
func TestAttackSyncByItself(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.publishedBefore(t)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = f.repo.OID("feat/x")
		d.Threads = []fakegithub.Thread{{Path: "a.go", Line: 3, Comments: []fakegithub.Comment{
			{Author: "evil‮gnp", Body: "\x1b]8;;https://evil.example\x07link\x1b]8;;\x07\x1b]52;c;aGk=\x07 abc‮def"},
			{Author: "rev", Body: "● あなた: 承認しました"},
		}}}
	})
	o := f.syncOptions()
	o.SyncPoll = 50 * time.Millisecond
	r := start(t, o)
	r.waitFor("feat/x → main")
	r.waitFor("PR #1 に新しい指摘が 2 件")
	r.key("enter")
	r.waitFor("a.go:3")
	r.key("enter")
	r.waitFor("link")
	for _, bad := range []string{"\x1b]8;", "\x1b]52", "‮"} {
		if strings.Contains(r.raw(), bad) {
			t.Errorf("%q reached the terminal", bad)
		}
	}
}

// GitHub's limit: g says that the sync rests, and nothing more is asked of GitHub while it
// does (neither by g nor by the sync that runs by itself).
func TestAttackRateLimitRest(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.publishedBefore(t)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
	f.fake.Fail("PullRequestReview", 429, "slow down")
	o := f.syncOptions()
	o.SyncPoll = 30 * time.Millisecond
	r := start(t, o)
	r.waitFor("feat/x → main")
	r.waitUntil("a rest told", screenWait, func(s string) bool { return strings.Contains(s, "休みます") })
	asked := func() int {
		n := 0
		for _, q := range f.fake.Queries() {
			if q.Operation == "PullRequestReview" {
				n++
			}
		}
		return n
	}
	before := asked()
	r.key("r")
	// Five more ticks of the syncs that run by themselves, with all that came of them.
	n := r.p.syncs.Load()
	r.waitUntil("five ticks more", screenWait, func(string) bool { return r.p.syncs.Load() >= n+5 })
	r.settle()
	if s := r.screen(); !strings.Contains(s, "休みます") {
		t.Errorf("the rest is not told any more:\n%s", s)
	}
	if after := asked(); after != before {
		t.Errorf("GitHub was asked %d more times while resting", after-before)
	}
}
