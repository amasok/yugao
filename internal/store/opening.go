package store

import (
	"context"
	"os"
	"time"
)

// opening is how a store is opened: whose files it trusts, and what the tests run between
// its checks and the opening (openspec/changes/archive/2026-12-14-test-env design-tests.md 3 章). The
// exported Open functions use osOpening; the store opened keeps it (Store.o).
type opening struct {
	uid int // the user whose files are trusted
	// place, when set (by a test), runs after the checks with Lstat, before the path
	// SQLite should open is made.
	place func()
	// open and still, when set (by a test), run after the checks before opening and before
	// the checks after opening.
	open, still func()
	// migrateStep, when set (by a test), runs inside the migration's transaction after each
	// migration is applied, with the version it reached.
	migrateStep func(version int)
	// backup, when set (by a test), runs after backups/ is opened and before the copy.
	backup func()
	// deadline, when set (by a test), makes the deadline of a ReadOnly's reading in place
	// of context.WithTimeout: the test then decides when it ends, whatever the machine's
	// load (#149). It is asked with CrossTimeout.
	deadline func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc)
	// busy, when set (by a test), is how long a Store opened with openFileAs waits for
	// the write lock in place of busyTimeout (the DSN's busy_timeout and migrateRetry's
	// budget): a test of what opens at the same moment do, not of how long they wait, then
	// does not fail as busy when the machine's load makes one migration outlast
	// busyTimeout (#149). TestBusyWait tests the default and that both follow busy.
	busy time.Duration
	// checkSchema, when set (by a test), runs when CrossSummary checks the schema (and not
	// when it skips the checks of a schema it checked: checkedSchemas, #157).
	checkSchema func()
}

// busyWait is how long a Store waits for the write lock: busyTimeout, unless a test set
// o.busy.
func (o *opening) busyWait() time.Duration {
	if o != nil && o.busy > 0 {
		return o.busy
	}
	return busyTimeout
}

// withDeadline is ctx with the deadline d of a reading: context.WithTimeout, unless a
// test set o.deadline.
func (o *opening) withDeadline(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if o.deadline != nil {
		return o.deadline(ctx, d)
	}
	return context.WithTimeout(ctx, d)
}

// osOpening trusts the current user's files and runs nothing between the checks.
func osOpening() *opening { return &opening{uid: os.Getuid()} }
