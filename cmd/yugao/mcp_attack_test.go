package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/i18n"
)

// More on `yugao mcp --tool-prefix` (mcp_test.go has the refusals and the notice).

// A refused prefix is refused before the repository is looked at: outside any repository
// it is still the prefix that is refused, nothing is made in the folder or the settings,
// and standard error has no notice.
func TestAttackMCPToolPrefixRefusedOutsideRepo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	langEnv(t, "")
	for _, v := range []string{"A", "a b", "draft_", strings.Repeat("a", 17), "a\x1b[2J", "a‮b", "\n"} {
		_, stderr, err := run(t, "mcp", "--tool-prefix", v)
		if err == nil || cli.ExitCode(err) != 1 {
			t.Errorf("%q: exit %d, %v", v, cli.ExitCode(err), err)
			continue
		}
		if msg := i18n.Message(i18n.En, err); !strings.HasPrefix(msg, "--tool-prefix ") || strings.ContainsAny(msg, "\x1b‮\n") {
			t.Errorf("%q: %q", v, msg)
		}
		if strings.Contains(stderr, "道具名は") {
			t.Errorf("%q: the notice was printed: %q", v, stderr)
		}
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 0 {
		t.Errorf("folder not empty: %v %v", left, err)
	}
}

// The flag repeated: the last value is the one used, and a refused one anywhere stops
// the start even when a later one is fine ("draft_" is not the last).
func TestAttackMCPToolPrefixRepeated(t *testing.T) {
	mcpRepo(t)
	stderr, err := runMCPToEnd(t, "--tool-prefix", "yy_", "--tool-prefix", "zz_")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "zz_<道具>") || strings.Contains(stderr, "yy_") {
		t.Errorf("stderr %q", stderr)
	}
	stderr, err = runMCPToEnd(t, "--tool-prefix", "zz_", "--tool-prefix", "")
	if err != nil || stderr != "" {
		t.Errorf("the last is empty: %v %q", err, stderr)
	}
	_, _, err = run(t, "mcp", "--tool-prefix", "zz_", "--tool-prefix", "draft_")
	if err == nil {
		t.Error("draft_ last was let through")
	}
	// An argument after the flag is not a prefix.
	if _, _, err := run(t, "mcp", "--tool-prefix", "zz_", "extra"); err == nil {
		t.Error("an extra argument was let through")
	}
}

// The notice is in the language of the server (English), and is one line.
func TestAttackMCPToolPrefixNoticeEnglish(t *testing.T) {
	mcpRepo(t)
	t.Setenv("YUGAO_LANG", "en")
	stderr, err := runMCPToEnd(t, "--tool-prefix", "_")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "yugao mcp: tool names are _<tool> (e.g. _start_review). Rewrite the permission rules (allow, deny, ask) and the hooks' matchers for them.\n" {
		t.Errorf("stderr %q", stderr)
	}
}

// The refused prefix opens no store even when the repository has one to open.
func TestAttackMCPToolPrefixRefusedOpensNothing(t *testing.T) {
	r := mcpRepo(t)
	if _, _, err := run(t, "mcp", "--tool-prefix", "Bad"); err == nil {
		t.Fatal("refused value was let through")
	}
	for _, p := range []string{filepath.Join(r.Dir, ".git", "yugao"), filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao")} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was made (%v)", p, err)
		}
	}
}
