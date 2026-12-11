package wire

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
)

// What makes the package's tests take less time without changing what they check: a new
// store copied instead of migrated, and the tests run at once (most of their time is spent
// waiting for git), each with an environment of its own (tenv). The ones that stay serial
// are in archtest's serialTests, with why.

// The environment the fixtures' git runs with is the process's, set before any test runs
// (gitfixture.Env stops a test without it: design-tests.md 6 章).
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
