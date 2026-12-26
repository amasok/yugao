package store

import (
	"errors"

	"github.com/amasok/yugao/internal/domain/review"
)

// What yugao moved by itself to be as on GitHub (auto_follows, migration 44,
// openspec/changes/archive/2026-12-26-send-all design-follow.md 5 章). Anyone who can write the .git directory
// can write a row: it is only shown.

// maxFollowValue is the most bytes read of a branch's name or a commit.
const maxFollowValue = 255

// AutoFollows are those of change id, the newest first, at most review.MaxAutoFollows. A
// row of another kind than yugao's is left out.
func (t *ReadTx) AutoFollows(id review.ChangeID) ([]review.AutoFollow, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT id, `+cutBytes("kind", 16)+`, `+cutBytes("from_value", maxFollowValue)+`, `+
		cutBytes("to_value", maxFollowValue)+`, CAST(commits AS INTEGER), `+cutBytes("at", 65)+`
  FROM auto_follows WHERE change_id = ? AND kind IN ('base','head') ORDER BY id DESC LIMIT ?`, id, review.MaxAutoFollows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.AutoFollow
	for rows.Next() {
		f := review.AutoFollow{ChangeID: id}
		var kind, at string
		if err := rows.Scan(&f.ID, &kind, &f.From, &f.To, &f.Commits, &at); err != nil {
			return nil, err
		}
		f.Kind, f.At = review.AutoFollowKind(kind), parseTime(at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddAutoFollow records f, and drops the oldest of its change past review.MaxAutoFollows.
func (t *Tx) AddAutoFollow(f review.AutoFollow) error {
	if f.From == "" || f.To == "" {
		return errors.New("store: what was followed without its values")
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO auto_follows (change_id, kind, from_value, to_value, commits, at) VALUES (?,?,?,?,?,?)`,
		f.ChangeID, string(f.Kind), f.From, f.To, f.Commits, fmtTime(f.At)); err != nil {
		return err
	}
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM auto_follows WHERE change_id = ? AND id NOT IN (
  SELECT id FROM auto_follows WHERE change_id = ? ORDER BY id DESC LIMIT ?)`, f.ChangeID, f.ChangeID, review.MaxAutoFollows)
	return err
}
