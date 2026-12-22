package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// What the user asks an agent (agent_requests, migration 19, openspec/changes/archive/2026-12-17-tui-redesign
// design-store.md 4 章). Anyone who can write the .git directory can write the table, so a
// row is not trusted: one whose id, change, kind or state does not read is left out, and so
// is a thread id that is no thread's. The moves between the states are conditional updates
// (one row whose state is still the one expected), so that two agents never both take one.

const requestCols = `ifnull(CAST(id AS TEXT), ''), ifnull(CAST(change_id AS TEXT), ''), ifnull(CAST(kind AS TEXT), ''),
  ifnull(CAST(note AS TEXT), ''), ifnull(CAST(threads AS TEXT), ''), ifnull(CAST(head_oid AS TEXT), ''),
  ifnull(CAST(state AS TEXT), ''), ifnull(CAST(taken_by AS TEXT), ''), ifnull(CAST(taken_at AS TEXT), ''),
  ifnull(CAST(worktree AS TEXT), ''), ifnull(CAST(result_oid AS TEXT), ''), ifnull(CAST(result_note AS TEXT), ''),
  ifnull(CAST(created_by AS TEXT), ''), ifnull(CAST(created_at AS TEXT), ''), ifnull(CAST(updated_at AS TEXT), ''),
  ifnull(CAST(accepted_oid AS TEXT), ''), ifnull(CAST(pushed_oid AS TEXT), '')`

