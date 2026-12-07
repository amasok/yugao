package outbox

import "time"

// WebApproval is the passkey's result an approval in the browser was made with
// (openspec/changes/archive/2026-12-07-web-approval design.md 4.3): kept with the approval's id to check
// again what was approved, never read before sending (whether an operation is sent stays
// the approval key's HMAC's). Its binary values are base64url (no padding), and
// ChallengeInput is the JSON whose SHA-256 was the challenge, as base64url too.
type WebApproval struct {
	ApprovalID        string
	CredentialID      string
	ChallengeInput    string
	ClientDataJSON    string
	AuthenticatorData string
	Signature         string
	CreatedAt         time.Time
}
