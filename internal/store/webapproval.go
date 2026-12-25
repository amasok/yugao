package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// InsertWebApproval keeps the passkey's result an approval in the browser was made with
// (openspec/changes/archive/2026-12-07-web-approval design.md 4.3), in the approval's transaction. One row a
// approval: a second for the same approval fails. Its kind ("" is outbox) decides its
// fingerprint: a link_pr approval has one (64 hex), an outbox approval none (#169).
func (t *Tx) InsertWebApproval(w outbox.WebApproval) error {
	kind := w.Kind
	if kind == "" {
		kind = outbox.WebKindOutbox
	}
	switch {
	case kind == outbox.WebKindOutbox && w.Fingerprint == "":
	case (kind == outbox.WebKindLinkPR || kind == outbox.WebKindAlignBase) && review.ValidFingerprint(w.Fingerprint):
	default:
		return fmt.Errorf("store: a web approval of kind %q with fingerprint %q", kind, w.Fingerprint)
	}
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO web_approvals (approval_id, kind, fingerprint, credential_id, challenge_input,
  client_data_json, authenticator_data, signature, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ApprovalID, kind, nullStr(w.Fingerprint), w.CredentialID, w.ChallengeInput, w.ClientDataJSON, w.AuthenticatorData,
		w.Signature, fmtTime(w.CreatedAt))
	return err
}

// WebApproval is the passkey's result kept for approval id (false when the approval was
// not made in the browser).
func (t *ReadTx) WebApproval(approvalID string) (outbox.WebApproval, bool, error) {
	var w outbox.WebApproval
	var at string
	var fp sql.NullString
	err := t.tx.QueryRowContext(t.ctx, `SELECT approval_id, kind, fingerprint, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at FROM web_approvals WHERE approval_id = ?`, approvalID).Scan(&w.ApprovalID, &w.Kind,
		&fp, &w.CredentialID, &w.ChallengeInput, &w.ClientDataJSON, &w.AuthenticatorData, &w.Signature, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return outbox.WebApproval{}, false, nil
	}
	if err != nil {
		return outbox.WebApproval{}, false, err
	}
	w.Fingerprint = fp.String
	w.CreatedAt = parseTime(at)
	return w, true, nil
}
