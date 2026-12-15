package workspace

import (
	"testing"

	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }

// pl is the one place s as Places (none for "").
func pl(s string) Places {
	if s == "" {
		return nil
	}
	return Places{s}
}

// Every git of the tests runs with gitfixture's environment, the process's, set before any
// test runs (openspec/changes/archive/2026-12-14-test-env design-tests.md 6 章).
func init() {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
}
