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

// Every secret in an Env made with env.Map is taken out before the agent runs, whatever the
// Env is, while the agents' own logins, the Env's other variables and PATH stay; PWD is the
// agent's own folder and OLDPWD is gone.
func TestAttackMapSecretsNeverReachTheAgent(t *testing.T) {
	secrets := map[string]string{
		"GH_TOKEN": "s3cr3t-a", "GITHUB_TOKEN": "s3cr3t-b", "GH_ENTERPRISE_TOKEN": "s3cr3t-c",
		"AWS_SECRET_ACCESS_KEY": "s3cr3t-d", "SSH_AUTH_SOCK": "/tmp/s3cr3t-e", "YUGAO_ANYTHING": "s3cr3t-f",
		"ASANA_PAT": "s3cr3t-g", "OP_SERVICE_ACCOUNT_TOKEN": "s3cr3t-h", "db_password": "s3cr3t-i",
		"HTTPS_PROXY": "http://user:s3cr3t-j@proxy.example:8080", "REMOTE": "https://ghp_s3cr3t-k@github.com/x/y",
		"NPM_TOKEN": "s3cr3t-l", "ASAGAO_X": "s3cr3t-m",
	}
	m := map[string]string{
		"PATH": "/usr/bin:/bin", "KEEP": "kept", "ANTHROPIC_API_KEY": "login-key", "PWD": "/the/repo", "OLDPWD": "/the/repo/x",
	}
	for k, v := range secrets {
		m[k] = v
	}
	// the process holds the same secrets: neither source may reach the agent
	for k, v := range secrets {
		if !strings.ContainsAny(k, "a-z") {
			t.Setenv(k, v)
		}
	}
	ans, err := NewCommand([]string{script(t, "/usr/bin/env")}, 10*time.Second, env.Map(m)).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ans.Text, "s3cr3t") {
		t.Errorf("a secret reached the agent:\n%s", ans.Text)
	}
	for _, want := range []string{"KEEP=kept", "ANTHROPIC_API_KEY=login-key", "PATH=/usr/bin:/bin"} {
		if !strings.Contains(ans.Text, want) {
			t.Errorf("%s did not reach the agent:\n%s", want, ans.Text)
		}
	}
	if strings.Contains(ans.Text, "/the/repo") || strings.Contains(ans.Text, "OLDPWD") {
		t.Errorf("the repository's folder reached the agent:\n%s", ans.Text)
	}
}

// With the Env's PATH empty, or without one, the agent named by a bare name is not found
// (the process's PATH is not a fallback); an absolute path still runs.
func TestAttackMapWithoutPATH(t *testing.T) {
	name := "yugao-nopath-agent"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho ran\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, e := range []env.Env{env.Map(nil), env.Map(map[string]string{"PATH": ""})} {
		if _, err := NewCommand([]string{name}, 5*time.Second, e).Ask(context.Background(), ""); err == nil {
			t.Error("found in the process's PATH")
		}
	}
	ans, err := NewCommand([]string{filepath.Join(bin, name)}, 5*time.Second, env.Map(nil)).Ask(context.Background(), "")
	if err != nil || strings.TrimSpace(ans.Text) != "ran" {
		t.Fatalf("absolute: %q, %v", ans.Text, err)
	}
}

// Relative spellings of the program are not run from the folder yugao was started in:
// "./agent", "../x/agent", "sub/agent" are read from the agent's own empty folder (so they
// are not found / do not start), whatever the Env's PATH.
func TestAttackMapRelativeNames(t *testing.T) {
	cwd := t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	body := []byte("#!/bin/sh\ntouch " + ran + "\necho here\n")
	if err := os.MkdirAll(filepath.Join(cwd, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"agent", "sub/agent"} {
		if err := os.WriteFile(filepath.Join(cwd, p), body, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(cwd, "sub"))
	e := env.Map(map[string]string{"PATH": "/usr/bin:/bin"})
	for _, name := range []string{"./agent", "../agent", "agent", "./sub/agent", "../sub/agent"} {
		if ans, err := NewCommand([]string{name}, 5*time.Second, e).Ask(context.Background(), ""); err == nil {
			t.Errorf("%q ran: %q", name, ans.Text)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("a program of the folder yugao started in ran")
	}
}
