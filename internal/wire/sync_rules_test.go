package wire

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/xdg"
)

// The rules of the sync (openspec/changes/archive/2026-12-04-review-response design.md 2.1, 2.4, 10 章).

func (f *pubFixture) sync(t *testing.T) readmodel.SyncResult {
	t.Helper()
	f.s = f.open(t) // a new process: no memory of the last sync
	res, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *pubFixture) db(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func (f *pubFixture) ghThreads(t *testing.T) []readmodel.Thread {
	t.Helper()
	ths, err := f.s.Query.Threads(ctx, user, f.change, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	var out []readmodel.Thread
	for _, th := range ths {
		if th.IsGitHub() {
			out = append(out, th)
		}
	}
	return out
}

// An edited comment gets its new body and is new again; a resolved thread is resolved
// here, and open again when it is reopened on GitHub.
func TestSyncEditedAndResolved(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	if err := f.s.Sync.MarkSeen(ctx, user, f.ghThreads(t)[0].ID); err != nil {
		t.Fatal(err)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments[0].Body = "書き直した"
		r.Threads[0].Comments[0].EditedAt = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		r.Threads[0].Resolved = true
	})
	f.sync(t)
	var line readmodel.Thread
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == "line" {
			line = th
		}
	}
	if c := line.Comments[0]; c.Body != "書き直した" || !c.New || !c.GitHub.Edited || line.State != "resolved" {
		t.Fatalf("thread = %+v (%+v)", line, line.Comments[0])
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Threads[0].Resolved = false })
	f.sync(t)
	for _, th := range f.ghThreads(t) {
		if th.ID == line.ID && th.State != "open" {
			t.Errorf("reopened on GitHub: %s", th.State)
		}
	}
}

// A thread no longer on GitHub is marked gone and keeps its comments; a comment of the
// conversation no longer there is removed.
func TestSyncGone(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = nil
		r.Comments = nil
	})
	f.sync(t)
	for _, th := range f.ghThreads(t) {
		switch th.GitHub.Subject {
		case "line":
			if !th.GitHub.Gone || len(th.Comments) != 1 {
				t.Errorf("line thread = %+v", th)
			}
		case "conversation":
			if len(th.Comments) != 1 || !strings.Contains(th.Comments[0].Body, "直して") {
				t.Errorf("conversation = %+v", th.Comments)
			}
		}
	}
}

// A pull request merged on GitHub closes the change.
func TestSyncMergedCloses(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.SetState(1, "MERGED")
	if res := f.sync(t); !res.Closed {
		t.Fatalf("sync = %+v", res)
	}
	if c := f.changeState(t); c.State != review.StateClosed {
		t.Errorf("change = %s", c.State)
	}
	// Closed: no more syncs.
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("sync of a closed change: %v", err)
	}
}

// GitHub's rate limit pauses the syncs: in this process even when the store's row is
// removed, and a time far ahead written in the store counts as at most 15 minutes.
func TestSyncBackoff(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.fake.Fail("PullRequestReview", http.StatusTooManyRequests, "slow down gho_test")
	_, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	var bo *app.BackoffError
	if !errors.As(err, &bo) || strings.Contains(err.Error(), "gho_") {
		t.Fatalf("sync = %v", err)
	}
	f.fake.Clear("PullRequestReview")
	db := f.db(t)
	if _, err := db.Exec(`DELETE FROM gh_backoff`); err != nil {
		t.Fatal(err)
	}
	before := len(f.fake.Queries())
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); !errors.As(err, &bo) {
		t.Errorf("after the row was removed: %v", err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked while paused")
	}
	// Another process reads the store's pause, capped at 15 minutes.
	if _, err := db.Exec(`INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, '2099-01-01T00:00:00Z', 60)`); err != nil {
		t.Fatal(err)
	}
	other := f.open(t)
	_, err = other.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	if !errors.As(err, &bo) || bo.RetryAfter > 15*time.Minute {
		t.Errorf("a pause far ahead: %v", err)
	}
}

