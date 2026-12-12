package store

import (
	"context"
	"os"
	"time"
)

// opening is how a store is opened: whose files it trusts, and what the tests run between
// its checks and the opening (openspec/changes/test-env design-tests.md 3 章). The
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
