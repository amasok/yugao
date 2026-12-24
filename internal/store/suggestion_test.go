package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 35 (openspec/changes/archive/2026-12-24-withdraw-accepted design.md 3.1) only adds a table:
// the drafts and the withdrawn ones of a store of 34 stay as they were.
func TestMigrate35(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 35 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:34])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	want := putDraft(t, s, wdReply)
	gone := withdrawnOf(want)
	gone.ReplyID = "rp_01J00000000000000000000002"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutWithdrawn(gone) }); err != nil {
		t.Fatal(err)
	}
	s.Close()

	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		if r, ok, err := tx.LiveReply(th1); err != nil || !ok || r != want {
			t.Errorf("the draft = %+v, %v, %v, want %+v", r, ok, err, want)
		}
		if w, ok, err := tx.Withdrawn(gone.ReplyID); err != nil || !ok || w != gone {
			t.Errorf("the withdrawn = %+v, %v, %v", w, ok, err)
		}
		if has, kept, err := tx.HasSuggestionRow(wdReply); err != nil || has || kept {
			t.Errorf("suggested: %v, %v, %v", has, kept, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func suggestionOf(r review.GHReply) review.WithdrawSuggestion {
	return review.WithdrawSuggestion{ReplyID: r.ID, ChangeID: r.ChangeID, ThreadID: r.ThreadID, Version: r.Version, Reason: "直った",
		SuggestedBy: r.WrittenBy, Request: wdReq2, Head: oid("b"), At: t0.Add(time.Hour)}
}

// A suggestion is read as it was made, one a draft, and answered once.
func TestSuggestionRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	r := putDraft(t, s, wdReply)
	want := suggestionOf(r)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSuggestion(want) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSuggestion(want) }); err == nil {
		t.Error("suggested twice")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if got, ok, err := tx.Suggestion(wdReply); err != nil || !ok || got != want {
			t.Errorf("read = %+v, %v, %v, want %+v", got, ok, err, want)
		}
		if err := tx.DecideSuggestion(wdReply, review.SuggestionTaken, t0.Add(2*time.Hour)); err != nil {
			return err
		}
		if err := tx.DecideSuggestion(wdReply, review.SuggestionKept, t0.Add(3*time.Hour)); err == nil {
			t.Error("answered twice")
		}
		if got, ok, err := tx.Suggestion(wdReply); err != nil || !ok || !got.Decided {
			t.Errorf("answered = %+v, %v, %v", got, ok, err)
		}
		if has, kept, err := tx.HasSuggestionRow(wdReply); err != nil || !has || kept {
			t.Errorf("the row: %v, %v, %v", has, kept, err)
		}
		// Withdrawn as suggested: the user withdrew it.
		if err := tx.PutWithdrawn(withdrawnOf(r)); err != nil {
			return err
		}
		if w, ok, err := tx.Withdrawn(wdReply); err != nil || !ok || !w.ByUser {
			t.Errorf("withdrawn = %+v, %v, %v", w, ok, err)
		}
		if has, err := tx.HasWithdrawnRow(wdReply); err != nil || !has {
			t.Errorf("the withdrawn row: %v, %v", has, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSuggestionChecks(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	r := putDraft(t, s, wdReply)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSuggestion(suggestionOf(r)) }); err != nil {
		t.Fatal(err)
	}
	for col, v := range map[string]string{"reason": strings.Repeat("あ", 342), "suggested_by": "user:tui", "decision": "yes"} {
		if _, err := s.db.Exec(`UPDATE withdraw_suggestions SET `+col+` = ?`, v); err == nil {
			t.Errorf("%s = %.20q was taken", col, v)
		}
	}
	if _, err := s.db.Exec(`UPDATE withdraw_suggestions SET reason = ''`); err == nil {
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
	if err := s.db.QueryRow(`SELECT count(*) FROM withdraw_suggestions`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left, %v", n, err)
	}
}

// A row not of its form (written from outside) is none, yet still a row: nothing is written
// over it. One that says it was answered in any way is answered.
func TestSuggestionRowNotTrusted(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	r := putDraft(t, s, wdReply)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSuggestion(suggestionOf(r)) }); err != nil {
		t.Fatal(err)
	}
	read := func() (got review.WithdrawSuggestion, ok, has bool) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			if got, ok, err = tx.Suggestion(wdReply); err != nil {
				return err
			}
			has, _, err = tx.HasSuggestionRow(wdReply)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got, ok, has
	}
	for col, v := range map[string]any{"suggested_by": "agent:mcp:x\x1b[2J", "version": "many", "head_oid": "main", "request_id": "req",
		"suggested_at": "yesterday", "reason": "\u200b"} {
		var was any
		if err := s.db.QueryRow(`SELECT ` + col + ` FROM withdraw_suggestions`).Scan(&was); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE withdraw_suggestions SET `+col+` = ?`, v); err != nil {
			t.Fatal(err)
		}
		if got, ok, has := read(); ok || !has {
			t.Errorf("%s = %q was read: %+v (a row: %v)", col, v, got, has)
		}
		if _, err := s.db.Exec(`UPDATE withdraw_suggestions SET `+col+` = ?`, was); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok, _ := read(); !ok || got.Decided {
		t.Fatalf("the row again: %+v, %v", got, ok)
	}
	if _, err := s.db.Exec(`UPDATE withdraw_suggestions SET decided_at = 'x'`); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := read(); !ok || !got.Decided {
		t.Errorf("answered at no time: %+v, %v", got, ok)
	}
}
