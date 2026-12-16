package store

import (
	"database/sql"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The threads' marks of the viewer (thread_marks, migration 16, openspec/changes/archive/2026-12-17-tui-redesign
// design-store.md 1 章). Anyone who can write the .git directory can write the table, so a
// value not of its form (an oid that is not one, a time that does not read) is read as
// none: it only changes what marks a thread shows.

// ThreadMarks are the marks of change changeID's threads, by thread.
func (t *ReadTx) ThreadMarks(changeID review.ChangeID) (map[review.ThreadID]review.ThreadMark, error) {
	// touched_seen is read as 1 or 0 whatever was written there (a text, a NULL), and the
	// other columns as text: a value of no form is none, never an error that stops the list.
	rows, err := t.tx.QueryContext(t.ctx, `SELECT ifnull(CAST(m.thread_id AS TEXT), ''), CAST(m.seen_at AS TEXT),
  CAST(m.touched_oid AS TEXT), CASE WHEN typeof(m.touched_seen) = 'integer' AND m.touched_seen = 1 THEN 1 ELSE 0 END,
  CAST(m.checked_oid AS TEXT)
  FROM thread_marks m JOIN threads th ON th.id = m.thread_id WHERE th.change_id = ?`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[review.ThreadID]review.ThreadMark{}
	for rows.Next() {
		var id string
		var seen, touched, checked sql.NullString
		var touchedSeen sql.NullInt64
		if err := rows.Scan(&id, &seen, &touched, &touchedSeen, &checked); err != nil {
			return nil, err
		}
		tid, err := threadID(id)
		if err != nil {
			continue // not of an id's form: no thread of the change's has it
		}
		m := review.ThreadMark{ThreadID: tid}
		if seen.Valid {
			m.SeenAt = parseTime(seen.String)
		}
		if review.ValidOID(touched.String) {
			m.TouchedOID, m.TouchedSeen = touched.String, touchedSeen.Int64 == 1
		}
		if review.ValidOID(checked.String) {
			m.CheckedOID = checked.String
		}
		out[tid] = m
	}
	return out, rows.Err()
}

// SeenHead is the head of change id the user last opened its review screen on ("" for
// none, or a value not of an oid's form).
func (t *ReadTx) SeenHead(id review.ChangeID) (string, error) {
	var oid sql.NullString
	err := t.tx.QueryRowContext(t.ctx, `SELECT CAST(seen_head_oid AS TEXT) FROM changes WHERE id = ?`, id).Scan(&oid)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil || !review.ValidOID(oid.String) {
		return "", err
	}
	return oid.String, nil
}

// PutSeenHead records that the user opened change id's review screen on head oid.
func (t *Tx) PutSeenHead(id review.ChangeID, oid string) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET seen_head_oid = ? WHERE id = ?`, nullStr(oid), id)
	return err
}

// PutSeen records that the user opened thread id at at: its fix, if any, is looked at too.
func (t *Tx) PutSeen(id review.ThreadID, at time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO thread_marks (thread_id, seen_at, touched_seen) VALUES (?, ?, 1)
  ON CONFLICT (thread_id) DO UPDATE SET seen_at = excluded.seen_at, touched_seen = 1`, id, fmtTime(at))
	return err
}

// PutTouched records that thread id's commits were checked up to checked: touched, when
// not "", is the newest commit that changed its lines among them (not looked at yet, unless
// it is the one recorded and looked at: two checks racing do not take back a look); ""
// keeps the one recorded.
func (t *Tx) PutTouched(id review.ThreadID, touched, checked string) error {
	if touched == "" {
		_, err := t.tx.ExecContext(t.ctx, `INSERT INTO thread_marks (thread_id, checked_oid) VALUES (?, ?)
  ON CONFLICT (thread_id) DO UPDATE SET checked_oid = excluded.checked_oid`, id, nullStr(checked))
		return err
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO thread_marks (thread_id, touched_oid, touched_seen, checked_oid) VALUES (?, ?, 0, ?)
  ON CONFLICT (thread_id) DO UPDATE SET touched_oid = excluded.touched_oid,
  touched_seen = CASE WHEN thread_marks.touched_oid IS excluded.touched_oid THEN thread_marks.touched_seen ELSE 0 END,
  checked_oid = excluded.checked_oid`,
		id, touched, nullStr(checked))
	return err
}
