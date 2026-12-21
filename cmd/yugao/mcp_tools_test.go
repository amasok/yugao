package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mcpserver"
)

// `yugao mcp --tools` and [mcp] tools (openspec/changes/mcp-tool-groups design.md 2 章).

// mcpToolsRepo is mcpRepo with config as config.toml ("" none).
func mcpToolsRepo(t *testing.T, config string) string {
	t.Helper()
	r := mcpRepo(t)
	langEnv(t, config)
	t.Setenv("LANG", "ja_JP.UTF-8")
	return r.Dir
}

// listedTools are the names tools/list shows of srv.
func listedTools(t *testing.T, srv *mcpserver.Server) []string {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "tools", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tl := range res.Tools {
		out = append(out, tl.Name)
	}
	slices.Sort(out)
	return out
}

// toolsOfGroups are the tools of the groups, sorted, list_repos only when repos.
func toolsOfGroups(groups []string, repos bool) []string {
	var out []string
	for _, n := range mcpserver.ToolNamesFor(repos) {
		g, ok := mcpserver.GroupOf(n)
		if ok && slices.Contains(groups, g) || n == "list_repos" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// With neither --tools nor [mcp] tools, the server lists the default groups: 27 tools with
// [mcp] repos, 26 without (open_approval_page is still in approval until stage 2 of
// mcp-tool-groups, which makes them 26 and 25).
func TestDefaultTools(t *testing.T) {
	dir := mcpToolsRepo(t, "")
	root := newRoot(&strings.Builder{}, &strings.Builder{})
	cmd, _, err := root.Find([]string{"mcp"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetContext(context.Background())
	var stderr strings.Builder
	cmd.SetErr(&stderr)
	set, err := mcpToolSet(cmd, env.OS(), nil, mcpserver.ToolPrefix{})
	if err != nil {
		t.Fatal(err)
	}
	srv, closeAll, err := prepareMCP(cmd, env.OS(), dir, mcpserver.ToolPrefix{}, set)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if stderr.String() != "" {
		t.Errorf("stderr %q: the default says nothing", stderr.String())
	}
	got := listedTools(t, srv)
	if want := toolsOfGroups(mcpserver.DefaultGroups, false); !slices.Equal(got, want) || len(got) != 26 {
		t.Errorf("tools %v (%d), want %v", got, len(got), want)
	}
	for _, n := range []string{"get_status", "list_events", "get_openspec"} {
		if slices.Contains(got, n) {
			t.Errorf("%s is listed by default", n)
		}
	}
	srv.Repos = reposOn{}
	got = listedTools(t, srv)
	if want := toolsOfGroups(mcpserver.DefaultGroups, true); !slices.Equal(got, want) || len(got) != 27 {
		t.Errorf("with repos: tools %v (%d), want %v", got, len(got), want)
	}
}

// --tools wins over [mcp] tools (which is then not read); [mcp] tools alone is used; the
// line on standard error names what is listed when it is not the default.
func TestMCPToolsFlagAndSettings(t *testing.T) {
	for _, c := range []struct {
		name, config string
		args         []string
		want         string
	}{
		{"flag wins", "[mcp]\ntools = [\"all\"]\n", []string{"--tools", "core"}, "yugao mcp: tools: core (12)\n"},
		{"flag wins over a bad setting", "[mcp]\ntools = [\"wach\"]\n", []string{"--tools", "core,watch"}, "yugao mcp: tools: core, watch (14)\n"},
		{"setting", "[mcp]\ntools = [\"default\", \"watch\"]\n", nil, "yugao mcp: tools: core, review, approval, request, conversation, watch (28)\n"},
		{"setting with a tool", "[mcp]\ntools = [\"default\", \"get_openspec\"]\n", nil, "yugao mcp: tools: core, review, approval, request, conversation, openspec (27)\n"},
		{"flag repeated", "", []string{"--tools", "core", "--tools", " get_status "}, "yugao mcp: tools: core, get_status (13)\n"},
		{"flag default", "[mcp]\ntools = [\"core\"]\n", []string{"--tools", "default"}, ""},
		{"neither", "", nil, ""},
		{"no tools key", "[mcp]\nrepos = []\n", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			mcpToolsRepo(t, c.config)
			stderr, err := runMCPToEnd(t, c.args...)
			if err != nil || stderr != c.want {
				t.Errorf("%v, stderr %q, want %q", err, stderr, c.want)
			}
		})
	}
}

// A value refused stops yugao mcp with exit code 1 before anything is opened: no
// .git/yugao is made. The setting's empty list has its own words.
func TestMCPToolsRefused(t *testing.T) {
	for _, c := range []struct {
		name, config string
		args         []string
		want         string
	}{
		{"unknown", "", []string{"--tools", "core,wach"}, `--tools: "wach" is not known. Groups: core, review, approval, request, conversation, watch, openspec. all for every tool, default for the default`},
		{"capital", "", []string{"--tools", "Core"}, `--tools: "Core" is not known.`},
		{"prefixed", "", []string{"--tool-prefix", "yugao_", "--tools", "yugao_get_openspec"}, "--tools takes the name without --tool-prefix: get_openspec"},
		{"empty flag", "", []string{"--tools", ""}, "--tools: write the name of a group"},
		{"commas", "", []string{"--tools", " , ,"}, "--tools: write the name of a group"},
		{"too many", "", []string{"--tools", strings.Repeat("core,", 33)}, "--tools takes at most 32 names"},
		{"setting unknown", "[mcp]\ntools = [\"wach\"]\n", nil, `--tools: "wach" is not known.`},
		{"setting empty", "[mcp]\ntools = []\n", nil, "[mcp] tools is empty"},
		{"setting commas", "[mcp]\ntools = [\" , \"]\n", nil, "[mcp] tools is empty"},
		{"control characters", "", []string{"--tools", "co\x1b[31mre"}, `--tools: "co[31mre" is not known.`},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := mcpToolsRepo(t, c.config)
			_, stderr, err := run(t, append([]string{"mcp"}, c.args...)...)
			if err == nil || cli.ExitCode(err) != 1 {
				t.Fatalf("exit %d, %v", cli.ExitCode(err), err)
			}
			msg := i18n.Message(i18n.En, err)
			if !strings.HasPrefix(msg, c.want) {
				t.Errorf("%q, want %q", msg, c.want)
			}
			if strings.Contains(msg+stderr, "\x1b") {
				t.Errorf("the control character is in %q %q", msg, stderr)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf(".git/yugao: %v", err)
			}
		})
	}
}

// config.toml that cannot be read (tools of the wrong type) starts the default groups,
// with a line on standard error (D12).
func TestMCPToolsConfigUnreadable(t *testing.T) {
	mcpToolsRepo(t, "[mcp]\ntools = \"all\"\n")
	stderr, err := runMCPToEnd(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stderr, "yugao mcp: config.toml を読めないので、既定の組で起動します: ") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("stderr %q", stderr)
	}
}
