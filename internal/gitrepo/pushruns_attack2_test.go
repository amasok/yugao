//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Other ways to write a remote named like the URL: by hand in .git/config (any case of the
// section, a ":"-only name), in an included file, and in config.worktree.
func TestAttackRemoteAliasWrittenOtherWays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		write func(t *testing.T, work, bare, other string)
	}{
		{"upper case section", func(t *testing.T, work, bare, other string) {
			appendFile(t, filepath.Join(work, ".git", "config"), "[REMOTE \""+bare+"\"]\n\tPUSHURL = "+other+"\n")
		}},
		{"colon only", func(t *testing.T, work, bare, other string) {
			appendFile(t, filepath.Join(work, ".git", "config"), "[remote \"x:y\"]\n\tpushurl = "+other+"\n")
		}},
		{"included file", func(t *testing.T, work, bare, other string) {
			inc := filepath.Join(t.TempDir(), "inc.cfg")
			appendFile(t, inc, "[remote \""+bare+"\"]\n\tpushurl = "+other+"\n")
			gitIn(t, work, "config", "include.path", inc)
		}},
		{"config.worktree", func(t *testing.T, work, bare, other string) {
			gitIn(t, work, "config", "extensions.worktreeConfig", "true")
			appendFile(t, filepath.Join(work, ".git", "config.worktree"), "[remote \""+bare+"\"]\n\tpushurl = "+other+"\n")
		}},
		{"multi-valued", func(t *testing.T, work, bare, other string) {
			gitIn(t, work, "config", "--add", "remote.a/b.pushurl", other)
			gitIn(t, work, "config", "--add", "remote.a/b.pushurl", other)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, folder := repos(t)
			bare := testRemote // sent to folder
			other := filepath.Join(t.TempDir(), "other.git")
			gitIn(t, work, "init", "-q", "--bare", other)
			oid := gitIn(t, work, "rev-parse", "HEAD")
			tc.write(t, work, bare, other)
			if err := Push(ctx, osEnv, work, bare, oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
				t.Errorf("Push = %v", err)
			}
			if _, _, err := LsRemote(ctx, osEnv, work, bare, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
				t.Errorf("LsRemote = %v", err)
			}
			for _, d := range []string{folder, other} {
				if out := gitIn(t, d, "for-each-ref"); out != "" {
					t.Errorf("pushed to %s: %s", d, out)
				}
			}
			r, err := Open(ctx, osEnv, work)
			if err != nil {
				t.Fatal(err)
			}
			runs, err := r.PushRuns(ctx, "origin")
			if err != nil {
				t.Fatal(err)
			}
			listed := false
			for _, x := range runs {
				if x.Value == other {
					listed = true
				}
			}
			if !listed {
				t.Errorf("not listed: %+v", runs)
			}
		})
	}
}

// Ordinary remotes (a dot in the name, a url with ":" and "/" in its value) are no matter.
func TestAttackOrdinaryRemotesAllowed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	gitIn(t, work, "config", "remote.my.fork.url", "git@github.com:me/x.git")
	gitIn(t, work, "config", "remote.my.fork.fetch", "+refs/heads/*:refs/remotes/my.fork/*")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Errorf("Push = %v", err)
	}
}

// A hook that is a link to a FIFO, and a FIFO under core.hooksPath, are refused at once.
func TestAttackHookFIFOVariants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []string{"symlink", "hooksPath"} {
		t.Run(tc, func(t *testing.T) {
			work, _ := repos(t)
			r, err := Open(ctx, osEnv, work)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(r.CommonDir().String(), "hooks")
			fifo := filepath.Join(t.TempDir(), "f")
			if tc == "hooksPath" {
				dir = t.TempDir()
				gitIn(t, work, "config", "core.hooksPath", dir)
				fifo = filepath.Join(dir, "reference-transaction")
			}
			os.MkdirAll(dir, 0o755)
			if err := syscall.Mkfifo(fifo, 0o755); err != nil {
				t.Skip(err)
			}
			if tc == "symlink" {
				if err := os.Symlink(fifo, filepath.Join(dir, "pre-push")); err != nil {
					t.Fatal(err)
				}
			}
			done := make(chan error, 1)
			go func() { _, err := r.PushRuns(ctx, "origin"); done <- err }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("a FIFO hook was taken")
				}
			case <-time.After(10 * time.Second):
				if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
					f.Close()
				}
				<-done
				t.Fatal("PushRuns waited on a FIFO")
			}
		})
	}
}

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}
