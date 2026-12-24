package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 4 (openspec/changes/archive/2026-12-04-review-response design.md 3.2): a store of migration 3
// keeps its rows, its GitHub threads get hold auto and no resolve on sending, its changes
// no closer.
func TestMigration4KeepsTheRows(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:3])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, pr_number,
  pr_node_id, pr_url, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` +
			oid("b") + `', '` + oid("a") + `', 'user', 'closed', '題', 1, 'PR_1', 'https://github.com/octocat/hello/pull/1',
  'agent:cli', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_1', 'conversation')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.View(ctx, func(tx *Tx) error {
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		if c.State != review.StateClosed || c.ClosedBy != "" {
			t.Errorf("change = %s by %q", c.State, c.ClosedBy)
		}
		th, err := tx.Thread(th1)
		if err != nil {
			return err
		}
		if !th.IsGitHub() || th.Hold != review.HoldAuto || th.ResolveOnSend {
			t.Errorf("thread = %+v", th)
		}
		if _, ok, err := tx.LiveReply(th1); ok || err != nil {
			t.Errorf("live reply: %v %v", ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A thread has at most one reply draft; a posted one does not count; the choices and the
// closer are written and read back.
func TestReplyRows(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	th := review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, Origin: review.OriginGitHub,
		CreatedBy: "github:rev", CreatedAt: t0, UpdatedAt: t0, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectConversation}}
	r1 := review.GHReply{ID: "rp_01J00000000000000000000001", ChangeID: chg1, ThreadID: th1, Body: "直しました",
		WrittenBy: actor.AgentMCP("x"), State: review.ReplyDraft, CreatedAt: t0, UpdatedAt: t0}
	r2 := r1
	r2.ID, r2.Body = "rp_01J00000000000000000000002", "二つ目"
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		if err := tx.InsertGHThread(th); err != nil {
			return err
		}
		return tx.InsertReply(r1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertReply(r2) }); err == nil {
		t.Fatal("two reply drafts on one thread")
	}
	err = s.Update(ctx, func(tx *Tx) error {
		r1.Picked, r1.WrittenBy, r1.UpdatedAt = true, actor.UserTUI, t0.Add(time.Second)
		if err := tx.UpdateReply(r1); err != nil {
			return err
		}
		th.Hold, th.ResolveOnSend = review.HoldHold, true
		if err := tx.SetThreadChoices(th); err != nil {
			return err
		}
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		c.State, c.ClosedBy = review.StateClosed, review.ClosedByGitHub
		return tx.UpdateChange(c)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx, func(tx *Tx) error {
		got, ok, err := tx.LiveReply(th1)
		if err != nil || !ok || got.Body != "直しました" || !got.Picked || got.WrittenBy != actor.UserTUI {
			t.Errorf("reply = %+v %v %v", got, ok, err)
		}
		gth, err := tx.Thread(th1)
		if err != nil {
			return err
		}
		if gth.Hold != review.HoldHold || !gth.ResolveOnSend {
			t.Errorf("thread = %+v", gth)
		}
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		if c.ClosedBy != review.ClosedByGitHub {
			t.Errorf("closed by %q", c.ClosedBy)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A bad hold is refused by the table.
	if _, err := s.db.Exec(`UPDATE threads SET hold = 'maybe' WHERE id = ?`, th1); err == nil {
		t.Error("hold 'maybe' written")
	}
}