// InsertRequest adds request r. Past review.MaxRequests in the store, the oldest ended
// ones (done, failed, withdrawn, canceled) go.
func (t *Tx) InsertRequest(r review.Request) error {
	ths := make([]string, 0, len(r.Threads))
	for _, id := range r.Threads {
		ths = append(ths, string(id))
	}
	b, err := json.Marshal(ths)
	if err != nil {
		return err
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state,
  created_by, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`, r.ID, r.ChangeID, string(r.Kind), r.Note, string(b),
		r.HeadOID, string(r.State), string(r.CreatedBy), fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt)); err != nil {
		return err
	}
	_, err = t.tx.ExecContext(t.ctx, `DELETE FROM agent_requests WHERE rowid IN (
  SELECT rowid FROM agent_requests WHERE state NOT IN ('queued','taken') ORDER BY rowid
  LIMIT max(0, (SELECT count(*) FROM agent_requests) - ?))`, review.MaxRequests)
	return err
}

// Request is the request of id (review.ErrNoRequest when there is none that reads).
func (t *ReadTx) Request(id string) (review.Request, error) {
	rs, err := t.requests(`SELECT `+requestCols+` FROM agent_requests WHERE id = ?`, id)
	if err != nil {
		return review.Request{}, err
	}
	if len(rs) == 0 {
		return review.Request{}, review.ErrNoRequest
	}
	return rs[0], nil
}

// Requests are the requests in the order asked: change changeID's, or all ("").
func (t *ReadTx) Requests(changeID review.ChangeID) ([]review.Request, error) {
	if changeID == "" {
		return t.requests(`SELECT ` + requestCols + ` FROM agent_requests ORDER BY rowid`)
	}
	return t.requests(`SELECT `+requestCols+` FROM agent_requests WHERE change_id = ? ORDER BY rowid`, changeID)
}

func (t *ReadTx) requests(q string, args ...any) ([]review.Request, error) {
	rows, err := t.tx.QueryContext(t.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.Request
	for rows.Next() {
		var r review.Request
		var chg, kind, ths, state, takenBy, takenAt, createdBy, createdAt, updatedAt string
		if err := rows.Scan(&r.ID, &chg, &kind, &r.Note, &ths, &r.HeadOID, &state, &takenBy, &takenAt,
			&r.Worktree, &r.ResultOID, &r.ResultNote, &createdBy, &createdAt, &updatedAt, &r.AcceptedOID, &r.PushedOID); err != nil {
			return nil, err
		}
		// The oids and the path are an agent's to write (the .git directory): one not of its
		// form is none.
		if !review.ValidOID(r.ResultOID) {
			r.ResultOID = ""
		}
		if !review.ValidOID(r.AcceptedOID) || r.AcceptedOID != r.ResultOID {
			r.AcceptedOID = ""
		}
		if !review.ValidOID(r.PushedOID) || r.PushedOID != r.AcceptedOID {
			r.PushedOID = ""
		}
		r.Kind, r.State = review.RequestKind(kind), review.RequestState(state)
		r.CreatedBy = actor.Actor(createdBy)
		cid, err := changeID(chg)
		if err != nil || !review.ValidID(review.PrefixRequest, r.ID) ||
			!review.ValidRequestKind(r.Kind) || !review.ValidRequestState(r.State) || !requester(r.CreatedBy, r.Kind) {
			continue
		}
		r.ChangeID = cid
		var ids []string
		if err := json.Unmarshal([]byte(ths), &ids); err == nil {
			for _, s := range ids {
				if id, err := threadID(s); err == nil && len(r.Threads) < review.MaxRequestThreads {
					r.Threads = append(r.Threads, id)
				}
			}
		}
		if takenBy != "" {
			r.TakenBy = actor.Actor(takenBy)
		}
		if takenAt != "" {
			r.TakenAt = parseTime(takenAt)
		}
		r.CreatedAt, r.UpdatedAt = parseTime(createdAt), parseTime(updatedAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

// requester reports whether a may have made a request of kind: the user, or yugao by the
// user's setting (replies only, review.NewAutoRequest).
func requester(a actor.Actor, kind review.RequestKind) bool {
	return a.IsUser() || a == actor.UserAuto && kind == review.RequestReply
}

// AddRequestThreads makes threads those of request id, one yugao asked by itself
// (actor.UserAuto) that no agent took yet: false when it is not so (taken meanwhile,
// canceled, or the user's own). threads are all of the request's, those it has included. One
// an agent released is as new again (who released it and why go): the agents that wait for
// any request are told of it, as they are not of one released.
func (t *Tx) AddRequestThreads(id string, threads []review.ThreadID, now time.Time) (bool, error) {
	if len(threads) == 0 || len(threads) > review.MaxRequestThreads {
		return false, review.ErrRequestThreads
	}
	b, err := json.Marshal(threads)
	if err != nil {
		return false, err
	}
	return t.moveRequest(`UPDATE agent_requests SET threads = ?, updated_at = ?, taken_by = NULL, result_note = NULL
  WHERE id = ? AND state = 'queued' AND kind = 'reply' AND created_by = ?`, string(b), fmtTime(now), id, string(actor.UserAuto))
}

// TakeRequest makes request id taken by `by` when it is queued: false when it is not (another
// agent took it first, or it was canceled). The word of an agent that released it before
// goes (it is not the taker's).
func (t *Tx) TakeRequest(id string, by actor.Actor, now time.Time) (bool, error) {
	return t.moveRequest(`UPDATE agent_requests SET state = 'taken', taken_by = ?, taken_at = ?, updated_at = ?, result_note = NULL
  WHERE id = ? AND state = 'queued'`, string(by), fmtTime(now), fmtTime(now), id)
}

// FinishRequest ends request id with state, the agent's note and, for a fix, the commit
// yugao checked (resultOID, "" none) when it is taken by `by`: false when it is not.
func (t *Tx) FinishRequest(id string, by actor.Actor, state review.RequestState, note, resultOID string, now time.Time) (bool, error) {
	return t.moveRequest(`UPDATE agent_requests SET state = ?, result_note = ?, result_oid = ?, updated_at = ?
  WHERE id = ? AND state = 'taken' AND taken_by = ?`, string(state), nullString(note), nullString(resultOID), fmtTime(now), id, string(by))
}

// ReleaseRequest puts request id back in the queue when it is taken by `by` and nothing
// moved it since it was taken (no draft nor proposal tied to it): taken_by stays as who
// released it, taken_at goes, and note is why. False when it is not so.
func (t *Tx) ReleaseRequest(id string, by actor.Actor, note string, now time.Time) (bool, error) {
	return t.moveRequest(`UPDATE agent_requests SET state = 'queued', taken_at = NULL, result_note = ?, updated_at = ?
  WHERE id = ? AND state = 'taken' AND taken_by = ? AND taken_at IS NOT NULL AND updated_at <= taken_at`,
		nullString(note), fmtTime(now), id, string(by))
}

// SetRequestWorktree records the worktree yugao made for fix request id.
func (t *Tx) SetRequestWorktree(id, path string) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE agent_requests SET worktree = ? WHERE id = ? AND kind = 'fix'`, nullString(path), id)
	return err
}

