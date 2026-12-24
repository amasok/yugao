package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 34 that fails midway leaves the store at 33 with its drafts, and goes through
// the next time.
func TestWithdrawnAttackMigration34FailsWhole(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:33])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	want := putDraft(t, s, wdReply)
	s.Close()

	o.migs = append(append([]string(nil), all[:33]...), all[33]+"\nINSERT INTO no_such_table VALUES (1);")
	if s, err = o.openPath(ctx, path); err == nil {
		s.Close()
		t.Fatal("a broken migration went through")
	}

	o.migs = all[:33]
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatalf("not at 33 any more: %v", err)
	}
	if v := userVersion(t, s); v != 33 {
		t.Errorf("version %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE 'withdrawn_drafts%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d left of the table, %v", n, err)
	}
	s.Close()

	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		r, ok, err := tx.LiveReply(th1)
		if err != nil || !ok || r != want {
			t.Errorf("the draft = %+v, %v, %v", r, ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Rows written from outside with the CHECKs off: texts past their sizes, writers that are
// no agent or hide characters, BLOBs, huge numbers. The one row is read as none, and the
// reading goes on to the good one.
func TestWithdrawnAttackForgedRows(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	good := withdrawnOf(putDraft(t, s, wdReply))
	bad := good
	bad.ReplyID = "rp_01J00000000000000000000009"
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.PutWithdrawn(good); err != nil {
			return err
		}
		return tx.PutWithdrawn(bad)
	}); err != nil {
		t.Fatal(err)
	}
	s.db.SetMaxOpenConns(1)
	if _, err := s.db.Exec(`PRAGMA ignore_check_constraints = 1`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		col string
		val any
		// text: only the texts are wrong, which the marks do not read.
		text bool
	}{
		{"body", strings.Repeat("x", review.MaxReplyBytes+1), true},
		{"body", strings.Repeat("x", 3<<20), true},
		{"reason", strings.Repeat("x", review.MaxWithdrawReason+1), true},
		{"written_by", "user:tui", false},
		{"written_by", "github:octocat", false},
		{"written_by", []byte("agent:mcp:x\x1b"), false},
		{"written_by", "agent:mcp:x\x00user:tui", false},
		{"withdrawn_by", "agent:mcp:" + strings.Repeat("x", 4096), false},
		{"version", int64(1) << 62, false},
		{"version", -1, false},
		{"version", 1.5, false},
		{"reply_id", "rp_" + strings.Repeat("a", 4096), false},
		{"thread_id", "th_x", false},
		{"head_oid", oid("a") + "0000000000000000000000000000000", false},
		{"created_at", strings.Repeat("2", 4096), false},
	} {
		if _, err := s.db.Exec(`PRAGMA foreign_keys = 0`); err != nil {
			t.Fatal(err)
		}
		var was any
		if err := s.db.QueryRow(`SELECT ` + tc.col + ` FROM withdrawn_drafts WHERE rowid = 2`).Scan(&was); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET `+tc.col+` = ? WHERE rowid = 2`, tc.val); err != nil {
			t.Fatal(err)
		}
		if err := s.View(ctx, func(tx *Tx) error {
			ws, _, err := tx.WithdrawnOfChange(chg1, 100)
			if err != nil || len(ws) != 1 || ws[0].ReplyID != good.ReplyID {
				t.Errorf("%s = %.20q: listed %d, %v", tc.col, tc.val, len(ws), err)
			}
			marks, err := tx.WithdrawnMarks(chg1)
			// (of a row moved to another change, or with another reply id, only the good one)
			want := 1
			if tc.text {
				want = 2
			}
			if err != nil || len(marks) != want {
				t.Errorf("%s = %.20q: %d marks, %v", tc.col, tc.val, len(marks), err)
			}
			if tc.col != "reply_id" {
				if _, ok, err := tx.Withdrawn(bad.ReplyID); ok || err != nil {
					t.Errorf("%s = %.20q: read, %v", tc.col, tc.val, err)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE withdrawn_drafts SET `+tc.col+` = ? WHERE rowid = 2`, was); err != nil {
			t.Fatal(err)
		}
	}
}
