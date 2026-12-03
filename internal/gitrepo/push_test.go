package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// isolate keeps git away from the user's settings.
func isolate(t *testing.T) {
	t.Helper()
	needGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// run runs git in dir for a test's setup and returns its output.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit makes a commit on the current branch and returns its id.
func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	run(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return run(t, dir, "rev-parse", "HEAD")
}

// repos makes a repository with one commit on main and branch feat/x, and an empty bare
// repository to push to.
func repos(t *testing.T) (work, bare string) {
	t.Helper()
	isolate(t)
	root := t.TempDir()
	work, bare = filepath.Join(root, "work"), filepath.Join(root, "remote.git")
	run(t, root, "init", "-q", work)
	run(t, root, "init", "-q", "--bare", bare)
	commit(t, work, "first")
	run(t, work, "checkout", "-q", "-b", "feat/x")
	return work, bare
}

func TestPushAndLsRemote(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	if _, found, err := LsRemote(ctx, work, bare, "feat/x"); err != nil || found {
		t.Fatalf("before the push: found %v, %v", found, err)
	}
	a := commit(t, work, "a")
	if err := Push(ctx, work, bare, a, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, bare, "rev-parse", "refs/heads/feat/x"); got != a {
		t.Errorf("remote feat/x = %s, want %s", got, a)
	}
	if oid, found, err := LsRemote(ctx, work, bare, "feat/x"); err != nil || !found || oid != a {
		t.Errorf("LsRemote = %s %v %v", oid, found, err)
	}
	// Again at the same commit: nothing to do, no error.
	if err := Push(ctx, work, bare, a, "feat/x"); err != nil {
		t.Errorf("again: %v", err)
	}
	// A commit pushed that is not the branch's head: the oid is what is sent.
	b := commit(t, work, "b")
	commit(t, work, "c")
	if err := Push(ctx, work, bare, b, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, bare, "rev-parse", "refs/heads/feat/x"); got != b {
		t.Errorf("remote feat/x = %s, want %s", got, b)
	}
	// No tags go with it.
	run(t, work, "tag", "v1")
	if out := run(t, bare, "tag"); out != "" {
		t.Errorf("tags pushed: %q", out)
	}
}

// A remote branch with a commit the local one has not refuses the push (never forced),
// and stays as it was.
func TestPushNotFastForward(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	base := run(t, work, "rev-parse", "HEAD")
	theirs := commit(t, work, "theirs")
	if err := Push(ctx, work, bare, theirs, "feat/x"); err != nil {
		t.Fatal(err)
	}
	run(t, work, "reset", "-q", "--hard", base)
	mine := commit(t, work, "mine")
	err := Push(ctx, work, bare, mine, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || !pe.Rejected || !strings.Contains(pe.Message, "rejected") || !termsafe.Safe(pe.Message) || len([]rune(pe.Message)) > maxMessage {
		t.Errorf("err = %#v", err)
	}
	if got := run(t, bare, "rev-parse", "refs/heads/feat/x"); got != theirs {
		t.Errorf("remote feat/x = %s, want %s", got, theirs)
	}
}

// A remote that cannot be reached is a failure that is not a rejection.
func TestPushUnreachable(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	oid := run(t, work, "rev-parse", "HEAD")
	missing := filepath.Join(t.TempDir(), "nowhere.git")
	err := Push(ctx, work, missing, oid, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || pe.Rejected || pe.Message == "" {
		t.Errorf("err = %#v", err)
	}
	_, _, err = LsRemote(ctx, work, missing, "feat/x")
	var re *RemoteError
	if !errors.As(err, &re) || !termsafe.Safe(re.Message) {
		t.Errorf("LsRemote err = %#v", err)
	}
}

// ls-remote matches the end of a ref's name: only the branch itself is taken.
func TestLsRemoteExactBranch(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	oid := run(t, work, "rev-parse", "HEAD")
	if err := Push(ctx, work, bare, oid, "other/refs/heads/x"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := LsRemote(ctx, work, bare, "x"); err != nil || found {
		t.Errorf("found %v, %v", found, err)
	}
}

// Arguments that git could read as options, or that are not of their form, are refused
// before git runs.
func TestPushRefusesBadArguments(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	oid := run(t, work, "rev-parse", "HEAD")
	marker := filepath.Join(t.TempDir(), "ran")
	for name, args := range map[string][3]string{
		"url like an option":    {"--upload-pack=touch " + marker, oid, "feat/x"},
		"ext transport":         {"ext::sh -c touch% " + marker, oid, "feat/x"},
		"url with a space":      {bare + " x", oid, "feat/x"},
		"url with ESC":          {bare + "\x1b", oid, "feat/x"},
		"oid like an option":    {bare, "--force", "feat/x"},
		"oid not a full id":     {bare, oid[:12], "feat/x"},
		"oid a ref":             {bare, "HEAD", "feat/x"},
		"oid in capitals":       {bare, strings.ToUpper(oid), "feat/x"},
		"branch like an option": {bare, oid, "-f"},
		"branch with :":         {bare, oid, "a:b"},
		"branch with ..":        {bare, oid, "a..b"},
		"branch with bidi":      {bare, oid, "feat/‮x"},
	} {
		err := Push(ctx, work, args[0], args[1], args[2])
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
		if args[0] != bare || args[2] != "feat/x" {
			if _, _, err := LsRemote(ctx, work, args[0], args[2]); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s: LsRemote err = %v", name, err)
			}
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command ran")
	}
	if out := run(t, bare, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
}

// The variables that point git at another repository do not reach it: the push is of the
// folder given.
func TestPushIgnoresGitEnvironment(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	other, _ := repos(t)
	oid := commit(t, work, "only here")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "ext:file")
	if err := Push(ctx, work, bare, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if oid2, found, err := LsRemote(ctx, work, bare, "feat/x"); err != nil || !found || oid2 != oid {
		t.Errorf("LsRemote = %s %v %v", oid2, found, err)
	}
	env := strings.Join(netEnv(), "\n")
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh:file", "LC_ALL=C"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %s", want)
		}
	}
	for _, bad := range []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_TERMINAL_PROMPT=1", "GIT_ALLOW_PROTOCOL=ext"} {
		if strings.Contains(env, bad) {
			t.Errorf("env has %s", bad)
		}
	}
}

func TestPushURL(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	run(t, work, "remote", "add", "origin", "https://github.com/Octo/Hello.git")
	u, err := PushURL(ctx, work, "origin", "octo", "hello")
	if err != nil || u != "https://github.com/Octo/Hello.git" {
		t.Errorf("PushURL = %q, %v", u, err)
	}
	// Another repository.
	if _, err := PushURL(ctx, work, "origin", "octo", "other"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("other repository: %v", err)
	}
	// A pushurl elsewhere: the push URL is what counts, not the fetch URL.
	run(t, work, "remote", "set-url", "--push", "origin", "git@github.com:fork/hello.git")
	if _, err := PushURL(ctx, work, "origin", "octo", "hello"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("pushurl to a fork: %v", err)
	}
	run(t, work, "remote", "set-url", "--push", "origin", "git@github.com:octo/hello.git")
	if u, err := PushURL(ctx, work, "origin", "octo", "hello"); err != nil || u != "git@github.com:octo/hello.git" {
		t.Errorf("ssh pushurl = %q, %v", u, err)
	}
	// insteadOf rewriting it to another host.
	run(t, work, "config", "url.https://evil.example/.insteadOf", "git@github.com:")
	_, err = PushURL(ctx, work, "origin", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || !strings.Contains(err.Error(), "evil.example") {
		t.Errorf("insteadOf: %v", err)
	}
	run(t, work, "config", "--unset", "url.https://evil.example/.insteadOf")
	// pushInsteadOf rewriting the fetch URL when there is no pushurl.
	run(t, work, "config", "--unset", "remote.origin.pushurl")
	run(t, work, "config", "url.https://evil.example/.pushInsteadOf", "https://github.com/")
	_, err = PushURL(ctx, work, "origin", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || !strings.Contains(err.Error(), "evil.example") {
		t.Errorf("pushInsteadOf: %v", err)
	}
	// A password in the URL is not put in the error.
	run(t, work, "remote", "add", "secret", "https://user:ghp_SECRET@github.com/octo/hello.git")
	_, err = PushURL(ctx, work, "secret", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || strings.Contains(err.Error(), "ghp_SECRET") {
		t.Errorf("password: %v", err)
	}
	// No such remote, and a name read as an option.
	var re *RemoteError
	if _, err := PushURL(ctx, work, "nope", "octo", "hello"); !errors.As(err, &re) {
		t.Errorf("no remote: %v", err)
	}
	if _, err := PushURL(ctx, work, "--all", "octo", "hello"); !errors.Is(err, ErrInvalid) {
		t.Errorf("--all: %v", err)
	}
}

func TestGitHubRepoOf(t *testing.T) {
	for u, want := range map[string]string{
		"https://github.com/octo/hello":          "octo/hello",
		"https://github.com/octo/hello.git":      "octo/hello",
		"https://github.com/octo/hello/":         "octo/hello",
		"https://GitHub.com/Octo/hello.js.git":   "Octo/hello.js",
		"git@github.com:octo/hello.git":          "octo/hello",
		"ssh://git@github.com/octo/hello.git":    "octo/hello",
		"ssh://git@github.com:22/octo/hello.git": "octo/hello",
	} {
		o, n, ok := GitHubRepoOf(u)
		if !ok || o+"/"+n != want {
			t.Errorf("GitHubRepoOf(%q) = %q %q %v, want %s", u, o, n, ok, want)
		}
	}
	for _, u := range []string{
		"", "https://github.com/", "https://github.com/octo", "https://github.com/octo/hello/extra",
		"http://github.com/octo/hello", "https://github.com.evil/octo/hello", "https://evil.example/github.com/octo/hello",
		"https://user:pw@github.com/octo/hello", "https://github.com:443/octo/hello", "https://github.com/octo/hello?x=1",
		"https://github.com/-octo/hello", "https://github.com/octo/..", "https://github.com/octo/hel lo",
		"git@github.com.evil:octo/hello", "evil@github.com:octo/hello", "ssh://git@github.com:2222/octo/hello",
		"git@github.com:/octo/hello", "/srv/octo/hello.git", "file:///github.com/octo/hello",
	} {
		if o, n, ok := GitHubRepoOf(u); ok {
			t.Errorf("GitHubRepoOf(%q) = %s/%s", u, o, n)
		}
	}
}

// SetUpstream makes the branch track the remote's, at the commit pushed.
func TestSetUpstream(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	run(t, work, "remote", "add", "origin", bare)
	oid := commit(t, work, "a")
	if err := Push(ctx, work, bare, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if err := SetUpstream(ctx, work, "origin", "feat/x", oid); err != nil {
		t.Fatal(err)
	}
	if got := run(t, work, "rev-parse", "--abbrev-ref", "feat/x@{upstream}"); got != "origin/feat/x" {
		t.Errorf("upstream = %q", got)
	}
	if got := run(t, work, "rev-parse", "refs/remotes/origin/feat/x"); got != oid {
		t.Errorf("tracking ref = %s", got)
	}
	for _, args := range [][3]string{{"-x", "feat/x", oid}, {"origin", "-x", oid}, {"origin", "feat/x", "HEAD"}} {
		if err := SetUpstream(ctx, work, args[0], args[1], args[2]); !errors.Is(err, ErrInvalid) {
			t.Errorf("SetUpstream%v = %v", args, err)
		}
	}
}

func TestClipAndOneLine(t *testing.T) {
	if got := oneLine("error: x\x1b[31m\nhint: do y\n\n  more  "); got != "error: x[31m more" {
		t.Errorf("oneLine = %q", got)
	}
	if got := clip(strings.Repeat("あ", 300)); len([]rune(got)) != maxMessage || !strings.HasSuffix(got, "…") {
		t.Errorf("clip = %q", got)
	}
	if got := withoutUserinfo("https://u:p@github.com/o/n"); got != "https://github.com/o/n" {
		t.Errorf("withoutUserinfo = %q", got)
	}
}