// AcceptFix marks fix request id's commit oid accepted (the user's a) when it is done with
// that commit: false when it is not.
func (t *Tx) AcceptFix(id, oid string, now time.Time) (bool, error) {
	return t.moveRequest(`UPDATE agent_requests SET accepted_oid = ?, updated_at = ?
  WHERE id = ? AND kind = 'fix' AND state = 'done' AND result_oid = ? AND worktree IS NOT NULL`, oid, fmtTime(now), id, oid)
}

// FixPushed records that fix request id's accepted commit oid was pushed (in the
// transaction that records the push done): it is not pushed nor checked again.
func (t *Tx) FixPushed(id, oid string, now time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE agent_requests SET pushed_oid = ?, updated_at = ?
  WHERE id = ? AND kind = 'fix' AND accepted_oid = ?`, oid, fmtTime(now), id, oid)
	return err
}

// DropFixWorktree forgets worktree path of change changeID's fix requests (thrown away):
// their commits are no longer accepted.
func (t *Tx) DropFixWorktree(changeID review.ChangeID, path string, now time.Time) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE agent_requests SET worktree = NULL, accepted_oid = NULL, updated_at = ?
  WHERE change_id = ? AND kind = 'fix' AND worktree = ?`, fmtTime(now), changeID, path)
	return err
}

// CancelRequest cancels request id when it is open (queued or taken): false when it is not.
func (t *Tx) CancelRequest(id string, now time.Time) (bool, error) {
	return t.moveRequest(`UPDATE agent_requests SET state = 'canceled', updated_at = ?
  WHERE id = ? AND state IN ('queued','taken')`, fmtTime(now), id)
}

// TouchRequest records a move on request id taken by `by` (a draft tied to it), so that it
// is not shown as stuck.
func (t *Tx) TouchRequest(id string, by actor.Actor, now time.Time) error {
	_, err := t.moveRequest(`UPDATE agent_requests SET updated_at = ? WHERE id = ? AND state = 'taken' AND taken_by = ?`,
		fmtTime(now), id, string(by))
	return err
}

func (t *Tx) moveRequest(q string, args ...any) (bool, error) {
	res, err := t.tx.ExecContext(t.ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetReplyRequest ties reply draft replyID to request requestID ("" unties it).
func (t *Tx) SetReplyRequest(replyID, requestID string) error {
	_, err := t.tx.ExecContext(t.ctx, `UPDATE gh_replies SET request_id = ? WHERE id = ?`, nullString(requestID), replyID)
	return err
}

// ReplyRequest is the request reply draft replyID is tied to ("" for none).
func (t *ReadTx) ReplyRequest(replyID string) (string, error) {
	var id string
	err := t.tx.QueryRowContext(t.ctx, `SELECT ifnull(CAST(request_id AS TEXT), '') FROM gh_replies WHERE id = ?`, replyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil || !review.ValidID(review.PrefixRequest, id) {
		return "", err
	}
	return id, nil
}
