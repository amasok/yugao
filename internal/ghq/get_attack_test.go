//go:build !windows

package ghq

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// Whatever is typed, the arguments are ghq's own words and one URL last; no element but
// the first words begins with "-" other than --no-recursive and --bare.
func TestAttackArgsInjection(t *testing.T) {
	bad := []string{
		"-acme/web", "acme/-web", "--upload-pack=x/web", "acme/--config=x", "acme/web\x00", "acme/web\r\n", "acme/we\tb",
		"acme /web", "acme/web ", " acme/web", "acme/web/", "/acme/web", "acme//web", "a/b/c", "acme/web‮", "acme/wéb",
		"аcme/web", "acme/web;rm", "acme/$(x)", "acme/`x`", "acme/a|b", "acme/a&b", "acme/a*", "acme/a%2f", "acme/..",
		"../web", "./web", "acme/.GIT", "acme/x.Git", "acme\\web", "acme:web", "git@github.com:acme/web", "ssh://x/y",
		"https://github.com/acme/web", "acme/web@{u}", "acme/web~1", "acme/web^", "acme/a b",
	}
	for _, gh := range bad {
		for _, o := range []GetOptions{{}, {SSH: true, Bare: true}} {
			if args, ok := Args(gh, o); ok {
				t.Errorf("Args(%q, %+v) = %q, want refused", gh, o, args)
			}
		}
	}
	// Whatever is accepted gives only: get, --no-recursive, [--bare], one URL that begins
	// with a scheme.
	for _, gh := range []string{"a/b", "A-b/_x", "acme/.hidden", "acme/web.", "acme/a.gitx", "acme/..a", "acme/a..", "a-/b"} {
		args, ok := Args(gh, GetOptions{Bare: true})
		if !ok {
			continue
		}
		if len(args) != 4 || args[0] != "get" || args[1] != "--no-recursive" || args[2] != "--bare" || !strings.HasPrefix(args[3], "https://github.com/") {
			t.Errorf("Args(%q) = %q", gh, args)
		}
	}
}

// The edges of the lengths: an owner of 39 and a name of 100 are fine; one more is not.
func TestAttackURLLengthEdges(t *testing.T) {
	for _, tc := range []struct {
		gh string
		ok bool
	}{
		{strings.Repeat("a", 39) + "/" + strings.Repeat("n", 100), true},
		{strings.Repeat("a", 40) + "/n", false},
		{"a/" + strings.Repeat("n", 101), false},
		{"a/" + strings.Repeat("n", 96) + ".git", false},
		{"a/" + strings.Repeat("n", 95) + ".gi", true},
		{"a/.g", true},
		{"a/.git", false},
		{"a/git", true},
		{"a/-", false},
	} {
		if _, ok := URL(tc.gh, false); ok != tc.ok {
			t.Errorf("URL(%q...) ok = %v, want %v", tc.gh[:min(len(tc.gh), 20)], ok, tc.ok)
		}
	}
}

