package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// isolate keeps git away from the user's settings: gitfixture.ProcessEnv (gitrepo_test.go's
// init) set GIT_CONFIG_GLOBAL to os.DevNull and GIT_CONFIG_NOSYSTEM=1 for the whole test
// binary, and a test that changes them is serial and has them back after. It changes
// nothing, so the test may be parallel (#149).
func isolate(t *testing.T) {
	t.Helper()
	gitfixture.Env(t)
}

// gitIn runs git in dir for a test's setup and returns its output.
func gitIn(t *testing.T, dir string, args ...string) string {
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
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return gitIn(t, dir, "rev-parse", "HEAD")
}

// testRemote is the github.com URL the tests push to: repos sends it to their bare
// repository (RedirectRepoForTests).
const testRemote = "https://github.com/octo/hello.git"

// repos makes a repository with one commit on main and branch feat/x, and an empty bare
// repository to push to: testRemote from work goes to bare until the test ends.
func repos(t *testing.T) (work, bare string) {
	t.Helper()
	work, bare = plainRepos(t)
	RedirectRepoForTests(t, work, testRemote, bare)
	return work, bare
}

// plainRepos is repos without the redirect: as outside the tests, only github.com is
// pushed to.
func plainRepos(t *testing.T) (work, bare string) {
	t.Helper()
	isolate(t)
	root := t.TempDir()
	work, bare = filepath.Join(root, "work"), filepath.Join(root, "remote.git")
	gitIn(t, root, "init", "-q", work)
	gitIn(t, root, "init", "-q", "--bare", bare)
	commit(t, work, "first")
	gitIn(t, work, "checkout", "-q", "-b", "feat/x")
	return work, bare
}

