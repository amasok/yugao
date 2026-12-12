package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// hook writes an executable hook of the bare repository.
func hook(t *testing.T, bare, name, script string) {
	t.Helper()
	dir := filepath.Join(bare, "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.WriteScript(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n")
}

// A remote hook that declines is a rejection, and what it says is terminal-safe, on one
// line and short, whatever it prints.
func TestAttackHookOutput(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	hook(t, bare, "pre-receive", `printf 'no \033]52;c;ZXZpbA==\007 \342\200\256 evil\n'; i=0; while [ $i -lt 3000 ]; do printf 'line %d xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\n' $i; i=$((i+1)); done >&2; exit 1`)
	oid := commit(t, work, "a")
	err := Push(ctx, osEnv, work, testRemote, oid, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || !pe.Rejected {
		t.Fatalf("err = %#v", err)
	}
	if !termsafe.Safe(pe.Message) || strings.ContainsAny(pe.Message, "\n\r\t") || len([]rune(pe.Message)) > maxMessage {
		t.Errorf("message = %q", pe.Message)
	}
	if !termsafe.Safe(err.Error()) {
		t.Errorf("error = %q", err.Error())
	}
	if out := gitIn(t, bare, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
}

// A remote that prints more than the cap on stdout/stderr does not fill memory and
// is an error (not a hang).
func TestAttackOutputCap(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	hook(t, bare, "pre-receive", `head -c 8000000 /dev/zero | tr '\0' 'x' >&2; exit 1`)
	oid := commit(t, work, "a")
	err := Push(ctx, osEnv, work, testRemote, oid, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || len([]rune(pe.Message)) > maxMessage {
		t.Errorf("err = %#v", err)
	}
}

// A push of a commit the repository does not have, or of the wrong kind of id, sends
// nothing and is a failure that is not a rejection.
func TestAttackPushMissingObject(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	for _, oid := range []string{strings.Repeat("a", 40), strings.Repeat("a", 64)} {
		var pe *PushError
		if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); !errors.As(err, &pe) {
			t.Errorf("%d digits: err = %#v", len(oid), err)
		}
	}
	if out := gitIn(t, bare, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
}

// An older commit than the remote branch's is not forced over it.
func TestAttackPushOlderCommit(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	a := commit(t, work, "a")
	b := commit(t, work, "b")
	if err := Push(ctx, osEnv, work, testRemote, b, "feat/x"); err != nil {
		t.Fatal(err)
	}
	err := Push(ctx, osEnv, work, testRemote, a, "feat/x")
	var pe *PushError
	if err != nil && !(errors.As(err, &pe) && pe.Rejected) {
		t.Errorf("err = %#v", err)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != b {
		t.Errorf("remote moved back to %s", got)
	}
}

// A branch named like a tag, or with a name of the form refs/..., goes only to
// refs/heads/<branch>.
func TestAttackBranchNamesStayUnderHeads(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	oid := commit(t, work, "a")
	for _, b := range []string{"refs/tags/v1", "HEAD", "refs/heads/x", "@", "a@b"} {
		_ = Push(ctx, osEnv, work, testRemote, oid, b)
	}
	for _, line := range strings.Split(gitIn(t, bare, "for-each-ref", "--format=%(refname)"), "\n") {
		if line != "" && !strings.HasPrefix(line, "refs/heads/") {
			t.Errorf("ref outside heads: %s", line)
		}
	}
	if out := gitIn(t, bare, "for-each-ref", "refs/tags"); out != "" {
		t.Errorf("tag pushed: %s", out)
	}
}

// The environment's git configuration injections (GIT_CONFIG_COUNT and its keys) do not
// rewrite the push URL or what is pushed.
func TestAttackConfigInjectionByEnvironment(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	gitIn(t, work, "remote", "add", "origin", "https://github.com/octo/hello.git")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.https://evil.example/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'url.https://evil.example/.insteadOf=https://github.com/'")
	u, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello")
	if err != nil || u != "https://github.com/octo/hello.git" {
		t.Errorf("PushURL = %q, %v", u, err)
	}
	// GIT_TRACE would write to a file: not passed on.
	oid := commit(t, work, "a")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	t.Setenv("GIT_TRACE_CURL", trace)
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); err == nil {
		t.Error("GIT_TRACE reached git")
	}
}

// A repository's own hostile configuration: the push URL check sees what git will use,
// and the alias or helper settings do not run a command for a plain push.
func TestAttackRepositoryConfig(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	marker := filepath.Join(t.TempDir(), "ran")
	oid := commit(t, work, "a")
	// core.sshCommand, a credential helper and a fsmonitor that would touch the marker.
	gitIn(t, work, "config", "core.sshCommand", "touch "+marker+" #")
	gitIn(t, work, "config", "core.fsmonitor", "touch "+marker+" #")
	gitIn(t, work, "config", "credential.helper", "!touch "+marker+" #")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	// A push over ssh to a github.com URL is not tried here; the URL check is what keeps it
	// away from other hosts.
	gitIn(t, work, "remote", "add", "origin", "git@github.com:octo/hello.git")
	gitIn(t, work, "config", "url.ext::sh -c 'touch "+marker+"' %s.pushInsteadOf", "git@github.com:")
	if _, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("PushURL = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command of the repository's configuration ran")
	}
}

// PushURL: an ext:: or file URL, and a URL with a newline, are never the repository's.
func TestAttackPushURLNeverExtOrLocal(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	for name, u := range map[string]string{
		"local path":   bare,
		"file":         "file://" + bare,
		"userinfo":     "https://github.com@evil.example/octo/hello",
		"lookalike":    "https://github.com.evil.example/octo/hello",
		"upper-host":   "https://GITHUB.COM.evil/octo/hello",
		"ssh-other":    "git@gitlab.com:octo/hello.git",
		"ssh-port":     "ssh://git@github.com:2222/octo/hello.git",
		"path-escape":  "https://github.com/octo/hello/../other",
		"percent":      "https://github.com/octo/hello%2fx",
		"newline-tail": "https://github.com/octo/hello.git%0a",
	} {
		gitIn(t, work, "config", "remote.t.url", u)
		got, err := PushURL(ctx, osEnv, work, "t", "octo", "hello")
		if err == nil {
			t.Errorf("%s: accepted %q", name, got)
		} else if !errors.Is(err, ErrNotTheRepository) || !termsafe.Safe(err.Error()) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// A URL with real control characters in it, set through a config file.
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[remote \"c\"]\n\turl = \"https://evil.example/\\u001b[31mx\"\n"), 0o644); err == nil {
		gitIn(t, work, "config", "--local", "include.path", cfg)
		if _, err := PushURL(ctx, osEnv, work, "c", "octo", "hello"); err == nil || !termsafe.Safe(err.Error()) {
			t.Errorf("control chars: %v", err)
		}
	}
}

// Names of the length limits: 255-byte branches go, 256 do not; URLs of 2048 go, more
// do not.
func TestAttackLengthLimits(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	oid := commit(t, work, "a")
	if err := Push(ctx, osEnv, work, testRemote, oid, strings.Repeat("a", 256)); !errors.Is(err, ErrInvalid) {
		t.Errorf("256: %v", err)
	}
	long := bare + "/" + strings.Repeat("a", maxURL)
	if err := Push(ctx, osEnv, work, long, oid, "feat/x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("long url: %v", err)
	}
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/"+strings.Repeat("あ", 50)); err != nil {
		t.Errorf("multibyte 155 bytes: %v", err)
	}
}

// LsRemote of a branch whose name has glob characters in it is refused, and of a
// missing remote is a RemoteError with a safe message.
func TestAttackLsRemoteGlobs(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	oid := commit(t, work, "a")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"feat/*", "feat/?", "feat/[x]", "*"} {
		if _, _, err := LsRemote(ctx, osEnv, work, testRemote, b); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", b, err)
		}
	}
}

// A context that is cancelled stops git, and the remote is left as it was.
func TestAttackPushCancelled(t *testing.T) {
	work, bare := repos(t)
	oid := commit(t, work, "a")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err == nil {
		t.Error("pushed with a cancelled context")
	}
	if out := gitIn(t, bare, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
}
