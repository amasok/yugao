package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The changes linked to the user's own pull request without asking (auto_links, migration
// 45, openspec/changes/archive/2026-12-26-send-all design-link.md 4 章), and taking such a link off (5.2).
// Anyone who can write the .git directory can write a row: it guards nothing.

// AutoLink is the record that change id was linked to the pull request of node id nodeID
// without asking, if it was (taken off or not).
func (t *ReadTx) AutoLink(id review.ChangeID, nodeID string) (review.AutoLink, bool, error) {
	a := review.AutoLink{ChangeID: id, PRNodeID: nodeID}
	var by, at, undoneAt string
	var undone bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT pr_number, `+cutBytes("head_oid", 65)+`, `+cutBytes("proposed_by", 129)+`, `+
		cutBytes("linked_at", 65)+`, `+cutBytes("undone_at", 65)+`, undone_at IS NOT NULL
  FROM auto_links WHERE change_id = ? AND pr_node_id = ? AND typeof(pr_number) = 'integer'`, id, nodeID).Scan(
		&a.PRNumber, &a.HeadOID, &by, &at, &undoneAt, &undone)
	if errors.Is(err, sql.ErrNoRows) {
		return review.AutoLink{}, false, nil
	}
	if err != nil {
		return review.AutoLink{}, false, err
	}
	a.ProposedBy, a.LinkedAt = actor.Actor(by), parseTime(at)
	if undone {
		if a.UndoneAt = parseTime(undoneAt); a.UndoneAt.IsZero() {
			a.UndoneAt = time.Unix(0, 0).UTC() // not a time, but taken off all the same
		}
	}
	return a, true, nil
}

// AutoLinkUndone reports whether the user took the pull request of node id nodeID off any
// change (it is not linked without asking then).
func (t *ReadTx) AutoLinkUndone(nodeID string) (bool, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS (SELECT 1 FROM auto_links WHERE pr_node_id = ? AND undone_at IS NOT NULL)`, nodeID).Scan(&n)
	return n != 0, err
}

// PutAutoLink records that a's change was linked without asking, in the place of what was
// recorded of the two.
func (t *Tx) PutAutoLink(a review.AutoLink) error {
	if !review.ValidPRNumber(a.PRNumber) || !review.ValidNodeID(a.PRNodeID) || !review.ValidOID(a.HeadOID) || a.LinkedAt.IsZero() || a.Undone() {
		return fmt.Errorf("store: a link without asking not of its form")
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO auto_links (change_id, pr_node_id, pr_number, head_oid, proposed_by, linked_at)
  VALUES (?,?,?,?,?,?) ON CONFLICT (change_id, pr_node_id) DO UPDATE SET pr_number = excluded.pr_number,
  head_oid = excluded.head_oid, proposed_by = excluded.proposed_by, linked_at = excluded.linked_at, undone_at = NULL`,
		a.ChangeID, a.PRNodeID, a.PRNumber, a.HeadOID, string(a.ProposedBy), fmtTime(a.LinkedAt))
	return err
}

// ForgetAutoLinks takes away every record of the pull request of node id nodeID: the user
// linked it, so what was done without asking, and its taking off, are over.
func (t *Tx) ForgetAutoLinks(nodeID string) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM auto_links WHERE pr_node_id = ?`, nodeID)
	return err
}

// localWork is whether thread t has work done here: a comment written here, a message, a
// request or a plan of the agents', or a commit tied to it.
const localWork = `(EXISTS (SELECT 1 FROM comments c WHERE c.thread_id = t.id AND c.origin = 'local')
  OR EXISTS (SELECT 1 FROM fix_links f WHERE f.thread_id = t.id)
  OR EXISTS (SELECT 1 FROM agent_messages m WHERE m.change_id = t.change_id AND m.thread_id = t.id)
  OR EXISTS (SELECT 1 FROM agent_requests r WHERE r.change_id = t.change_id AND instr(r.threads, '"' || t.id || '"') > 0)
  OR EXISTS (SELECT 1 FROM thread_plans p WHERE p.thread_id = t.id))`

// UnlinkPR takes the link of a.ChangeID to its pull request off (design-link.md 5.2): the
// change is open with no pull request, what was copied of the pull request and the records
// of what was seen of its sending are gone, and so are the drafts and proposals made for it
// (the replies, the title and body, the artifacts, the reviewers). A GitHub thread with
// work done here stays, marked gone from GitHub; the others are removed. a's record is
// marked taken off at now. The caller checked that nothing was sent and nothing is being
// sent. review.ErrChangeClosed when the change is not published with a's pull request.
func (t *Tx) UnlinkPR(a review.AutoLink, now time.Time) error {
	id := a.ChangeID
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET state = 'open', pr_number = NULL, pr_node_id = NULL, pr_url = NULL,
  pr_link_sig = NULL, stack_number = 0, stack_position = 0, stack_size = 0, proposed_reviewers = '[]', updated_at = ?
  WHERE id = ? AND state = 'published' AND role = 'mine' AND pr_number = ? AND pr_node_id = ?`, fmtTime(now), id, a.PRNumber, a.PRNodeID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return review.ErrChangeClosed
	}
	for _, q := range []string{
		`DELETE FROM pr_snapshots WHERE change_id = ?`,
		`DELETE FROM pr_artifacts WHERE change_id = ?`,
		`DELETE FROM pr_artifact_reads WHERE change_id = ?`,
		`DELETE FROM send_seen WHERE change_id = ?`,
		`DELETE FROM pr_edits WHERE change_id = ?`,
		`DELETE FROM artifact_drafts WHERE change_id = ?`,
		`DELETE FROM gh_replies WHERE change_id = ? AND state = 'draft'`,
	} {
		if _, err := t.tx.ExecContext(t.ctx, q, id); err != nil {
			return err
		}
	}
	gone, err := t.unusedGitHubThreads(id)
	if err != nil {
		return err
	}
	for _, th := range gone {
		if err := t.DeleteThread(th); err != nil {
			return err
		}
	}
	if _, err := t.tx.ExecContext(t.ctx, `UPDATE threads SET gh_gone = 1, gh_awaiting = 0, gh_can_reply = 0, gh_can_resolve = 0,
  resolve_on_send = 0, updated_at = ? WHERE change_id = ? AND origin = 'github'`, fmtTime(now), id); err != nil {
		return err
	}
	res, err = t.tx.ExecContext(t.ctx, `UPDATE auto_links SET undone_at = ? WHERE change_id = ? AND pr_node_id = ?`, fmtTime(now), id, a.PRNodeID)
	return affectedOne(res, err)
}

// unusedGitHubThreads are the GitHub threads of change id with no work done here.
func (t *ReadTx) unusedGitHubThreads(id review.ChangeID) ([]review.ThreadID, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT t.id FROM threads t WHERE t.change_id = ? AND t.origin = 'github' AND NOT `+localWork+` ORDER BY t.rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.ThreadID
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		th, err := threadID(s)
		if err != nil {
			return nil, err
		}
		out = append(out, th)
	}
	return out, rows.Err()
}
