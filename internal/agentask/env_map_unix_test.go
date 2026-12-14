//go:build unix

package agentask

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
)

// The command is found in, and its environment made from, the Env it is given, not the
// process's (openspec/changes/archive/2026-12-14-test-env tasks.md 1.10).

// TestCommandEnvFromTheEnv: the secrets of the Env are taken out (dropEnv), its other
// variables reach the agent, and the process's do not.
func TestCommandEnvFromTheEnv(t *testing.T) {
	t.Setenv("YUGAO_PROCESS_ONLY", "p")
	t.Setenv("KEPT_FROM_PROCESS", "p")
	e := env.Map(map[string]string{
		"PATH":          "/usr/bin:/bin",
		"GH_TOKEN":      "secretvalue",
		"MY_API_KEY":    "secretvalue",
		"PROXY_URL":     "http://u:secretvalue@proxy",
		"KEPT_FROM_MAP": "m",
	})
	ans, err := NewCommand([]string{script(t, "/usr/bin/env")}, 10*time.Second, e).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ans.Text, "secretvalue") {
		t.Errorf("a secret of the Env reached the agent:\n%s", ans.Text)
	}
	if !strings.Contains(ans.Text, "KEPT_FROM_MAP=m") || !strings.Contains(ans.Text, "PATH=/usr/bin:/bin") {
		t.Errorf("the Env's variables did not reach the agent:\n%s", ans.Text)
	}
	if strings.Contains(ans.Text, "KEPT_FROM_PROCESS") || strings.Contains(ans.Text, "YUGAO_PROCESS_ONLY") {
		t.Errorf("the process's variables reached the agent:\n%s", ans.Text)
	}
}

// A bare name is looked for in the Env's PATH, not the process's.
func TestCommandLooksInTheEnvPATH(t *testing.T) {
	mine := t.TempDir()
	if err := os.WriteFile(filepath.Join(mine, "yugao-test-agent"), []byte("#!/bin/sh\necho mine\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "yugao-test-agent"), []byte("#!/bin/sh\necho other\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", other+string(os.PathListSeparator)+os.Getenv("PATH"))
	ans, err := NewCommand([]string{"yugao-test-agent"}, 10*time.Second, env.Map(map[string]string{"PATH": mine})).Ask(context.Background(), "")
	if err != nil || strings.TrimSpace(ans.Text) != "mine" {
		t.Fatalf("Ask = %q, %v; want mine", ans.Text, err)
	}
	if _, err := NewCommand([]string{"yugao-test-agent"}, 10*time.Second, env.Map(map[string]string{"PATH": t.TempDir()})).Ask(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "見つかりません") {
		t.Fatalf("only in the process's PATH: err = %v", err)
	}
}

// A program found through "." (or an empty element) of the Env's PATH is not run: the
// folder yugao was started in may be a repository (exec.ErrDot).
func TestCommandRefusesTheCurrentFolder(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(filepath.Join(dir, "agent"), []byte("#!/bin/sh\ntouch "+ran+"\necho here\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "agent"), []byte("#!/bin/sh\ntouch "+ran+"\necho here\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	abs := t.TempDir()
	if err := os.WriteFile(filepath.Join(abs, "agent"), []byte("#!/bin/sh\necho abs\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	sep := string(os.PathListSeparator)
	for _, path := range []string{"." + sep + abs, sep + abs, "bin" + sep + abs} {
		_, err := NewCommand([]string{"agent"}, 10*time.Second, env.Map(map[string]string{"PATH": path})).Ask(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "見つかりません") {
			t.Errorf("PATH %q: err = %v", path, err)
		}
	}
	// A name with a separator is read from the command's own (empty) folder, not the one
	// yugao was started in.
	if ans, err := NewCommand([]string{"bin/agent"}, 10*time.Second, env.Map(map[string]string{"PATH": abs})).Ask(context.Background(), ""); err == nil {
		t.Errorf("bin/agent ran: %q", ans.Text)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the current folder's agent ran")
	}
}
