package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 8 (openspec/changes/archive/2026-12-06-review-others design-theirs.md 1.2) makes changes again with
// the foreign keys off: every row of changes and of the tables that refer to it stays,
// foreign_key_check is empty, the foreign keys are on again, the live head branch is still
// unique among one's own changes, and an open theirs change is one per pull request.
func TestMigration8KeepsTheRowsAndTheForeignKeys(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 8 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:7])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	for _, q := range []string{
		`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, reviewed_oid, turn, round, state, title, body,
  pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig, closed_by, proposed_reviewers) VALUES ('` + chg1 + `', 'mine',
  'main', 'feat/x', '` + oid("a") + `', '` + oid("b") + `', '` + oid("a") + `', '` + oid("c") + `', 'agent', 2, 'published', '題', '本文',
  1, 'PR_1', 'https://github.com/octocat/hello/pull/1', 'agent:cli', '` + ts + `', '` + ts + `', 'sig', NULL, '["rev"]')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject) VALUES ('` +
			th1 + `', '` + chg1 + `', 'open', 'github:rev', '` + ts + `', '` + ts + `', 'github', 'PRRT_1', 'line')`,
		`INSERT INTO rounds (change_id, number, handed_off_at, handed_off_oid) VALUES ('` + chg1 + `', 1, '` + ts + `', '` + oid("a") + `')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at) VALUES ('rp_1', '` +
			chg1 + `', '` + th1 + `', '下書き', 'user:tui', 0, 'draft', '` + ts + `', '` + ts + `')`,
		`INSERT INTO pr_snapshots (change_id, number, node_id, state, is_draft, head_oid, base_branch, merge_methods, checks, reviewers,
  viewer_id, viewer_login, complete, read_at, synced_at) VALUES ('` + chg1 + `', 1, 'PR_1', 'OPEN', 0, '` + oid("a") + `', 'main', '[]',
  '{}', '[]', 'U_me', 'me', 1, '` + ts + `', '` + ts + `')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('op_1', '` + chg1 + `', 'apv_1', 'publish_pr', 1, 'push_branch', '{}',
  'd', 'user:tui', '` + ts + `', 'U', 'u', 'done', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	tables := []string{"changes", "threads", "rounds", "gh_replies", "outbox"}
	before := map[string][]string{}
	for _, tb := range tables {
		before[tb] = rowsOf(t, s.db, `SELECT * FROM `+tb+` ORDER BY rowid`)
	}
	snap := rowsOf(t, s.db, `SELECT * FROM pr_snapshots`)
	s.Close()

	o.migs = all[:9] // up to 9: 10 adds a column to threads
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, tb := range tables {
		if after := rowsOf(t, s.db, `SELECT * FROM `+tb+` ORDER BY rowid`); !reflect.DeepEqual(before[tb], after) {
			t.Errorf("%s changed:\n%v\n%v", tb, before[tb], after)
		}
	}
	if after := rowsOf(t, s.db, `SELECT * FROM pr_snapshots`); len(after) != 1 || after[0] != snap[0]+"|author=" {
		t.Errorf("pr_snapshots = %v", after)
	}
	if got := rowsOf(t, s.db, `PRAGMA foreign_key_check`); len(got) != 0 {
		t.Errorf("foreign_key_check = %v", got)
	}
	// The foreign keys are on again on every connection.
	for range 3 {
		var on int
		if err := s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&on); err != nil || on != 1 {
			t.Fatalf("foreign_keys = %d, %v", on, err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES
  ('th_x', 'chg_nothere', 'open', 'user:tui', '` + ts + `', '` + ts + `')`); err == nil {
		t.Error("a thread of no change was let in")
	}

	// The checks below use this build's reads and writes, of the last version (12 adds
	// changes.head_repo); the constraints of 8 are still there.
	s.Close()
	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mk := func(id, role, head, state string, pr int) review.Change {
		return review.Change{ID: review.ChangeID(id), Role: review.Role(role), BaseBranch: "main", HeadBranch: head, StartOID: oid("a"),
			BaseOID: oid("b"), HeadOID: oid("a"), Turn: review.TurnUser, State: review.State(state), Title: "t", PRNumber: pr,
			CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
	}
	err = s.Update(ctx, func(tx *Tx) error {
		// One's own live head branch stays unique.
		if err := tx.InsertChange(mk("chg_01J0000000000000000000BBBB", "mine", "feat/x", "open", 0)); !errors.Is(err, review.ErrChangeExists) {
			t.Errorf("a second live feat/x: %v", err)
		}
		// Another person's pull request may have the same branch.
		th := mk("chg_01J0000000000000000000CCCC", "theirs", "feat/x", "open", 34)
		th.PRLinkSig = "sig2"
		if err := tx.InsertTheirs(th); err != nil {
			t.Errorf("theirs feat/x: %v", err)
		}
		// One open theirs change per pull request.
		if err := tx.InsertChange(mk("chg_01J0000000000000000000DDDD", "theirs", "other", "open", 34)); !errors.Is(err, review.ErrChangeExists) {
			t.Errorf("a second open theirs of #34: %v", err)
		}
		// A closed one does not count.
		if err := tx.InsertChange(mk("chg_01J0000000000000000000EEEE", "theirs", "other", "closed", 34)); err != nil {
			t.Errorf("a closed theirs of #34: %v", err)
		}
		if err := tx.InsertChange(mk("chg_01J0000000000000000000FFFF", "nobody", "z", "open", 0)); err == nil {
			t.Error("role nobody let in")
		}
		c, ok, err := tx.LiveTheirs(34)
		if err != nil || !ok || c.ID != "chg_01J0000000000000000000CCCC" || c.PRLinkSig != "sig2" || c.Role != review.RoleTheirs {
			t.Errorf("LiveTheirs = %+v, %v, %v", c, ok, err)
		}
		if c, ok, err := tx.LiveChangeByHead("feat/x"); err != nil || !ok || c.ID != chg1 {
			t.Errorf("LiveChangeByHead = %v, %v, %v", c.ID, ok, err)
		}
		if n, err := tx.OpenTheirsCount(); err != nil || n != 1 {
			t.Errorf("OpenTheirsCount = %d, %v", n, err)
		}
		if cs, err := tx.LiveChangesOfPR(34); err != nil || len(cs) != 0 {
			t.Errorf("LiveChangesOfPR(34) = %v, %v", cs, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A migration whose rows would refer to nothing is not committed: foreign_key_check is run
// before the version moves.
func TestForeignKeysOffMigrationChecksTheKeys(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:7])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	bad := fkOff + `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES
  ('th_x', 'chg_nothere', 'open', 'user:tui', 'x', 'x');`
	o.migs = append(append([]string{}, all[:7]...), bad)
	if s, err := o.openPath(ctx, path); err == nil {
		s.Close()
		t.Fatal("a migration leaving a dangling key was committed")
	}
	o.migs = all[:7]
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rowsOf(t, s.db, `SELECT id FROM threads`); len(got) != 0 {
		t.Errorf("threads = %v", got)
	}
}

// The authors of other people's pull requests are kept with the snapshot, and one of no
// login's form is kept without its login.
func TestSnapshotKeepsTheAuthor(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	err := s.Update(ctx, func(tx *Tx) error {
		c := review.Change{ID: chg1, Role: review.RoleTheirs, BaseBranch: "main", HeadBranch: "x", StartOID: oid("a"),
			BaseOID: oid("b"), HeadOID: oid("a"), Turn: review.TurnUser, State: review.StateOpen, Title: "t", PRNumber: 3,
			CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		snap := review.PRSnapshot{ChangeID: chg1, Number: 3, NodeID: "PR_3", State: "OPEN", HeadOID: oid("a"), BaseBranch: "main",
			ViewerID: "U", ViewerLogin: "me", ReadAt: t0, SyncedAt: t0, Author: &review.PRAuthor{Login: "octocat", Insider: true}}
		if err := tx.PutPRSnapshot(snap); err != nil {
			return err
		}
		got, _, err := tx.PRSnapshot(chg1)
		if err != nil || got.Author == nil || *got.Author != (review.PRAuthor{Login: "octocat", Insider: true}) {
			t.Errorf("author = %+v, %v", got.Author, err)
		}
		snap.Author = &review.PRAuthor{Login: "bad login\x1b"}
		if err := tx.PutPRSnapshot(snap); err != nil {
			return err
		}
		got, _, err = tx.PRSnapshot(chg1)
		if err != nil || got.Author == nil || got.Author.Login != "" {
			t.Errorf("author = %+v, %v", got.Author, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
