package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The title and body the lines of a change's threads about them are of (body_texts, #253,
// openspec/changes/archive/2026-12-23-body-threads design.md 3.2): one row a change, made with its first such
// thread.

// BodyTexts are the texts the stored lines of change id's threads are of, if it has any.
func (t *ReadTx) BodyTexts(id review.ChangeID) (review.BodyTexts, bool, error) {
	var b review.BodyTexts
	err := t.tx.QueryRowContext(t.ctx, `SELECT title, body FROM body_texts WHERE change_id = ?`, id).Scan(&b.Title, &b.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return b, false, nil
	}
	return b, err == nil, err
}

// PutBodyTexts writes the texts the stored lines of change id's threads are of from now on:
// the caller moves the threads there are (MoveBodyThread) in the same transaction.
func (t *Tx) PutBodyTexts(id review.ChangeID, b review.BodyTexts, now time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO body_texts (change_id, title, body, updated_at) VALUES (?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET title = excluded.title, body = excluded.body, updated_at = excluded.updated_at`,
		id, b.Title, b.Body, fmtTime(now))
	return err
}

// MoveBodyThread writes where thread id, about the title or the body, points now: its lines
// and whether its text was rewritten. What it was made on (the part, the quote) stays.
func (t *Tx) MoveBodyThread(id review.ThreadID, p review.BodyPlace) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET start_line = ?, line = ?, outdated = ?
  WHERE id = ? AND about IS NOT NULL AND path IS NULL AND origin = 'local'`,
		nullInt(p.StartLine), nullInt(p.Line), p.Changed, id)
	return affectedOne(res, err)
}
