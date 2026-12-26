//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/xdg"
)

// [open] command at the entry points (#395, openspec/changes/archive/2026-12-25-open-command design.md 4・5・8 章).

// openScript makes a tool that writes its arguments, environment and folder under dir.
func openScript(t *testing.T) (e env.Env, argv []string, home, dir string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(dir, "tool")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done >> \"$T/args\"\nenv > \"$T/env\"\npwd > \"$T/cwd\"\n"
	if err := testenv.WriteFile(tool, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	e = env.Map(map[string]string{"PATH": "/bin:/usr/bin", "HOME": home, "T": dir, "GH_TOKEN": "users-own", "PWD": "/elsewhere"})
	return e, []string{tool, "open", "--pr={target}", "a b"}, home, dir
}

func TestAttackRunOpenCommand(t *testing.T) {
	t.Parallel()
	e, argv, home, dir := openScript(t)
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	for _, tc := range []struct {
		scope  string
		number int
	}{
		{"-rf/api", 52}, {"", 52}, {"acme", 52}, {"a/..", 52}, {"a b/c", 52}, {"acme/api;x", 52}, {"acme/$(x)", 52},
		{"acme/api", 0}, {"acme/api", -1}, {"acme/api", 1_000_000_001},
	} {
		if r := runOpenCommand(e, argv, home, tc.scope, tc.number, time.Minute); r.Kind != tui.OpenBadTarget {
			t.Errorf("%q #%d: %+v", tc.scope, tc.number, r)
		}
	}
	for _, h := range []string{"", ".", "home", "~"} {
		if r := runOpenCommand(e, argv, h, "acme/api", 52, time.Minute); r.Kind != tui.OpenNoHome {
			t.Errorf("home %q: %+v", h, r)
		}
	}
	if read("args") != "" {
		t.Fatalf("something was run: %q", read("args"))
	}
	if r := runOpenCommand(e, argv, home, "acme/api", 52, time.Minute); r != (tui.OpenResult{Kind: tui.OpenDone}) {
		t.Fatalf("result %+v", r)
	}
	if got := read("args"); got != "open\n--pr=acme/api#52\na b\n" {
		t.Errorf("arguments %q", got)
	}
	if argv[2] != "--pr={target}" {
		t.Errorf("the setting was changed: %q", argv)
	}
	if got := read("cwd"); got != home+"\n" {
		t.Errorf("ran in %q", got)
	}
	got := read("env")
	for _, want := range []string{"GH_TOKEN=users-own\n", "PWD=" + home + "\n", "HOME=" + home + "\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("environment has no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "YUGAO") || strings.Contains(got, "acme") {
		t.Errorf("something was added to the environment:\n%s", got)
	}
}

func TestAttackOpenCommandRunner(t *testing.T) {
	t.Parallel()
	e, argv, _, _ := openScript(t)
	if openCommand(e, nil, "") != nil || openCommand(e, []string{}, "") != nil {
		t.Error("not set: a runner")
	}
	if openCommand(e, nil, "why") == nil || openCommand(e, argv, "") == nil {
		t.Error("no runner")
	}
}

// With [open] command set, neither yugao mcp nor the CLI has a way to run it or to read it.
func TestAttackNoWayToTheOpenCommand(t *testing.T) {
	t.Parallel()
	e := testenv.New(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(base, "openmarker")
	path := xdg.ConfigFile(e)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[open]\ncommand = [\""+mark+"\", \"{target}\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitfixture.Env(t)
	r := gitfixture.At(t, filepath.Join(base, "repo"))
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("init", "-q", "-b", "main")
	r.Write("a", "1\n")
	r.Commit("init")

	leaks := func(where, s string) {
		for _, bad := range []string{"[open]", "openmarker", "{target}", "open_command", "open.command", "usercmd", "run_command"} {
			if strings.Contains(strings.ToLower(s), bad) {
				t.Errorf("%s: has %q", where, bad)
			}
		}
	}
	srv, log, err := startMCP(t, e, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	leaks("mcp's log", log)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	leaks("mcp's instructions", cs.InitializeResult().Instructions)
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) == 0 {
		t.Fatal("no tools")
	}
	for _, tool := range tools.Tools {
		b, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		leaks("tool "+tool.Name, string(b))
	}

	var out, errOut bytes.Buffer
	var walk func(c *cobra.Command)
	n := 0
	walk = func(c *cobra.Command) {
		n++
		name := c.CommandPath()
		leaks(name, name+" "+strings.Join(c.Aliases, " ")+" "+c.Short+" "+c.Long+" "+c.Example)
		c.Flags().VisitAll(func(f *pflag.Flag) { leaks(name+" --"+f.Name, f.Name+" "+f.Usage) })
		for _, bad := range []string{"config", "exec", "usercmd", "hook"} {
			if c.Name() == bad {
				t.Errorf("command %s", name)
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(newRootEnv(&out, &errOut, e))
	if n < 10 {
		t.Fatalf("%d commands", n)
	}
}
