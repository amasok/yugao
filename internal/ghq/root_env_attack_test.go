//go:build unix

package ghq

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// A ghq (or git) in the current folder, reached through "." or a relative or empty element
// of the Env's PATH, is not run.
func TestAttackRootsRefusesTheCurrentFolder(t *testing.T) {
	cwd := realDir(t, "cwd")
	ran := filepath.Join(realDir(t, "ran"), "ran")
	for _, n := range []string{"ghq", "git"} {
		if err := os.WriteFile(filepath.Join(cwd, n), []byte("#!/bin/sh\ntouch "+ran+"\necho "+cwd+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(cwd)
	sep := string(os.PathListSeparator)
	for _, p := range []string{".", sep + "/nonexistent", "./"} {
		e := env.Map(map[string]string{"PATH": p, "GIT_CONFIG_GLOBAL": os.DevNull})
		if got := Roots(context.Background(), e); len(got) != 0 {
			t.Errorf("PATH %q: Roots = %q", p, got)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a program of the current folder ran")
	}
}

// Every variable that points git elsewhere is taken out of what ghq (and git) get, whatever
// the value, and git never prompts.
func TestAttackRootsStripsGitVariables(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	vars := map[string]string{
		"PATH": fakePath(t, "env | grep -E '^GIT_' | sort > "+out+"\n"),
	}
	stripped := []string{
		"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
		"GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_KEY_17", "GIT_CONFIG_VALUE_17",
	}
	for _, k := range stripped {
		vars[k] = "/evil"
	}
	vars["GIT_TERMINAL_PROMPT"] = "1"
	Roots(context.Background(), env.Map(vars))
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(b))
	set := []string{"GIT_GRAFT_FILE=" + filepath.Join(os.DevNull, "yugao-no-grafts"), "GIT_NO_REPLACE_OBJECTS=1"}
	if !slices.Equal(got, append(slices.Clone(set), "GIT_TERMINAL_PROMPT=0")) && !slices.Equal(got, append(slices.Clone(set), "GIT_TERMINAL_PROMPT=1", "GIT_TERMINAL_PROMPT=0")) {
		t.Fatalf("ghq saw %q; want only %q and GIT_TERMINAL_PROMPT=0 (last wins)", got, set)
	}
	for _, g := range got {
		for _, k := range stripped {
			if strings.HasPrefix(g, k+"=") {
				t.Errorf("%s reached ghq", k)
			}
		}
	}
}

// git config --global is read from the Env's GIT_CONFIG_GLOBAL, not the process's, and
// GIT_CONFIG_COUNT/KEY/VALUE of the Env cannot set ghq.root.
func TestAttackRootsGitConfigFromTheEnv(t *testing.T) {
	mine := realDir(t, "mine")
	evil := realDir(t, "evil")
	other := realDir(t, "other")
	write := func(dir string) string {
		p := filepath.Join(realDir(t, "cfg"), "gitconfig")
		if err := os.WriteFile(p, []byte("[ghq]\n\troot = "+dir+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("GIT_CONFIG_GLOBAL", write(other))
	e := env.Map(map[string]string{
		"PATH":                  fakePath(t, ""),
		"GIT_CONFIG_GLOBAL":     write(mine),
		"GIT_CONFIG_COUNT":      "1",
		"GIT_CONFIG_KEY_0":      "ghq.root",
		"GIT_CONFIG_VALUE_0":    evil,
		"GIT_CONFIG_PARAMETERS": "'ghq.root=" + evil + "'",
	})
	if got := Roots(context.Background(), e); !slices.Equal(got, []string{mine}) {
		t.Fatalf("Roots = %q, want %q", got, []string{mine})
	}
}

// A ghq that prints more than 64 KiB is not believed, with an Env of its own too: the
// fallback of that Env is used.
func TestAttackRootsOutputLimitWithMap(t *testing.T) {
	g := realDir(t, "fallback")
	flood := realDir(t, "flood")
	e := env.Map(map[string]string{
		"PATH":              fakePath(t, "yes "+flood+" | head -c 70000\n"),
		"GHQ_ROOT":          g,
		"GIT_CONFIG_GLOBAL": os.DevNull,
	})
	if got := Roots(context.Background(), e); !slices.Equal(got, []string{g}) {
		t.Fatalf("Roots = %q, want %q", got, g)
	}
}
