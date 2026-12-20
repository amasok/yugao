package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// [keys] (openspec/changes/archive/2026-12-18-input-keys design.md 2 章): a mistake stops yugao tui before
// the screen opens, and changes nothing for yugao mcp and the CLI.

// keysRepo is a repository made the current directory, with config as config.toml.
func keysRepo(t *testing.T, config string) *gitfixture.Repo {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	langEnv(t, config)
	t.Setenv("LANG", "ja_JP.UTF-8") // auto: Japanese, as the messages below are
	return r
}

func TestTUIStopsOnKeysMistake(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{`input_save = "esc"`, `keys.input_save: "esc" cannot be used`},
		{`input_save = "g"`, `keys.input_save: "g" cannot be used`},
		{`save = "ctrl+x"`, `keys."save": unknown action`},
		{`input_save = []`, `keys.input_save: no key`},
		{`input_save = "shift+a"`, `keys.input_save: "shift+a" is not a key`},
		{`input_save = "ctrl+m"`, `keys.input_save: "ctrl+m" cannot be used`},
		{`input_save = 1`, `keys.input_save: want a key or a list of keys`},
		{`input_save = ["ctrl+x", 2]`, `keys.input_save: want a key or a list of keys`},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			r := keysRepo(t, "[keys]\n"+tc.keys+"\n")
			_, _, err := run(t, "tui")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("yugao tui: %v, want %s", err, tc.want)
			}
			if !strings.Contains(err.Error(), "config.toml") {
				t.Errorf("%v does not name the file", err)
			}
			// Stopped before the store was opened (made).
			if _, err := os.Stat(filepath.Join(r.Dir, ".git", "yugao")); err == nil {
				t.Error(".git/yugao was made")
			}
		})
	}
}

// Keys written right go on to the screen (here: no terminal, so the TUI asks for one).
func TestTUIGoesOnWithKeys(t *testing.T) {
	keysRepo(t, "[keys]\ninput_save = \"ctrl+x\"\ninput_preview = [\"ctrl+o\", \"f2\"]\n")
	_, _, err := run(t, "tui")
	if err == nil || !strings.Contains(err.Error(), "端末で開いて") {
		t.Fatalf("yugao tui: %v, want the refusal without a terminal", err)
	}
}

func TestMCPAndCLIIgnoreKeysMistake(t *testing.T) {
	keysRepo(t, "[keys]\ninput_save = \"esc\"\nsave = 1\n")
	if stderr, err := runMCPToEnd(t); err != nil || stderr != "" {
		t.Errorf("yugao mcp: %v, stderr %q", err, stderr)
	}
	if _, _, err := run(t, "status"); err != nil {
		t.Errorf("yugao status: %v", err)
	}
}
