package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// The sync's transaction when a write fails (#145): the whole of it goes back, and the
// process's pause is forgotten only when the store's was cleared.

var errWrite = errors.New("disk full")

// failStore is the store whose transactions fail the write named by *fail.
type failStore struct {
	testStore
	fail *string
}

func (a failStore) Update(ctx context.Context, fn func(Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(&failTx{Tx: t, fail: a.fail}) })
}

type failTx struct {
	Tx
	fail *string
}

func (f *failTx) hit(op string) error {
	if *f.fail == op {
		return errWrite
	}
	return nil
}

func (f *failTx) InsertGHThread(th review.Thread) error {
	if err := f.hit("InsertGHThread"); err != nil {
		return err
	}
	return f.Tx.InsertGHThread(th)
}

func (f *failTx) UpdateGHThread(th review.Thread) error {
	if err := f.hit("UpdateGHThread"); err != nil {
		return err
	}
	return f.Tx.UpdateGHThread(th)
}

func (f *failTx) InsertGHComment(c review.Comment) error {
	if err := f.hit("InsertGHComment"); err != nil {
		return err
	}
	return f.Tx.InsertGHComment(c)
}

func (f *failTx) UpdateGHComment(c review.Comment) error {
	if err := f.hit("UpdateGHComment"); err != nil {
		return err
	}
	return f.Tx.UpdateGHComment(c)
}

func (f *failTx) DeleteComment(id review.CommentID) error {
	if err := f.hit("DeleteComment"); err != nil {
		return err
	}
	return f.Tx.DeleteComment(id)
}

func (f *failTx) PutPRSnapshot(s review.PRSnapshot) error {
	if err := f.hit("PutPRSnapshot"); err != nil {
		return err
	}
	return f.Tx.PutPRSnapshot(s)
}

func (f *failTx) ClearBackoff() error {
	if err := f.hit("ClearBackoff"); err != nil {
		return err
	}
	return f.Tx.ClearBackoff()
}

func (f *failTx) UpdateChange(c review.Change) error {
	if err := f.hit("UpdateChange"); err != nil {
		return err
	}
	return f.Tx.UpdateChange(c)
}

// failSync is a sync of a new process on the failing store.
func (f *syncFix) failSync(fail *string) *Sync {
	return NewSync(failStore{testStore{f.st}, fail}, f.git, f.clock, f.gh, fakeLinks{}).WithSigner(fakeLinks{})
}

// fingerprint is what the sync writes, as rows.
func (f *syncFix) fingerprint(t *testing.T) string {
	t.Helper()
	var s string
	err := f.db(t).QueryRow(`SELECT
  (SELECT COALESCE(group_concat(id || ':' || state || ':' || updated_at, ','), '') FROM (SELECT * FROM threads ORDER BY id)) || '|' ||
  (SELECT COALESCE(group_concat(id || ':' || body || ':' || seen || ':' || updated_at, ','), '') FROM (SELECT * FROM comments ORDER BY id)) || '|' ||
  (SELECT COALESCE(group_concat(id || ':' || state || ':' || title, ','), '') FROM (SELECT * FROM changes ORDER BY id)) || '|' ||
  (SELECT COALESCE(group_concat(change_id || ':' || state || ':' || synced_at, ','), '') FROM pr_snapshots) || '|' ||
  (SELECT COUNT(*) FROM gh_backoff)`).Scan(&s)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A write that fails, wherever it is in the plan, leaves no row changed.
func TestSyncAttackFailedWriteRollsBackAll(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"InsertGHThread", "UpdateGHThread", "InsertGHComment", "UpdateGHComment", "DeleteComment",
		"PutPRSnapshot", "ClearBackoff", "UpdateChange"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			f := newSyncFix(t)
			f.reviewed()
			f.syncNow(t)
			f.clock.add(time.Minute)
			head := f.git.oid("feat/x")
			// Something for every kind of write: a new thread, a new comment and an edited one in
			// the old thread, the conversation's comment gone, and the pull request merged.
			f.edit(1, func(r *review.PRRead) {
				edited := ghComment("PRRC_1", "edited")
				edited.EditedAt = ghAt(30)
				r.Threads = []review.GHThreadRead{
					ghLine("PRRT_line", 2, head, edited, ghComment("PRRC_2", "new")),
					ghLine("PRRT_new", 3, head, ghComment("PRRC_3", "x"))}
				r.Conversation = r.Conversation[:1]
				r.Snapshot.State = review.PRMerged
			})
			before := f.fingerprint(t)
			fail := op
			s := f.failSync(&fail)
			_, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
			if !errors.Is(err, errWrite) {
				t.Fatalf("err = %v, want the failed write", err)
			}
			if after := f.fingerprint(t); after != before {
				t.Fatalf("rows changed by a failed sync:\n%s\n%s", before, after)
			}
			// The same sync with nothing failing writes all of it.
			fail = ""
			f.clock.add(time.Minute)
			res, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if res.NewThreads != 1 || res.NewComments != 2 || !res.Closed {
				t.Errorf("res = %+v", res)
			}
			if f.fingerprint(t) == before {
				t.Error("a good sync wrote nothing")
			}
		})
	}
}

