package gitrepo

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// listEnv is an Env that hands out its variables as given: a name twice, an entry with
// no "=", an empty value (env.Map cannot hold those).
type listEnv []string

func (l listEnv) Lookup(name string) (string, bool) {
	for i := len(l) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(l[i], "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}
func (l listEnv) Environ() []string { return slices.Clone(l) }

func namesOf(vars []string) map[string]int {
	m := map[string]int{}
	for _, kv := range vars {
		k, _, _ := strings.Cut(kv, "=")
		m[k]++
	}
	return m
}

// A name the Env holds twice (or with no "=", or empty) is taken out every time, for every
// Policy: one left over would be the one git used.
func TestEnvironAttackDuplicatesAndOddEntries(t *testing.T) {
	t.Parallel()
	var in []string
	for _, k := range slices.Concat(mustDrop, mustDropButNet, slices.Collect(maps.Keys(mustSet))) {
		in = append(in, k+"=/first", k, k+"=", k+"=/last")
	}
	in = append(in, "KEEP=1", "KEEP=2", "NOEQUALS", "GIT_TERMINAL_PROMPT=1", "GIT_TERMINAL_PROMPT=1", "LC_ALL=x", "LC_ALL=y")
	for _, p := range []Policy{Read, Net, Ghq} {
		vars := Environ(listEnv(in), p)
		names := namesOf(vars)
		checkMustSet(t, fmt.Sprintf("policy %d", p), vars)
		for _, k := range mustDrop {
			if names[k] != 0 {
				t.Errorf("policy %d: %s left %d times", p, k, names[k])
			}
		}
		for _, k := range mustDropButNet {
			if (names[k] != 0) != (p == Net) {
				t.Errorf("policy %d: %s left %d times", p, k, names[k])
			}
		}
		if names["GIT_TERMINAL_PROMPT"] != 1 || lastValues(vars)["GIT_TERMINAL_PROMPT"] != "0" {
			t.Errorf("policy %d: GIT_TERMINAL_PROMPT in %q", p, vars)
		}
		if names["KEEP"] != 2 || names["NOEQUALS"] != 1 {
			t.Errorf("policy %d: other variables changed: %q", p, vars)
		}
	}
}

// Net keeps GIT_SSH, GIT_SSH_COMMAND and GIT_ASKPASS, with their values, and nothing else
// of what the others take out; the three are not kept by a read or by ghq.
func TestEnvironAttackNetKeepsOnlyThree(t *testing.T) {
	t.Parallel()
	m := map[string]string{}
	for _, k := range slices.Concat(mustDrop, mustDropButNet, dropped) {
		m[k] = "v-" + k
	}
	vars := Environ(env.Map(m), Net)
	var kept []string
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		if _, was := m[k]; was && v == "v-"+k {
			kept = append(kept, k)
		}
	}
	slices.Sort(kept)
	if want := []string{"GIT_ASKPASS", "GIT_SSH", "GIT_SSH_COMMAND"}; !slices.Equal(kept, want) {
		t.Errorf("Net keeps %q, want %q", kept, want)
	}
	for _, p := range []Policy{Read, Ghq} {
		for _, k := range mustDropButNet {
			if lastValues(Environ(env.Map(m), p))[k] == "v-"+k {
				t.Errorf("policy %d keeps %s", p, k)
			}
		}
	}
}

// What begins a dropped kind goes with any ending; a name that only looks alike stays.
func TestEnvironAttackPrefixes(t *testing.T) {
	t.Parallel()
	m := map[string]string{
		"GIT_TRACE": "1", "GIT_TRACE2_PERF": "1", "GIT_TRACE_X": "1", "GIT_TRACEX": "1", "GIT_TRACE_": "1",
		"GIT_CONFIG_KEY_": "1", "GIT_CONFIG_KEY_99": "1", "GIT_CONFIG_VALUE_": "1", "GIT_CONFIG_VALUE_abc": "1",
		"MY_GIT_TRACE": "keep", "GIT_CONFIG_KEYS": "keep", "XGIT_DIR": "keep", "GIT_DIRX": "keep",
	}
	for _, p := range []Policy{Read, Net, Ghq} {
		last := lastValues(Environ(env.Map(m), p))
		for k, v := range m {
			_, in := last[k]
			if in != (v == "keep") {
				t.Errorf("policy %d: %s present: %v", p, k, in)
			}
		}
	}
}

// extra comes last and wins over a Policy's additions and the Env's, also for the names
// dropped, and what it names is not left twice from the Env.
func TestEnvironAttackExtraWins(t *testing.T) {
	t.Parallel()
	e := env.Map(map[string]string{"GIT_WORK_TREE": "/evil", "LANGUAGE": "ja", "LC_ALL": "ja", "GIT_ALLOW_PROTOCOL": "ext"})
	extra := []string{"GIT_ALLOW_PROTOCOL=https:ssh:file", "GIT_WORK_TREE=/w", "LC_ALL=C", "LANGUAGE=", "GIT_ALLOW_PROTOCOL=none"}
	for _, p := range []Policy{Read, Net, Ghq} {
		vars := Environ(e, p, extra...)
		if got := vars[len(vars)-len(extra):]; !slices.Equal(got, extra) {
			t.Errorf("policy %d: extra is not last: %q", p, got)
		}
		last := lastValues(vars)
		if last["GIT_ALLOW_PROTOCOL"] != "none" || last["GIT_WORK_TREE"] != "/w" || last["LC_ALL"] != "C" {
			t.Errorf("policy %d: %q", p, vars)
		}
		if v, ok := last["LANGUAGE"]; !ok || v != "" {
			t.Errorf("policy %d: LANGUAGE = %q, %v", p, v, ok)
		}
	}
}

// Environ does not write into the slices it is given (a caller's extra with room to
// grow), and gives the same result twice.
func TestEnvironAttackDoesNotAlias(t *testing.T) {
	t.Parallel()
	extra := make([]string, 1, 16)
	extra[0] = "A=1"
	spare := extra[:2]
	spare[1] = "SENTINEL=1"
	e := env.Map(map[string]string{"HOME": "/h"})
	a := Environ(e, Net, extra...)
	a[0] = "CHANGED=1"
	b := Environ(e, Net, extra...)
	if spare[1] != "SENTINEL=1" || extra[0] != "A=1" {
		t.Errorf("extra changed: %q %q", extra, spare)
	}
	if b[0] != "HOME=/h" {
		t.Errorf("second call = %q", b)
	}
	if adds[Net][0] != "GIT_TERMINAL_PROMPT=0" || len(adds[Net]) != 6 {
		t.Errorf("a Policy's additions changed: %q", adds[Net])
	}
}

// A repository's redirect is found by its real path and only by it: a symlink to it, a
// path with "..", a trailing slash; not a sub-folder, a linked work tree, a folder beside
// it, a link to another.
func TestRedirectingAttackPaths(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mine, other := filepath.Join(root, "mine"), filepath.Join(root, "other")
	for _, d := range []string{mine, filepath.Join(mine, "sub"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link, otherLink, dangling := filepath.Join(root, "link"), filepath.Join(root, "olink"), filepath.Join(root, "dangling")
	for from, to := range map[string]string{link: mine, otherLink: other, dangling: filepath.Join(root, "nothing")} {
		if err := os.Symlink(to, from); err != nil {
			t.Skip(err)
		}
	}
	linkOfLink := filepath.Join(root, "link2")
	if err := os.Symlink(link, linkOfLink); err != nil {
		t.Skip(err)
	}
	// Registered by a symlink: found by the real path too.
	RedirectRepoForTests(t, link, testRemote, t.TempDir())
	yes := []string{mine, link, linkOfLink, mine + "/", filepath.Join(mine, "sub", ".."), filepath.Join(other, "..", "mine")}
	no := []string{"", other, otherLink, dangling, filepath.Join(mine, "sub"), filepath.Join(root, "min"), filepath.Join(root, "mine2"), root}
	for _, d := range yes {
		if !redirecting(d) || len(testExtra(d)) != 1 {
			t.Errorf("redirecting(%q) = false", d)
		}
	}
	for _, d := range no {
		if redirecting(d) || testExtra(d) != nil {
			t.Errorf("redirecting(%q) = true", d)
		}
	}
}

// With a redirect for every repository (RedirectForTests), any dir, "" included, is
// redirecting; it ends with the test.
func TestRedirectingAttackAnyRepository(t *testing.T) {
	t.Run("set", func(t *testing.T) {
		RedirectForTests(t, testRemote, t.TempDir())
		for _, d := range []string{"", t.TempDir(), "relative/dir"} {
			if !redirecting(d) {
				t.Errorf("redirecting(%q) = false", d)
			}
		}
	})
	if redirecting("") || redirecting(t.TempDir()) {
		t.Error("a finished test's redirect is still seen")
	}
}

// A repository registered and asked for by a relative path is found.
func TestRedirectingAttackRelativePath(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	RedirectRepoForTests(t, "work", testRemote, t.TempDir())
	for _, d := range []string{"work", "./work", filepath.Join(root, "work")} {
		if !redirecting(d) {
			t.Errorf("redirecting(%q) = false", d)
		}
	}
}
