//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
)

func envOf(lines []string) map[string]string {
	m := map[string]string{}
	for _, kv := range lines {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

// With a test's redirect set (the file protocol allowed for the repository), the gits
// that must not reach a folder still do not: a read, runC, and a fast-forward's local
// git end with GIT_ALLOW_PROTOCOL=none; a git of another repository, https:ssh.
func TestGitsAttackRedirectDoesNotWidenOthers(t *testing.T) {
	t.Parallel()
	mine, other := t.TempDir(), t.TempDir()
	RedirectRepoForTests(t, mine, testRemote, t.TempDir())
	hostile := map[string]string{"GIT_ALLOW_PROTOCOL": "file:ext", "GIT_EXEC_PATH": "/evil"}
	proto := func(run func(ctx context.Context, e env.Env, dir string)) string {
		return envOf(seenBy(t, hostile, run))["GIT_ALLOW_PROTOCOL"]
	}
	ctx := context.Background()
	_ = ctx
	cases := []struct {
		name string
		want string
		run  func(ctx context.Context, e env.Env, dir string)
	}{
		{"read in the redirected repository", "none", func(ctx context.Context, e env.Env, _ string) { _, _ = TopLevel(ctx, e, mine) }},
		{"runC in the redirected repository", "none", func(ctx context.Context, e env.Env, _ string) { _, _ = runC(ctx, e, mine, maxOutput, "version") }},
		{"net in the redirected repository", "https:ssh:file", func(ctx context.Context, e env.Env, _ string) { _, _, _ = netGit(ctx, e, mine, "version") }},
		{"net in another repository", "https:ssh", func(ctx context.Context, e env.Env, _ string) { _, _, _ = netGit(ctx, e, other, "version") }},
		{"ls-remote shape (repo mine, run outside)", "https:ssh:file", func(ctx context.Context, e env.Env, _ string) {
			_, _, _ = netGitFor(ctx, e, mine, "", "version")
		}},
		{"ls-remote shape (repo other, run outside)", "https:ssh", func(ctx context.Context, e env.Env, _ string) {
			_, _, _ = netGitFor(ctx, e, other, "", "version")
		}},
		{"fast-forward local, redirected", "none", func(ctx context.Context, e env.Env, dir string) {
			f := &ffRun{env: e, root: dir, hooks: dir, r: &Repo{dir: mine}}
			_, _ = f.git(ctx, time.Minute, filepath.Join(dir, "x.git"), "", true, nil, "version")
		}},
		{"fast-forward fetch, redirected", "https:ssh:file", func(ctx context.Context, e env.Env, dir string) {
			f := &ffRun{env: e, root: dir, hooks: dir, r: &Repo{dir: mine}}
			_, _ = f.git(ctx, time.Minute, filepath.Join(dir, "x.git"), "", false, nil, "version")
		}},
		{"fast-forward fetch, another repository", "https:ssh", func(ctx context.Context, e env.Env, dir string) {
			f := &ffRun{env: e, root: dir, hooks: dir, r: &Repo{dir: other}}
			_, _ = f.git(ctx, time.Minute, filepath.Join(dir, "x.git"), "", false, nil, "version")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := proto(c.run); got != c.want {
				t.Errorf("GIT_ALLOW_PROTOCOL = %q, want %q", got, c.want)
			}
		})
	}
}

// A real git is given neither the Env's names taken out (twice, in odd cases) nor, for a
// read, the three Net keeps.
func TestGitsAttackRealChildSeesNoDroppedName(t *testing.T) {
	t.Parallel()
	bad := map[string]string{}
	for _, k := range append(append([]string{}, mustDrop...), mustDropButNet...) {
		bad[k] = "/evil"
	}
	bad["GIT_TRACE_PERF"] = "/evil"
	bad["GIT_CONFIG_KEY_7"] = "/evil"
	for k := range mustSet {
		bad[k] = "/evil"
	}
	seen := seenBy(t, bad, func(ctx context.Context, e env.Env, dir string) {
		_, _, _ = netGitFor(ctx, e, "", "", "version")
	})
	checkMustSet(t, "a real git", seen)
	got := envOf(seen)
	for _, k := range mustDrop {
		if _, ok := got[k]; ok {
			t.Errorf("%s reached git", k)
		}
	}
	if _, ok := got["GIT_TRACE_PERF"]; ok {
		t.Error("GIT_TRACE_PERF reached git")
	}
	if got["GIT_CEILING_DIRECTORIES"] == "" {
		t.Error("no ceiling for a git outside a repository")
	}
	for k := range got {
		if strings.HasPrefix(k, "GIT_") && os.Getenv(k) == "" {
			switch k {
			case "GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS", "GIT_TERMINAL_PROMPT", "GIT_ALLOW_PROTOCOL", "GIT_CEILING_DIRECTORIES",
				"GIT_NO_REPLACE_OBJECTS", "GIT_GRAFT_FILE":
			default:
				t.Errorf("unexpected %s=%s", k, got[k])
			}
		}
	}
}
