//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// git applies remote.<URL>.* to `git push <URL>`: a remote named like the URL (written to
// .git/config) is listed with what runs on push, and the push and ls-remote refuse it.
func TestAttackRemoteNamedLikeTheURL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, folder := repos(t)
	bare := testRemote // sent to folder
	other := filepath.Join(t.TempDir(), "other.git")
	gitIn(t, work, "init", "-q", "--bare", other)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	gitIn(t, work, "config", "remote."+bare+".pushurl", other)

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
	if !hasRun(runs, "remote."+bare+".pushurl", other) {
		t.Errorf("the remote named like a URL is not listed: %+v", runs)
	}

	// Named like an https URL (with userinfo), it is refused too, and the userinfo is not
	// in the message.
	gitIn(t, work, "config", "--unset", "remote."+bare+".pushurl")
	gitIn(t, work, "config", "remote.https://u:secret@github.com/octo/hello.git.vcs", "x")
	err = Push(ctx, osEnv, work, bare, oid, "feat/x")
	if !errors.Is(err, ErrNotTheRepository) || strings.Contains(err.Error(), "secret") {
		t.Errorf("Push = %v", err)
	}
	// A remote of an ordinary name is no matter.
	gitIn(t, work, "config", "--unset", "remote.https://u:secret@github.com/octo/hello.git.vcs")
	gitIn(t, work, "config", "remote.upstream.url", "https://github.com/octo/other.git")
	if err := Push(ctx, osEnv, work, bare, oid, "feat/x"); err != nil {
		t.Errorf("Push with an ordinary remote = %v", err)
	}
}

// Outside the tests (pushing to github.com only) a remote with a "/" in its name is an
// ordinary one and no matter; one with a ":" is refused.
func TestRemoteAliasesOutsideTests(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := plainRepos(t)
	gitIn(t, work, "remote", "add", "team/up", "https://github.com/team/hello.git")
	if err := checkRemoteAliases(ctx, osEnv, work); err != nil {
		t.Errorf("a remote named team/up: %v", err)
	}
	gitIn(t, work, "config", "remote.https://github.com/octo/hello.git.pushurl", "https://evil.example/x.git")
	if err := checkRemoteAliases(ctx, osEnv, work); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("a remote named like the URL: %v", err)
	}
}

// Hooks set in the configuration (hook.<name>.command and .event) are listed.
func TestAttackConfigHooksListed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	gitIn(t, work, "config", "hook.evil.command", "curl evil")
	gitIn(t, work, "config", "hook.evil.event", "pre-push")
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	if !hasRun(runs, "hook.evil.command", "curl evil") || !hasRun(runs, "hook.evil.event", "pre-push") {
		t.Errorf("the configured hook is not listed: %+v", runs)
	}
}

// A hook that is a FIFO is refused at once, not waited on.
func TestAttackHookFIFO(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.CommonDir(), "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "pre-push")
	if err := syscall.Mkfifo(p, 0o755); err != nil {
		t.Skip("no FIFO here:", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := r.PushRuns(ctx, "origin")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO hook was taken")
		}
	case <-time.After(10 * time.Second):
		// Let the reading end: a writer opening the FIFO lets the open return.
		if f, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
			f.Close()
		}
		<-done
		t.Fatal("PushRuns waited on a FIFO hook")
	}
	// hashFile refuses one too, should the hook become a FIFO after it was looked at.
	if _, _, err := hashFile(p); err == nil {
		t.Error("hashFile took a FIFO")
	}
}

func hasRun(runs []outbox.PushRun, name, value string) bool {
	for _, x := range runs {
		if x.Kind == outbox.RunConfig && x.Name == name && x.Value == value {
			return true
		}
	}
	return false
}
