package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The proposal of rewriting a published change's pull request (pr_edits, #166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 2 章・3 章): one row a change. Anyone who can write
// the .git directory can write it: the writer is shown, never trusted, and what is sent is
// what the user approved on the confirmation screen.

// PREdit is change id's proposal, if it has one.
func (t *ReadTx) PREdit(id review.ChangeID) (review.PREdit, bool, error) {
	var e review.PREdit
	var chg, by, createdAt, updatedAt string
	var title, body, seenTitle, seenBody sql.NullString
	err := t.tx.QueryRowContext(t.ctx, `SELECT change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at
  FROM pr_edits WHERE change_id = ?`, id).Scan(&chg, &title, &body, &seenTitle, &seenBody, &by, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	if e.ChangeID, err = changeID(chg); err != nil {
		return review.PREdit{}, false, err
	}
	if title.Valid {
		e.Title = &title.String
	}
	if body.Valid {
		e.Body = &body.String
	}
	e.SeenTitle, e.SeenBody = seenTitle.String, seenBody.String
	e.CreatedBy = actor.Actor(by)
	e.CreatedAt, e.UpdatedAt = parseTime(createdAt), parseTime(updatedAt)
	return e, true, nil
}

// PutPREdit writes the change's proposal (one row a change, replaced). A proposal that
// changes nothing is not written (DeletePREdit takes it away).
func (t *Tx) PutPREdit(e review.PREdit) error {
	if e.Empty() {
		return fmt.Errorf("store: a proposal that changes nothing")
	}
	title, seenTitle := optStr(e.Title), nullStr(e.SeenTitle)
	body, seenBody := optStr(e.Body), nullStr(e.SeenBody)
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO pr_edits (change_id, title, body, seen_title, seen_body, created_by, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET title = excluded.title, body = excluded.body, seen_title = excluded.seen_title,
  seen_body = excluded.seen_body, created_by = excluded.created_by, updated_at = excluded.updated_at`,
		e.ChangeID, title, body, seenTitle, seenBody, string(e.CreatedBy), fmtTime(e.CreatedAt), fmtTime(e.UpdatedAt))
	return err
}

// DeletePREdit takes change id's proposal away (nothing when it has none).
func (t *Tx) DeletePREdit(id review.ChangeID) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM pr_edits WHERE change_id = ?`, id)
	return err
}

// optStr is a nullable column's value: NULL for nil.
func optStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
