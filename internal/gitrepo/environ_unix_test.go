//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// seenBy runs a git in the Env's PATH that writes its environment to a file, through run,
// and gives that environment (NAME=value lines).
func seenBy(t *testing.T, more map[string]string, run func(ctx context.Context, e env.Env, dir string)) []string {
	t.Helper()
	bin := t.TempDir()
	out := filepath.Join(t.TempDir(), "env")
	script := "#!/bin/sh\nenv > '" + out + "'\n"
	testenv.WriteScript(t, filepath.Join(bin, "git"), script)
	m := map[string]string{"PATH": bin + ":/usr/bin:/bin", "HOME": t.TempDir()}
	for k, v := range more {
		m[k] = v
	}
	run(context.Background(), env.Map(m), t.TempDir())
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the git did not run: %v", err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// What each kind of git is really given leaves out the least it must (mustDrop, and
// mustDropButNet but for the gits that talk to a remote): a read with GIT_EXEC_PATH would
// run the programs of another folder.
func TestGitsAreGivenTheirPolicysEnvironment(t *testing.T) {
	t.Parallel()
	bad := map[string]string{"YUGAO_OTHER": "kept"}
	for _, k := range slices.Concat(mustDrop, mustDropButNet) {
		bad[k] = "/evil"
	}
	for k := range mustSet {
		bad[k] = "/evil"
	}
	gits := []struct {
		name string
		net  bool
		run  func(ctx context.Context, e env.Env, dir string)
		last map[string]string
	}{
		{"read", false, func(ctx context.Context, e env.Env, dir string) { _, _ = TopLevel(ctx, e, dir) },
			map[string]string{"GIT_ALLOW_PROTOCOL": "none", "GIT_NO_LAZY_FETCH": "1", "GIT_TERMINAL_PROMPT": "0"}},
		{"runC", false, func(ctx context.Context, e env.Env, dir string) { _, _ = runC(ctx, e, dir, maxOutput, "version") },
			map[string]string{"GIT_ALLOW_PROTOCOL": "none", "LC_ALL": "C", "LANGUAGE": ""}},
		{"net", true, func(ctx context.Context, e env.Env, dir string) { _, _, _ = netGit(ctx, e, dir, "version") },
			map[string]string{"GIT_ALLOW_PROTOCOL": "https:ssh", "LC_ALL": "C", "SSH_ASKPASS_REQUIRE": "never"}},
		{"fast-forward", true, func(ctx context.Context, e env.Env, dir string) {
			f := &ffRun{env: e, root: dir, hooks: dir}
			_, _ = f.git(ctx, time.Minute, filepath.Join(dir, "x.git"), "", true, nil, "version")
		}, map[string]string{"GIT_ALLOW_PROTOCOL": "none", "GIT_NO_LAZY_FETCH": "1", "LC_ALL": "C"}},
	}
	for _, g := range gits {
		t.Run(g.name, func(t *testing.T) {
			seen := seenBy(t, bad, g.run)
			checkMustSet(t, g.name, seen)
			names := map[string]string{}
			for _, kv := range seen {
				k, v, _ := strings.Cut(kv, "=")
				names[k] = v
			}
			for _, k := range mustDrop {
				if _, ok := names[k]; ok {
					t.Errorf("%s is given to git", k)
				}
			}
			for _, k := range mustDropButNet {
				if _, ok := names[k]; ok != g.net {
					t.Errorf("%s given: %v, want %v", k, ok, g.net)
				}
			}
			for k, v := range g.last {
				if got, ok := names[k]; !ok || got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			if names["YUGAO_OTHER"] != "kept" {
				t.Error("a variable that has nothing to do with git is not kept")
			}
		})
	}
}
