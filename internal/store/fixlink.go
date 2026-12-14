package store

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

const fixLinkCols = `f.thread_id, f.oid, f.source, f.lost, f.linked_by, f.linked_at`

// FixLinksOfChange are the fix links of every thread of the change, in the order they
// were made.
func (t *ReadTx) FixLinksOfChange(changeID review.ChangeID) ([]review.FixLink, error) {
	return t.fixLinks(`SELECT `+fixLinkCols+` FROM fix_links f JOIN threads th ON th.id = f.thread_id
  WHERE th.change_id = ? ORDER BY f.rowid`, string(changeID))
}

// FixLinks are the thread's fix links, in the order they were made.
func (t *ReadTx) FixLinks(threadID review.ThreadID) ([]review.FixLink, error) {
	return t.fixLinks(`SELECT `+fixLinkCols+` FROM fix_links f WHERE f.thread_id = ? ORDER BY f.rowid`, string(threadID))
}

func (t *ReadTx) fixLinks(q, arg string) ([]review.FixLink, error) {
	rows, err := t.tx.QueryContext(t.ctx, q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.FixLink
	for rows.Next() {
		var l review.FixLink
		var th, source, by, at string
		if err := rows.Scan(&th, &l.OID, &source, &l.Lost, &by, &at); err != nil {
			return nil, err
		}
		if l.ThreadID, err = threadID(th); err != nil {
			return nil, err
		}
		l.Source, l.LinkedBy, l.LinkedAt = review.LinkSource(source), actor.Actor(by), parseTime(at)
		out = append(out, l)
	}
	return out, rows.Err()
}

// InsertFixLink adds l. A link of the same thread and commit is left as it is (the first
// source stays).
func (t *Tx) InsertFixLink(l review.FixLink) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT OR IGNORE INTO fix_links (thread_id, oid, source, lost, linked_by, linked_at)
  VALUES (?,?,?,?,?,?)`, string(l.ThreadID), l.OID, string(l.Source), l.Lost, string(l.LinkedBy), fmtTime(l.LinkedAt))
	return err
}

// DeleteFixLink removes the link of the thread and the commit.
func (t *Tx) DeleteFixLink(threadID review.ThreadID, oid string) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM fix_links WHERE thread_id = ? AND oid = ?`, string(threadID), oid)
	return affectedOne(res, err)
}

// SetFixLinkLost marks the link of the thread and the commit lost (or found again).
func (t *Tx) SetFixLinkLost(threadID review.ThreadID, oid string, lost bool) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE fix_links SET lost = ? WHERE thread_id = ? AND oid = ?`, lost, string(threadID), oid)
	return affectedOne(res, err)
}
