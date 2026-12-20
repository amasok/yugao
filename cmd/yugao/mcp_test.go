package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// `yugao mcp --tool-prefix` (openspec/changes/archive/2026-12-15-mcp-tool-prefix design.md 1 章).

// mcpRepo is a repository to start yugao mcp in, made the current directory, with the
// settings in a temporary folder.
func mcpRepo(t *testing.T) *gitfixture.Repo {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	langEnv(t, "")
	t.Setenv("LANG", "ja_JP.UTF-8") // auto: Japanese, as the messages in these tests are
	return r
}

// runMCPToEnd runs yugao mcp with args on an input that ends at once: the server stops
// when it starts.
func runMCPToEnd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	pw.Close()
	old := os.Stdin
	os.Stdin = pr
	t.Cleanup(func() { os.Stdin = old; pr.Close() })
	type ran struct {
		stderr string
		err    error
	}
	done := make(chan ran, 1)
	go func() {
		_, stderr, err := run(t, append([]string{"mcp"}, args...)...)
		done <- ran{stderr, err}
	}()
	select {
	case r := <-done:
		return r.stderr, r.err
	case <-time.After(20 * time.Second):
		t.Fatal("yugao mcp did not stop at the end of its input")
		return "", nil
	}
}

// A prefix refused stops yugao mcp with exit code 1 before anything is opened: no
// .git/yugao is made.
func TestMCPToolPrefixRefused(t *testing.T) {
	r := mcpRepo(t)
	for _, v := range []string{" ", "yugao_ ", "Yugao_", "abcdefghijklmnopq", "yugao-", "yugao.", "ｙｕｇａｏ_", "yu\x1b[31mgao", "yu‮gao", "draft_"} {
		_, stderr, err := run(t, "mcp", "--tool-prefix", v)
		if err == nil || cli.ExitCode(err) != 1 {
			t.Errorf("%q: exit %d, %v", v, cli.ExitCode(err), err)
			continue
		}
		msg := i18n.Message(i18n.En, err)
		if !strings.HasPrefix(msg, "--tool-prefix ") {
			t.Errorf("%q: %q", v, msg)
		}
		for _, bad := range []string{"\x1b", "‮"} {
			if strings.Contains(msg+stderr, bad) {
				t.Errorf("%q: the control character is in %q %q", v, msg, stderr)
			}
		}
		if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q: .git/yugao was made (%v)", v, err)
		}
	}
	_, _, err := run(t, "mcp", "--tool-prefix", "draft_")
	if got, want := i18n.Message(i18n.En, err), `--tool-prefix "draft_": draft_reply would also be the name of draft_ + reply; choose another prefix`; got != want {
		t.Errorf("draft_: %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.Ja, err), `--tool-prefix "draft_": draft_ + reply が別の道具の名前 (draft_reply) になります。別の接頭辞にしてください`; got != want {
		t.Errorf("draft_ (ja): %q, want %q", got, want)
	}
	_, _, err = run(t, "mcp", "--tool-prefix", "Yugao-")
	if got, want := i18n.Message(i18n.En, err), `--tool-prefix "Yugao-": use only a-z, 0-9 and _, at most 16 characters`; got != want {
		t.Errorf("Yugao-: %q, want %q", got, want)
	}
}

// With a prefix the server starts and says its names on standard error, once; with ""
// it is as without the flag.
func TestMCPToolPrefixNotice(t *testing.T) {
	mcpRepo(t)
	stderr, err := runMCPToEnd(t, "--tool-prefix", "yugao_")
	if err != nil {
		t.Fatal(err)
	}
	want := "yugao mcp: 道具名は yugao_<道具> です (例: yugao_start_review)。許可 (allow・deny・ask) とフックの matcher を、この名前に書き直してください。\n"
	if stderr != want {
		t.Errorf("stderr %q, want %q", stderr, want)
	}
	for _, args := range [][]string{{"--tool-prefix", ""}, {"--tool-prefix="}, nil} {
		stderr, err := runMCPToEnd(t, args...)
		if err != nil || stderr != "" {
			t.Errorf("%q: %v, stderr %q", args, err, stderr)
		}
	}
	// The longest prefix allowed starts.
	if _, err := runMCPToEnd(t, "--tool-prefix", "abcdefghijklmnop"); err != nil {
		t.Errorf("16 characters: %v", err)
	}
}
