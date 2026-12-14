package webui

import (
	"testing"

	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// Every git of the tests runs with gitfixture's environment, the process's, set before any
// test runs: the tests run in parallel and cannot use t.Setenv (openspec/changes/archive/2026-12-14-test-env
// design-tests.md 6 章).
func init() {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
}
