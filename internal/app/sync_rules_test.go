package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The rules of the sync (openspec/changes/archive/2026-12-04-review-response design.md
// 2.1, 2.4, 10 章) on the ports' fakes and the real store.

// An edited comment gets its new body and is new again; a resolved thread is resolved
// here, and open again when it is reopened on GitHub.
func TestSyncEditedAndResolved(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	f.syncNow(t)
	if err := f.sync.MarkSeen(context.Background(), pubUser, f.line(t).ID); err != nil {
		t.Fatal(err)
	}
	f.edit(1, func(r *review.PRRead) {
		r.Threads[0].Comments[0].Body = "書き直した"
		r.Threads[0].Comments[0].EditedAt = ghAt(30)
		r.Threads[0].Resolved = true
	})
	f.syncNow(t)
	line := f.line(t)
	if c := line.Comments[0]; c.Body != "書き直した" || !c.New || !c.GitHub.Edited || line.State != "resolved" {
		t.Fatalf("thread = %+v (%+v)", line, line.Comments[0])
	}
	f.edit(1, func(r *review.PRRead) { r.Threads[0].Resolved = false })
	f.syncNow(t)
	if th := f.line(t); th.ID != line.ID || th.State != "open" {
		t.Errorf("reopened on GitHub: %+v", th)
	}
}

// A thread no longer on GitHub is marked gone and keeps its comments; a comment of the
// conversation no longer there is removed.
func TestSyncGone(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	f.syncNow(t)
	f.edit(1, func(r *review.PRRead) {
		r.Threads = nil
		r.Conversation = r.Conversation[:1] // the review's body stays, the bot's comment goes
	})
	f.syncNow(t)
	ths := f.ghThreads(t)
	if len(ths) != 2 {
		t.Fatalf("threads = %+v", ths)
	}
	for _, th := range ths {
		switch th.GitHub.Subject {
		case "line":
			if !th.GitHub.Gone || len(th.Comments) != 1 {
				t.Errorf("line thread = %+v", th)
			}
		case "conversation":
			if len(th.Comments) != 1 || !strings.Contains(string(th.Comments[0].Body), "直して") {
				t.Errorf("conversation = %+v", th.Comments)
			}
		}
	}
}

// A pull request merged on GitHub closes the change; one closed (not merged) does not.
func TestSyncMergedCloses(t *testing.T) {
	t.Parallel()
	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.reviewed()
		f.edit(1, func(r *review.PRRead) { r.Snapshot.State = review.PRClosed })
		res := f.syncNow(t)
		if res.Closed || res.PR == nil || res.PR.State != "CLOSED" {
			t.Fatalf("sync = %+v", res)
		}
		if c := f.changeState(t); c.State == review.StateClosed {
			t.Error("closed")
		}
	})
	t.Run("merged", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.reviewed()
		f.edit(1, func(r *review.PRRead) { r.Snapshot.State = review.PRMerged })
		if res := f.syncNow(t); !res.Closed {
			t.Fatalf("sync = %+v", res)
		}
		if c := f.changeState(t); c.State != review.StateClosed {
			t.Errorf("change = %s", c.State)
		}
		// Closed: no more syncs.
		if _, err := f.tui().SyncPR(context.Background(), pubUser, f.change, SyncOptions{}); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("sync of a closed change: %v", err)
		}
	})
	// A merged pull request does not close a change that still has something to send.
	t.Run("merged with an unfinished operation", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.reviewed()
		f.sqlExec(t, `UPDATE outbox SET state = 'held' WHERE change_id = ? AND kind = 'create_pr'`, f.change)
		f.edit(1, func(r *review.PRRead) { r.Snapshot.State = review.PRMerged })
		res := f.syncNow(t)
		if res.Closed || len(res.Warnings) == 0 {
			t.Fatalf("closed with an unfinished operation, or no warning: %+v", res)
		}
		if c := f.changeState(t); c.State == review.StateClosed {
			t.Error("the change is closed")
		}
	})
}

