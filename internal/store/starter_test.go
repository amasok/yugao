package store

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 10 records each GitHub review thread's first comment from the oldest GitHub
// comment the store has of it; a local thread and the conversation get none. The sync
// writes it afterwards only while it is empty (UpdateGHThread).
func TestMigration10RecordsTheFirstCommentAndKeepsIt(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 10 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:9])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts, later := fmtTime(t0), fmtTime(t0.Add(1))
	const thLocal, thConv, thEmpty = "th_01J00000000000000000000002", "th_01J00000000000000000000003", "th_01J00000000000000000000004"
	const thDeleted = "th_01J00000000000000000000005"
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, body,
  created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'theirs', 'main', 'feat/x', '` + oid("a") + `', '` + oid("b") + `', '` +
			oid("a") + `', 'agent', 1, 'published', '題', '本文', 'agent:cli', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_1', 'line')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES ('` +
			thLocal + `', '` + chg1 + `', 'open', 'user:tui', '` + ts + `', '` + ts + `')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_subject) VALUES ('` +
			thConv + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'conversation')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			thEmpty + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_4', 'file')`,
		// rev started it, but the store has only the viewer's reply now (rev's comment
		// deleted and the sync dropped it): nothing is recorded.
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			thDeleted + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_5', 'line')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id) VALUES ('cm_5', '` +
			thDeleted + `', 'github:me', 'sent_local', '返信', '` + later + `', '` + later + `', 'github', 'PRRC_mine')`,
		// The reply is inserted first (its rowid is lower): the oldest by time is recorded.
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id) VALUES ('cm_2', '` +
			th1 + `', 'github:me', 'sent_local', '返信', '` + later + `', '` + later + `', 'github', 'PRRC_reply')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id) VALUES ('cm_1', '` +
			th1 + `', 'github:rev', 'sent_local', '指摘', '` + ts + `', '` + ts + `', 'github', 'PRRC_first')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at) VALUES ('cm_3', '` +
			thLocal + `', 'user:tui', 'sent_local', 'ローカル', '` + ts + `', '` + ts + `')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, gh_node_id) VALUES ('cm_4', '` +
			thConv + `', 'github:rev', 'sent_local', '会話', '` + ts + `', '` + ts + `', 'github', 'IC_1')`,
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
	want := map[string]string{th1: "PRRC_first", thLocal: "", thConv: "", thEmpty: "", thDeleted: ""}
	got := map[string]string{}
	err = s.Update(ctx, func(tx *Tx) error {
		ths, err := tx.Threads(chg1)
		for _, th := range ths {
			got[string(th.ID)] = th.GH.FirstComment
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: first comment %q, want %q", id, got[id], w)
		}
	}

	// The sync writes it only while it is empty: a thread read later with another first
	// comment (the first deleted on GitHub) keeps the one recorded.
	err = s.Update(ctx, func(tx *Tx) error {
		for _, id := range []string{th1, thEmpty} {
			th, err := tx.Thread(review.ThreadID(id))
			if err != nil {
				return err
			}
			th.GH.FirstComment = "PRRC_reply"
			if err := tx.UpdateGHThread(th); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(ctx, func(tx *Tx) error {
		for id, w := range map[string]string{th1: "PRRC_first", thEmpty: "PRRC_reply"} {
			th, err := tx.Thread(review.ThreadID(id))
			if err != nil {
				return err
			}
			if th.GH.FirstComment != w {
				t.Errorf("%s after the sync: %q, want %q", id, th.GH.FirstComment, w)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