func TestPushAndLsRemote(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	if _, found, err := LsRemote(ctx, osEnv, work, testRemote, "feat/x"); err != nil || found {
		t.Fatalf("before the push: found %v, %v", found, err)
	}
	a := commit(t, work, "a")
	if err := Push(ctx, osEnv, work, testRemote, a, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != a {
		t.Errorf("remote feat/x = %s, want %s", got, a)
	}
	if oid, found, err := LsRemote(ctx, osEnv, work, testRemote, "feat/x"); err != nil || !found || oid != a {
		t.Errorf("LsRemote = %s %v %v", oid, found, err)
	}
	// Again at the same commit: nothing to do, no error.
	if err := Push(ctx, osEnv, work, testRemote, a, "feat/x"); err != nil {
		t.Errorf("again: %v", err)
	}
	// A commit pushed that is not the branch's head: the oid is what is sent.
	b := commit(t, work, "b")
	commit(t, work, "c")
	if err := Push(ctx, osEnv, work, testRemote, b, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != b {
		t.Errorf("remote feat/x = %s, want %s", got, b)
	}
	// No tags go with it.
	gitIn(t, work, "tag", "v1")
	if out := gitIn(t, bare, "tag"); out != "" {
		t.Errorf("tags pushed: %q", out)
	}
}

// A remote branch with a commit the local one has not refuses the push (never forced),
// and stays as it was.
func TestPushNotFastForward(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	theirs := commit(t, work, "theirs")
	if err := Push(ctx, osEnv, work, testRemote, theirs, "feat/x"); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "reset", "-q", "--hard", base)
	mine := commit(t, work, "mine")
	err := Push(ctx, osEnv, work, testRemote, mine, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || !pe.Rejected || !strings.Contains(pe.Message, "rejected") || !termsafe.Safe(pe.Message) || len([]rune(pe.Message)) > maxMessage {
		t.Errorf("err = %#v", err)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != theirs {
		t.Errorf("remote feat/x = %s, want %s", got, theirs)
	}
}

// A remote that cannot be reached is a failure that is not a rejection.
func TestPushUnreachable(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	RedirectRepoForTests(t, work, testRemote, filepath.Join(t.TempDir(), "nowhere.git"))
	err := Push(ctx, osEnv, work, testRemote, oid, "feat/x")
	var pe *PushError
	if !errors.As(err, &pe) || pe.Rejected || pe.Message == "" {
		t.Errorf("err = %#v", err)
	}
	_, _, err = LsRemote(ctx, osEnv, work, testRemote, "feat/x")
	var re *RemoteError
	if !errors.As(err, &re) || !termsafe.Safe(re.Message) {
		t.Errorf("LsRemote err = %#v", err)
	}
}

// What a log keeps of git failing has nothing git wrote.
func TestLogCause(t *testing.T) {
	for want, err := range map[string]interface{ LogCause() string }{
		"git fetch: exit 128":                  &Error{Args: "fetch secret", name: "fetch", Msg: "secret", Exit: 128},
		"git: exit 1 (in a partial clone)":     &Error{Args: "secret", Msg: "secret", Exit: 1, NotFetched: true},
		"git status: did not run to its end":   &Error{Args: "status", name: "status", Msg: "secret", Exit: -1},
		"git: the remote was not reached":      &RemoteError{Message: "secret", NotReached: true, exit: 128},
		"git: exit 128":                        &RemoteError{Message: "secret", exit: 128},
		"git: failed":                          &RemoteError{Message: "secret"},
		"git push: rejected":                   &PushError{Message: "secret", Rejected: true},
		"git push: the remote was not reached": &PushError{Message: "secret", NotReached: true},
		"git push: failed":                     &PushError{Message: "secret"},
		"git: exit 3":                          &gitErr{exit: 3, msg: "secret", short: "secret"},
	} {
		if got := err.LogCause(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// Nor has it a line of a diff that does not read, or the arguments of a git that took too
// long; the error's own words, which a screen shows, have them.
func TestLogCauseOfWhatGitWasGivenAndWrote(t *testing.T) {
	t.Parallel()
	head := "diff --git a/x b/x\n"
	errs := map[string]error{}
	for name, diff := range map[string]string{
		"no file":        "secret\n",
		"a header line":  head + "secret\n",
		"a hunk header":  head + "--- a/x\n+++ b/x\n@@ secret\n",
		"a hunk's line":  head + "--- a/x\n+++ b/x\n@@ -1 +1 @@\nsecret\n",
		"a path":         head + "--- secret\n",
		"a quote":        head + "rename from \"secret\n",
		"a quote's oct":  head + "rename to \"secret\\9\"\n",
		"a quoted +++":   head + "+++ \"b/secret\\1\"\n",
		"a deleted file": head + "+++ secret\n",
	} {
		_, errs[name] = ParseDiff([]byte(diff))
	}
	past, cancel := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancel()
	_, errs["time"] = git(past, osEnv, t.TempDir(), "--git-dir=secret", "log", "secret")
	for name, err := range errs {
		want := "git diff: its output does not read"
		if name == "time" {
			want = "git log: timed out"
		}
		var c interface{ LogCause() string }
		if !errors.As(err, &c) || c.LogCause() != want {
			t.Errorf("%s: %#v, want the cause %q", name, err, want)
		}
		if !strings.Contains(i18n.Message(i18n.En, err), "secret") || !strings.Contains(i18n.Message(i18n.Ja, err), "secret") {
			t.Errorf("%s: shown %v", name, err)
		}
	}
}

// ls-remote matches the end of a ref's name: only the branch itself is taken.
func TestLsRemoteExactBranch(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	if err := Push(ctx, osEnv, work, testRemote, oid, "other/refs/heads/x"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := LsRemote(ctx, osEnv, work, testRemote, "x"); err != nil || found {
		t.Errorf("found %v, %v", found, err)
	}
}

// Arguments that git could read as options, or that are not of their form, are refused
// before git runs.
func TestPushRefusesBadArguments(t *testing.T) {
	ctx := context.Background()
	work, folder := repos(t)
	bare := testRemote // sent to folder
	oid := gitIn(t, work, "rev-parse", "HEAD")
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
		err := Push(ctx, osEnv, work, args[0], args[1], args[2])
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
		if args[0] != bare || args[2] != "feat/x" {
			if _, _, err := LsRemote(ctx, osEnv, work, args[0], args[2]); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s: LsRemote err = %v", name, err)
			}
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command ran")
	}
	if out := gitIn(t, folder, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
}

// The variables that point git at another repository do not reach it: the push is of the
// folder given.
func TestPushIgnoresGitEnvironment(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	other, _ := repos(t)
	oid := commit(t, work, "only here")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "ext:file")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if oid2, found, err := LsRemote(ctx, osEnv, work, testRemote, "feat/x"); err != nil || !found || oid2 != oid {
		t.Errorf("LsRemote = %s %v %v", oid2, found, err)
	}
	env := strings.Join(Environ(osEnv, Net, testExtra(work)...), "\n")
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
	gitIn(t, work, "remote", "add", "origin", "https://github.com/Octo/Hello.git")
	u, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello")
	if err != nil || u != "https://github.com/Octo/Hello.git" {
		t.Errorf("PushURL = %q, %v", u, err)
	}
	// Another repository.
	if _, err := PushURL(ctx, osEnv, work, "origin", "octo", "other"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("other repository: %v", err)
	}
	// A pushurl elsewhere: the push URL is what counts, not the fetch URL.
	gitIn(t, work, "remote", "set-url", "--push", "origin", "git@github.com:fork/hello.git")
	if _, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("pushurl to a fork: %v", err)
	}
	gitIn(t, work, "remote", "set-url", "--push", "origin", "git@github.com:octo/hello.git")
	if u, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello"); err != nil || u != "git@github.com:octo/hello.git" {
		t.Errorf("ssh pushurl = %q, %v", u, err)
	}
	// insteadOf rewriting it to another host.
	gitIn(t, work, "config", "url.https://evil.example/.insteadOf", "git@github.com:")
	_, err = PushURL(ctx, osEnv, work, "origin", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || !strings.Contains(err.Error(), "evil.example") {
		t.Errorf("insteadOf: %v", err)
	}
	gitIn(t, work, "config", "--unset", "url.https://evil.example/.insteadOf")
	// pushInsteadOf rewriting the fetch URL when there is no pushurl.
	gitIn(t, work, "config", "--unset", "remote.origin.pushurl")
	gitIn(t, work, "config", "url.https://evil.example/.pushInsteadOf", "https://github.com/")
	_, err = PushURL(ctx, osEnv, work, "origin", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || !strings.Contains(err.Error(), "evil.example") {
		t.Errorf("pushInsteadOf: %v", err)
	}
	// A password in the URL is not put in the error.
	gitIn(t, work, "remote", "add", "secret", "https://user:ghp_SECRET@github.com/octo/hello.git")
	_, err = PushURL(ctx, osEnv, work, "secret", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) || strings.Contains(err.Error(), "ghp_SECRET") {
		t.Errorf("password: %v", err)
	}
	// No such remote, and a name read as an option.
	var re *RemoteError
	if _, err := PushURL(ctx, osEnv, work, "nope", "octo", "hello"); !errors.As(err, &re) {
		t.Errorf("no remote: %v", err)
	}
	if _, err := PushURL(ctx, osEnv, work, "--all", "octo", "hello"); !errors.Is(err, ErrInvalid) {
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
	gitIn(t, work, "remote", "add", "origin", bare)
	oid := commit(t, work, "a")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if err := SetUpstream(ctx, osEnv, work, "origin", "feat/x", oid); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, work, "rev-parse", "--abbrev-ref", "feat/x@{upstream}"); got != "origin/feat/x" {
		t.Errorf("upstream = %q", got)
	}
	if got := gitIn(t, work, "rev-parse", "refs/remotes/origin/feat/x"); got != oid {
		t.Errorf("tracking ref = %s", got)
	}
	for _, args := range [][3]string{{"-x", "feat/x", oid}, {"origin", "-x", oid}, {"origin", "feat/x", "HEAD"}} {
		if err := SetUpstream(ctx, osEnv, work, args[0], args[1], args[2]); !errors.Is(err, ErrInvalid) {
			t.Errorf("SetUpstream%v = %v", args, err)
		}
	}
}

func TestClipAndOneLine(t *testing.T) {
	if got := oneLine("error: x\x1b[31m\nhint: do y\n\n  more  "); got != "error: x[31m more" {
		t.Errorf("oneLine = %q", got)
	}
	if got := clipMsg(strings.Repeat("あ", 300)); len([]rune(got)) != maxMessage || !strings.HasSuffix(got, "…") {
		t.Errorf("clipMsg = %q", got)
	}
	if got := clipMsg(" a\n\tb\x1b[31m  c "); got != "a b[31m c" {
		t.Errorf("clipMsg = %q", got)
	}
	for in, want := range map[string]string{
		"https://u:p@github.com/o/n":                 "https://github.com/o/n",
		"https://github.com/o/n?access_token=SECRET": "https://github.com/o/n",
		"https://u:p@evil.example#frag":              "https://evil.example",
		"git@github.com:o/n":                         "git@github.com:o/n",
	} {
		if got := redactURL(in); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// git applies the rewriting rules again to a URL it is given: a URL a rule would rewrite
// is refused before git talks to anyone, however the rules are stacked.
func TestRewrittenURLRefused(t *testing.T) {
	ctx := context.Background()
	work, bare := repos(t)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	gitIn(t, work, "remote", "add", "origin", "https://example.invalid/x.git")
	gitIn(t, work, "config", "remote.origin.pushurl", "git@github.com:octo/hello.git")
	gitIn(t, work, "config", "url.https://github.com/octo/hello.git.insteadOf", "git@github.com:octo/hello.git")
	gitIn(t, work, "config", "url."+bare+".pushInsteadOf", "https://github.com/octo/hello.git")
	// get-url applies one rule; the URL it gives would be rewritten again by the second.
	_, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello")
	if !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("PushURL = %v", err)
	}
	for _, u := range []string{"https://github.com/octo/hello.git", "HTTPS://GITHUB.COM/octo/hello.git"} {
		if err := Push(ctx, osEnv, work, u, oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("Push(%s) = %v", u, err)
		}
		if _, _, err := LsRemote(ctx, osEnv, work, u, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("LsRemote(%s) = %v", u, err)
		}
	}
	if out := gitIn(t, bare, "for-each-ref"); out != "" {
		t.Errorf("pushed: %s", out)
	}
	// A rule whose base has spaces and quotes in it is read whole.
	gitIn(t, work, "config", "--unset", "url."+bare+".pushInsteadOf")
	gitIn(t, work, "config", "--unset", "url.https://github.com/octo/hello.git.insteadOf")
	gitIn(t, work, "config", "url.ext::sh -c 'x' %s.pushInsteadOf", "git@github.com:")
	if err := Push(ctx, osEnv, work, "git@github.com:octo/hello.git", oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("rule with spaces: %v", err)
	}
	gitIn(t, work, "config", "--unset", "url.ext::sh -c 'x' %s.pushInsteadOf")
	// A rule with an empty value matches every URL; so does one without a value.
	for _, rule := range []string{"url.https://evil.example/x?.pushInsteadOf", "url.https://evil.example/x?.insteadOf"} {
		gitIn(t, work, "config", rule, "")
		if _, err := PushURL(ctx, osEnv, work, "origin", "octo", "hello"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("%s empty: PushURL = %v", rule, err)
		}
		if err := Push(ctx, osEnv, work, "https://github.com/octo/hello.git", oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("%s empty: Push = %v", rule, err)
		}
		if _, _, err := LsRemote(ctx, osEnv, work, "https://github.com/octo/hello.git", "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("%s empty: LsRemote = %v", rule, err)
		}
		gitIn(t, work, "config", "--unset", rule)
	}
	cfg := filepath.Join(work, ".git", "config")
	f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("[url \"https://evil.example/\"]\n\tpushInsteadOf\n")
	f.Close()
	if err := Push(ctx, osEnv, work, "https://github.com/octo/hello.git", oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
		t.Errorf("rule without a value: Push = %v", err)
	}
}

// Outside the tests, a remote must be the repository's on github.com: a local folder or
// a file URL is refused, and git may not use the file protocol.
func TestLocalRemotesOnlyInTests(t *testing.T) {
	ctx := context.Background()
	work, bare := plainRepos(t)
	oid := gitIn(t, work, "rev-parse", "HEAD")
	for _, u := range []string{bare, "file://" + bare, "https://evil.example/octo/hello.git"} {
		if err := Push(ctx, osEnv, work, u, oid, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("Push(%s) = %v", u, err)
		}
		if _, _, err := LsRemote(ctx, osEnv, work, u, "feat/x"); !errors.Is(err, ErrNotTheRepository) {
			t.Errorf("LsRemote(%s) = %v", u, err)
		}
	}
	// work has no redirect (another repository of this test has one): only https and ssh.
	vars := Environ(osEnv, Net, testExtra(work)...)
	if last := lastValues(vars)["GIT_ALLOW_PROTOCOL"]; last != "https:ssh" {
		t.Errorf("protocols: %s", last)
	}
}

// What git says when the remote cannot be reached is told from a refusal.
func TestUnreachable(t *testing.T) {
	for msg, want := range map[string]bool{
		"fatal: unable to access 'https://github.com/o/n/': Could not resolve host: github.com":    true,
		"ssh: connect to host github.com port 22: Connection refused":                              true,
		"ssh: connect to host github.com port 22: Operation timed out":                             true,
		"fatal: unable to access 'https://github.com/o/n/': Failed to connect to github.com":       true,
		"git@github.com: Permission denied (publickey).":                                           false,
		"remote: Repository not found.":                                                            false,
		"fatal: unable to access 'https://github.com/o/n/': The requested URL returned error: 403": false,
		"fatal: Authentication failed for 'https://github.com/o/n/'":                               false,
	} {
		if got := unreachable(msg); got != want {
			t.Errorf("unreachable(%q) = %v", msg, got)
		}
	}
	// A remote whose host cannot be found (no network needed: .invalid never resolves).
	ctx := context.Background()
	work, _ := repos(t)
	RedirectRepoForTests(t, work, testRemote, "https://github.invalid/o/n.git")
	_, _, err := LsRemote(ctx, osEnv, work, testRemote, "feat/x")
	var re *RemoteError
	if !errors.As(err, &re) || !re.NotReached {
		t.Errorf("LsRemote of a host not found = %#v", err)
	}
}

// A push of a commit that is not in the repository fails before git talks to the remote,
// and is not taken for the remote's refusal.
func TestPushMissingCommit(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	for _, oid := range []string{strings.Repeat("a", 40), strings.Repeat("b", 64)} {
		err := Push(ctx, osEnv, work, testRemote, oid, "feat/x")
		var pe *PushError
		if !errors.As(err, &pe) || pe.Rejected || pe.NotReached || !strings.Contains(pe.Message, "not in the repository") {
			t.Errorf("%d digits: %#v", len(oid), err)
		}
	}
}
