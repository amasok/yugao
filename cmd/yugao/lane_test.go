package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
)

// The root's --lane (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 3.3): only the marked
// commands take it; a value not of its form, given or in YUGAO_LANE for a command that
// reads it, stops the command with exit code 2 before it does anything. The commands that
// do not read YUGAO_LANE never look at it.
func TestLaneFlagIsRefusedWhereItMeansNothing(t *testing.T) {
	t.Setenv("YUGAO_LANE", "")
	for _, args := range [][]string{
		{"version", "--lane", "prj-a"},
		{"status", "--lane", "prj-a"},
		{"approval", "show", "--lane", "prj-a"},
		{"events", "--lane", "prj-a"},
		{"review", "start", "--title", "t", "--lane", "prj-a"},
	} {
		out, _, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" {
			t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
		}
	}
}

func TestLaneOfItsFormOnly(t *testing.T) {
	t.Setenv("YUGAO_LANE", "")
	for _, args := range [][]string{
		{"review", "request", "--lane", "-x"},
		{"review", "describe", "--title", "t", "--lane", "a b"},
		{"review", "propose", "--event", "COMMENT", "--lane", "a/b"},
		{"approval", "group", "--file", "-", "--lane", "."},
		{"approval", "list", "--lane", "\x1b[31m"},
		{"mcp", "--lane", strings.Repeat("a", 65)},
	} {
		out, _, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" {
			t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
		}
	}
}

func TestYugaoLaneIsReadOnlyWhereItIsUsed(t *testing.T) {
	t.Setenv("YUGAO_LANE", "-x")
	// A command that does not read it goes on.
	if out, _, err := run(t, "version"); err != nil || !strings.HasPrefix(out, "yugao version") {
		t.Errorf("version: %q, %v", out, err)
	}
	// One that reads it stops with 2, writing nothing.
	for _, args := range [][]string{{"review", "request"}, {"mcp"}, {"approval", "group", "--file", "-"}} {
		out, _, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" || !strings.Contains(err.Error(), "YUGAO_LANE") {
			t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
		}
	}
	// --lane wins over it.
	_, _, err := run(t, "approval", "list", "--lane", "-y")
	if cli.ExitCode(err) != 2 || !strings.Contains(err.Error(), "--lane") {
		t.Errorf("approval list: %v", err)
	}
}
