//go:build unix

package agentask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tests of asagao's internal/agentask/command_unix_test.go, for yugao (design-entry.md
// 10 章 段 1).

// script writes a small shell script (the fake agent) and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCommandEchoesStdin(t *testing.T) {
	a := NewCommand([]string{script(t, "cat")}, 10*time.Second)
	ans, err := a.Ask(context.Background(), "質問\nです\t$(rm -rf /) `x` ; | &")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Text != "質問\nです\t$(rm -rf /) `x` ; | &" || ans.Truncated {
		t.Fatalf("answer = %+v", ans)
	}
}

// The text is only on the standard input: the arguments are the settings' alone.
func TestCommandArgsAreSettings(t *testing.T) {
	a := NewCommand([]string{script(t, `printf '%s|' "$#" "$@"`), "-p", ""}, 10*time.Second)
	ans, err := a.Ask(context.Background(), "--dangerous")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Text != "2|-p||" {
		t.Fatalf("args = %q", ans.Text)
	}
}

// PWD is the empty working folder, not the folder yugao was started in; OLDPWD is gone.
func TestCommandPWD(t *testing.T) {
	t.Setenv("PWD", "/started/here")
	t.Setenv("OLDPWD", "/before")
	a := NewCommand([]string{script(t, `printf '%s|%s|%s|%s\n' "$PWD" "$(/bin/pwd -P)" "$(ls -A | wc -l | tr -d ' ')" "${OLDPWD-unset}"`)}, 10*time.Second)
	ans, err := a.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.TrimSpace(ans.Text), "|")
	if len(parts) != 4 {
		t.Fatalf("answer %q", ans.Text)
	}
	// (pwd -P resolves the temporary folder's symbolic links, as /var -> /private/var)
	if !strings.HasPrefix(filepath.Base(parts[0]), "yugao-ask-") || !strings.HasSuffix(parts[1], parts[0][strings.Index(parts[0][1:], "/")+1:]) || parts[2] != "0" || parts[3] != "unset" {
		t.Fatalf("PWD|pwd|entries|OLDPWD = %q", ans.Text)
	}
	if _, err := os.Stat(parts[0]); !os.IsNotExist(err) {
		t.Errorf("the working folder %s is left: %v", parts[0], err)
	}
}

func TestCommandEnvWithoutTokens(t *testing.T) {
	t.Setenv("GH_TOKEN", "g")
	t.Setenv("GITHUB_TOKEN", "g")
	t.Setenv("GH_ENTERPRISE_TOKEN", "g")
	t.Setenv("GITHUB_ENTERPRISE_TOKEN", "g")
	t.Setenv("YUGAO_X", "y")
	t.Setenv("yugao_lower", "y")
	t.Setenv("ASAGAO_X", "x")
	t.Setenv("ASANA_TOKEN", "a")
	t.Setenv("OP_SESSION_abc", "o")
	a := NewCommand([]string{script(t, "env")}, 10*time.Second)
	ans, err := a.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "GH_ENTERPRISE_TOKEN=", "GITHUB_ENTERPRISE_TOKEN=", "YUGAO_X=", "yugao_lower=", "ASAGAO_X=", "ASANA_TOKEN=", "OP_SESSION_abc="} {
		if strings.Contains(ans.Text, "\n"+k) || strings.HasPrefix(ans.Text, k) {
			t.Errorf("%s reached the agent", k)
		}
	}
	for _, k := range []string{"PATH=", "HOME="} {
		if !strings.Contains(ans.Text, k) {
			t.Errorf("%s did not reach the agent", k)
		}
	}
}

func TestCommandTimeoutStopsGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	a := &command{argv: []string{script(t, "sleep 60 & echo $! > "+pidFile+"; wait")}, timeout: 2 * time.Second, grace: time.Second}
	_, err := a.Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Fatalf("err = %v", err)
	}
	b, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("pid %q", b)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the grandchild %d is left: %v", pid, err)
	}
}

func TestCommandCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &command{argv: []string{script(t, "sleep 60")}, timeout: time.Minute, grace: time.Second}
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := a.Ask(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("took too long to stop")
	}
}

func TestCommandTruncatesAndCleans(t *testing.T) {
	a := NewCommand([]string{script(t, `printf '\033]8;;http://x\033\\link\033[31m red\n'; yes あいう | head -c 200000`)}, 10*time.Second)
	ans, err := a.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Truncated || len(ans.Text) > MaxAnswer {
		t.Fatalf("truncated=%v len=%d", ans.Truncated, len(ans.Text))
	}
	if strings.ContainsRune(ans.Text, 0x1b) || strings.ContainsRune(ans.Text, '�') {
		t.Fatal("control characters or a cut character are left")
	}
}

func TestCommandFailure(t *testing.T) {
	a := NewCommand([]string{script(t, "echo boom >&2; exit 3")}, 10*time.Second)
	_, err := a.Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "終わりの状態 3") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if _, err := NewCommand([]string{script(t, "true")}, 10*time.Second).Ask(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "空") {
		t.Fatalf("empty answer: %v", err)
	}
	if _, err := NewCommand([]string{"yugao-no-such-agent-command"}, 10*time.Second).Ask(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "見つかりません") {
		t.Fatalf("not found: %v", err)
	}
}