// A bad name never reaches ghq, even through the unexported path (Get with options).
func TestAttackGetBadNameRunsNothing(t *testing.T) {
	marker := filepath.Join(realDir(t, "m"), "ran")
	e := env.Map(map[string]string{"PATH": fakePath(t, "touch "+marker+"\n")})
	for _, gh := range []string{"acme/-web", "-a/b", "a/b.git", "a/b c", "a/b\n--x", ""} {
		c, done, err := Get(context.Background(), e, gh, GetOptions{SSH: true, Bare: true})
		if err == nil || c != nil || done != nil {
			t.Errorf("Get(%q) = %v, %v, %v", gh, c, done != nil, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("ghq ran")
	}
}

// done may be called twice, removes the folder though the command was never run, and no
// folder of the user's repository is touched.
func TestAttackGetDoneIdempotentAndNeverRun(t *testing.T) {
	e := env.Map(map[string]string{"PATH": fakePath(t, "exit 0\n")})
	c, done, err := Get(context.Background(), e, "acme/web", GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(c.Dir); err != nil || !st.IsDir() {
		t.Fatalf("no folder: %v", err)
	}
	done()
	done()
	if _, err := os.Stat(c.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("folder left: %v", err)
	}
}

// A failing ghq (exit 128) still leaves no folder once done is called, and what ghq wrote
// in its folder goes with it.
func TestAttackGetFolderRemovedAfterFailure(t *testing.T) {
	e := env.Map(map[string]string{"PATH": fakePath(t, "echo junk > leftover; mkdir sub; exit 128\n")})
	c, done, err := Get(context.Background(), e, "acme/web", GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Run(); err == nil {
		t.Fatal("no failure")
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "leftover")); err != nil {
		t.Fatalf("ghq did not run in its folder: %v", err)
	}
	done()
	if _, err := os.Stat(c.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("folder left: %v", err)
	}
}

// Every variable that points git elsewhere or traces it is gone, and yugao adds no token:
// GH_TOKEN / GITHUB_TOKEN are the user's own when set, and absent when not.
func TestAttackGetEnvironment(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	script := "env > " + out + "\n"
	e := env.Map(map[string]string{
		"PATH":                             fakePath(t, script),
		"GIT_DIR":                          "/x/.git",
		"GIT_COMMON_DIR":                   "/x/.git",
		"GIT_WORK_TREE":                    "/x",
		"GIT_INDEX_FILE":                   "/x/index",
		"GIT_OBJECT_DIRECTORY":             "/x/o",
		"GIT_CONFIG":                       "/x/c",
		"GIT_CONFIG_GLOBAL":                "/x/g",
		"GIT_CONFIG_COUNT":                 "1",
		"GIT_CONFIG_KEY_0":                 "core.sshCommand",
		"GIT_CONFIG_VALUE_0":               "evil",
		"GIT_CONFIG_PARAMETERS":            "'a.b'='c'",
		"GIT_EXEC_PATH":                    "/evil",
		"GIT_EXTERNAL_DIFF":                "/evil",
		"GIT_PAGER":                        "/evil",
		"GIT_EDITOR":                       "/evil",
		"GIT_TRACE":                        "/tmp/trace",
		"GIT_TRACE_CURL":                   "/tmp/trace2",
		"GIT_TRACE2_EVENT":                 "/tmp/trace3",
		"GIT_PROTOCOL_FROM_USER":           "1",
		"GIT_NAMESPACE":                    "n",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": "/x",
		"GIT_SHALLOW_FILE":                 "/x/s",
		"GIT_SSH":                          "/users/ssh",
		"GIT_ASKPASS":                      "/users/askpass",
	})
	c, done, err := Get(context.Background(), e, "acme/web", GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(l, "=")
		seen[k] = v
	}
	for _, k := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG",
		"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_PARAMETERS", "GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF",
		"GIT_PAGER", "GIT_EDITOR", "GIT_TRACE", "GIT_TRACE_CURL", "GIT_TRACE2_EVENT", "GIT_PROTOCOL_FROM_USER", "GIT_NAMESPACE",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN"} {
		if v, ok := seen[k]; ok {
			t.Errorf("%s=%q reached ghq", k, v)
		}
	}
	// The user's own ssh and askpass are kept (they are theirs, at their terminal).
	if seen["GIT_SSH"] != "/users/ssh" || seen["GIT_ASKPASS"] != "/users/askpass" {
		t.Errorf("the user's ssh/askpass: %q %q", seen["GIT_SSH"], seen["GIT_ASKPASS"])
	}
	// Git is never told not to prompt: the user is at the terminal.
	if _, ok := seen["GIT_TERMINAL_PROMPT"]; ok {
		t.Errorf("GIT_TERMINAL_PROMPT = %q", seen["GIT_TERMINAL_PROMPT"])
	}
}

// Available runs nothing.
func TestAttackAvailableRunsNothing(t *testing.T) {
	marker := filepath.Join(realDir(t, "m"), "ran")
	e := env.Map(map[string]string{"PATH": fakePath(t, "touch "+marker+"\n")})
	if !Available(e) {
		t.Fatal("ghq not found")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("Available ran ghq")
	}
	if Available(env.Map(map[string]string{"PATH": fakePath(t, "")})) {
		t.Error("found a ghq that is not there")
	}
	if Available(env.Map(map[string]string{})) {
		t.Error("found ghq with no PATH")
	}
}
