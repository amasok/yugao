package store

import (
	"database/sql"
	"errors"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// InsertWebApproval keeps the passkey's result an approval in the browser was made with
// (openspec/changes/archive/2026-12-07-web-approval design.md 4.3), in the approval's transaction. One row a
// approval: a second for the same approval fails.
func (t *Tx) InsertWebApproval(w outbox.WebApproval) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.ApprovalID, w.CredentialID, w.ChallengeInput, w.ClientDataJSON, w.AuthenticatorData, w.Signature, fmtTime(w.CreatedAt))
	return err
}

// WebApproval is the passkey's result kept for approval id (false when the approval was
// not made in the browser).
func (t *ReadTx) WebApproval(approvalID string) (outbox.WebApproval, bool, error) {
	var w outbox.WebApproval
	var at string
	err := t.tx.QueryRowContext(t.ctx, `SELECT approval_id, credential_id, challenge_input, client_data_json, authenticator_data,
  signature, created_at FROM web_approvals WHERE approval_id = ?`, approvalID).Scan(&w.ApprovalID, &w.CredentialID,
		&w.ChallengeInput, &w.ClientDataJSON, &w.AuthenticatorData, &w.Signature, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return outbox.WebApproval{}, false, nil
	}
	if err != nil {
		return outbox.WebApproval{}, false, err
	}
	w.CreatedAt = parseTime(at)
	return w, true, nil
}
