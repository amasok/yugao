package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/review"
)

// What the user saw of what is to be sent (send_seen, migration 43, openspec/changes/archive/2026-12-26-send-all
// design-approve.md 1 章): one row an item of a change, the last. Anyone who can write the
// .git directory can write a row: it says nothing until its signature is checked (app's
// sendSeenOf), so a row is read as it is, whatever it holds.

// SendSeen is the record of item of change id, not checked, if it has one.
func (t *ReadTx) SendSeen(id review.ChangeID, item review.SendItemName) (review.SendSeen, bool, error) {
	s := review.SendSeen{ChangeID: id, Item: item}
	var at string
	err := t.tx.QueryRowContext(t.ctx, `SELECT `+cutBytes("digest", 65)+`, `+cutBytes("seen_at", 65)+`, `+cutBytes("mac", 65)+`
  FROM send_seen WHERE change_id = ? AND item = ?`, id, string(item)).Scan(&s.Digest, &at, &s.MAC)
	if errors.Is(err, sql.ErrNoRows) {
		return review.SendSeen{}, false, nil
	}
	if err != nil {
		return review.SendSeen{}, false, err
	}
	s.SeenAt = parseTime(at)
	return s, true, nil
}

// PutSendSeen writes s in the place of the record of its item.
func (t *Tx) PutSendSeen(s review.SendSeen) error {
	if s.Item == "" || s.Digest == "" || s.MAC == "" {
		return fmt.Errorf("store: a record of what was seen without its item, digest or signature")
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO send_seen (change_id, item, digest, seen_at, mac) VALUES (?,?,?,?,?)
  ON CONFLICT (change_id, item) DO UPDATE SET digest = excluded.digest, seen_at = excluded.seen_at, mac = excluded.mac`,
		s.ChangeID, string(s.Item), s.Digest, fmtTime(s.SeenAt), s.MAC)
	return err
}

// DeleteSendSeen takes away the record of item of change id (nothing when it has none).
func (t *Tx) DeleteSendSeen(id review.ChangeID, item review.SendItemName) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM send_seen WHERE change_id = ? AND item = ?`, id, string(item))
	return err
}
