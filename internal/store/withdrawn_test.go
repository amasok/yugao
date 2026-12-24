package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

const (
	wdReply = "rp_01J00000000000000000000001"
	wdReq   = "req_01J00000000000000000000001"
	wdReq2  = "req_01J00000000000000000000002"
)

// Migration 34 (openspec/changes/archive/2026-12-24-withdraw-proposals design.md 3.1) only adds a table: the
// drafts of a store of 33 stay as they were, and none is withdrawn.
func TestMigrate34(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 34 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:33])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	want := putDraft(t, s, wdReply)
	s.Close()

	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		r, ok, err := tx.LiveReply(th1)
		if err != nil || !ok || r != want {
			t.Errorf("the draft = %+v, %v, %v, want %+v", r, ok, err, want)
		}
		ws, err := tx.WithdrawnMarks(chg1)
		if err != nil || len(ws) != 0 {
			t.Errorf("withdrawn = %+v, %v", ws, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// putDraft makes a change with a line thread and draft id of an agent's on it.
func putDraft(t *testing.T, s *Store, id string) review.GHReply {
	t.Helper()
	r := review.GHReply{ID: id, ChangeID: chg1, ThreadID: th1, Body: "名前が分かりにくい", WrittenBy: actor.AgentMCP("x"),
		State: review.ReplyDraft, Version: 3, HeadOID: oid("a"), CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		if err := tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: r.WrittenBy,
			Anchor:    &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 3, Line: 3, CommitOID: oid("a")},
			CreatedAt: t0, UpdatedAt: t0}); err != nil {
			return err
		}
		return tx.InsertReply(r)
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func withdrawnOf(r review.GHReply) review.WithdrawnDraft {
	return review.WithdrawnDraft{ReplyID: r.ID, ChangeID: r.ChangeID, ThreadID: r.ThreadID, Body: r.Body, WrittenBy: r.WrittenBy,
		Version: r.Version, HeadOID: r.HeadOID, RequestID: wdReq, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Reason: "直った", WithdrawnBy: r.WrittenBy, Request: wdReq2, Head: oid("b"), WithdrawnAt: t0.Add(time.Hour)}
}

// A withdrawn draft is read as it was kept, put back with every value it had, and marked
// put back once.
func TestWithdrawnRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	r := putDraft(t, s, wdReply)
	w := withdrawnOf(r)
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.PutWithdrawn(w); err != nil {
			return err
		}
		return tx.DeleteReply(r.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutWithdrawn(w) }); err == nil {
		t.Error("withdrawn twice")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		got, ok, err := tx.Withdrawn(r.ID)
		if err != nil || !ok || got != w {
			t.Errorf("read = %+v, %v, %v, want %+v", got, ok, err, w)
		}
		ws, total, err := tx.WithdrawnOfChange(chg1, 100)
		if err != nil || total != 1 || len(ws) != 1 || ws[0] != w {
			t.Errorf("of the change = %+v, %d, %v", ws, total, err)
		}
		ms, err := tx.WithdrawnMarks(chg1)
		if err != nil || len(ms) != 1 || ms[0].Body != "" || ms[0].Reason != "" || ms[0].Version != 3 {
			t.Errorf("the marks = %+v, %v", ms, err)
		}
		if err := tx.PutBackReply(got); err != nil {
			return err
		}
		if err := tx.MarkRestored(r.ID, t0.Add(2*time.Hour)); err != nil {
			return err
		}
		if err := tx.MarkRestored(r.ID, t0.Add(3*time.Hour)); err == nil {
			t.Error("put back twice")
		}
		back, ok, err := tx.LiveReply(th1)
		if err != nil || !ok || back != r {
			t.Errorf("put back = %+v, %v, %v, want %+v", back, ok, err, r)
		}
		if req, err := tx.ReplyRequest(r.ID); err != nil || req != wdReq {
			t.Errorf("its request = %q, %v", req, err)
		}
		if _, total, err := tx.WithdrawnOfChange(chg1, 100); err != nil || total != 0 {
			t.Errorf("still withdrawn: %d, %v", total, err)
		}
		if got, ok, err := tx.Withdrawn(r.ID); err != nil || !ok || !got.RestoredAt.Equal(t0.Add(2*time.Hour)) {
			t.Errorf("the record = %+v, %v, %v", got, ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Of more than the limit the newest are listed, and all are counted.
func TestWithdrawnLimit(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w := withdrawnOf(putDraft(t, s, wdReply))
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := range 3 {
			w.ReplyID = "rp_01J0000000000000000000000" + string(rune('1'+i))
			w.WithdrawnAt = t0.Add(time.Duration(i) * time.Hour)
			if err := tx.PutWithdrawn(w); err != nil {
				return err
			}
		}
		ws, total, err := tx.WithdrawnOfChange(chg1, 2)
		if err != nil || total != 3 || len(ws) != 2 || !ws[0].WithdrawnAt.After(ws[1].WithdrawnAt) || ws[0].ReplyID != w.ReplyID {
			t.Errorf("%d of %d: %+v, %v", len(ws), total, ws, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// However many rows were written into the store, a reading goes through the newest
// maxWithdrawnMarks.
func TestWithdrawnMarksBounded(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w := withdrawnOf(putDraft(t, s, wdReply))
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.PutWithdrawn(w); err != nil {
			return err
		}
		// The same row again and again, each with an id of its own and a day older.
		if _, err := tx.tx.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
  INSERT INTO withdrawn_drafts (reply_id, change_id, thread_id, body, written_by, version, head_oid, request_id, created_at,
    updated_at, reason, withdrawn_by, withdrawn_request, withdrawn_head, withdrawn_at)
  SELECT 'rp_01J' || printf('%023d', i + 1000000), change_id, thread_id, body, written_by, version, head_oid, request_id, created_at,
    updated_at, reason, withdrawn_by, withdrawn_request, withdrawn_head, created_at FROM withdrawn_drafts, n`, maxWithdrawnMarks+5); err != nil {
			return err
		}
		ms, err := tx.WithdrawnMarks(chg1)
		if err != nil || len(ms) != maxWithdrawnMarks || ms[0].ReplyID != w.ReplyID {
			t.Errorf("%d marks, %v", len(ms), err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The CHECKs of the table hold the sizes and the writers, and the thread takes its rows
// along when it goes.
func TestWithdrawnChecks(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w := withdrawnOf(putDraft(t, s, wdReply))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutWithdrawn(w) }); err != nil {
		t.Fatal(err)
	}
	for col, v := range map[string]string{"body": strings.Repeat("x", 65001), "reason": strings.Repeat("あ", 342),
		"written_by": "user:tui", "withdrawn_by": "user:tui"} {
		if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET `+col+` = ?`, v); err == nil {
			t.Errorf("%s of %d bytes (%.10s) was taken", col, len(v), v)
		}
	}
	if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET reason = ''`); err == nil {
		t.Error("an empty reason was taken")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.DeleteReply(wdReply); err != nil {
			return err
		}
		return tx.DeleteThread(th1)
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM withdrawn_drafts`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left, %v", n, err)
	}
}

// A row not of its form (written from outside) is none, and does not stop the reading; a
// put-back time that does not read is still put back.
func TestWithdrawnRowNotTrusted(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w := withdrawnOf(putDraft(t, s, wdReply))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutWithdrawn(w) }); err != nil {
		t.Fatal(err)
	}
	read := func() (review.WithdrawnDraft, bool, int) {
		t.Helper()
		var got review.WithdrawnDraft
		var ok bool
		var total int
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			if got, ok, err = tx.Withdrawn(wdReply); err != nil {
				return err
			}
			_, total, err = tx.WithdrawnOfChange(chg1, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got, ok, total
	}
	for col, v := range map[string]any{"written_by": "agent:mcp:x\x1b[2J", "withdrawn_by": "agent:mcp:\u202ex", "version": "many",
		"head_oid": "main", "withdrawn_head": "", "withdrawn_request": "req", "withdrawn_at": "yesterday", "request_id": "x"} {
		var was any
		if err := s.db.QueryRow(`SELECT ` + col + ` FROM withdrawn_drafts`).Scan(&was); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET `+col+` = ?`, v); err != nil {
			t.Fatal(err)
		}
		if got, ok, total := read(); ok || total != 0 {
			t.Errorf("%s = %q was read: %+v (%d)", col, v, got, total)
		}
		if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET `+col+` = ?`, was); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, total := read(); !ok || total != 1 {
		t.Fatalf("the row again: %v, %d", ok, total)
	}
	if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET restored_at = 'x'`); err != nil {
		t.Fatal(err)
	}
	if got, ok, total := read(); !ok || !got.Restored() || total != 0 {
		t.Errorf("put back at no time: %+v, %v, %d", got, ok, total)
	}
}
