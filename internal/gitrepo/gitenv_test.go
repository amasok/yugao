//go:build unix

package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// What git runs with is read from the Env it is given, never from the process
// (openspec/changes/archive/2026-12-14-test-env tasks.md 2.5): the variables that point git at another
// repository or run a command are taken out of the Env's, and git is the one in the Env's
// PATH.

// mapEnv is an env.Map of the tests' git variables, the real git's folder as PATH and a
// home of its own, with more set.
func mapEnv(t *testing.T, more map[string]string) env.Env {
	t.Helper()
	m := gitfixture.Vars()
	m["PATH"] = realGitDir(t)
	m["HOME"] = t.TempDir()
	for k, v := range more {
		m[k] = v
	}
	return env.Map(m)
}

// realGitDir is the folder of the git the tests run.
func realGitDir(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(abs)
}

// fakeGit writes a git into dir that leaves mark and prints "fake".
func fakeGit(t *testing.T, dir, mark string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho ran > '" + mark + "'\necho fake\n"
	testenv.WriteScript(t, filepath.Join(dir, "git"), script)
}

func ran(mark string) bool {
	_, err := os.Stat(mark)
	return err == nil
}

func has(vars []string, prefix string) bool {
	for _, kv := range vars {
		if strings.HasPrefix(kv, prefix) {
			return true
		}
	}
	return false
}

// The variables that would point git at another repository, set its configuration or run
// a command are taken out of the Env given (not only the process's): git reads the
// repository asked for, and runs no external diff.
func TestGitEnvDropsTheEnvsVariables(t *testing.T) {
	ctx := context.Background()
	r := gitfixture.New(t)
	r.Write("a", "1\n")
	base := r.Commit("base")
	r.Write("a", "2\n")
	head := r.Commit("head")
	other := gitfixture.New(t)
	other.Commit("other")
	mark := filepath.Join(t.TempDir(), "ran")
	cmd := filepath.Join(t.TempDir(), "cmd")
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\necho ran > '"+mark+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"GIT_DIR":            filepath.Join(other.Dir, ".git"),
		"GIT_WORK_TREE":      other.Dir,
		"GIT_CONFIG_COUNT":   "1",
		"GIT_CONFIG_KEY_0":   "diff.external",
		"GIT_CONFIG_VALUE_0": cmd,
		"GIT_EXTERNAL_DIFF":  cmd,
		"GIT_SSH_COMMAND":    cmd,
	}
	e := mapEnv(t, bad)
	for k := range bad {
		if has(Environ(e, Read), k+"=") {
			t.Errorf("%s is given to the gits that read", k)
		}
	}
	// The gits that talk to a remote keep the user's ssh command (netKeeps).
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_EXTERNAL_DIFF"} {
		if has(Environ(e, Net), k+"=") {
			t.Errorf("%s is given to the gits that talk to a remote", k)
		}
	}
	repo, err := Open(ctx, e, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if repo.CommonDir().String() != r.CommonDir() {
		t.Errorf("opened %s, want %s", repo.CommonDir().String(), r.CommonDir())
	}
	files, err := repo.Diff(ctx, base, head)
	if err != nil || len(files) != 1 {
		t.Fatalf("Diff = %v, %v", files, err)
	}
	if ran(mark) {
		t.Error("a command of the Env's variables ran")
	}
}

