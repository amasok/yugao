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

// The proposals of linking a change to the user's own pull request (link_proposals,
// migration 14, #169, openspec/changes/archive/2026-12-15-link-own-pr design.md 2 章): one row a change.
// Anyone who can write the .git directory can write it: the confirmation screen reads
// GitHub again and only compares the row with it.

const linkProposalCols = `lp.change_id, lp.repo, lp.pr_number, lp.pr_node_id, lp.head_branch, lp.base_branch, lp.head_oid,
  lp.author, lp.title, lp.proposed_by, hex(lp.proposed_by), lp.proposed_at, lp.approval_id, lp.approved_by, lp.approved_at,
  lp.fingerprint`

// scanLinkProposal reads a row of linkProposalCols; ok is false when the row is to be
// read as none (its proposed_by is not as written).
func scanLinkProposal(sc interface{ Scan(...any) error }) (review.LinkProposal, bool, error) {
	var p review.LinkProposal
	var chg, by, byHex, at string
	var apID, apBy, apAt, fp sql.NullString
	if err := sc.Scan(&chg, &p.Repo, &p.Number, &p.NodeID, &p.HeadBranch, &p.BaseBranch, &p.HeadOID, &p.Author, &p.Title,
		&by, &byHex, &at, &apID, &apBy, &apAt, &fp); err != nil {
		return review.LinkProposal{}, false, err
	}
	var err error
	if p.ChangeID, err = changeID(chg); err != nil {
		return review.LinkProposal{}, false, err
	}
	// The driver drops control characters from the writer, which can leave another agent's
	// name ("agent:mcp:clau\x1bde" reads "agent:mcp:claude"). The column's bytes as written
	// (hex, which the driver leaves alone) must be the writer read: else the row is none
	// (as ReviewProposal's, #168).
	if raw, err := hex.DecodeString(byHex); err != nil || string(raw) != by {
		return review.LinkProposal{}, false, nil
	}
	// Only an agent proposes (a row naming a user is not one yugao wrote).
	if !actor.Actor(by).IsAgent() {
		return review.LinkProposal{}, false, nil
	}
	p.ProposedBy, p.ProposedAt = actor.Actor(by), parseTime(at)
	if apBy.Valid {
		p.ApprovalID, p.ApprovedBy, p.ApprovedAt, p.Fingerprint = apID.String, actor.Actor(apBy.String), parseTime(apAt.String), fp.String
	}
	return p, true, nil
}

// LinkProposal is change id's link proposal (approved or not), if it has one.
func (t *ReadTx) LinkProposal(id review.ChangeID) (review.LinkProposal, bool, error) {
	p, ok, err := scanLinkProposal(t.tx.QueryRowContext(t.ctx, `SELECT `+linkProposalCols+` FROM link_proposals lp WHERE lp.change_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return review.LinkProposal{}, false, nil
	}
	if err != nil || !ok {
		return review.LinkProposal{}, false, err
	}
	return p, true, nil
}

// LiveLinkProposalsOfPR are the proposals waiting for approval (review.LinkProposal.Live:
// not approved, of an open change) that point at pull request number.
func (t *ReadTx) LiveLinkProposalsOfPR(number int) ([]review.LinkProposal, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+linkProposalCols+` FROM link_proposals lp JOIN changes c ON c.id = lp.change_id
  WHERE lp.pr_number = ? AND lp.approved_at IS NULL AND c.state = ? ORDER BY lp.proposed_at, lp.change_id`,
		number, string(review.StateOpen))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []review.LinkProposal
	for rows.Next() {
		p, ok, err := scanLinkProposal(rows)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// errLinkProposalApproved is a write of a proposal that was approved (a record only): the
// change's link is recorded, said in words (a row read as none, its writer hidden, may
// still be an approved one).
var errLinkProposalApproved = review.ErrLinkHeadLinked

// PutLinkProposal writes the change's proposal, not approved (one row a change, replaced
// while it is not approved). An approved row is a record and is not replaced.
func (t *Tx) PutLinkProposal(p review.LinkProposal) error {
	if p.Approved() || p.ApprovalID != "" || !p.ApprovedAt.IsZero() || p.Fingerprint != "" {
		return fmt.Errorf("store: a link proposal put as approved")
	}
	res, err := t.tx.ExecContext(t.ctx, `INSERT INTO link_proposals (change_id, repo, pr_number, pr_node_id, head_branch, base_branch,
  head_oid, author, title, proposed_by, proposed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)
  ON CONFLICT (change_id) DO UPDATE SET repo = excluded.repo, pr_number = excluded.pr_number, pr_node_id = excluded.pr_node_id,
  head_branch = excluded.head_branch, base_branch = excluded.base_branch, head_oid = excluded.head_oid, author = excluded.author,
  title = excluded.title, proposed_by = excluded.proposed_by, proposed_at = excluded.proposed_at
  WHERE link_proposals.approved_at IS NULL`,
		p.ChangeID, p.Repo, p.Number, p.NodeID, p.HeadBranch, p.BaseBranch, p.HeadOID, p.Author, p.Title,
		string(p.ProposedBy), fmtTime(p.ProposedAt))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errLinkProposalApproved
	}
	return nil
}

// ApproveLinkProposal writes the approval on change id's live proposal (not approved, of
// an open change: review.LinkProposal.Live): its id, the user who approved it (user:tui
// or user:web), when, and the confirmation screen's fingerprint. review.ErrNoLinkProposal
// when it has none waiting.
func (t *Tx) ApproveLinkProposal(id review.ChangeID, approvalID string, by actor.Actor, at time.Time, fingerprint string) error {
	if approvalID == "" || !by.IsUser() || at.IsZero() || !review.ValidFingerprint(fingerprint) {
		return fmt.Errorf("store: a link proposal's approval of %q by %q", approvalID, by)
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE link_proposals SET approval_id = ?, approved_by = ?, approved_at = ?, fingerprint = ?
  WHERE change_id = ? AND approved_at IS NULL AND change_id IN (SELECT id FROM changes WHERE state = ?)`,
		approvalID, string(by), fmtTime(at), fingerprint, id, string(review.StateOpen))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return review.ErrNoLinkProposal
	}
	return nil
}

// DeleteLinkProposal takes change id's proposal away if it is not approved (nothing when
// it has none; an approved one stays as the record).
func (t *Tx) DeleteLinkProposal(id review.ChangeID) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM link_proposals WHERE change_id = ? AND approved_at IS NULL`, id)
	return err
}
