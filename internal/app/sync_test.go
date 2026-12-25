package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章) on the
// ports' fakes and the real store: a change published as pull request #1, reviewed on
// GitHub, synced by the TUI and by the MCP server.

func TestSyncCopiesTheReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	res, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh || !res.Complete || res.NewThreads != 1 || res.NewComments != 3 || res.PR == nil || res.PR.State != "OPEN" ||
		res.PR.ReviewDecision != "CHANGES_REQUESTED" || res.PR.Checks.State != "FAILURE" || len(res.PR.Checks.Failing) != 1 {
		t.Fatalf("sync = %+v (pr %+v)", res, res.PR)
	}
	// The user sees the GitHub threads (the line one and the conversation), the comments
	// cleaned (the store's reading) and new.
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	var line, conv *readmodel.Thread
	for i := range ov.Threads {
		th := &ov.Threads[i]
		if !th.IsGitHub() {
			continue
		}
		switch th.GitHub.Subject {
		case string(review.SubjectLine):
			line = th
		case string(review.SubjectConversation):
			conv = th
		}
	}
	if line == nil || conv == nil {
		t.Fatalf("threads = %+v", ov.Threads)
	}
	if line.Anchor == nil || line.Anchor.Path != "a.go" || line.Anchor.Line != 2 || len(line.Comments) != 1 {
		t.Errorf("line thread = %+v", line)
	}
	c := line.Comments[0]
	if strings.ContainsAny(string(c.Body), "\x1b\x07") || !c.External || !c.New || c.GitHub == nil || !c.GitHub.Insider ||
		c.Author != "github:rev" || !strings.HasPrefix(string(c.GitHub.URL), "https://github.com/octo/hello/pull/1#discussion_r") {
		t.Errorf("comment = %+v (%+v)", c, c.GitHub)
	}
	if len(conv.Comments) != 2 {
		t.Errorf("conversation = %+v", conv.Comments)
	}
	if ov.GH == nil || ov.GH.State != "OPEN" || ov.GH.Threads != 2 || ov.GH.Awaiting != 1 || ov.GH.New != 2 {
		t.Errorf("board = %+v", ov.GH)
	}
	if ov.PR == nil || ov.PR.NotHanded != 2 {
		t.Errorf("pr = %+v", ov.PR)
	}
	// The local counts do not count GitHub's threads.
	if ov.Unresolved != 0 || ov.NeedsAgent != 0 {
		t.Errorf("local counts = %d unresolved, %d needs agent", ov.Unresolved, ov.NeedsAgent)
	}
	// Agents see none of it: nothing was handed off.
	for _, by := range []actor.Actor{pubAgent, syncMCP} {
		ths, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		if len(ths) != 0 {
			t.Errorf("%s sees %+v", by, ths)
		}
	}
	// A second sync (another process) changes nothing.
	if res := f.syncNow(t); res.NewThreads != 0 || res.NewComments != 0 {
		t.Fatalf("again = %+v", res)
	}
}

// The user's syncs in one process are 10 seconds apart unless forced (design.md 2.1).
func TestSyncUserGap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	before := f.gh.asked()
	res, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{})
	if err != nil || !res.Skipped || res.Fresh || res.PR == nil {
		t.Fatalf("again = %+v, %v", res, err)
	}
	if f.gh.asked() != before {
		t.Error("GitHub was asked again within 10 seconds")
	}
	if res, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); err != nil || !res.Fresh {
		t.Errorf("forced = %+v, %v", res, err)
	}
	f.clock.add(syncGap)
	if res, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil || !res.Fresh {
		t.Errorf("10 seconds later = %+v, %v", res, err)
	}
}

func TestSyncFromTheMCPServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	m := f.mcp(fakeLinks{})
	res, err := m.SyncPR(ctx, syncMCP, f.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh || res.NewThreads != 1 || res.NotHanded != 2 || f.agents.taken() != 1 {
		t.Fatalf("sync = %+v (taken %d)", res, f.agents.taken())
	}
	// The result has numbers and the pull request's state: no one's text.
	b, _ := json.Marshal(res)
	for _, w := range []string{"直して", "coverage", "two より", `"rev"`, "github:rev", "ci-bot"} {
		if strings.Contains(string(b), w) {
			t.Errorf("result has %q: %s", w, b)
		}
	}
	// Within 60 seconds GitHub is not asked again, by this process or another (the store's
	// synced_at), nor is the hour's count taken; a forced sync of an agent is not forced.
	before := f.gh.asked()
	for _, s := range []*Sync{m, f.mcp(fakeLinks{})} {
		for _, opt := range []SyncOptions{{}, {Force: true}} {
			res, err = s.SyncPR(ctx, syncMCP, f.change, opt)
			if err != nil || res.Fresh || res.RetryAfterSec <= 0 || res.RetryAfterSec > 60 {
				t.Fatalf("again = %+v, %v", res, err)
			}
		}
	}
	if f.gh.asked() != before || f.agents.taken() != 1 {
		t.Errorf("GitHub was asked again within 60 seconds (taken %d)", f.agents.taken())
	}
	// 60 seconds after: it reads again.
	f.clock.add(agentSyncGap)
	if res, err := m.SyncPR(ctx, syncMCP, f.change, SyncOptions{}); err != nil || !res.Fresh {
		t.Errorf("60 seconds later = %+v, %v", res, err)
	}
	// The CLI may not sync (its sync has no agents' counter).
	if _, err := f.sync.SyncPR(ctx, pubAgent, f.change, SyncOptions{}); !errors.Is(err, actor.ErrNoSyncFromCLI) {
		t.Errorf("agent:cli: %v", err)
	}
	// The sync wrote nothing to GitHub.
	if f.remote.writes() != 2 { // the push and the create of the publishing
		t.Errorf("writes = %d", f.remote.writes())
	}
}

// A link rewritten in the store (from a sandbox) is not synced, by anyone.
func TestSyncRefusesAnUnsignedLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	f.gh.pulls[2] = f.pull(2, "feat/x")
	f.sqlExec(t, `UPDATE changes SET pr_number = 2 WHERE id = ?`, f.change)
	before := f.gh.asked()
	for by, s := range map[actor.Actor]*Sync{pubUser: f.tui(), syncMCP: f.mcp(fakeLinks{})} {
		if _, err := s.SyncPR(ctx, by, f.change, SyncOptions{}); !errors.Is(err, review.ErrLinkUnverified) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if f.gh.asked() != before {
		t.Error("GitHub was asked for an unsigned link")
	}
	// Signed but not checking out: the list and the overview say so, and L may link the
	// change again (to pull request #1, of its branch).
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil || ov.GH == nil || !ov.GH.LinkUnverified {
		t.Fatalf("overview = %+v, %v", ov.GH, err)
	}
	f.gh.prs = []review.OpenPR{{NodeID: "PR_1", Number: 1, Head: "feat/x", Base: "main", ByViewer: true}}
	found, err := f.sync.FindLink(ctx, pubUser, f.change)
	if err != nil || len(found.Choices) != 1 || !found.Published || found.Choices[0].Blocked != "" {
		t.Fatalf("B = %+v, %v", found, err)
	}
	cand := found.Choices[0].Candidate
	if cand.PR.Number != 1 || cand.Repo != "octo/hello" {
		t.Fatalf("B = %+v", cand)
	}
	if got := f.gh.got; got.owner != "octo" || got.name != "hello" || got.head != "feat/x" {
		t.Errorf("OpenPRsOfHead(%+v)", got)
	}
	if _, err := f.sync.LinkPR(ctx, pubUser, cand); err != nil {
		t.Fatal(err)
	}
	if ov, _ := f.query.Overview(ctx, pubUser, f.change); ov.GH == nil || ov.GH.LinkUnverified {
		t.Errorf("after L: %+v", ov.GH)
	}
}
