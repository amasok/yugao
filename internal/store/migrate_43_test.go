package store

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 43 (#419, openspec/changes/archive/2026-12-26-send-all design-approve.md 1.1): the table send_seen,
// empty (nothing accepted before counts as seen), and no other table changed.
func TestMigration43AddsSendSeen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(42, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	queries := []string{`SELECT * FROM changes`,
		`SELECT name, sql FROM sqlite_master WHERE tbl_name <> 'send_seen' ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	s.Close()
	if s, err = openAt(43, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if after := rowsDump(t, s, q); after != before[i] {
			t.Errorf("%s:\n%s\nwas\n%s", q, after, before[i])
		}
	}
	if v := userVersion(t, s); v != 43 {
		t.Errorf("user_version = %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM send_seen`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// A record is one an item of a change: put again it is replaced, and it goes with its change.
func TestSendSeen(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	a := review.SendSeen{ChangeID: chg1, Item: review.SendPush, Digest: "d1", SeenAt: t0, MAC: "m1"}
	b := a
	b.Digest, b.MAC = "d2", "m2"
	other := a
	other.Item = review.SendPublish
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		for _, r := range []review.SendSeen{a, other, b} {
			if err := tx.PutSendSeen(r); err != nil {
				return err
			}
		}
		if got, ok, err := tx.SendSeen(chg1, review.SendPush); err != nil || !ok || !got.SeenAt.Equal(t0) ||
			got.Digest != "d2" || got.MAC != "m2" || got.Item != review.SendPush || got.ChangeID != chg1 {
			t.Errorf("read = %+v %v %v", got, ok, err)
		}
		if err := tx.DeleteSendSeen(chg1, review.SendPush); err != nil {
			return err
		}
		if err := tx.DeleteSendSeen(chg1, review.SendPush); err != nil {
			return err
		}
		if _, ok, err := tx.SendSeen(chg1, review.SendPush); ok || err != nil {
			t.Errorf("after deleting: %v %v", ok, err)
		}
		if _, ok, err := tx.SendSeen(chg1, review.SendPublish); !ok || err != nil {
			t.Errorf("the other item: %v %v", ok, err)
		}
		unsigned := a
		unsigned.MAC = ""
		if tx.PutSendSeen(unsigned) == nil {
			t.Error("a record without a signature was written")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM changes WHERE id = ?`, chg1); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM send_seen`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left after the change went, %v", n, err)
	}
}