// The process's pause is forgotten when the store's was cleared, not before: a failed
// ClearBackoff keeps both.
func TestSyncAttackPauseForgottenOnlyWhenCleared(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	fail := ""
	s := f.failSync(&fail)
	f.gh.err = &review.RateLimitedError{}
	_, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
	var bo *BackoffError
	if !errors.As(err, &bo) {
		t.Fatalf("err = %v", err)
	}
	f.gh.err = nil
	f.clock.add(time.Hour)
	if f.count(t, `SELECT COUNT(*) FROM gh_backoff`) != 1 {
		t.Fatal("no pause row")
	}
	paused := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.backoff > 0 || !s.until.IsZero()
	}
	if !paused() {
		t.Fatal("no pause in the process")
	}
	fail = "ClearBackoff"
	f.clock.add(time.Minute)
	if _, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{}); !errors.Is(err, errWrite) {
		t.Fatalf("err = %v", err)
	}
	if !paused() || f.count(t, `SELECT COUNT(*) FROM gh_backoff`) != 1 {
		t.Error("a failed ClearBackoff forgot the pause")
	}
	// A failure before it also keeps them.
	fail = "PutPRSnapshot"
	f.clock.add(time.Minute)
	if _, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{}); !errors.Is(err, errWrite) {
		t.Fatalf("err = %v", err)
	}
	if !paused() || f.count(t, `SELECT COUNT(*) FROM gh_backoff`) != 1 {
		t.Error("a sync failed before ClearBackoff forgot the pause")
	}
	fail = ""
	f.clock.add(time.Minute)
	if _, err := s.SyncPR(context.Background(), pubUser, f.change, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if paused() || f.count(t, `SELECT COUNT(*) FROM gh_backoff`) != 0 {
		t.Error("a good sync kept the pause")
	}
}

// A sync that is not applied (a newer reading was written meanwhile) clears no pause and
// writes nothing.
func TestSyncAttackOlderReadingWritesNothing(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.reviewed()
	f.syncNow(t)
	f.sqlExec(t, `UPDATE pr_snapshots SET read_at = ?`, f.clock.Now().Add(5*time.Minute).UTC().Format(time.RFC3339Nano))
	f.sqlExec(t, `INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, '2000-01-01T00:00:00Z', 60)`)
	f.edit(1, func(r *review.PRRead) { r.Conversation = nil; r.Threads = nil })
	before := f.fingerprint(t)
	f.clock.add(time.Minute)
	res, err := f.tui().SyncPR(context.Background(), pubUser, f.change, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh {
		t.Error("an older reading is fresh")
	}
	if f.fingerprint(t) != before {
		t.Error("an older reading wrote")
	}
}
