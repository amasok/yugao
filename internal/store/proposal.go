package store

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The proposals of the review of another person's pull request (review_proposals,
// migration 15, #168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2・3.4 章): one
// row a change. Anyone who can write the .git directory can write it, so a row that is not
// of a proposal's form (review.ReviewProposal.Valid: a kind or way out of the table, a time
// that does not read, a writer that is no agent, a head that is no oid) is read as none:
// the review's screen still opens.

// proposalCols are the columns scanProposal reads, each cut in the SQL to a byte more than
// a proposal's form has (so that a longer value is told, and none is read whole).
var proposalCols = strings.Join([]string{cutBytes("change_id", 65), cutBytes("event", 32), cutBytes("send_mode", 32),
	cutBytes("reason", review.MaxProposalReason+1), "ifnull(length(CAST(reason AS BLOB)), 0)", cutBytes("head_oid", 65),
	cutBytes("proposed_by", 129), "hex(substr(CAST(proposed_by AS BLOB), 1, 129))", cutBytes("proposed_at", 65)}, ", ")

// cutBytes is the SQL of column col as text of at most n bytes ("" when NULL).
func cutBytes(col string, n int) string {
	return "ifnull(CAST(substr(CAST(" + col + " AS BLOB), 1, " + strconv.Itoa(n) + ") AS TEXT), '')"
}

// scanProposal reads a row of proposalCols: the one reading of a proposal, for its change's
// screen and for the lists. ok is false for a row not of a proposal's form.
func scanProposal(sc interface{ Scan(...any) error }) (p review.ReviewProposal, ok bool, err error) {
	var chg, by, byHex, at string
	var reasonBytes int64
	if err := sc.Scan(&chg, &p.Event, &p.SendMode, &p.Reason, &reasonBytes, &p.HeadOID, &by, &byHex, &at); err != nil {
		return review.ReviewProposal{}, false, err
	}
	id, err := changeID(chg)
	if err != nil {
		return review.ReviewProposal{}, false, nil
	}
	p.ChangeID, p.ProposedBy, p.ProposedAt = id, actor.Actor(by), parseTime(at)
	// The driver drops control characters from the writer, which can leave another agent's
	// name ("agent:mcp:clau\x1bde" reads "agent:mcp:claude"). The column's bytes as written
	// (hex, which the driver leaves alone) must be the writer read: else the row is none.
	if raw, err := hex.DecodeString(byHex); err != nil || string(raw) != by {
		return review.ReviewProposal{}, false, nil
	}
	if reasonBytes > review.MaxProposalReason || !p.Valid() {
		return review.ReviewProposal{}, false, nil
	}
	return p, true, nil
}

// ReviewProposal is change id's proposal of the review, if it has one of a proposal's form.
func (t *ReadTx) ReviewProposal(id review.ChangeID) (review.ReviewProposal, bool, error) {
	p, ok, err := scanProposal(t.tx.QueryRowContext(t.ctx, `SELECT `+proposalCols+` FROM review_proposals WHERE change_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return review.ReviewProposal{}, false, nil
	}
	if err != nil || !ok || p.ChangeID != id {
		return review.ReviewProposal{}, false, err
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
