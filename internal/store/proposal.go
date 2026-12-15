package store

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The proposals of the review of another person's pull request (review_proposals,
// migration 15, #168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2・3.4 章): one
// row a change. Anyone who can write the .git directory can write it, so a row that is not
// of a proposal's form (review.ReviewProposal.Valid: a kind or way out of the table, a time
// that does not read, a writer that is no agent, a head that is no oid) is read as none:
// the review's screen still opens.

// ReviewProposal is change id's proposal of the review, if it has one of a proposal's form.
func (t *ReadTx) ReviewProposal(id review.ChangeID) (review.ReviewProposal, bool, error) {
	var p review.ReviewProposal
	var chg, by, byHex, at string
	err := t.tx.QueryRowContext(t.ctx, `SELECT change_id, event, send_mode, reason, head_oid, proposed_by, hex(proposed_by), proposed_at
  FROM review_proposals WHERE change_id = ?`, id).Scan(&chg, &p.Event, &p.SendMode, &p.Reason, &p.HeadOID, &by, &byHex, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return review.ReviewProposal{}, false, nil
	}
	if err != nil {
		return review.ReviewProposal{}, false, err
	}
	p.ChangeID, p.ProposedBy, p.ProposedAt = id, actor.Actor(by), parseTime(at)
	// The driver drops control characters from the writer, which can leave another agent's
	// name ("agent:mcp:clau\x1bde" reads "agent:mcp:claude"). The column's bytes as written
	// (hex, which the driver leaves alone) must be the writer read: else the row is none.
	if raw, err := hex.DecodeString(byHex); err != nil || string(raw) != by {
		return review.ReviewProposal{}, false, nil
	}
	if chg != string(id) || !p.Valid() {
		return review.ReviewProposal{}, false, nil
	}
	return p, true, nil
}

// PutReviewProposal writes the change's proposal, replacing the one it had.
func (t *Tx) PutReviewProposal(p review.ReviewProposal) error {
	if !p.Valid() {
		return fmt.Errorf("store: a review proposal not of its form")
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  VALUES (?,?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET event = excluded.event, send_mode = excluded.send_mode, reason = excluded.reason,
  head_oid = excluded.head_oid, proposed_by = excluded.proposed_by, proposed_at = excluded.proposed_at`,
		p.ChangeID, p.Event, p.SendMode, p.Reason, p.HeadOID, string(p.ProposedBy), fmtTime(p.ProposedAt))
	return err
}

// DeleteReviewProposal takes change id's proposal away (nothing when it has none).
func (t *Tx) DeleteReviewProposal(id review.ChangeID) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM review_proposals WHERE change_id = ?`, id)
	return err
}