// GitHub's rate limit pauses the syncs: in this process even when the store's row is
// removed, and a time far ahead written in the store counts as at most 15 minutes.
func TestSyncBackoff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	f.gh.err = &review.RateLimitedError{}
	_, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{})
	var bo *BackoffError
	if !errors.As(err, &bo) || !bo.Received || bo.RetryAfter != minBackoff {
		t.Fatalf("sync = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM gh_backoff`); n != 1 {
		t.Errorf("gh_backoff rows = %d", n)
	}
	f.gh.err = nil
	f.sqlExec(t, `DELETE FROM gh_backoff`)
	before := f.gh.asked()
	if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); !errors.As(err, &bo) || bo.Received {
		t.Errorf("after the row was removed: %v", err)
	}
	if f.gh.asked() != before {
		t.Error("GitHub was asked while paused")
	}
	// Another process reads the store's pause, capped at 15 minutes.
	f.sqlExec(t, `INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, '2099-01-01T00:00:00Z', 900)`)
	_, err = f.tui().SyncPR(ctx, pubUser, f.change, SyncOptions{})
	if !errors.As(err, &bo) || bo.RetryAfter > maxBackoff || bo.RetryAfter < maxBackoff-time.Second {
		t.Errorf("a pause far ahead: %v", err)
	}
	if f.gh.asked() != before {
		t.Error("GitHub was asked while paused")
	}
	// When it is over, a sync reads and clears the pause.
	f.sqlExec(t, `DELETE FROM gh_backoff`)
	f.clock.add(maxBackoff)
	if res := f.syncNow(t); !res.Fresh {
		t.Errorf("after the pause: %+v", res)
	}
}

// A synced_at ahead of now (written from a sandbox) does not stop an agent's sync.
func TestSyncFutureSyncedAt(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	f.syncNow(t)
	f.sqlExec(t, `UPDATE pr_snapshots SET synced_at = '2099-01-01T00:00:00Z'`)
	res, err := f.mcp(fakeLinks{}).SyncPR(context.Background(), syncMCP, f.change, SyncOptions{})
	if err != nil || !res.Fresh {
		t.Fatalf("sync = %+v, %v", res, err)
	}
}

