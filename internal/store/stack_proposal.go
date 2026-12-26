package store

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The proposals of the stack of GitHub's (stack_proposals, migration 47,
// openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 5 章): one row a change. Anyone who can
// write the .git directory can write it, so a row not of a proposal's form
// (review.StackProposal.Valid) is read as none: all it decides is what is in at first on the
// list of what to send.

// hexBytes is the SQL of the first n bytes of column col in hex, which the driver leaves
// alone ("" when NULL).
func hexBytes(col string, n int) string {
	return fmt.Sprintf("ifnull(hex(substr(CAST(%s AS BLOB), 1, %d)), '')", col, n)
}

// stackProposalCols are the columns of a proposal, each cut to a byte or more past what its
// form has, so that a longer value is told and none is read whole.
var stackProposalCols = hexBytes("choice", 16) + ", " + hexBytes("base_branch", 256) + ", " + hexBytes("under_change", 65) + ", " +
	hexBytes("proposed_by", 129) + ", " + hexBytes("proposed_at", 65)

// StackProposal is change id's proposal of the stack, if it has one of a proposal's form.
func (t *ReadTx) StackProposal(id review.ChangeID) (review.StackProposal, bool, error) {
	var cols [5]string
	err := t.tx.QueryRowContext(t.ctx, `SELECT `+stackProposalCols+` FROM stack_proposals WHERE change_id = ?`, id).
		Scan(&cols[0], &cols[1], &cols[2], &cols[3], &cols[4])
	if errors.Is(err, sql.ErrNoRows) {
		return review.StackProposal{}, false, nil
	}
	if err != nil {
		return review.StackProposal{}, false, err
	}
	for i, c := range cols {
		b, err := hex.DecodeString(c)
		if err != nil {
			return review.StackProposal{}, false, nil
		}
		cols[i] = string(b)
	}
	p := review.StackProposal{ChangeID: id, Choice: cols[0], BaseBranch: cols[1],
		ProposedBy: actor.Actor(cols[3]), ProposedAt: parseTime(cols[4])}
	if cols[2] != "" {
		if p.Under, err = review.ParseChangeID(cols[2]); err != nil {
			return review.StackProposal{}, false, nil
		}
	}
	if !p.Valid() {
		return review.StackProposal{}, false, nil
	}
	return p, true, nil
}

// PutStackProposal writes the change's proposal, replacing the one it had.
func (t *Tx) PutStackProposal(p review.StackProposal) error {
	if !p.Valid() {
		return fmt.Errorf("store: a stack proposal not of its form")
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO stack_proposals (change_id, choice, base_branch, under_change, proposed_by, proposed_at)
  VALUES (?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET choice = excluded.choice, base_branch = excluded.base_branch,
  under_change = excluded.under_change, proposed_by = excluded.proposed_by, proposed_at = excluded.proposed_at`,
		p.ChangeID, p.Choice, p.BaseBranch, p.Under, string(p.ProposedBy), fmtTime(p.ProposedAt)); err != nil {
		return err
	}
	return t.touchChange(p.ChangeID, p.ProposedAt)
}

// ClearStackProposal takes change id's proposal away at now.
func (t *Tx) ClearStackProposal(id review.ChangeID, now time.Time) error {
	if err := t.dropStackProposal(id); err != nil {
		return err
	}
	return t.touchChange(id, now)
}

// dropStackProposal removes change id's proposal: also when the change is linked to its pull
// request, which it was for.
func (t *Tx) dropStackProposal(id review.ChangeID) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM stack_proposals WHERE change_id = ?`, id)
	return err
}

func (t *Tx) touchChange(id review.ChangeID, now time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET updated_at = ? WHERE id = ?`, fmtTime(now), id)
	return affectedOne(res, err)
}
