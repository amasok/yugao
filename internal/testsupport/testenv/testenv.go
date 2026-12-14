// Package testenv makes the environment of one test (openspec/changes/archive/2026-12-14-test-env design.md
// 7 章): a small map with a home and XDG folders of the test's own, so that tests that pass
// it (env.Map) instead of the process's environment can run in parallel.
//
// Only tests import it (archtest).
package testenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Vars is a new map of the test's variables, for the test to change before env.Map:
//   - HOME, XDG_CONFIG_HOME, XDG_DATA_HOME, XDG_CACHE_HOME, XDG_STATE_HOME: separate
//     folders (0700) under tb.TempDir();
//   - PATH and TMPDIR: the process's (to find git and the tests' fake programs);
//   - YUGAO_LANG=ja and gitfixture's variables for git (gitfixture.Vars).
//
// Nothing else (a GH_TOKEN of the person running the tests does not reach the test).
func Vars(tb testing.TB) map[string]string {
	tb.Helper()
	root := tb.TempDir()
	m := gitfixture.Vars()
	for _, d := range []struct{ name, dir string }{
		{"HOME", "home"},
		{"XDG_CONFIG_HOME", "config"},
		{"XDG_DATA_HOME", "data"},
		{"XDG_CACHE_HOME", "cache"},
		{"XDG_STATE_HOME", "state"},
	} {
		p := filepath.Join(root, d.dir)
		if err := os.Mkdir(p, 0o700); err != nil {
			tb.Fatal(err)
		}
		m[d.name] = p
	}
	for _, k := range []string{"PATH", "TMPDIR"} {
		if v, ok := env.OS().Lookup(k); ok {
			m[k] = v
		}
	}
	m["YUGAO_LANG"] = "ja"
	return m
}

// New is env.Map(Vars(tb)).
func New(tb testing.TB) env.Env {
	tb.Helper()
	return env.Map(Vars(tb))
}