// What the reading does not have is removed with care: a comment the outbox added after
// the reading began stays; a GitHub comment in a local thread (written from a sandbox) goes.
func TestSyncRemovesWithCare(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	f.syncNow(t)
	line := f.line(t).ID
	local := "th_01J000000000000000000001C1"
	f.sqlExec(t, `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at)
  VALUES (?, ?, 'open', 'user:tui', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, local, f.change)
	ins := `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id, gh_kind, gh_local_at)
  VALUES (?, ?, 'github:me', 'sent_local', ?, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'github', ?, 'review_comment', ?)`
	f.sqlExec(t, ins, "cm_01J000000000000000000000T1", line, "送った返信", "PRRC_out", "2099-01-01T00:00:00Z")
	f.sqlExec(t, ins, "cm_01J0000000000000000000FAK1", local, "偽の GitHub のコメント", "PRRC_fake", nil)
	f.syncNow(t)
	if n := f.count(t, `SELECT count(*) FROM comments WHERE gh_node_id = 'PRRC_out'`); n != 1 {
		t.Error("the outbox's comment was removed")
	}
	if n := f.count(t, `SELECT count(*) FROM comments WHERE gh_node_id = 'PRRC_fake'`); n != 0 {
		t.Error("a GitHub comment in a local thread stayed")
	}
}

// A read_at far ahead (written from a sandbox) does not make every later reading count as
// older: the sync still copies. One a little ahead (a later reading that finished first)
// is not put back by an older reading.
func TestSyncReadAt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		ahead  func(now time.Time) string
		copied bool
	}{
		{"far ahead", func(time.Time) string { return "2099-01-01T00:00:00Z" }, true},
		{"a little ahead", func(now time.Time) string { return now.Add(5 * time.Minute).UTC().Format(time.RFC3339Nano) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFix(t)
			f.reviewed()
			f.syncNow(t)
			f.sqlExec(t, `UPDATE pr_snapshots SET read_at = ?, synced_at = '2000-01-01T00:00:00Z'`, tc.ahead(f.clock.Now()))
			f.edit(1, func(r *review.PRRead) {
				r.Threads[0].Comments[0].Body = "書き直した"
				r.Threads[0].Comments[0].EditedAt = ghAt(30)
			})
			res := f.syncNow(t)
			if res.Fresh != tc.copied {
				t.Fatalf("sync = %+v", res)
			}
			if got := f.line(t).Comments[0].Body; (got == "書き直した") != tc.copied {
				t.Errorf("body = %q", got)
			}
		})
	}
}

// The agents' syncs are counted (outside the repository): one past the hour's is refused
// before GitHub is asked; the user's syncs are not counted.
func TestSyncAgentHourLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	f.agents.left = 0
	before := f.gh.asked()
	_, err := f.mcp(fakeLinks{}).SyncPR(ctx, syncMCP, f.change, SyncOptions{})
	var lim *AgentLimitError
	if !errors.As(err, &lim) || lim.RetryAfter <= 0 {
		t.Fatalf("31st sync: %v", err)
	}
	if f.gh.asked() != before {
		t.Error("GitHub was asked past the limit")
	}
	if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil {
		t.Errorf("the user's sync: %v", err)
	}
}

// The agents' syncs stop when GitHub has less than a fifth of its points left (design.md
// 2.1): the rate of the first reading reaches the next sync, of another change.
func TestSyncAgentRefusedWhenRateLow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	first := f.change
	// A second published change (the agent's gap is per change; the rate is the process's).
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "three")
	c2, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "three", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c2.ID)
	f.approve(t)
	if r := f.send(t); r.PRNumber != 2 {
		t.Fatalf("send = %+v", r)
	}
	f.gh.pulls[2] = f.pull(2, "feat/y")
	f.gh.rate = review.GitHubRate{Limit: 5000, Remaining: 900, ResetAt: f.clock.Now().Add(time.Hour), Known: true}
	m := f.mcp(fakeLinks{})
	if _, err := m.SyncPR(ctx, syncMCP, first, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	before := f.gh.asked()
	_, err = m.SyncPR(ctx, syncMCP, string(c2.ID), SyncOptions{})
	var lim *AgentLimitError
	if !errors.As(err, &lim) {
		t.Fatalf("second change: %v", err)
	}
	if f.gh.asked() != before || f.agents.taken() != 1 {
		t.Errorf("GitHub was asked with the points low (taken %d)", f.agents.taken())
	}
	if _, err := m.SyncPR(ctx, pubUser, string(c2.ID), SyncOptions{}); err != nil {
		t.Errorf("user sync: %v", err)
	}
}

// Without the links' key the MCP server's sync refuses, before GitHub is asked.
func TestSyncNoKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	if _, err := f.mcp(NoLinkKey{}).SyncPR(ctx, syncMCP, f.change, SyncOptions{}); !errors.Is(err, ErrNoLinkKey) {
		t.Fatalf("sync = %v", err)
	}
	if f.gh.asked() != 0 {
		t.Error("GitHub was asked")
	}
}

// Who may do what (design.md 10 章 書き手): linking and starting from a pull request are
// the user's; the sync is refused only to agent:cli.
func TestSyncWriterTable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.reviewed()
	cand := LinkCandidate{ChangeID: review.ChangeID(f.change), Repo: "octo/hello", PR: review.OpenPR{NodeID: "PR_1", Number: 1, Head: "feat/x", Base: "main"}}
	for _, by := range []actor.Actor{pubAgent, syncMCP} {
		if _, err := f.sync.LinkPR(ctx, by, cand); err == nil {
			t.Errorf("%s linked", by)
		}
		if _, err := f.sync.FindLink(ctx, by, f.change); err == nil {
			t.Errorf("%s looked for a link", by)
		}
		if _, _, err := f.sync.StartFromPR(ctx, by, cand.PR); err == nil {
			t.Errorf("%s started from a pull request", by)
		}
		if _, err := f.sync.StartCandidates(ctx, by); err == nil {
			t.Errorf("%s listed pull requests to start from", by)
		}
		if _, _, err := f.sync.StartMine(ctx, by, StartMineInput{Number: 1, Head: "feat/x", Base: "main"}); err == nil {
			t.Errorf("%s started its own pull request", by)
		}
		if err := f.sync.MarkSeen(ctx, by, "th_x"); err == nil {
			t.Errorf("%s marked seen", by)
		}
	}
	if f.gh.asked() != 0 {
		t.Error("GitHub was asked for an agent")
	}
	if _, err := f.sync.SyncPR(ctx, pubAgent, f.change, SyncOptions{}); !errors.Is(err, actor.ErrNoSyncFromCLI) {
		t.Errorf("agent:cli: %v", err)
	}
	if _, err := f.mcp(fakeLinks{}).SyncPR(ctx, syncMCP, f.change, SyncOptions{}); err != nil {
		t.Errorf("agent:mcp: %v", err)
	}
	// The MCP server's sync cannot link, nor start (no signer), even for the user.
	m := f.mcp(fakeLinks{})
	if _, err := m.LinkPR(ctx, pubUser, cand); !errors.Is(err, ErrNoSigner) {
		t.Errorf("link from the MCP server: %v", err)
	}
	if _, err := m.FindLink(ctx, pubUser, f.change); !errors.Is(err, ErrNoSigner) {
		t.Errorf("L from the MCP server: %v", err)
	}
	if _, _, err := m.StartMine(ctx, pubUser, StartMineInput{Number: 1, Head: "feat/x", Base: "main"}); !errors.Is(err, ErrNoSigner) {
		t.Errorf("start from the MCP server: %v", err)
	}
}
