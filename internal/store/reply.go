package store

import (
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The replies to GitHub drafted here (openspec/changes/review-response design.md 3.2, 4.4):
// one draft not sent per thread.

const replyCols = `id, change_id, thread_id, body, written_by, picked, state, posted_node_id, posted_url, created_at, updated_at`

func scanReply(sc interface{ Scan(...any) error }) (review.GHReply, error) {
	var r review.GHReply
	var by, state, created, updated string
	var nodeID, url sql.NullString
	err := sc.Scan(&r.ID, &r.ChangeID, &r.ThreadID, &r.Body, &by, &r.Picked, &state, &nodeID, &url, &created, &updated)
	if err != nil {
		return r, err
	}
	r.WrittenBy, r.State = actor.Actor(by), review.ReplyState(state)
	r.PostedNodeID, r.PostedURL = nodeID.String, url.String
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	return r, nil
}

// LiveReply is the thread's reply draft not sent, if there is one.
func (t *Tx) LiveReply(threadID string) (review.GHReply, bool, error) {
	r, err := scanReply(t.tx.QueryRowContext(t.ctx, `SELECT `+replyCols+` FROM gh_replies WHERE thread_id = ? AND state = 'draft'`, threadID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// RepliesOfChange are the change's replies (drafts and sent ones), in the order made.
func (t *Tx) RepliesOfChange(changeID string) ([]review.GHReply, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+replyCols+` FROM gh_replies WHERE change_id = ? ORDER BY rowid`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.GHReply
	for rows.Next() {
		r, err := scanReply(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertReply adds a reply draft. A thread with a draft already makes it fail (the
// unique index of the live drafts).
func (t *Tx) InsertReply(r review.GHReply) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state,
  created_at, updated_at) VALUES (?,?,?,?,?,?,'draft',?,?)`,
		r.ID, r.ChangeID, r.ThreadID, r.Body, string(r.WrittenBy), r.Picked, fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt))
	return err
}

// UpdateReply writes a draft's body, writer and pick (only while it is a draft).
func (t *Tx) UpdateReply(r review.GHReply) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE gh_replies SET body = ?, written_by = ?, picked = ?, updated_at = ?
  WHERE id = ? AND state = 'draft'`, r.Body, string(r.WrittenBy), r.Picked, fmtTime(r.UpdatedAt), r.ID)
	return affectedOne(res, err)
}

// DeleteReply removes a draft (a sent reply stays).
func (t *Tx) DeleteReply(id string) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM gh_replies WHERE id = ? AND state = 'draft'`, id)
	return affectedOne(res, err)
}

// PostedReplyNodes are the node ids of the change's replies sent to GitHub (the sync does
// not remove those comments, design.md 2.4 の 7).
func (t *Tx) PostedReplyNodes(changeID string) (map[string]bool, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT posted_node_id FROM gh_replies WHERE change_id = ? AND posted_node_id IS NOT NULL`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ShowGitHubComments lets the agent's entry points show the GitHub comments of the thread
// (the user handed it off, design.md 4.3).
func (t *Tx) ShowGitHubComments(threadID string) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE comments SET agent_visible = 1 WHERE thread_id = ? AND origin = 'github' AND agent_visible = 0`, threadID)
	return err
}
