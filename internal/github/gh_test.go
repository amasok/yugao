package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// fakeGH is an Env whose PATH holds only a gh running script (sh): GHToken runs it. It
// writes its arguments to the returned file.
func fakeGH(t *testing.T, script string) (env.Env, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake gh is a shell script")
	}
	bin := t.TempDir()
	args := filepath.Join(t.TempDir(), "args")
	body := "#!/bin/sh\necho \"$@\" > " + args + "\n" + script
	testenv.WriteScript(t, filepath.Join(bin, "gh"), body)
	return env.Map(map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"), "YUGAO_GH_SEEN": "mine"}), args
}

func TestGHToken(t *testing.T) {
	t.Parallel()
	e, args := fakeGH(t, "echo gho_abc123\n")
	tok, err := GHToken(context.Background(), e)
	if err != nil || tok != "gho_abc123" {
		t.Fatalf("GHToken = %q, %v", tok, err)
	}
	b, _ := os.ReadFile(args)
	if got := strings.TrimSpace(string(b)); got != "auth token --hostname github.com" {
		t.Errorf("ran gh %q", got)
	}
}

// gh is found in the Env's PATH and given the Env's variables, not the process's
// (openspec/changes/archive/2026-12-14-test-env tasks.md 1.10).
func TestGHTokenReadsTheEnv(t *testing.T) {
	e, _ := fakeGH(t, "echo \"gho_${YUGAO_GH_SEEN}${YUGAO_GH_PROCESS}\"\n")
	t.Setenv("YUGAO_GH_PROCESS", "process")
	other, _ := fakeGH(t, "echo gho_other\n")
	t.Setenv("PATH", env.Get(other, "PATH"))
	tok, err := GHToken(context.Background(), e)
	if err != nil || tok != "gho_mine" {
		t.Fatalf("GHToken = %q, %v; want gho_mine", tok, err)
	}
	// gh only in the process's PATH is not found.
	if _, err := GHToken(context.Background(), env.Map(map[string]string{"PATH": t.TempDir()})); !errors.Is(err, ErrGHNotFound) {
		t.Fatalf("err = %v, want ErrGHNotFound", err)
	}
}

// gh missing, failing, or printing something that is not one token. Its output is never
// in the error; its error output is cut and made terminal-safe.
func TestGHTokenFailures(t *testing.T) {
	t.Parallel()
	if _, err := GHToken(context.Background(), env.Map(map[string]string{"PATH": t.TempDir()})); !errors.Is(err, ErrGHNotFound) {
		t.Errorf("not installed: %v", err)
	}
	for _, tc := range []struct {
		name          string
		script        string
		out           string
		want          error
		wantInMessage string
	}{
		{name: "empty", script: "echo\n", want: ErrGHOutput},
		{name: "two words", script: "echo gho_a gho_b\n", out: "gho_a gho_b", want: ErrGHOutput},
		{name: "two lines", script: "printf 'gho_a\\ngho_b\\n'\n", out: "gho_a", want: ErrGHOutput},
		{name: "too long", script: "head -c 5000 /dev/zero | tr '\\0' a\n", want: ErrGHOutput},
		{name: "control characters", script: "printf 'gho_\\033[2Ja'\n", want: ErrGHOutput},
		{name: "not logged in", script: "printf 'no oauth token found for github.com\\033]0;evil\\007\\n' >&2; exit 1\n", wantInMessage: "no oauth token found for github.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, _ := fakeGH(t, tc.script)
			tok, err := GHToken(context.Background(), e)
			if tok != "" || err == nil {
				t.Fatalf("GHToken = %q, %v", tok, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if tc.out != "" && strings.Contains(err.Error(), tc.out) {
				t.Errorf("gh's output is in the error: %v", err)
			}
			if tc.wantInMessage != "" {
				var ge *GHError
				if !errors.As(err, &ge) || !strings.Contains(ge.Message, tc.wantInMessage) || strings.ContainsAny(ge.Message, "\x1b\x07\n") {
					t.Errorf("err = %#v", err)
				}
			}
		})
	}
}

// gh that runs past its time limit is reported as timed out.
func TestGHTokenTimeout(t *testing.T) {
	t.Parallel()
	e, _ := fakeGH(t, "exec sleep 10\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := GHToken(ctx, e)
	var ge *GHError
	if !errors.As(err, &ge) || ge.Message != "timed out" {
		t.Fatalf("err = %v", err)
	}
	// With a context that never ends, gh is stopped by the time limit itself.
	start := time.Now()
	_, err = ghToken(context.Background(), e, 200*time.Millisecond)
	if !errors.As(err, &ge) || ge.Message != "timed out" {
		t.Fatalf("no deadline: err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("gh ran %v past its limit", d)
	}
}

// A long error output is cut to 200 characters.
func TestGHTokenLongError(t *testing.T) {
	t.Parallel()
	e, _ := fakeGH(t, "head -c 3000 /dev/zero | tr '\\0' e >&2; exit 1\n")
	_, err := GHToken(context.Background(), e)
	var ge *GHError
	if !errors.As(err, &ge) || len([]rune(ge.Message)) != 200 {
		t.Fatalf("err = %v", err)
	}
}

// The writer of gh's output: stdout past its cap fails, stderr past it is cut.
func TestCapped(t *testing.T) {
	strict := &capped{max: 4, strict: true}
	if _, err := strict.Write([]byte("abcde")); !errors.Is(err, errOutputTooLong) || !strict.over {
		t.Errorf("strict: %v", err)
	}
	loose := &capped{max: 4}
	if n, err := loose.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := loose.Write([]byte("defg")); n != 4 || err != nil || loose.buf.String() != "abcd" {
		t.Errorf("loose: %d %v %q", n, err, loose.buf.String())
	}
}
