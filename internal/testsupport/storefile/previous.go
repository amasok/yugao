package storefile

import (
	"fmt"
	"testing"
)

// The last migration Previous knows, and the SQL that takes out of a store what it added.
// A new migration in internal/store/schema.go changes both.
const (
	// 43: what the user saw of what is to be sent (send-all): the table send_seen.
	lastMigration     = 43
	undoLastMigration = `DROP TABLE send_seen;`
)

// Previous is the SQL that makes a store of this build's version (version:
// wire.StoreVersion) one of the version before, by its number and its tables: migrating
// it again then succeeds, so a test that a store is not migrated cannot pass by an error
// of SQL (change-refs design.md 9.2). It stops the test when a migration was added since
// this file was written: the SQL would fail later with an error that does not say where
// to look.
func Previous(tb testing.TB, version int) string {
	tb.Helper()
	if version != lastMigration {
		tb.Fatalf("the store's migrations are %d, storefile.Previous knows %d: write lastMigration and undoLastMigration "+
			"(internal/testsupport/storefile/previous.go) again", version, lastMigration)
	}
	return fmt.Sprintf("%s PRAGMA user_version = %d;", undoLastMigration, version-1)
}
