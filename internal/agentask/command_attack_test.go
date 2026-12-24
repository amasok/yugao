//go:build unix

package agentask

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// The attack tests of Issue #35 stage 1 (design-command.md), ported from asagao's
// internal/agentask/command_attack_test.go: the fake agents are small shell scripts.

func attackCmd(argv []string, timeout time.Duration) *command {
	return &command{argv: argv, timeout: timeout, grace: 700 * time.Millisecond, env: env.OS()}
}

func readPid(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("pid %q", b)
	}
	return pid
}

// mustBeGone fails unless the process pid is gone. A grandchild that was killed belongs to init
// (launchd) once its parent has ended, and stays visible to kill(pid, 0) until init reaps it; on
// a busy machine that takes a moment. A process that was not killed (the sleep 60 of the tests)
// is still there when the wait ends, so the wait only covers the reaping.
func mustBeGone(t *testing.T, pid int) {
	t.Helper()
	const reapWait = 10 * time.Second // well under the sleep 60
	var err error
	start := time.Now()
	await.Poll(func() bool {
		err = syscall.Kill(pid, 0)
		return errors.Is(err, syscall.ESRCH) || time.Since(start) > reapWait
	})
	if !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("process %d is left behind after %v: %v", pid, reapWait, err)
	}
}

func TestAttackTimeoutKillsTermIgnoringGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "trap '' TERM\n(trap '' TERM; exec sleep 60) &\necho $! > " + pidFile + "\nwhile :; do sleep 1; done"
	c := attackCmd([]string{script(t, body)}, 2*time.Second)
	start := time.Now()
	_, err := c.Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Fatalf("err = %v", err)
	}
	mustBeGone(t, readPid(t, pidFile))
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestAttackCancelKillsTermIgnoringGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "trap '' TERM\n(trap '' TERM; exec sleep 60) &\necho $! > " + pidFile + "\nwhile :; do sleep 1; done"
	ctx, cancel := context.WithCancel(context.Background())
	c := attackCmd([]string{script(t, body)}, time.Minute)
	go func() {
		await.Poll(func() bool {
			b, err := os.ReadFile(pidFile)
			return err == nil && strings.TrimSpace(string(b)) != ""
		})
		cancel()
	}()
	_, err := c.Ask(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	mustBeGone(t, readPid(t, pidFile))
}

func TestAttackCancelledBeforeStartRunsNothing(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := attackCmd([]string{script(t, "touch "+marker+"; echo hi")}, time.Minute)
	if _, err := c.Ask(ctx, "q"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	// Ask returns once the command's group is stopped: nothing makes the marker after it.
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the command was run")
	}
	// Nor was it begun and stopped at once: it does not come to make its folder.
	t.Setenv("TMPDIR", filepath.Join(filepath.Dir(marker), "none"))
	if _, err := c.Ask(ctx, "q"); !errors.Is(err, context.Canceled) {
		t.Fatalf("begun: err = %v", err)
	}
}

func TestAttackOverflowStopsGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "(trap '' TERM; exec sleep 60) >/dev/null 2>&1 &\necho $! > " + pidFile + "\nyes xxxxxxxxx | head -c 300000\nsleep 60"
	c := attackCmd([]string{script(t, body)}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Truncated || len(ans.Text) > MaxAnswer || len(ans.Text) < MaxAnswer-8 {
		t.Fatalf("truncated=%v len=%d", ans.Truncated, len(ans.Text))
	}
	mustBeGone(t, readPid(t, pidFile))
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestAttackNormalEndWithGrandchildHoldingOutput(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	c := attackCmd([]string{script(t, "sleep 60 &\necho $! > "+pidFile+"\necho answer\nexit 0")}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(ans.Text) != "answer" {
		t.Fatalf("answer %q", ans.Text)
	}
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Errorf("took %v: waited for the grandchild", d)
	}
	mustBeGone(t, readPid(t, pidFile))
}

func TestAttackSilentGrandchildKilledAfterEnd(t *testing.T) {
	for _, exit := range []string{"0", "3"} {
		pidFile := filepath.Join(t.TempDir(), "pid")
		body := "sleep 60 >/dev/null 2>&1 </dev/null &\necho $! > " + pidFile + "\necho answer\nexit " + exit
		_, _ = attackCmd([]string{script(t, body)}, time.Minute).Ask(context.Background(), "")
		mustBeGone(t, readPid(t, pidFile))
	}
}

func TestAttackEscapedHolderDoesNotBlock(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("no perl to start a new session with")
	}
	c := attackCmd([]string{script(t, "perl -MPOSIX -e 'POSIX::setsid(); sleep 3' &\necho answer\nexit 0")}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(ans.Text) != "answer" {
		t.Fatalf("answer %q", ans.Text)
	}
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Errorf("took %v", d)
	}
}

