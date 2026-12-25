package outbox

import "time"

// The kinds of what an approval in the browser approved (web_approvals.kind, migration 14).
const (
	// WebKindOutbox is an approval of operations to send (every approval before #169).
	WebKindOutbox = "outbox"
	// WebKindLinkPR is an approval of linking a change to the user's own pull request as an
	// agent proposed (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 5.4): it has no
	// operation in the outbox; Fingerprint is the confirmation screen's.
	WebKindLinkPR = "link_pr"
	// WebKindAlignBase is an approval of taking the base GitHub changed a pull request to as
	// the change's (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章, migration 36): no
	// operation in the outbox either; Fingerprint is the confirmation screen's.
	WebKindAlignBase = "align_base"
)

// WebApproval is the passkey's result an approval in the browser was made with
// (openspec/changes/archive/2026-12-07-web-approval design.md 4.3): kept with the approval's id to check
// again what was approved, never read before sending (whether an operation is sent stays
// the approval key's HMAC's). Its binary values are base64url (no padding), and
// ChallengeInput is the JSON whose SHA-256 was the challenge, as base64url too.
type WebApproval struct {
	ApprovalID string
	// Kind is WebKindOutbox ("" is taken as it), WebKindLinkPR or WebKindAlignBase.
	Kind string
	// Fingerprint is the screen's fingerprint (64 hex) for WebKindLinkPR and
	// WebKindAlignBase, "" for WebKindOutbox.
	Fingerprint       string
	CredentialID      string
	ChallengeInput    string
	ClientDataJSON    string
	AuthenticatorData string
	Signature         string
	CreatedAt         time.Time
}