// A synced_at ahead of now (written from a sandbox) does not stop an agent's sync.
func TestSyncFutureSyncedAt(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	if _, err := f.db(t).Exec(`UPDATE pr_snapshots SET synced_at = '2099-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	res, err := f.openMCP(t).Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{})
	if err != nil || !res.Fresh {
		t.Fatalf("sync = %+v, %v", res, err)
	}
}

// A pending review (not submitted yet) and its comments are not copied.
func TestSyncSkipsPending(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 1,
			Comments: []fakegithub.Comment{{Author: "rev", Body: "まだ下書き", ReviewState: "PENDING"}}})
		r.Reviews = append(r.Reviews, fakegithub.Review{Author: "rev", State: "PENDING", Body: "下書きの本文"})
	})
	f.sync(t)
	if n := f.count(t, `SELECT count(*) FROM comments WHERE body LIKE '%下書き%'`); n != 0 {
		t.Errorf("%d pending comments copied", n)
	}
	if n := len(f.ghThreads(t)); n != 2 {
		t.Errorf("%d GitHub threads", n)
	}
}

// What the reading does not have is removed with care: a comment the outbox added after
// the reading began stays; a GitHub comment in a local thread (written from a sandbox) goes.
func TestSyncRemovesWithCare(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	var line string
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == "line" {
			line = th.ID
		}
	}
	db := f.db(t)
	local := "th_01J0000000000000000000LOC1"
	if _, err := db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at)
  VALUES (?, ?, 'open', 'user:tui', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, local, f.change); err != nil {
		t.Fatal(err)
	}
	ins := `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id, gh_kind, gh_local_at)
  VALUES (?, ?, 'github:me', 'sent_local', ?, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'github', ?, 'review_comment', ?)`
	if _, err := db.Exec(ins, "cm_01J0000000000000000000OUT1", line, "送った返信", "PRRC_out", "2099-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ins, "cm_01J0000000000000000000FAK1", local, "偽の GitHub のコメント", "PRRC_fake", nil); err != nil {
		t.Fatal(err)
	}
	f.sync(t)
	if n := f.count(t, `SELECT count(*) FROM comments WHERE gh_node_id = 'PRRC_out'`); n != 1 {
		t.Error("the outbox's comment was removed")
	}
	if n := f.count(t, `SELECT count(*) FROM comments WHERE gh_node_id = 'PRRC_fake'`); n != 0 {
		t.Error("a GitHub comment in a local thread stayed")
	}
}

// A read_at far ahead (written from a sandbox) does not make every later reading count as
// older: the sync still copies.
func TestSyncFutureReadAt(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	if _, err := f.db(t).Exec(`UPDATE pr_snapshots SET read_at = '2099-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments[0].Body = "書き直した"
		r.Threads[0].Comments[0].EditedAt = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	})
	if res := f.sync(t); !res.Fresh {
		t.Fatalf("sync = %+v", res)
	}
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == "line" && th.Comments[0].Body != "書き直した" {
			t.Errorf("body = %q", th.Comments[0].Body)
		}
	}
}

// The agents' syncs are counted outside the repository: the 31st of the hour is refused,
// by any MCP server.
func TestSyncAgentHourLimit(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	now := time.Now()
	times := make([]time.Time, approvalkey.AgentSyncsPerHour)
	for i := range times {
		times[i] = now.Add(-time.Duration(i) * time.Minute)
	}
	b, _ := json.Marshal(map[string]any{"times": times})
	path := filepath.Join(f.stateDir, approvalkey.AgentSyncFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(f.fake.Queries())
	_, err := f.openMCP(t).Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{})
	var lim *app.AgentLimitError
	if !errors.As(err, &lim) || lim.RetryAfter <= 0 {
		t.Fatalf("31st sync: %v", err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked past the limit")
	}
	// The user's syncs are not counted.
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Errorf("the user's sync: %v", err)
	}
}

// Without the approvals' key the MCP server refuses, and makes none.
func TestSyncNoKeyFromMCP(t *testing.T) {
	t.Parallel()
	f := published(t)
	keyPath := filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName)
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	_, err := f.openMCP(t).Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{})
	if !errors.Is(err, app.ErrNoLinkKey) {
		t.Fatalf("sync = %v", err)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Error("the MCP server made a key")
	}
}

// Who may do what (design.md 10 章 書き手): linking and starting from a pull request are
// the user's; the sync is refused only to agent:cli.
func TestSyncWriterTable(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	cand := app.LinkCandidate{ChangeID: f.change, Repo: "octo/hello", PR: review.OpenPR{Number: 1, Head: "feat/x", Base: "main"}}
	for _, by := range []actor.Actor{agent, mcp} {
		if _, err := f.s.Sync.LinkPR(ctx, by, cand); err == nil {
			t.Errorf("%s linked", by)
		}
		if _, err := f.s.Sync.FindLink(ctx, by, f.change); err == nil {
			t.Errorf("%s looked for a link", by)
		}
		if _, _, err := f.s.Sync.StartFromPR(ctx, by, cand.PR); err == nil {
			t.Errorf("%s started from a pull request", by)
		}
		if _, err := f.s.Sync.StartCandidates(ctx, by); err == nil {
			t.Errorf("%s listed pull requests to start from", by)
		}
		if err := f.s.Sync.MarkSeen(ctx, by, "th_x"); err == nil {
			t.Errorf("%s marked seen", by)
		}
	}
	if _, err := f.s.Sync.SyncPR(ctx, agent, f.change, app.SyncOptions{}); !errors.Is(err, actor.ErrNoSyncFromCLI) {
		t.Errorf("agent:cli: %v", err)
	}
	if _, err := f.openMCP(t).Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{}); err != nil {
		t.Errorf("agent:mcp: %v", err)
	}
	// The MCP server's sync cannot link (no signer).
	if _, err := f.openMCP(t).Sync.LinkPR(ctx, user, cand); !errors.Is(err, app.ErrNoSigner) {
		t.Errorf("link from the MCP server: %v", err)
	}
}
