package app

import "github.com/amasok/yugao/internal/webauthn"

// WebCredentials is where the keys that may approve in the browser are kept
// (openspec/changes/archive/2026-12-07-web-approval design.md 3.1): outside the repository, signed with the
// approval key, so that a sandboxed agent cannot add its own. Every call reads the file
// again: a key removed in the TUI cannot be used by a `yugao web` that is running.
type WebCredentials interface {
	// Load is the registered keys (none when nothing is registered). It fails when the
	// file's signature does not check, it is a link, another user's, or others may read it.
	Load() ([]webauthn.Credential, error)
	// Add registers a key (the TUI's registration only). A file that cannot be trusted is
	// set aside and replaced by one holding this key only.
	Add(c webauthn.Credential) error
	// Remove forgets the key id (the TUI's key screen only).
	Remove(id []byte) error
	// RaiseSignCount saves the key id's sign count when count is greater, under the
	// file's lock. It fails when the key is no longer registered (it is not written back)
	// and when count is not greater (webauthn.ErrSignCount; both 0 is fine): the approval
	// is then not made.
	RaiseSignCount(id []byte, count uint32) error
}