// The variables git keeps are the Env's, not the process's.
func TestGitEnvIsTheEnvsNotTheProcesss(t *testing.T) {
	ctx := context.Background()
	needGit(t)
	dir := t.TempDir()
	config := func(name string) string {
		p := filepath.Join(t.TempDir(), "gitconfig")
		if err := os.WriteFile(p, []byte("[yugao]\n\twho = "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config("process"))
	e := mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": config("env")})
	out, err := git(ctx, e, dir, "config", "--global", "--get", "yugao.who")
	if err != nil || strings.TrimSpace(out) != "env" {
		t.Errorf("read git %q, %v; want the Env's", out, err)
	}
	out, _, err = netGit(ctx, e, dir, "config", "--global", "--get", "yugao.who")
	if err != nil || strings.TrimSpace(out) != "env" {
		t.Errorf("net git %q, %v; want the Env's", out, err)
	}
	f := &ffRun{env: e, root: t.TempDir(), hooks: t.TempDir()}
	out, err = f.git(ctx, time.Minute, filepath.Join(t.TempDir(), "x.git"), "", true, nil, "config", "--global", "--get", "yugao.who")
	if err != nil || strings.TrimSpace(out) != "env" {
		t.Errorf("ffRun.git %q, %v; want the Env's", out, err)
	}
}

// GIT_TRACE and its kind are taken out for the gits that talk to a remote: a trace would
// write what git sends (a token in a header) to a file.
func TestNetEnvDropsTheEnvsTrace(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	traces := t.TempDir()
	more := map[string]string{}
	for _, k := range []string{"GIT_TRACE", "GIT_TRACE_PACKET", "GIT_TRACE_CURL", "GIT_TRACE2", "GIT_TRACE2_EVENT"} {
		more[k] = filepath.Join(traces, strings.ToLower(k))
	}
	e := mapEnv(t, more)
	vars := Environ(e, Net)
	if has(vars, "GIT_TRACE") {
		t.Errorf("a trace is given to git: %q", vars)
	}
	if _, _, err := netGit(ctx, e, work, "rev-parse", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LsRemote(ctx, e, work, testRemote, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(traces); len(ents) != 0 {
		t.Errorf("traces written: %v", ents)
	}
}

// git is the one in the Env's PATH: a git put first in the Env's PATH runs, one put first
// in the process's does not.
func TestGitIsTheEnvsPATHs(t *testing.T) {
	ctx := context.Background()
	needGit(t)
	r := gitfixture.New(t)
	r.Commit("first")
	fakeDir := filepath.Join(t.TempDir(), "bin")
	mark := filepath.Join(t.TempDir(), "ran")
	fakeGit(t, fakeDir, mark)

	// The Env's PATH has the fake git: it is what runs, for a read and for the network.
	e := mapEnv(t, map[string]string{"PATH": fakeDir + string(os.PathListSeparator) + realGitDir(t)})
	if top, err := TopLevel(ctx, e, r.Dir); err != nil || top != "fake" || !ran(mark) {
		t.Errorf("TopLevel = %q, %v; the Env's git ran: %v", top, err, ran(mark))
	}
	os.Remove(mark)
	if out, _, err := netGit(ctx, e, r.Dir, "version"); err != nil || strings.TrimSpace(out) != "fake" || !ran(mark) {
		t.Errorf("netGit = %q, %v; the Env's git ran: %v", out, err, ran(mark))
	}
	os.Remove(mark)
	f := &ffRun{env: e, root: t.TempDir(), hooks: t.TempDir()}
	if out, err := f.git(ctx, time.Minute, t.TempDir(), "", true, nil, "version"); err != nil || strings.TrimSpace(out) != "fake" || !ran(mark) {
		t.Errorf("ffRun.git = %q, %v; the Env's git ran: %v", out, err, ran(mark))
	}
	os.Remove(mark)

	// The process's PATH has it: the Env's (real) git runs.
	realPATH := realGitDir(t)
	t.Setenv("PATH", fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e = mapEnv(t, map[string]string{"PATH": realPATH})
	repo, err := Open(ctx, e, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CurrentBranch(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := netGit(ctx, e, r.Dir, "version"); err != nil {
		t.Fatal(err)
	}
	ff := &ffRun{env: e, root: t.TempDir(), hooks: t.TempDir()}
	if out, err := ff.git(ctx, time.Minute, t.TempDir(), "", true, nil, "version"); err != nil || strings.TrimSpace(out) == "fake" {
		t.Errorf("ffRun.git = %q, %v; want the Env's real git", out, err)
	}
	if ran(mark) {
		t.Error("the process's git ran")
	}

	// No git in the Env's PATH: an error, not the process's git.
	e = mapEnv(t, map[string]string{"PATH": t.TempDir()})
	if _, err := Open(ctx, e, r.Dir); err == nil {
		t.Error("Open with no git in the Env's PATH")
	}
	if _, _, err := netGit(ctx, e, r.Dir, "version"); err == nil {
		t.Error("netGit with no git in the Env's PATH")
	}
	if ran(mark) {
		t.Error("the process's git ran")
	}
}

// A "." (or another relative folder) in the Env's PATH does not run a git in the
// repository (one an agent may have written there): git is not run at all.
func TestGitNotFromARelativePATH(t *testing.T) {
	ctx := context.Background()
	needGit(t)
	r := gitfixture.New(t)
	r.Commit("first")
	mark := filepath.Join(t.TempDir(), "ran")
	fakeGit(t, r.Dir, mark)
	fakeGit(t, filepath.Join(r.Dir, "bin"), mark)
	t.Chdir(r.Dir)
	for _, path := range []string{".", "", "bin", "./bin"} {
		e := mapEnv(t, map[string]string{"PATH": path + string(os.PathListSeparator) + realGitDir(t)})
		if _, err := Open(ctx, e, r.Dir); err == nil {
			t.Errorf("PATH %q: Open ran a git", path)
		}
		if _, err := Locate(ctx, e, r.Dir); err == nil {
			t.Errorf("PATH %q: Locate ran a git", path)
		}
		if _, _, err := netGit(ctx, e, r.Dir, "version"); err == nil {
			t.Errorf("PATH %q: netGit ran a git", path)
		}
		ff := &ffRun{env: e, root: t.TempDir(), hooks: t.TempDir()}
		if out, err := ff.git(ctx, time.Minute, t.TempDir(), "", true, nil, "version"); err == nil && strings.TrimSpace(out) == "fake" {
			t.Errorf("PATH %q: ffRun.git ran the repository's git", path)
		}
		if ran(mark) {
			t.Fatalf("PATH %q: the repository's git ran", path)
		}
	}
}
