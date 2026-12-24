package store

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The agents' suggestions to withdraw drafts the user accepted (withdraw_suggestions,
// migration 35, #318, openspec/changes/archive/2026-12-24-withdraw-accepted design.md 3 章). As the
// withdrawn drafts' (withdrawn.go), a row not of its form is read as none; whether there is
// a row at all is asked apart (HasSuggestionRow), since any holds the primary key. They are
// read by a draft's id only: however many rows of no draft are written, none is read.

var suggestionCols = strings.Join([]string{cutBytes("reply_id", 65), cutBytes("change_id", 65), cutBytes("thread_id", 65),
	"CASE WHEN typeof(version) = 'integer' AND version BETWEEN 1 AND 1000000000 THEN version ELSE 0 END",
	cutBytes("reason", review.MaxWithdrawReason+1), cutBytes("suggested_by", 129), "hex(substr(CAST(suggested_by AS BLOB), 1, 129))",
	cutBytes("request_id", 65), cutBytes("head_oid", 65), cutBytes("suggested_at", 65),
	"decision IS NOT NULL OR decided_at IS NOT NULL",
	// The reason as written: read as text, bytes that are not UTF-8 are already replaced.
	fmt.Sprintf("hex(substr(CAST(reason AS BLOB), 1, %d))", review.MaxWithdrawReason+1)}, ", ")

// textBytes reports whether the bytes of hexed are UTF-8.
func textBytes(hexed string) bool {
	raw, err := hex.DecodeString(hexed)
	return err == nil && utf8.Valid(raw)
}

// Suggestion is the suggestion made of reply replyID, answered or not (false: none of its
// form).
func (t *ReadTx) Suggestion(replyID string) (review.WithdrawSuggestion, bool, error) {
	var s review.WithdrawSuggestion
	none := review.WithdrawSuggestion{}
	var chg, th, by, byHex, at, reasonHex string
	err := t.tx.QueryRowContext(t.ctx, `SELECT `+suggestionCols+` FROM withdraw_suggestions WHERE reply_id = ?`, replyID).Scan(
		&s.ReplyID, &chg, &th, &s.Version, &s.Reason, &by, &byHex, &s.Request, &s.Head, &at, &s.Decided, &reasonHex)
	if errors.Is(err, sql.ErrNoRows) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	if s.ChangeID, err = changeID(chg); err != nil {
		return none, false, nil
	}
	if s.ThreadID, err = threadID(th); err != nil {
		return none, false, nil
	}
	s.SuggestedBy, s.At = actor.Actor(by), parseTime(at)
	if s.ReplyID != replyID || !sameBytes(byHex, by) || !textBytes(reasonHex) || !s.Valid() {
		return none, false, nil
	}
	return s, true, nil
}

// HasSuggestionRow reports whether a suggestion was made of reply replyID, its row of any
// form, and whether the row says the user decided to keep the draft.
func (t *ReadTx) HasSuggestionRow(replyID string) (has, kept bool, err error) {
	err = t.tx.QueryRowContext(t.ctx, `SELECT EXISTS (SELECT 1 FROM withdraw_suggestions WHERE reply_id = ?1),
  EXISTS (SELECT 1 FROM withdraw_suggestions WHERE reply_id = ?1 AND decision = 'kept')`, replyID).Scan(&has, &kept)
	return has, kept, err
}

// HasWithdrawnRow reports whether withdrawn_drafts has a row of reply replyID, of any form,
// put back or not.
func (t *ReadTx) HasWithdrawnRow(replyID string) (bool, error) {
	var has bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS (SELECT 1 FROM withdrawn_drafts WHERE reply_id = ?)`, replyID).Scan(&has)
	return has, err
}

// PutSuggestion adds s (one a draft: a row of it already makes it fail).
func (t *Tx) PutSuggestion(s review.WithdrawSuggestion) error {
	if !s.Valid() || s.Decided {
		return fmt.Errorf("store: a suggestion to withdraw not of its form")
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO withdraw_suggestions (reply_id, change_id, thread_id, version, reason, suggested_by,
  request_id, head_oid, suggested_at) VALUES (?,?,?,?,?,?,?,?,?)`, s.ReplyID, s.ChangeID, s.ThreadID, s.Version, s.Reason,
		string(s.SuggestedBy), s.Request, s.Head, fmtTime(s.At))
	return err
}

// DecideSuggestion writes what the user decided at at on the suggestion of reply replyID
// (once only: else review.ErrNotFound).
func (t *Tx) DecideSuggestion(replyID string, d review.SuggestionDecision, at time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE withdraw_suggestions SET decision = ?, decided_at = ?
  WHERE reply_id = ? AND decision IS NULL AND decided_at IS NULL`, string(d), fmtTime(at), replyID)
	return affectedOne(res, err)
}
