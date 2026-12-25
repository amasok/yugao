package storefile

import (
	"fmt"
	"testing"
)

// The last migration Previous knows, and the SQL that takes out of a store what it added.
// A new migration in internal/store/schema.go changes both.
const (
	// 36: web_approvals made again with align_base in its kind's CHECK (stacked-prs): the
	// table is made as migrations 11 and 14 made it, with the rows the earlier CHECK takes.
	lastMigration     = 36
	undoLastMigration = `ALTER TABLE web_approvals RENAME TO web_approvals_36;
CREATE TABLE web_approvals (
  approval_id        TEXT PRIMARY KEY,
  credential_id      TEXT NOT NULL,
  challenge_input    TEXT NOT NULL,
  client_data_json   TEXT NOT NULL,
  authenticator_data TEXT NOT NULL,
  signature          TEXT NOT NULL,
  created_at         TEXT NOT NULL
);
ALTER TABLE web_approvals ADD COLUMN kind TEXT NOT NULL DEFAULT 'outbox' CHECK (kind IN ('outbox','link_pr'));
ALTER TABLE web_approvals ADD COLUMN fingerprint TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64);
INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature,
  created_at, kind, fingerprint)
SELECT approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at, kind, fingerprint
FROM web_approvals_36 WHERE kind IN ('outbox','link_pr');
DROP TABLE web_approvals_36;`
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
