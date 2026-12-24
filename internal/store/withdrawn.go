package store

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The line drafts an agent withdrew (withdrawn_drafts, migration 34, #316,
// openspec/changes/archive/2026-12-24-withdraw-proposals design.md 3 章): a draft is in gh_replies or here, never
// in both. Anyone who can write the .git directory can write a row, so one that is not of a
// withdrawn draft's form (review.WithdrawnDraft.Valid) is read as none, as a review's
// proposal is (proposal.go): the screens still open.

// withdrawnTexts and withdrawnNoTexts are the columns of the body and the reason, cut in the
// SQL to a byte more than their form has (so that a longer value is told), or empty when
// only the marks are read; withdrawnCols the others.
var (
	withdrawnTexts   = cutBytes("body", review.MaxReplyBytes+1) + ", " + cutBytes("reason", review.MaxWithdrawReason+1)
	withdrawnNoTexts = "'', ''"
	withdrawnCols    = strings.Join([]string{cutBytes("reply_id", 65), cutBytes("change_id", 65), cutBytes("thread_id", 65),
		cutBytes("written_by", 129), "hex(substr(CAST(written_by AS BLOB), 1, 129))",
		"CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000 THEN version ELSE 0 END",
		cutBytes("head_oid", 65), cutBytes("request_id", 65), cutBytes("created_at", 65), cutBytes("updated_at", 65),
		cutBytes("withdrawn_by", 129), "hex(substr(CAST(withdrawn_by AS BLOB), 1, 129))", cutBytes("withdrawn_request", 65),
		cutBytes("withdrawn_head", 65), cutBytes("withdrawn_at", 65), "restored_at IS NOT NULL", cutBytes("restored_at", 65),
		// The user withdrew it, as the agent suggested (suggestion.go).
		"EXISTS (SELECT 1 FROM withdraw_suggestions s WHERE s.reply_id = withdrawn_drafts.reply_id AND s.decision = 'taken')"}, ", ")
)

// scanWithdrawn reads a row of withdrawnCols and of withdrawnTexts (texts) or
// withdrawnNoTexts. ok is false for a row not of a withdrawn draft's form.
func scanWithdrawn(sc interface{ Scan(...any) error }, texts bool) (w review.WithdrawnDraft, ok bool, err error) {
	var chg, th, by, byHex, created, updated, withdrawer, withdrawerHex, at, restoredAt string
	var restored bool
	if err := sc.Scan(&w.ReplyID, &chg, &th, &by, &byHex, &w.Version, &w.HeadOID, &w.RequestID, &created, &updated,
		&withdrawer, &withdrawerHex, &w.Request, &w.Head, &at, &restored, &restoredAt, &w.ByUser, &w.Body, &w.Reason); err != nil {
		return review.WithdrawnDraft{}, false, err
	}
	none := review.WithdrawnDraft{}
	if w.ChangeID, err = changeID(chg); err != nil {
		return none, false, nil
	}
	if w.ThreadID, err = threadID(th); err != nil {
		return none, false, nil
	}
	w.WrittenBy, w.WithdrawnBy = actor.Actor(by), actor.Actor(withdrawer)
	w.CreatedAt, w.UpdatedAt, w.WithdrawnAt = parseTime(created), parseTime(updated), parseTime(at)
	if restored {
		// A time that does not read is a draft put back all the same: it is not withdrawn
		// again.
		if w.RestoredAt = parseTime(restoredAt); w.RestoredAt.IsZero() {
			w.RestoredAt = time.Unix(0, 0).UTC()
		}
	}
	// The writers' bytes as written must be the writers read (scanProposal).
	if !sameBytes(byHex, by) || !sameBytes(withdrawerHex, withdrawer) || !w.Valid() {
		return none, false, nil
	}
	if texts && (len(w.Body) > review.MaxReplyBytes || len(w.Reason) > review.MaxWithdrawReason) {
		return none, false, nil
	}
	return w, true, nil
}

// sameBytes reports whether the bytes of hexed are s.
func sameBytes(hexed, s string) bool {
	raw, err := hex.DecodeString(hexed)
	return err == nil && string(raw) == s
}

// Withdrawn is the withdrawn draft that was reply replyID, put back or not (false: none).
func (t *ReadTx) Withdrawn(replyID string) (review.WithdrawnDraft, bool, error) {
	w, ok, err := scanWithdrawn(t.tx.QueryRowContext(t.ctx, `SELECT `+withdrawnCols+`, `+withdrawnTexts+
		` FROM withdrawn_drafts WHERE reply_id = ?`, replyID), true)
	if errors.Is(err, sql.ErrNoRows) {
		return review.WithdrawnDraft{}, false, nil
	}
	return w, ok && err == nil, err
}

// WithdrawnMarks are all of change id's withdrawn drafts, those put back too, without their
// texts: what the counts and the marks are made of. The newest maxWithdrawnMarks at most.
func (t *ReadTx) WithdrawnMarks(id review.ChangeID) ([]review.WithdrawnDraft, error) {
	return t.withdrawnRows(`SELECT `+withdrawnCols+`, `+withdrawnNoTexts+` FROM withdrawn_drafts WHERE change_id = ?
  ORDER BY withdrawn_at DESC, reply_id DESC LIMIT ?`, false, id, maxWithdrawnMarks)
}

// maxWithdrawnMarks bounds what each reading of a change goes through: far more than agents
// withdraw, but rows can be written into the store from the sandbox.
const maxWithdrawnMarks = 10_000

// WithdrawnOfChange are change id's withdrawn drafts not put back, the newest first, at most
// limit of them, and how many there are in all.
func (t *ReadTx) WithdrawnOfChange(id review.ChangeID, limit int) ([]review.WithdrawnDraft, int, error) {
	marks, err := t.WithdrawnMarks(id)
	if err != nil {
		return nil, 0, err
	}
	total := review.WithdrawnSince(marks, time.Time{})
	if total == 0 || limit <= 0 {
		return nil, total, nil
	}
	ws, err := t.withdrawnRows(`SELECT `+withdrawnCols+`, `+withdrawnTexts+` FROM withdrawn_drafts WHERE change_id = ?
  AND restored_at IS NULL ORDER BY withdrawn_at DESC, reply_id DESC LIMIT ?`, true, id, limit)
	return ws, total, err
}

func (t *ReadTx) withdrawnRows(q string, texts bool, args ...any) ([]review.WithdrawnDraft, error) {
	rows, err := t.tx.QueryContext(t.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.WithdrawnDraft
	for rows.Next() {
		w, ok, err := scanWithdrawn(rows, texts)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, w)
		}
	}
	return out, rows.Err()
}

