package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 33 (openspec/changes/chrome-ask design.md 3.2): no thread there is a question
// only one, and the line draft on it and what was approved stay as they were.
func TestMigration33Question(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 33 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:32])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	at := "'" + fmtTime(t0) + "'"
	for _, q := range []string{
		`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, base_oid, created_by, created_at, updated_at)
  VALUES ('` + th1 + `','` + chg1 + `','open','a.go','LEFT',3,4,'` + oid("b") + `','` + oid("b") + `','agent:cli',` + at + `,` + at + `)`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp_1','` + chg1 + `','` + th1 + `','行の下書き','agent:cli',1,'draft',` + at + `,` + at + `)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		th, err := tx.Thread(th1)
		if err != nil {
			return err
		}
		c.Role = review.RoleTheirs // (as the draft of another person's pull request reads it)
		if th.Question || !th.IsLineDraftThread(c) {
			t.Errorf("the thread = %+v", th)
		}
		r, ok, err := tx.LiveReply(th1)
		if err != nil || !ok || r.Body != "行の下書き" || !r.Picked {
			t.Errorf("the draft = %+v, %v, %v", r, ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The mark is read as it was made, by every reading, and no update of the thread moves it.
func TestQuestionRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	const other = "th_01J00000000000000000000002"
	mk := func(id string, question bool) review.Thread {
		return review.Thread{ID: review.ThreadID(id), ChangeID: chg1, State: review.ThreadOpen, Question: question,
			Anchor:    &anchor.Anchor{Path: "a.go", Side: anchor.Left, StartLine: 9, Line: 9, CommitOID: oid("b")},
			CreatedBy: actor.UserChrome, CreatedAt: t0, UpdatedAt: t0}
	}
	m := review.Message{ID: msgID(1), ChangeID: chg1, Author: actor.UserChrome, Kind: review.MessageSay, Body: "なぜ?", Path: "a.go", Line: 9,
		ThreadID: th1, CreatedAt: t0}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		for _, th := range []review.Thread{mk(th1, true), mk(other, false)} {
			if err := tx.InsertThread(th); err != nil {
				return err
			}
			th.Question, th.State = !th.Question, review.ThreadResolved
			if err := tx.UpdateThread(th); err != nil {
				return err
			}
		}
		return tx.InsertMessage(m)
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		ths, err := tx.Threads(chg1)
		if err != nil || len(ths) != 2 {
			t.Fatalf("threads = %+v, %v", ths, err)
		}
		for _, th := range ths {
			one, err := tx.Thread(th.ID)
			if want := th.ID == th1; err != nil || th.Question != want || one.Question != want || th.State != review.ThreadResolved {
				t.Errorf("%s: %v %v, %v", th.ID, th.Question, one.Question, err)
			}
		}
		if got, err := tx.Message(m.ID); err != nil || got != m {
			t.Errorf("message = %+v, %v; want %+v", got, err, m)
		}
		if _, err := tx.Message(msgID(2)); !errors.Is(err, review.ErrNoMessage) {
			t.Errorf("no message: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A GitHub thread is never one, whatever its row says.
	if _, err := s.db.Exec(`UPDATE threads SET origin = 'github', gh_node_id = 'PRRT_1', gh_subject = 'line' WHERE id = ?`, th1); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		th, err := tx.Thread(th1)
		if th.Question {
			t.Error("a GitHub thread read as a question")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
