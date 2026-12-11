//go:build unix

package wire

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Every git wire runs is the one in the Env it was given (WithEnv), never the process's:
// the process has no git in its PATH here, the Env has, so a call that was not given the
// Env (it would use env.OS()) cannot find git and fails (openspec/changes/test-env
// tasks.md 2.3).

func envWithGit(t *testing.T) env.Env {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	p, err = filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	m := gitfixture.Vars()
	base := t.TempDir()
	m["PATH"] = filepath.Dir(p)
	m["HOME"] = filepath.Join(base, "home")
	m["XDG_CONFIG_HOME"] = filepath.Join(base, "c")
	m["XDG_DATA_HOME"] = filepath.Join(base, "d")
	m["XDG_CACHE_HOME"] = filepath.Join(base, "k")
	return env.Map(m)
}

// noProcessGit takes git out of the process's PATH, for the rest of the test.
func noProcessGit(t *testing.T) {
	t.Helper()
	setVar(t, "PATH", t.TempDir())
	if p, err := exec.LookPath("git"); err == nil {
		t.Skipf("git still found at %s", p)
	}
}

func TestGitComesFromTheEnvInEveryEntry(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(realTempDir(t), "repo")
	mkRepo(t, repo)
	parent, mod := withSubmodule(t)
	e := envWithGit(t)
	noProcessGit(t)
	state := func(o *options) { o.stateDir = t.TempDir() }

	for name, dir := range map[string]string{"repo": repo, "submodule": mod, "parent": parent} {
		t.Run(name, func(t *testing.T) {
			if p, err := Locate(ctx, dir, WithEnv(e)); err != nil || p.Cross {
				t.Errorf("Locate = %+v, %v", p, err)
			}
			s, err := Open(ctx, dir, WithEnv(e))
			if err != nil {
				t.Errorf("Open = %v", err)
			} else {
				s.Close()
			}
			m, err := OpenMCP(ctx, dir, WithEnv(e), state)
			if err != nil {
				t.Errorf("OpenMCP = %v", err)
			} else {
				m.Close()
			}
			if _, err := OpenStatus(ctx, dir, WithEnv(e)); err != nil {
				t.Errorf("OpenStatus = %v", err)
			}
			if _, err := OpenApproval(ctx, dir, WithEnv(e)); err != nil {
				t.Errorf("OpenApproval = %v", err)
			}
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