// PutWithdrawn adds w (the same draft is withdrawn once: a row of it already makes it fail).
func (t *Tx) PutWithdrawn(w review.WithdrawnDraft) error {
	if !w.Valid() || w.Restored() || review.ValidateWithdrawReason(w.Reason) != nil {
		return fmt.Errorf("store: a withdrawn draft not of its form")
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO withdrawn_drafts (reply_id, change_id, thread_id, body, written_by, version, head_oid,
  request_id, created_at, updated_at, reason, withdrawn_by, withdrawn_request, withdrawn_head, withdrawn_at)
  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, w.ReplyID, w.ChangeID, w.ThreadID, w.Body, string(w.WrittenBy), w.Version, w.HeadOID,
		nullString(w.RequestID), fmtTime(w.CreatedAt), fmtTime(w.UpdatedAt), w.Reason, string(w.WithdrawnBy), w.Request, w.Head,
		fmtTime(w.WithdrawnAt))
	return err
}

// MarkRestored writes that the user put the draft replyID back at at (once only: else
// review.ErrNotFound).
func (t *Tx) MarkRestored(replyID string, at time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE withdrawn_drafts SET restored_at = ? WHERE reply_id = ? AND restored_at IS NULL`,
		fmtTime(at), replyID)
	return affectedOne(res, err)
}

// PutBackReply adds the draft w was to gh_replies again, every value as it was, its request
// too: a proposal waiting.
func (t *Tx) PutBackReply(w review.WithdrawnDraft) error {
	if err := t.InsertReply(w.Reply()); err != nil {
		return err
	}
	return t.SetReplyRequest(w.ReplyID, w.RequestID)
}
