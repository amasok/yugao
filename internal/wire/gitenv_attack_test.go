//go:build unix

package wire

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Every git wire runs is the one in the Env it was given (WithEnv), never the process's:
// the Env's PATH has a git of the test's own (it notes each run, then runs the real one),
// which the process's PATH has not, so a call that was not given the Env (it would use
// env.OS()) runs another git and notes nothing (openspec/changes/archive/2026-12-14-test-env tasks.md 2.3).
// The process's PATH is not changed: the tests run in parallel.

// envWithGit is an Env whose PATH has only the test's git, which appends a line to the
// file runs at each run.
func envWithGit(t *testing.T) (e env.Env, runs string) {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	p, err = filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	bin := filepath.Join(base, "bin")
	runs = filepath.Join(base, "runs")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho run >> '" + runs + "'\nexec '" + p + "' \"$@\"\n"
	testenv.WriteScript(t, filepath.Join(bin, "git"), script)
	m := gitfixture.Vars()
	m["PATH"] = bin
	m["HOME"] = filepath.Join(base, "home")
	m["XDG_CONFIG_HOME"] = filepath.Join(base, "c")
	m["XDG_DATA_HOME"] = filepath.Join(base, "d")
	m["XDG_CACHE_HOME"] = filepath.Join(base, "k")
	return env.Map(m), runs
}

// gitRuns is how many times the test's git of envWithGit ran.
func gitRuns(t *testing.T, runs string) int {
	t.Helper()
	b, err := os.ReadFile(runs)
	if errors.Is(err, fs.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "run\n")
}

func TestGitComesFromTheEnvInEveryEntry(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, repo)
	parent, mod := withSubmodule(t)
	e, runs := envWithGit(t)
	state := func(o *options) { o.stateDir = t.TempDir() }

	for name, dir := range map[string]string{"repo": repo, "submodule": mod, "parent": parent} {
		t.Run(name, func(t *testing.T) {
			// ran fails the test when the Env's git did not run since the last call.
			last := gitRuns(t, runs)
			ran := func(entry string) {
				t.Helper()
				if n := gitRuns(t, runs); n == last {
					t.Errorf("%s did not run the Env's git", entry)
				} else {
					last = n
				}
			}
			if p, err := Locate(ctx, dir, WithEnv(e)); err != nil || p.Cross {
				t.Errorf("Locate = %+v, %v", p, err)
			}
			ran("Locate")
			s, err := Open(ctx, dir, WithEnv(e))
			if err != nil {
				t.Errorf("Open = %v", err)
			} else {
				s.Close()
			}
			ran("Open")
			m, err := OpenMCP(ctx, dir, WithEnv(e), state)
			if err != nil {
				t.Errorf("OpenMCP = %v", err)
			} else {
				m.Close()
			}
			ran("OpenMCP")
			if _, err := OpenStatus(ctx, dir, WithEnv(e)); err != nil {
				t.Errorf("OpenStatus = %v", err)
			}
			ran("OpenStatus")
			if _, err := OpenApproval(ctx, dir, WithEnv(e)); err != nil {
				t.Errorf("OpenApproval = %v", err)
			}
			ran("OpenApproval")
		})
	}
}

// With no git in the Env's PATH the entries fail even though the process has one.
func TestNoGitInTheEnvFailsEveryEntry(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, repo)
	m := gitfixture.Vars()
	m["PATH"] = t.TempDir()
	m["HOME"] = t.TempDir()
	e := env.Map(m)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if s, err := Open(ctx, repo, WithEnv(e)); err == nil {
		s.Close()
		t.Error("Open ran the process's git")
	}
	if _, err := OpenStatus(ctx, repo, WithEnv(e)); err == nil {
		t.Error("OpenStatus ran the process's git")
	}
	if _, err := OpenApproval(ctx, repo, WithEnv(e)); err == nil {
		t.Error("OpenApproval ran the process's git")
	}
}
