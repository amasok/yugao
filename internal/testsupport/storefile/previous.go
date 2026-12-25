package storefile

import (
	"fmt"
	"testing"
)

// The last migration Previous knows, and the SQL that takes out of a store what it added.
// A new migration in internal/store/schema.go changes both.
const (
	// 42: several pull requests made at once (stacked-prs): outbox made again with the kinds
	// publish_stack.
	lastMigration = 42
	// outbox made again as migration 41 wrote it (the very text: the schema is compared with
	// a store that never had 42). A row of publish_stack does not go back.
	undoLastMigration = `CREATE TABLE outbox_v10 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','waiting','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1)),
  request_ref   TEXT CHECK (request_ref IS NULL OR length(CAST(request_ref AS BLOB)) BETWEEN 1 AND 64),
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind IN ('merge_pr','delete_branch'))
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr')
      OR (approval_kind = 'artifact_pr' AND kind = 'put_artifact' AND approved_by = 'user:tui'))
);
INSERT INTO outbox_v10 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled, request_ref)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled, request_ref
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v10 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;`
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
