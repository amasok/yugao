package store

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 7 (openspec/changes/archive/2026-12-06-review-others design-pending.md 6 章) copies every outbox
// row as it is, lets ('respond_pr','pending_review') and ('respond_pr','review_body') in,
// still refuses them elsewhere, and gives the replies on_pending 0.
func TestMigration7KeepsOutboxAndReplies(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 7 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:6])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, pr_number,
  pr_node_id, pr_url, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` +
			oid("b") + `', '` + oid("a") + `', 'user', 'published', '題', 1, 'PR_1', 'https://github.com/octocat/hello/pull/1',
  'agent:cli', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_1', 'line')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, posted_node_id, posted_url, created_at,
  updated_at) VALUES ('rp_1', '` + chg1 + `', '` + th1 + `', '送った', 'user:tui', 0, 'posted', 'PRRC_1', 'https://x', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range [][4]string{
		{"op_p1", "publish_pr", "push_branch", "done"}, {"op_p2", "publish_pr", "request_reviews", "pending"},
		{"op_r1", "respond_pr", "reply_thread", "held"}, {"op_r2", "respond_pr", "comment_pr", "failed"},
		{"op_m1", "merge_pr", "merge_pr", "sending"},
	} {
		if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?,?, 'user:tui', ?, 'U_me', 'me', ?, 1, 'mk', 2, ?, '{"r":1}', 'sig', ?, ?)`,
			r[0], chg1, "apv_"+r[1], r[1], i+1, r[2], "thr", fmt.Sprintf(`{"p":%d}`, i), fmt.Sprintf("dg%d", i), ts, r[3], ts, ts, ts); err != nil {
			t.Fatalf("%s: %v", r[0], err)
		}
	}
	before := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`)
	idx := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	replies := rowsOf(t, s.db, `SELECT * FROM gh_replies ORDER BY id`)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	without25(t, s)
	if after := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`); !reflect.DeepEqual(before, after) {
		t.Errorf("rows changed:\n%v\n%v", before, after)
	}
	if got := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`); !reflect.DeepEqual(idx, got) {
		t.Errorf("indexes = %v, was %v", got, idx)
	}
	if after := rowsOf(t, s.db, `SELECT * FROM gh_replies ORDER BY id`); len(after) != 1 || after[0] != replies[0]+"|on_pending=0|memo=0|accepted_at=NULL|request_id=NULL|version=1|head_oid=NULL" {
		t.Errorf("replies = %v", after)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		r, ok, err := tx.Reply("rp_1")
		if err != nil || !ok || r.OnPending != review.NotPending || r.Body != "送った" || r.PostedNodeID != "PRRC_1" {
			t.Errorf("reply = %+v, %v, %v", r, ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ins := func(id, apk, kind string) error {
		_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, '{}', 'd', 'user:tui', ?, 'U', 'u', 'pending', ?, ?)`,
			id, chg1, "apv_new_"+id, apk, kind, ts, ts, ts)
		return err
	}
	for _, k := range []string{"pending_review", "review_body", "reply_thread", "request_reviews"} {
		if err := ins("ok_"+k, "respond_pr", k); err != nil {
			t.Errorf("respond_pr %s: %v", k, err)
		}
	}
	for _, c := range [][2]string{{"merge_pr", "review_body"}, {"merge_pr", "pending_review"}, {"publish_pr", "pending_review"},
		{"publish_pr", "review_body"}, {"respond_pr", "create_pr"}} {
		if err := ins("bad"+c[0]+c[1], c[0], c[1]); err == nil {
			t.Errorf("(%s, %s) accepted", c[0], c[1])
		}
	}
	for _, v := range []int{3, -1} {
		if _, err := s.db.Exec(`UPDATE gh_replies SET on_pending = ? WHERE id = 'rp_1'`, v); err == nil {
			t.Errorf("on_pending %d accepted", v)
		}
	}
	if _, err := s.db.Exec(`UPDATE gh_replies SET on_pending = NULL WHERE id = 'rp_1'`); err == nil {
		t.Error("on_pending NULL accepted")
	}
}

// A reply posted to the pending review is read back stacked; the sync's states are written
// only to a posted reply that was stacked.
func TestReplyOnPending(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	th := review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, Origin: review.OriginGitHub,
		CreatedBy: "github:rev", CreatedAt: t0, UpdatedAt: t0, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}}
	r1 := review.GHReply{ID: "rp_01J00000000000000000000001", ChangeID: chg1, ThreadID: th1, Body: "直しました",
		WrittenBy: "user:tui", State: review.ReplyDraft, CreatedAt: t0, UpdatedAt: t0}
	r2 := r1
	r2.ID, r2.ThreadID = "rp_01J00000000000000000000002", "th_01J00000000000000000000002"
	th2 := th
	th2.ID, th2.GH.NodeID = r2.ThreadID, "PRRT_2"
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, x := range []review.Thread{th, th2} {
			if err := tx.InsertGHThread(x); err != nil {
				return err
			}
		}
		for _, r := range []review.GHReply{r1, r2} {
			if err := tx.InsertReply(r); err != nil {
				return err
			}
		}
		if ok, err := tx.PostReply(review.PostedReply{ID: r1.ID, ThreadID: th1, Body: "直しました", NodeID: "PRRC_9", URL: "https://x", OnPending: true}, t0); !ok || err != nil {
			return fmt.Errorf("post: %v %v", ok, err)
		}
		if ok, err := tx.PostReply(review.PostedReply{ID: r2.ID, ThreadID: r2.ThreadID, Body: "直しました", NodeID: "PRRC_8", URL: "https://x"}, t0); !ok || err != nil {
			return fmt.Errorf("post: %v %v", ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func(id string) review.PendingState {
		var st review.PendingState
		if err := s.View(ctx, func(tx *Tx) error {
			r, _, err := tx.Reply(id)
			st = r.OnPending
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if read(r1.ID) != review.StackedPending || read(r2.ID) != review.NotPending {
		t.Fatalf("on_pending = %d %d", read(r1.ID), read(r2.ID))
	}
	set := func(id string, st review.PendingState) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.SetReplyPending(id, st, t0) })
	}
	if err := set(r1.ID, review.GonePending); err != nil || read(r1.ID) != review.GonePending {
		t.Errorf("gone: %v %d", err, read(r1.ID))
	}
	if err := set(r1.ID, review.NotPending); err != nil || read(r1.ID) != review.NotPending {
		t.Errorf("submitted: %v %d", err, read(r1.ID))
	}
	// One sent at once (or submitted) is never made stacked again.
	if err := set(r2.ID, review.StackedPending); err != nil || read(r2.ID) != review.NotPending {
		t.Errorf("at once: %v %d", err, read(r2.ID))
	}
	if err := set(r2.ID, review.PendingState(5)); err == nil {
		t.Error("an unknown state written")
	}
}
