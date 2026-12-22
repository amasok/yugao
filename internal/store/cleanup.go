package store

import (
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// How the steps of a cleanup after a merge went (merge_cleanups, migration 29, #258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.7・7 章). Anyone who can write the .git
// directory can write the table: a row says neither what to remove nor that it may be (the
// signed payload of the merge's approval does), and one that does not read as a step is
// left out.

const cleanupCols = `change_id, approval_id, step, state, reason, owner, lease_until, updated_at`

// Cleanups are change id's steps in the order they are done.
func (t *ReadTx) Cleanups(id review.ChangeID) ([]review.CleanupRow, error) {
	return t.cleanups(`WHERE change_id = ?`, id)
}

// CleanupsToDo are the steps pending or running, of every change (at most 1,000).
func (t *ReadTx) CleanupsToDo() ([]review.CleanupRow, error) {
	return t.cleanups(`WHERE state IN ('pending','running')`)
}

// CleanupsLeft are the steps on this computer kept or failed, of every change (at most
// 1,000).
func (t *ReadTx) CleanupsLeft() ([]review.CleanupRow, error) {
	return t.cleanups(`WHERE state IN ('kept','failed') AND step IN ('fix','worktree','branch')`)
}

func (t *ReadTx) cleanups(where string, args ...any) ([]review.CleanupRow, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+txt("change_id", "64")+`, `+txt("approval_id", "65")+`, `+txt("step", "16")+`, `+
		txt("state", "16")+`, `+txt("reason", "16")+`, `+txt("owner", "65")+`, `+txt("lease_until", "40")+`, `+txt("updated_at", "40")+`
  FROM merge_cleanups `+where+` ORDER BY change_id, CASE step WHEN 'gh_branch' THEN 1 WHEN 'base' THEN 2 WHEN 'fix' THEN 3
  WHEN 'worktree' THEN 4 ELSE 5 END LIMIT 1000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.CleanupRow
	for rows.Next() {
		var r review.CleanupRow
		var chg, step, state, reason, lease, at string
		if err := rows.Scan(&chg, &r.ApprovalID, &step, &state, &reason, &r.Owner, &lease, &at); err != nil {
			return nil, err
		}
		id, err := changeID(chg)
		if err != nil {
			continue
		}
		r.ChangeID, r.Step, r.State, r.Reason = id, review.CleanupStep(step), review.CleanupState(state), review.CleanupReason(reason)
		r.UpdatedAt = parseTime(at)
		if lease != "" {
			r.LeaseUntil = parseTime(lease)
		}
		if review.ValidCleanup(r) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// PutCleanup writes r, over the change's row of the same step if it has one.
func (t *Tx) PutCleanup(r review.CleanupRow) error {
	if !review.ValidCleanup(r) {
		return fmt.Errorf("store: a cleanup's step %q in state %q not of its fields", r.Step, r.State)
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO merge_cleanups (`+cleanupCols+`) VALUES (?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id, step) DO UPDATE SET approval_id = excluded.approval_id, state = excluded.state,
  reason = excluded.reason, owner = excluded.owner, lease_until = excluded.lease_until, updated_at = excluded.updated_at`,
		r.ChangeID, r.ApprovalID, string(r.Step), string(r.State), nullStr(string(r.Reason)), nullStr(r.Owner), nullTime(r.LeaseUntil),
		fmtTime(r.UpdatedAt))
	return err
}

// TakeCleanup makes the step of approvalID's cleanup owner's until lease: only one that is
// pending, or running past its lease at now. False: another process has it, or it is done.
func (t *Tx) TakeCleanup(id review.ChangeID, approvalID string, step review.CleanupStep, owner string, now, lease time.Time) (bool, error) {
	return t.moveRequest(`UPDATE merge_cleanups SET state = 'running', reason = NULL, owner = ?, lease_until = ?, updated_at = ?
  WHERE change_id = ? AND approval_id = ? AND step = ?
    AND (state = 'pending' OR (state = 'running' AND (lease_until IS NULL OR lease_until <= ?)))`,
		owner, fmtTime(lease), fmtTime(now), id, approvalID, string(step), fmtTime(now))
}

// RetakeCleanup is TakeCleanup for the user's own word to try the step again: one that was
// kept or failed is taken too. One done, or another process's, is not.
func (t *Tx) RetakeCleanup(id review.ChangeID, approvalID string, step review.CleanupStep, owner string, now, lease time.Time) (bool, error) {
	return t.moveRequest(`UPDATE merge_cleanups SET state = 'running', reason = NULL, owner = ?, lease_until = ?, updated_at = ?
  WHERE change_id = ? AND approval_id = ? AND step = ?
    AND (state IN ('pending','kept','failed') OR (state = 'running' AND (lease_until IS NULL OR lease_until <= ?)))`,
		owner, fmtTime(lease), fmtTime(now), id, approvalID, string(step), fmtTime(now))
}

// EndCleanup records how the step owner took ended (r's state and reason; pending puts it
// back). False: it is no longer owner's (its lease ended and another took it).
func (t *Tx) EndCleanup(r review.CleanupRow, owner string) (bool, error) {
	if !review.ValidCleanup(r) || r.State == review.CleanupRunning {
		return false, fmt.Errorf("store: a cleanup's step %q cannot end in state %q", r.Step, r.State)
	}
	return t.moveRequest(`UPDATE merge_cleanups SET state = ?, reason = ?, owner = NULL, lease_until = NULL, updated_at = ?
  WHERE change_id = ? AND approval_id = ? AND step = ? AND state = 'running' AND owner = ?`,
		string(r.State), nullStr(string(r.Reason)), fmtTime(r.UpdatedAt), r.ChangeID, r.ApprovalID, string(r.Step), owner)
}
