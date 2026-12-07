package app

import "github.com/amasok/yugao/internal/webauthn"

// WebCredentials is where the keys that may approve in the browser are kept
// (openspec/changes/web-approval design.md 3.1): outside the repository, signed with the
// approval key, so that a sandboxed agent cannot add its own. Every call reads the file
// again: a key removed in the TUI cannot be used by a `yugao web` that is running.
type WebCredentials interface {
	// Load is the registered keys (none when nothing is registered). It fails when the
	// file's signature does not check, it is a link, another user's, or others may read it.
	Load() ([]webauthn.Credential, error)
	// Add registers a key (the TUI's registration only).
	Add(c webauthn.Credential) error
	// Remove forgets the key id (the TUI's key screen only).
	Remove(id []byte) error
	// RaiseSignCount saves the key id's sign count when count is greater: a key that is
	// no longer registered is not written back.
	RaiseSignCount(id []byte, count uint32) error
}
