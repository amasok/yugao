package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The replies to GitHub drafted here (openspec/changes/archive/2026-12-04-review-response design.md 3.2, 4.4):
// one draft not sent per thread.

// The version is read as 1 when it is no positive integer, and the head as none when it is
// no oid (a row is not trusted).
const replyCols = `id, change_id, thread_id, body, written_by, picked, state, posted_node_id, posted_url, on_pending, created_at, updated_at, memo, accepted_at,
  CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000 THEN version ELSE 1 END,
  CASE WHEN typeof(head_oid) = 'text' AND length(head_oid) <= 64 THEN head_oid END`

func scanReply(sc interface{ Scan(...any) error }) (review.GHReply, error) {
	var r review.GHReply
	var chg, th, by, state, created, updated string
	var nodeID, url, accepted, head sql.NullString
	var onPending int
	err := sc.Scan(&r.ID, &chg, &th, &r.Body, &by, &r.Picked, &state, &nodeID, &url, &onPending, &created, &updated, &r.Memo, &accepted,
		&r.Version, &head)
	if err == nil && accepted.Valid {
		r.AcceptedAt = parseTime(accepted.String)
	}
	if err != nil {
		return r, err
	}
	if r.ChangeID, err = changeID(chg); err != nil {
		return review.GHReply{}, err
	}
	if r.ThreadID, err = threadID(th); err != nil {
		return review.GHReply{}, err
	}
	r.WrittenBy, r.State, r.OnPending = actor.Actor(by), review.ReplyState(state), review.PendingState(onPending)
	r.PostedNodeID, r.PostedURL = nodeID.String, url.String
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	if review.ValidOID(head.String) {
		r.HeadOID = head.String
	}
	return r, nil
}

// LiveReply is the thread's reply draft not sent, if there is one.
func (t *ReadTx) LiveReply(threadID review.ThreadID) (review.GHReply, bool, error) {
	r, err := scanReply(t.tx.QueryRowContext(t.ctx, `SELECT `+replyCols+` FROM gh_replies WHERE thread_id = ? AND state = 'draft'`, threadID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// RepliesOfChange are the change's replies (drafts and sent ones), in the order made.
func (t *ReadTx) RepliesOfChange(changeID review.ChangeID) ([]review.GHReply, error) {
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
  created_at, updated_at, memo, accepted_at, version, head_oid) VALUES (?,?,?,?,?,?,'draft',?,?,?,?,?,?)`,
		r.ID, r.ChangeID, r.ThreadID, r.Body, string(r.WrittenBy), r.Picked, fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt), r.Memo,
		nullTime(r.AcceptedAt), max(r.Version, 1), nullStr(r.HeadOID))
	if err != nil {
		return err
	}
	return t.replyProposed(r)
}

// UpdateReply writes a draft's body, writer, pick, memo, acceptance, version and head (only
// while it is a draft).
func (t *Tx) UpdateReply(r review.GHReply) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE gh_replies SET body = ?, written_by = ?, picked = ?, memo = ?, updated_at = ?,
  accepted_at = ?, version = ?, head_oid = ? WHERE id = ? AND state = 'draft'`, r.Body, string(r.WrittenBy), r.Picked, r.Memo,
		fmtTime(r.UpdatedAt), nullTime(r.AcceptedAt), max(r.Version, 1), nullStr(r.HeadOID), r.ID)
	if err := affectedOne(res, err); err != nil {
		return err
	}
	return t.replyProposed(r)
}

// DeleteReply removes a draft (a sent reply stays).
func (t *Tx) DeleteReply(id string) error {
	res, err := t.tx.ExecContext(t.ctx, `DELETE FROM gh_replies WHERE id = ? AND state = 'draft'`, id)
	return affectedOne(res, err)
}

// PostedReplyNodes are the node ids of the change's replies sent to GitHub (the sync does
// not remove those comments, design.md 2.4 の 7).
func (t *ReadTx) PostedReplyNodes(changeID review.ChangeID) (map[string]bool, error) {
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

// ShowGitHubComments lets the agent's entry points show the GitHub comments ids of the
// thread (the user handed it off, design.md 4.3).
func (t *Tx) ShowGitHubComments(threadID review.ThreadID, ids []review.CommentID) error {
	for _, id := range ids {
		if _, err := t.tx.ExecContext(t.ctx, `UPDATE comments SET agent_visible = 1
  WHERE id = ? AND thread_id = ? AND origin = 'github' AND agent_visible = 0`, id, threadID); err != nil {
			return err
		}
	}
	return nil
}

// Reply is reply id (a draft or a sent one).
func (t *ReadTx) Reply(id string) (review.GHReply, bool, error) {
	r, err := scanReply(t.tx.QueryRowContext(t.ctx, `SELECT `+replyCols+` FROM gh_replies WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// PostReply marks reply id of thread threadID sent (design.md 6.4): posted, with the body
// that was sent and GitHub's comment. Only a draft of that thread is changed; it reports
// whether one was. onPending: it was stacked on the viewer's pending review
// (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章).
func (t *Tx) PostReply(p review.PostedReply, now time.Time) (bool, error) {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE gh_replies SET state = 'posted', body = ?, picked = 0, memo = 0, posted_node_id = ?,
  posted_url = ?, on_pending = ?, updated_at = ? WHERE id = ? AND thread_id = ? AND state = 'draft'`,
		p.Body, nullStr(p.NodeID), nullStr(p.URL), boolInt(p.OnPending), fmtTime(now), p.ID, p.ThreadID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetReplyPending writes where posted reply id is on the viewer's pending review (the sync,
// design-pending.md 5 章). Only a posted reply that was stacked (on_pending not 0) changes.
func (t *Tx) SetReplyPending(id string, s review.PendingState, now time.Time) error {
	if s != review.NotPending && s != review.StackedPending && s != review.GonePending {
		return errors.New("store: an unknown pending state")
	}
	_, err := t.tx.ExecContext(t.ctx, `UPDATE gh_replies SET on_pending = ?, updated_at = ? WHERE id = ? AND state = 'posted'
  AND on_pending != 0`, int(s), fmtTime(now), id)
	return err
}

// AddPostedComment adds the comment the outbox sent to a GitHub thread (design.md 6.4),
// unless the sync put it in first (the same node id in the thread).
func (t *Tx) AddPostedComment(c review.Comment) error {
	args := append([]any{c.ID, c.ThreadID, string(c.Author), c.Body, fmtTime(c.CreatedAt), fmtTime(c.UpdatedAt)}, ghCommentArgs(c)...)
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin,
  gh_node_id, gh_url, gh_kind, gh_review_state, gh_author_type, gh_insider, gh_edited, gh_local_at, hidden_html, truncated,
  seen, agent_visible, imported_at)
  VALUES (?,?,?,'sent_local',?,?,?,'github',?,?,?,?,?,?,?,?,?,?,?,?,?)
  ON CONFLICT DO NOTHING`, args...)
	return err
}
