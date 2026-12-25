package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/xdg"
)

// Attack tests of `yugao mcp --tools` and [mcp] tools (Issue #240 stage 1).

// --tools given: config.toml is not read at all, so an unreadable one says nothing and
// does not change what is listed.
func TestAttackMCPToolsFlagIgnoresBrokenConfig(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"flag", []string{"--tools", "core"}, "yugao mcp: tools: core (12)\n"},
		{"flag equals", []string{"--tools=all"}, "yugao mcp: tools: core, review, approval, request, conversation, watch, openspec, artifact (31)\n"},
		{"flag default", []string{"--tools", "default"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			mcpToolsRepo(t, "[mcp]\ntools = \"all\"\n")
			stderr, err := runMCPToEnd(t, c.args...)
			if err != nil || stderr != c.want {
				t.Errorf("%v, stderr %q, want %q", err, stderr, c.want)
			}
		})
	}
}

// An unreadable config.toml gives the default with one line; with a prefix, the prefix's
// line comes first and the tools' line is still the one line of D12, nothing else.
func TestAttackMCPToolsBrokenConfigWithPrefix(t *testing.T) {
	mcpToolsRepo(t, "[mcp]\ntools = 5\n")
	stderr, err := runMCPToEnd(t, "--tool-prefix", "zz_")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "config.toml") || strings.Contains(stderr, "\x1b") {
		t.Errorf("stderr %q", stderr)
	}
}

// A setting that names a tool with the prefix on it, or an unknown name, stops the start
// before the store is made, like the flag; a good setting with a prefix starts.
func TestAttackMCPToolsSettingWithPrefix(t *testing.T) {
	dir := mcpToolsRepo(t, "[mcp]\ntools = [\"zz_get_status\"]\n")
	_, _, err := run(t, "mcp", "--tool-prefix", "zz_")
	if err == nil {
		t.Fatal("started with a prefixed name in [mcp] tools")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "yugao")); err == nil {
		t.Error(".git/yugao was made")
	}
	mcpToolsRepo(t, "[mcp]\ntools = [\"get_status\"]\n")
	stderr, err := runMCPToEnd(t, "--tool-prefix", "zz_")
	if err != nil || !strings.Contains(stderr, "tools: get_status (1)") {
		t.Errorf("%v %q", err, stderr)
	}
}

// --tools repeated is the sum, in any order, and a repeated bad one stops the start with
// the bad name, whichever place it is in.
func TestAttackMCPToolsRepeatedFlag(t *testing.T) {
	dir := mcpToolsRepo(t, "")
	for _, args := range [][]string{
		{"--tools", "core", "--tools", "nope"},
		{"--tools", "nope", "--tools", "core"},
	} {
		_, _, err := run(t, append([]string{"mcp"}, args...)...)
		if err == nil {
			t.Errorf("%v: started", args)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "yugao")); err == nil {
		t.Error(".git/yugao was made")
	}
	a, err := runMCPToEnd(t, "--tools", "core", "--tools", "watch")
	b, err2 := runMCPToEnd(t, "--tools", "watch", "--tools", "core")
	if err != nil || err2 != nil || a != b || a != "yugao mcp: tools: core, watch (14)\n" {
		t.Errorf("%q %q %v %v", a, b, err, err2)
	}
}

// Started outside a repository with [mcp] repos, the line counts list_repos.
func TestAttackMCPToolsOutsideRepoWithRepos(t *testing.T) {
	t.Parallel()
	e := testenv.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	path := xdg.ConfigFile(e)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp]\nrepos = [\"acme/none\"]\ntools = [\"watch\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := newRoot(&strings.Builder{}, &strings.Builder{})
	cmd, _, err := root.Find([]string{"mcp"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetContext(context.Background())
	var stderr strings.Builder
	cmd.SetErr(&stderr)
	set, err := mcpToolSet(cmd, e, nil, mcpserver.ToolPrefix{})
	if err != nil {
		t.Fatal(err)
	}
	srv, closeAll, err := prepareMCP(cmd, e, outside, mcpserver.ToolPrefix{}, set)
	if err != nil {
		t.Fatalf("outside with repos: %v", err)
	}
	defer closeAll()
	got := listedTools(t, srv)
	if want := []string{"get_status", "list_events", "list_repos"}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
	if !strings.Contains(stderr.String(), "(3)") {
		t.Errorf("stderr %q", stderr.String())
	}
}
