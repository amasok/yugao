//go:build !windows

package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The places of an entry's worktrees as repos.toml holds them (openspec/changes/
// mcp-repos-bare design.md 1 章): a string or an array, at most MaxPlaces.

// writeRepos writes repos.toml as a user would.
func (x *regFixture) writeRepos(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(x.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryPlacesRead(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	abs := filepath.Join(x.base, "wts")
	nine := `["a1","a2","a3","a4","a5","a6","a7","a8","a9"]`
	x.writeRepos(t, `version = 1
[[repo]]
github = "a/one"
worktrees = ".wt"
[[repo]]
github = "a/many"
worktrees = [".", ".wt", "`+abs+`"]
[[repo]]
github = "a/single"
worktrees = [".wt"]
[[repo]]
github = "a/twice"
worktrees = [".wt", ".wt"]
[[repo]]
github = "a/nine"
worktrees = `+nine+`
[[repo]]
github = "a/blank"
worktrees = [".wt", ""]
[[repo]]
github = "a/number"
worktrees = 3
[[repo]]
github = "a/mixed"
worktrees = [".wt", 3]
[[repo]]
github = "a/none"
worktrees = []
`)
	es := x.load(t)
	want := "a/one@#.wt,a/many@#.|.wt|" + abs + ",a/single@#.wt,a/twice@#.wt,a/none@"
	if got := keys(es); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if es.Skipped != 4 {
		t.Errorf("skipped %d, want 4 (nine, blank, number, mixed)", es.Skipped)
	}
}

// One place is written as a string, more as an array; a file of strings is written back
// byte for byte.
func TestRegistryPlacesWrite(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	if err := x.r.Add(Entry{GitHub: "a/b", Worktrees: pl(".wt")}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(x.cfg, ReposFile)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), "worktrees = '.wt'") && !strings.Contains(string(before), `worktrees = ".wt"`) {
		t.Fatalf("one place not a string:\n%s", before)
	}
	if err := x.r.SetWorktrees("a/b", Places{".wt"}, false); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Errorf("rewritten:\n%s\nwas:\n%s", after, before)
	}
	abs := filepath.Join(x.base, "wts")
	if err := x.r.SetWorktrees("a/b", Places{".", abs}, false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "worktrees = [") {
		t.Errorf("two places not an array:\n%s", got)
	}
	if k := keys(x.load(t)); k != "a/b@#.|"+abs {
		t.Errorf("read back %q", k)
	}
	if err := x.r.SetWorktrees("a/b", nil, false); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if strings.Contains(string(got), "worktrees") {
		t.Errorf("none still written:\n%s", got)
	}
}

func TestRegistrySetWorktreesRefuses(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	if err := x.r.Add(Entry{GitHub: "a/b"}, false); err != nil {
		t.Fatal(err)
	}
	nine := Places{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9"}
	for _, bad := range []Places{nine, {".wt", ""}, {"../x"}, {"/"}, {x.cfg}} {
		if err := x.r.SetWorktrees("a/b", bad, false); err == nil {
			t.Errorf("SetWorktrees(%q) accepted", bad)
		}
	}
	if k := keys(x.load(t)); k != "a/b@" {
		t.Errorf("written: %q", k)
	}
}
