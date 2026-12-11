//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/env"
)

type doneMsg struct{ err error }

// The editor is found in the Env's PATH only: an editor in the current folder (through "."
// or an empty or relative element) is not started, and neither is one only the process's
// PATH has. The failure is told through done, not run.
func TestAttackEditorRunnerNotFound(t *testing.T) {
	cwd := t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(filepath.Join(cwd, "ed"), []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	only := t.TempDir()
	if err := os.WriteFile(filepath.Join(only, "ed"), []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", only+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(cwd)
	sep := string(os.PathListSeparator)
	for _, p := range []string{".", sep + "/nonexistent", "./", t.TempDir()} {
		e := env.Map(map[string]string{"PATH": p, "EDITOR": "ed"})
		cmd := editorRunner("", e)("/tmp/file", func(err error) tea.Msg { return doneMsg{err} })
		msg := cmd()
		d, ok := msg.(doneMsg)
		if !ok || d.err == nil {
			t.Errorf("PATH %q: msg %#v, want the failure through done", p, msg)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("an editor ran that the Env's PATH does not hold")
	}
}

// With the editor in the Env's PATH a command is made (not the failure), whatever the
// process's PATH is.
func TestAttackEditorRunnerFound(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ed"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	e := env.Map(map[string]string{"PATH": bin, "VISUAL": "ed -w"})
	cmd := editorRunner("", e)("/tmp/file", func(err error) tea.Msg { return doneMsg{err} })
	if cmd == nil {
		t.Fatal("no command")
	}
}
