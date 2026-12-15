package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Where `yugao mcp` starts with [mcp] repos (openspec/changes/archive/2026-12-15-mcp-repos design.md 4 章).

func writeMCPRepos(t *testing.T, e env.Env, repos string) {
	t.Helper()
	path := xdg.ConfigFile(e)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp]\nrepos = ["+repos+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func startMCP(t *testing.T, e env.Env, dir string) (*mcpserver.Server, string, error) {
	t.Helper()
	var log bytes.Buffer
	srv := &mcpserver.Server{}
	closeAll, err := openMCP(context.Background(), e, dir, &log, srv)
	if err == nil {
		t.Cleanup(closeAll)
	}
	return srv, log.String(), err
}

func TestMCPStartsWithRepos(t *testing.T) {
	t.Parallel()
	e := testenv.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// upper is a repository with another one (inner) right under it.
	upper := filepath.Join(base, "upper")
	if err := os.MkdirAll(upper, 0o755); err != nil {
		t.Fatal(err)
	}
	up := gitfixture.At(t, upper)
	up.Git("init", "-q", "-b", "main")
	up.Write("README", "x\n")
	up.Commit("init")
	inner := gitfixture.At(t, filepath.Join(upper, "inner"))
	if err := os.MkdirAll(inner.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	inner.Git("init", "-q", "-b", "main")
	inner.Write("README", "y\n")
	inner.Commit("init")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	reg := workspace.NewRegistry(xdg.ConfigDir(e), env.Get(e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/inner", Path: inner.Dir}, false); err != nil {
		t.Fatal(err)
	}

	// Without [mcp] repos: outside is refused, the folder above is the home, as before.
	if _, _, err := startMCP(t, e, outside); err == nil {
		t.Error("outside without repos: started")
	}
	srv, _, err := startMCP(t, e, upper)
	if err != nil || srv.Query == nil || srv.Repos != nil {
		t.Fatalf("upper without repos: %v", err)
	}

	writeMCPRepos(t, e, `"acme/inner"`)
	srv, log, err := startMCP(t, e, upper)
	if err != nil || srv.Query == nil || srv.Repos == nil || !srv.Repos.Enabled() {
		t.Fatalf("upper with repos: %v", err)
	}
	st, err := srv.Status.ReadWith(context.Background(), app.StatusAsk{})
	if err != nil || len(st.Repos) != 1 || st.Repos[0].Name != "upper" {
		t.Errorf("home = %+v, %v", st, err)
	}
	if log != "" {
		t.Errorf("log = %q", log)
	}

	srv, _, err = startMCP(t, e, outside)
	if err != nil || srv.Query != nil || srv.Repos == nil || !srv.Repos.Enabled() {
		t.Fatalf("outside with repos: %v", err)
	}

	// A name listed but not registered: the server starts (its tools take repo; the name
	// is refused when passed), and the line is written.
	writeMCPRepos(t, e, `"acme/none"`)
	if _, log, err := startMCP(t, e, outside); err != nil || !strings.Contains(log, "acme/none") {
		t.Errorf("outside, nothing registered: %v, log %q", err, log)
	}
	// A refused settings file: outside is refused as without repos.
	if err := os.Chmod(xdg.ConfigFile(e), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, log, err := startMCP(t, e, outside); err == nil || !strings.Contains(log, "[mcp] repos") {
		t.Errorf("0666 outside: %v, log %q", err, log)
	}
}
