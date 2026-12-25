package storefile

import (
	"fmt"
	"testing"
)

// The last migration Previous knows, and the SQL that takes out of a store what it added.
// A new migration in internal/store/schema.go changes both.
const (
	// 37: the columns of changes a stack keeps (stacked-prs): dropped again.
	lastMigration     = 37
	undoLastMigration = `ALTER TABLE changes DROP COLUMN under_oid;
ALTER TABLE changes DROP COLUMN under_rewritten;
ALTER TABLE changes DROP COLUMN stack_number;
ALTER TABLE changes DROP COLUMN stack_position;
ALTER TABLE changes DROP COLUMN stack_size;`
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