func TestAttackLargeInput(t *testing.T) {
	big := strings.Repeat("あいう\n", 200<<10/10)
	ans, err := attackCmd([]string{script(t, "echo hi")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != "hi" {
		t.Fatalf("unread: %q %v", ans.Text, err)
	}
	ans, err = attackCmd([]string{script(t, "cat | wc -c")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != strconv.Itoa(len(big)) {
		t.Fatalf("read: %q (want %d) %v", ans.Text, len(big), err)
	}
	ans, err = attackCmd([]string{script(t, "head -c 10 >/dev/null; sleep 0.3; echo done")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != "done" {
		t.Fatalf("partly read: %q %v", ans.Text, err)
	}
}

// The tokens of yugao, asagao, Asana, 1Password and GitHub do not reach the command;
// ordinary variables do.
func TestAttackEnvAllNames(t *testing.T) {
	dropped := []string{"YUGAO_TOKEN", "YUGAO_X", "yugao_lower", "ASANA_ACCESS_TOKEN", "ASANA_CLIENT_ID", "ASAGAO_TOKEN", "ASAGAO_X",
		"OP_SESSION_my", "OP_SERVICE_ACCOUNT_TOKEN", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "asana_lower",
		// Tokens under other names (asagao #183).
		"GITHUB_PERSONAL_ACCESS_TOKEN", "github_pat_lower_token", "GITLAB_PAT", "NPM_TOKEN", "AWS_SESSION_TOKEN",
		"AWS_SECRET_ACCESS_KEY", "AWS_ACCESS_KEY", "STRIPE_API_KEY", "SENTRY_APIKEY", "CLIENT_SECRET", "DB_PASSWORD",
		"FTP_PASSWD", "GITHUB_APP_PRIVATE_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "TOKEN", "API_KEY", "PAT",
		// Keys, auth and the ssh-agent socket (#78).
		"GPG_KEY", "NPM_AUTH", "SSH_AUTH_SOCK"}
	// The agents' own logins are left, or a command that logs in by environment could not answer.
	kept := []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "GEMINI_API_KEY",
		"GITHUB_ACTIONS", "ASANA", "MY_ASANA_X", "MY_YUGAO_X", "GH_HOST", "LANG_X", "TOKEN_DIR", "PATH_X", "KEYBOARD", "AUTHOR",
		"CLAUDE_CODE_SKIP_BEDROCK_AUTH", "CLAUDE_CODE_SKIP_VERTEX_AUTH", "CLAUDE_CODE_SKIP_FOUNDRY_AUTH"}
	for _, k := range append(append([]string{}, dropped...), kept...) {
		t.Setenv(k, "secretvalue")
	}
	ans, err := attackCmd([]string{script(t, "env")}, 10*time.Second).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, l := range strings.Split(ans.Text, "\n") {
		k, _, _ := strings.Cut(l, "=")
		have[k] = true
	}
	for _, k := range dropped {
		if have[k] {
			t.Errorf("%s reached the command", k)
		}
	}
	for _, k := range append(kept, "PATH", "HOME") {
		if !have[k] {
			t.Errorf("%s did not reach the command", k)
		}
	}
}

func TestAttackWorkDirIsEmptyAndRemoved(t *testing.T) {
	c := attackCmd([]string{script(t, "pwd -P; ls -A | wc -l; touch leftover")}, 10*time.Second)
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(ans.Text)
	if len(lines) != 2 || lines[1] != "0" {
		t.Fatalf("pwd and file count: %q", ans.Text)
	}
	if !strings.HasPrefix(filepath.Base(lines[0]), "yugao-ask-") {
		t.Errorf("folder %q", lines[0])
	}
	if _, err := os.Stat(lines[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder is left: %v", err)
	}
}

func TestAttackWorkDirRemovedAfterTimeout(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	_, err := attackCmd([]string{script(t, "touch leftover; sleep 30")}, 300*time.Millisecond).Ask(context.Background(), "")
	if err == nil {
		t.Fatal("no error")
	}
	left, _ := filepath.Glob(filepath.Join(tmp, "yugao-ask-*"))
	if len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestAttackTruncateNeverCutsCharacter(t *testing.T) {
	for pad := 0; pad < 4; pad++ {
		for _, ch := range []string{"あ", "😀", "é"} {
			data := strings.Repeat("x", pad) + strings.Repeat(ch, 40000)
			f := filepath.Join(t.TempDir(), "out")
			if err := os.WriteFile(f, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			ans, err := attackCmd([]string{script(t, "cat "+f)}, 20*time.Second).Ask(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			if !ans.Truncated || len(ans.Text) > MaxAnswer || !utf8.ValidString(ans.Text) || strings.ContainsRune(ans.Text, utf8.RuneError) {
				t.Errorf("pad=%d %q: truncated=%v len=%d valid=%v", pad, ch, ans.Truncated, len(ans.Text), utf8.ValidString(ans.Text))
			}
			if !strings.HasPrefix(data, ans.Text) {
				t.Errorf("pad=%d %q: the answer is not the head of the output", pad, ch)
			}
			if len(ans.Text) < MaxAnswer-utf8.UTFMax {
				t.Errorf("pad=%d %q: cut too early (%d)", pad, ch, len(ans.Text))
			}
		}
	}
}

func TestAttackTruncateBoundary(t *testing.T) {
	for _, tc := range []struct {
		n    int
		trun bool
	}{{MaxAnswer - 1, false}, {MaxAnswer, false}, {MaxAnswer + 1, true}} {
		f := filepath.Join(t.TempDir(), "out")
		if err := os.WriteFile(f, []byte(strings.Repeat("a", tc.n)), 0o600); err != nil {
			t.Fatal(err)
		}
		ans, err := attackCmd([]string{script(t, "cat "+f)}, 20*time.Second).Ask(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if ans.Truncated != tc.trun || len(ans.Text) != min(tc.n, MaxAnswer) {
			t.Errorf("n=%d: truncated=%v len=%d", tc.n, ans.Truncated, len(ans.Text))
		}
	}
}

func controlsLeft(s string) []rune {
	var bad []rune
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == 0x1b {
			bad = append(bad, r)
		}
	}
	return bad
}

func TestAttackAnswerIsTerminalSafe(t *testing.T) {
	body := `printf 'a\033[31mred\033[0m\n'
printf '\033]8;;http://evil.example/\033\\link\033]8;;\033\\\n'
printf '\033]0;title\007bell\007\n'
printf 'c1 \302\233 31m \302\235 x\n'
printf 'raw \233 \377\376 end\n'
printf 'cr\rnul\000nul\n'
printf 'tab\there\n'`
	ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if bad := controlsLeft(ans.Text); len(bad) > 0 {
		t.Errorf("controls left: %q in %q", bad, ans.Text)
	}
	if !utf8.ValidString(ans.Text) {
		t.Error("invalid UTF-8")
	}
	if !strings.Contains(ans.Text, "red") || !strings.Contains(ans.Text, "tab\there") {
		t.Errorf("the text itself is gone: %q", ans.Text)
	}
}

func TestAttackFailureShowsCleanStderrTail(t *testing.T) {
	body := `echo partial answer
i=1; while [ $i -le 100 ]; do echo "line $i" >&2; i=$((i+1)); done
printf 'bad \033[31mred\033]8;;x\033\\ \302\233 end\n' >&2
exit 7`
	ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "")
	if err == nil {
		t.Fatalf("no error, answer %q", ans.Text)
	}
	msg := err.Error()
	if !strings.Contains(msg, "終わりの状態 7") || !strings.Contains(msg, "line 100") || strings.Contains(msg, "line 50\n") {
		t.Errorf("message:\n%s", msg)
	}
	if bad := controlsLeft(msg); len(bad) > 0 {
		t.Errorf("controls in the error: %q", bad)
	}
	if n := strings.Count(msg, "\n"); n > 21 {
		t.Errorf("%d lines of the standard error", n)
	}
	if !utf8.ValidString(msg) {
		t.Error("invalid UTF-8 in the error")
	}
}

func TestAttackHugeStderr(t *testing.T) {
	body := "yes eeeeeeeeeeeeeeeeeeeeeeeee | head -c 500000 >&2; echo END >&2; exit 1"
	_, err := attackCmd([]string{script(t, body)}, 20*time.Second).Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "END") || len(err.Error()) > 8<<10 {
		n := 0
		if err != nil {
			n = len(err.Error())
		}
		t.Fatalf("err len %d: %v", n, err)
	}
}

func TestAttackKilledBySignal(t *testing.T) {
	_, err := attackCmd([]string{script(t, "kill -9 $$")}, 10*time.Second).Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "シグナル") {
		t.Fatalf("err = %v", err)
	}
}

func TestAttackEmptyAnswers(t *testing.T) {
	for _, body := range []string{"true", "printf '   \\n\\t\\n'", "printf '\\033\\007\\000'", "echo >&2 only stderr"} {
		ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || !strings.Contains(err.Error(), "空") {
			t.Errorf("%s: %q %v", body, ans.Text, err)
		}
	}
}

func TestAttackSbxStatuses(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		code int
		want string
	}{"125": {125, "sbx が動かせませんでした"}, "127": {127, "sandbox の中にそのコマンドがありません"}} {
		p := filepath.Join(dir, name, "sbx")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho oops >&2\nexit "+name+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := attackCmd([]string{p, "exec", "-i", "box", "claude"}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "oops") || !strings.Contains(err.Error(), "終わりの状態 "+name) {
			t.Errorf("sbx %s: %v", name, err)
		}
		_, err = attackCmd([]string{script(t, "exit "+name)}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || strings.Contains(err.Error(), "sbx") || strings.Contains(err.Error(), "sandbox") {
			t.Errorf("other command %s: %v", name, err)
		}
	}
}

func TestAttackCommandNotFound(t *testing.T) {
	for _, argv := range [][]string{{"no-such-command-yugao-xyz"}, {""}, nil, {filepath.Join(t.TempDir(), "missing")}} {
		if _, err := attackCmd(argv, time.Second).Ask(context.Background(), "q"); err == nil {
			t.Errorf("%q: no error", argv)
		}
	}
	if _, err := attackCmd([]string{"./agent.sh"}, time.Second).Ask(context.Background(), "q"); err == nil {
		t.Error("a relative path ran")
	}
}

func TestAttackConcurrentAsks(t *testing.T) {
	a := NewCommand([]string{script(t, "cat")}, 20*time.Second, env.OS())
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := strings.Repeat("q"+strconv.Itoa(i)+" ", 5000)
			ans, err := a.Ask(context.Background(), q)
			if err != nil || ans.Text != q {
				t.Errorf("ask %d: err=%v same=%v", i, err, ans.Text == q)
			}
		}()
	}
	wg.Wait()
}

func TestAttackTimeoutIsPrompt(t *testing.T) {
	start := time.Now()
	_, err := attackCmd([]string{script(t, "sleep 60")}, 200*time.Millisecond).Ask(context.Background(), "")
	if err == nil {
		t.Fatal("no error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
