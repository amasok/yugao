package store

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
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
	// migs, when set (by a test), are the migrations the store is opened with, in place of
	// the package's: a store of an older version, or a migration that fails. Nothing of
	// the program sets it (TestOnlyTheTestsSetMigrations).
	migs []string
}

// migrations are the migrations a store is opened with: the package's (schema.go), unless
// a test set o.migs.
func (o *opening) migrations() []string {
	if o != nil && o.migs != nil {
		return o.migs
	}
	return migrations
}

// busyWait is how long a Store waits for the write lock: busyTimeout (slowed), unless a
// test set o.busy.
func (o *opening) busyWait() time.Duration {
	if o != nil && o.busy > 0 {
		return o.busy
	}
	return slowed(busyTimeout)
}

// withDeadline is ctx with the deadline d (slowed) of a reading: context.WithTimeout,
// unless a test set o.deadline.
func (o *opening) withDeadline(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if o.deadline != nil {
		return o.deadline(ctx, d)
	}
	return context.WithTimeout(ctx, slowed(d))
}

// slowTests is how many times longer the stores wait (SlowForTests); 0 or 1 is the
// program's waits.
var slowTests atomic.Int64

// SlowForTests makes the waits of the stores opened after it n times longer: the wait for
// the write lock (busyTimeout, and the read-only connections' busy_timeout) and the
// deadline of a reading (CrossTimeout). It is for the packages whose tests run under
// -race beside the rest of go test ./..., where the machine's load makes SQLite in Go
// several times slower and a reading or a write of a store in a test that is not about
// those waits ran out of them (#127). It is process-wide (a package's tests set it once,
// in an init before any test); store's own tests, which test the waits themselves, set
// it only in TestSlowForTests, which is serial. It panics
// outside the tests.
func SlowForTests(n int) {
	if !testing.Testing() {
		panic("store: SlowForTests outside the tests")
	}
	slowTests.Store(int64(max(n, 1)))
}

// slowed is d, SlowForTests times longer.
func slowed(d time.Duration) time.Duration {
	if n := slowTests.Load(); n > 1 {
		return d * time.Duration(n)
	}
	return d
}

// osOpening trusts the current user's files and runs nothing between the checks.
func osOpening() *opening { return &opening{uid: os.Getuid()} }
