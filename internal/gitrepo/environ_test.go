package gitrepo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// lastValues are vars (NAME=value) by name, the last of a name winning (as for git).
func lastValues(vars []string) map[string]string {
	m := map[string]string{}
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

// hostileEnv is an Env holding every name of mustDrop, mustDropButNet and dropped, the
// names the Policies add (with values that would turn their guard off), and two that have
// nothing to do with git.
func hostileEnv() env.Env {
	m := map[string]string{
		"HOME": "/home/u", "PATH": "/usr/bin",
		"GIT_TERMINAL_PROMPT": "1", "GIT_OPTIONAL_LOCKS": "1", "GIT_NO_LAZY_FETCH": "0",
		"GIT_ALLOW_PROTOCOL": "ext:file", "LC_ALL": "ja_JP.UTF-8", "LANGUAGE": "ja",
		"SSH_ASKPASS_REQUIRE":    "force",
		"GIT_NO_REPLACE_OBJECTS": "0", "GIT_GRAFT_FILE": "/evil",
	}
	for _, k := range slices.Concat(mustDrop, mustDropButNet, dropped) {
		m[k] = "/evil"
	}
	return env.Map(m)
}

// Each Policy leaves out what it must, keeps what it may, and ends with what it adds (in
// its order), whatever the Env held under those names.
func TestEnvironPolicies(t *testing.T) {
	tests := []struct {
		p    Policy
		name string
		adds []string
		keep []string // of mustDropButNet
	}{
		{Read, "Read", []string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none", "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGrafts}, nil},
		{Net, "Net", []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh", "LC_ALL=C", "SSH_ASKPASS_REQUIRE=never", "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGrafts}, mustDropButNet},
		{Ghq, "Ghq", []string{"GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGrafts}, nil},
		{GhqGet, "GhqGet", []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGrafts}, mustDropButNet},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars := Environ(hostileEnv(), tt.p)
			names := map[string]int{}
			for _, kv := range vars {
				k, _, _ := strings.Cut(kv, "=")
				names[k]++
			}
			for _, k := range slices.Concat(mustDrop, dropped, mustDropButNet) {
				if slices.Contains(tt.keep, k) {
					continue
				}
				if names[k] > 0 {
					t.Errorf("%s is given to git", k)
				}
			}
			for _, k := range tt.keep {
				if lastValues(vars)[k] != "/evil" {
					t.Errorf("%s is not kept", k)
				}
			}
			if !slices.Equal(vars[len(vars)-len(tt.adds):], tt.adds) {
				t.Errorf("ends with %q, want %q", vars[len(vars)-len(tt.adds):], tt.adds)
			}
			// What it adds is not also there from the Env (each once).
			for _, kv := range tt.adds {
				k, _, _ := strings.Cut(kv, "=")
				if names[k] != 1 {
					t.Errorf("%s is there %d times", k, names[k])
				}
			}
			checkMustSet(t, tt.name, vars)
			if tt.p == Net && names["LANGUAGE"] > 0 {
				t.Error("LANGUAGE (stronger than LC_ALL=C) is given to the gits that talk to a remote")
			}
			for _, k := range []string{"HOME", "PATH"} {
				if names[k] != 1 {
					t.Errorf("%s is not kept", k)
				}
			}
		})
	}
}

// What a caller adds comes after what the Policy adds, and wins: runC's English, a
// fast-forward's local git.
func TestEnvironExtra(t *testing.T) {
	vars := Environ(hostileEnv(), Read, runCExtra...)
	if got := vars[len(vars)-2:]; !slices.Equal(got, []string{"LC_ALL=C", "LANGUAGE="}) {
		t.Errorf("runC ends with %q", got)
	}
	last := lastValues(vars)
	if last["GIT_ALLOW_PROTOCOL"] != "none" || last["GIT_NO_LAZY_FETCH"] != "1" {
		t.Errorf("runC's reads: %q", vars)
	}
	if n := strings.Count(strings.Join(vars, "\n"), "LC_ALL="); n != 1 {
		t.Errorf("LC_ALL is there %d times", n)
	}
	vars = Environ(hostileEnv(), Net, "GIT_ALLOW_PROTOCOL=https:ssh:file", "GIT_CEILING_DIRECTORIES=/t", "GIT_ALLOW_PROTOCOL=none")
	if got := lastValues(vars); got["GIT_ALLOW_PROTOCOL"] != "none" || got["GIT_CEILING_DIRECTORIES"] != "/t" {
		t.Errorf("a fast-forward's local git: %q", vars)
	}
}

// Environ reads nothing but what it is given: not the process's environment, not a
// test's redirect.
func TestEnvironReadsOnlyItsArguments(t *testing.T) {
	t.Setenv("YUGAO_PROCESS_ONLY", "x")
	RedirectForTests(t, testRemote, t.TempDir())
	vars := Environ(env.Map(map[string]string{"HOME": "/h"}), Net)
	want := []string{"HOME=/h", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh", "LC_ALL=C", "SSH_ASKPASS_REQUIRE=never", "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGrafts}
	if !slices.Equal(vars, want) {
		t.Errorf("Environ = %q, want %q", vars, want)
	}
}

// A test's redirect for one repository allows the file protocol for that repository's
// gits only (found by its real path), never for another's that runs at the same time.
func TestRedirectingIsTheRepositorys(t *testing.T) {
	root := t.TempDir()
	mine, other := filepath.Join(root, "mine"), filepath.Join(root, "other")
	for _, d := range []string{mine, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(mine, link); err != nil {
		t.Skip(err)
	}
	if redirecting(mine) || testExtra(mine) != nil {
		t.Fatal("redirecting with no redirect")
	}
	RedirectRepoForTests(t, mine, testRemote, t.TempDir())
	if !redirecting(mine) || !redirecting(link) {
		t.Error("the repository's own redirect is not seen")
	}
	if got := testExtra(mine); !slices.Equal(got, []string{"GIT_ALLOW_PROTOCOL=https:ssh:file"}) {
		t.Errorf("testExtra = %q", got)
	}
	for _, d := range []string{other, ""} {
		if redirecting(d) || testExtra(d) != nil {
			t.Errorf("another repository's redirect widens %q's git", d)
		}
	}
	if last := lastValues(Environ(env.Map(nil), Net, testExtra(other)...)); last["GIT_ALLOW_PROTOCOL"] != "https:ssh" {
		t.Errorf("another repository's git allows %q", last["GIT_ALLOW_PROTOCOL"])
	}
}
