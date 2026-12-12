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
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/xdg"
)

// The rules of the sync (openspec/changes/archive/2026-12-04-review-response design.md 2.1,
// 2.4, 10 章) are tested in internal/app on the ports' fakes (#134). What stays here goes
// through the real adapters: GitHub's answers read by ghsync's Importer, and the counter
// and the keys wire assembles from approvalkey.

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

// GitHub's rate limit (a 429 read by the Importer) pauses the syncs, with no token in the
// error, and GitHub is not asked while paused (the rest of the pause: app's
// TestSyncBackoff).
func TestSyncBackoff(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.fake.Fail("PullRequestReview", http.StatusTooManyRequests, "slow down gho_test")
	_, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	var bo *app.BackoffError
	if !errors.As(err, &bo) || !bo.Received || strings.Contains(err.Error(), "gho_") {
		t.Fatalf("sync = %v", err)
	}
	f.fake.Clear("PullRequestReview")
	before := len(f.fake.Queries())
	if _, err := f.open(t).Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); !errors.As(err, &bo) {
		t.Errorf("another process: %v", err)
	}
	if len(f.fake.Queries()) != before {
		t.Error("GitHub was asked while paused")
	}
}

// A pending review (not submitted yet) and its comments are not copied: the Importer
// leaves them out.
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

// The agents' syncs are counted outside the repository (approvalkey's file in the state
// folder): the 31st of the hour is refused, by any MCP server.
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
