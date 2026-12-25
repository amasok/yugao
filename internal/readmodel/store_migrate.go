package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// StoreMigrations is what `yugao repos migrate --all --json` prints (#377,
// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章): how the migration of every
// registered repository's store went, in the registration's order. It has no path of
// this computer.
type StoreMigrations struct {
	SchemaVersion int `json:"schema_version"`
	// Version is this build's version of the store.
	Version int              `json:"version"`
	Repos   []StoreMigration `json:"repos"`
	// Skipped are the entries of the registration that could not be read (of the wrong
	// form, beyond the bounds): their stores were not looked at.
	Skipped int `json:"skipped,omitempty"`
}

// StoreMigrationsVersion is StoreMigrations.SchemaVersion: keys are only added while it
// stays.
const StoreMigrationsVersion = 1

// How the migration of one store ended (StoreMigration.Result).
const (
	StoreMigrated    = "migrated"     // migrated to this build's version
	StoreCurrent     = "current"      // of this build's version already
	StoreNotMigrated = "not_migrated" // left as it was: Reason says why
	// StoreOlder is a store of an older yugao, still to be migrated: the state of a row as
	// it was read, before the migration. It is never printed.
	StoreOlder = "older"
)

// StoreMigration is one registered repository's store: as it was read (Result StoreOlder
// for one to migrate), then as its migration ended.
type StoreMigration struct {
	// Key is the registration's key of the repository (a path of this computer): what the
	// migration is asked with, never printed.
	Key string `json:"-"`
	// Scope is its owner/name when that names it alone in the registration, else "".
	Scope string `json:"scope"`
	Name  string `json:"name"`
	// Result is StoreMigrated, StoreCurrent or StoreNotMigrated.
	Result string `json:"result"`
	// From is the version it was migrated from, or was to be (0: not known, or current).
	From int `json:"from,omitempty"`
	// Backup is the name, in the repository's backups/, of the copy taken (a name yugao
	// gave).
	Backup string `json:"backup,omitempty"`
	// Reason is why it was not migrated, a word that does not change (busy, backup_failed,
	// backup_exists, bare, newer, no_store, missing, duplicate, version_changed,
	// migration_failed, refused), and Detail the same for people: not to be branched on.
	Reason string        `json:"reason,omitempty"`
	Detail termsafe.Text `json:"detail,omitempty"`
	// Old is whether a store of an older yugao is left there, or one whose version could
	// not be read: what `yugao repos migrate` ends with 1 for.
	Old bool `json:"-"`
}

// Label is what the repository is called on a line: its owner/name when that names it
// alone, else its name.
func (m StoreMigration) Label() string {
	if m.Scope != "" {
		return m.Scope
	}
	return m.Name
}
