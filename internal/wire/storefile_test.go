package wire

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
)

// What makes the package's tests take less time without changing what they check: a new
// store copied instead of migrated, and the tests with a repository of their own run at
// once (most of their time is spent waiting for git).

// The environment every git of the tests runs with is the process's, set before any test
// runs (a parallel test cannot use t.Setenv, which gitfixture.Env does otherwise). A test
// that changes one of its variables with t.Setenv is serial, and has it back after.
var _ = func() bool {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
	return true
}()

// newStore puts at the store's place in the repository at dir (its .git) a copy of a store
// migrated once for the test binary (storefile), so that a fixture's first Open migrates
// nothing: running every migration on a new store is what takes the longest of the
// fixture under -race. Open checks the copy (its folder, owner and permissions) as it
// checks a store it made. A test of how a store is made or migrated opens without it.
func newStore(tb testing.TB, dir string) {
	tb.Helper()
	path := filepath.Join(dir, ".git", store.DirName, store.FileName)
	storefile.Copy(tb, "wire:store", path, func(path string) error {
		s, err := store.Open(context.Background(), path)
		if err != nil {
			return err
		}
		return s.Close()
	})
}

// serialTests change what all the tests of the process share — the environment, the
// approvals' key and revoked list in the XDG folders, the sync's hook — and so run alone:
// go test runs every serial test before it lets the parallel ones go on.
var serialTests = map[string]bool{
	"TestAttackEnterErrorHasNoAbsolutePath": true,
	"TestAttackEnterSwapped":                true,
	"TestAttackMigrateBusy":                 true,
	"TestEnterErrorWords":                   true,
	"TestLocate":                            true,
	"TestTooManyTrailersKeepLinks":          true,
	"TestAttackRevokedFileContent":          true,
	"TestAttackRevokedFileUnreadable":       true,
	"TestAttackHeldAfterPushRunsChange":     true,
	"TestAttackKey":                         true,
	"TestAttackGitEnvironment":              true,
	"TestGitDirInEnvironment":               true,
	"TestSyncNoKeyFromMCP":                  true,
	"TestOpenWeb":                           true,
	// It sets the process's HOME, which an Env without HOME must not fall back to.
	"TestApprovalAndPublishHomeFromTheEnv": true,
	// It sets the sync's hook (app.ApplyHookForTests), which every sync of the process runs.
	"TestCrossSyncChecksTheRepositoryInTheWrite": true,
	"TestPendingStackedDuringSyncStays":          true,
	// They set i18n.Default() (English), which every test of the process reads.
	"TestEnglishBodyBlockedOnEmptyPending":                         true,
	"TestEnglishBodyHeldWhenEmptyPendingAppears":                   true,
	"TestEnglishBodyChangedAfterApprovalIsNotTakenForEmptyPending": true,
	"TestEnglishLookupReviewerUnconfirmedIsAnError":                true,
	"TestEnglishLookupReviewerUnknownNameIsARowWithAReason":        true,
	"TestEnglishMergeBlockedReasons":                               true,
	"TestEnglishMergeFlows":                                        true,
	"TestEnglishPublishFlows":                                      true,
	"TestEnglishSendResultFields":                                  true,
}

var parallelDone sync.Map // *testing.T → true: t.Parallel was called

// parallel lets top-level test t run at once with the other parallel tests (once, whatever
// number of fixtures it makes). A subtest is left as it is: its parent may check what it
// did after it.
func parallel(t *testing.T) {
	name := t.Name()
	if strings.Contains(name, "/") || serialTests[name] {
		return
	}
	if _, done := parallelDone.LoadOrStore(t, true); done {
		return
	}
	t.Cleanup(func() { parallelDone.Delete(t) })
	t.Parallel()
	if workspaceTest(name) {
		workspaceMu.Lock()
		t.Cleanup(workspaceMu.Unlock)
	}
	running <- struct{}{}
	t.Cleanup(func() { <-running })
}

// workspaceMu lets one test at a time of those that read or write the cross-repo view's
// folders.toml (in the XDG config folder all the tests share) run: they run at once with
// the other parallel tests, which never read it, but not with each other.
var workspaceMu sync.Mutex

func workspaceTest(name string) bool {
	return strings.HasPrefix(name, "TestCross") || strings.HasPrefix(name, "TestAttackCross") ||
		strings.Contains(name, "Status") || strings.Contains(name, "Planned") ||
		strings.Contains(name, "Mine") || strings.Contains(name, "Theirs") ||
		strings.Contains(name, "Threads")
}

// running holds a place for each parallel test running: more at once spend the time in
// the system starting git and the race detector's processes rather than in the tests.
var running = make(chan struct{}, 4)
