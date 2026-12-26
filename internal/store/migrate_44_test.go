package store

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 44 (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md 5 章): the table
// auto_follows, empty, and no other table changed.
func TestMigration44AddsAutoFollows(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(43, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	queries := []string{`SELECT * FROM changes`,
		`SELECT name, sql FROM sqlite_master WHERE tbl_name NOT IN ('auto_follows', 'sqlite_sequence') ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	s.Close()
	if s, err = openAt(44, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if after := rowsDump(t, s, q); after != before[i] {
			t.Errorf("%s:\n%s\nwas\n%s", q, after, before[i])
		}
	}
	if v := userVersion(t, s); v != 44 {
		t.Errorf("user_version = %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM auto_follows`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// The newest 50 of a change are kept, the newest first; another change's are its own.
func TestAutoFollowsKeepTheNewest(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	const more = 3
	if err := s.Update(ctx, func(tx *Tx) error {
		for id, head := range map[string]string{chg1: "feat/a", chg2: "feat/b"} {
			if err := tx.InsertChange(sampleChange(id, head)); err != nil {
				return err
			}
		}
		if err := tx.AddAutoFollow(review.AutoFollow{ChangeID: chg2, Kind: review.FollowHead, From: "a", To: "b", Commits: 2, At: t0}); err != nil {
			return err
		}
		for i := range review.MaxAutoFollows + more {
			if err := tx.AddAutoFollow(review.AutoFollow{ChangeID: chg1, Kind: review.FollowBase, From: fmt.Sprintf("b%d", i),
				To: fmt.Sprintf("b%d", i+1), At: t0}); err != nil {
				return err
			}
		}
		if tx.AddAutoFollow(review.AutoFollow{ChangeID: chg1, Kind: "other", From: "a", To: "b", At: t0}) == nil {
			t.Error("a kind of no form was written")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		got, err := tx.AutoFollows(chg1)
		if err != nil {
			return err
		}
		if len(got) != review.MaxAutoFollows || got[0].To != fmt.Sprintf("b%d", review.MaxAutoFollows+more) ||
			got[len(got)-1].From != fmt.Sprintf("b%d", more) || got[0].Kind != review.FollowBase || !got[0].At.Equal(t0) || got[0].ID <= got[1].ID {
			t.Errorf("%d rows, the first %+v, the last %+v", len(got), got[0], got[len(got)-1])
		}
		if got, err = tx.AutoFollows(chg2); err != nil || len(got) != 1 || got[0].Commits != 2 || got[0].Kind != review.FollowHead {
			t.Errorf("the other change's: %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM auto_follows WHERE change_id = ?`, chg1).Scan(&n); err != nil || n != review.MaxAutoFollows {
		t.Errorf("%d rows kept, %v", n, err)
	}
}
