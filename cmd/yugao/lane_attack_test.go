package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
)

// Attacks on the root's --lane and YUGAO_LANE (#221, openspec/changes/archive/2026-12-19-approval-lane
// design.md 3.3, 9 章 の 2・8).

// The lane's bound is 64 bytes: 65 is refused with exit code 2 by every command that takes
// it, a command that does not take --lane refuses even a good one, and the refusal comes
// before the command does anything (out stays empty).
func TestAttackLaneBoundsAtEveryMarkedCommand(t *testing.T) {
	t.Setenv("YUGAO_LANE", "")
	long := strings.Repeat("a", 65)
	for _, cmd := range [][]string{
		{"review", "request"},
		{"review", "describe", "--title", "t"},
		{"review", "propose", "--event", "COMMENT"},
		{"approval", "group", "--file", "-"},
		{"approval", "list"},
		{"mcp"},
	} {
		for _, bad := range []string{long, "a b", "-x", "_x", ".", "..", "a/b", " prj", "prj ", "prj\n", "\x1b[31m", "ｐｒｊ", "%2e", "a\x00b"} {
			args := append(append([]string{}, cmd...), "--lane", bad)
			out, _, err := run(t, args...)
			if cli.ExitCode(err) != 2 || out != "" {
				t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
			}
			// The same after = : --lane=<v>.
			args = append(append([]string{}, cmd...), "--lane="+bad)
			if _, _, err := run(t, args...); cli.ExitCode(err) != 2 {
				t.Errorf("%v: code %d (%v)", args, cli.ExitCode(err), err)
			}
		}
	}
}

// The error text never carries the raw value to the terminal (a control character in it).
func TestAttackLaneErrorTextIsWashed(t *testing.T) {
	t.Setenv("YUGAO_LANE", "")
	_, _, err := run(t, "review", "request", "--lane", "\x1b[2J‮"+strings.Repeat("z", 500))
	if cli.ExitCode(err) != 2 || err == nil {
		t.Fatalf("code %d, %v", cli.ExitCode(err), err)
	}
	if strings.ContainsAny(err.Error(), "\x1b‮") {
		t.Errorf("a control character in the error: %q", err.Error())
	}
	if len(err.Error()) > 400 {
		t.Errorf("the value is not clipped: %d bytes", len(err.Error()))
	}
	t.Setenv("YUGAO_LANE", "\x1b[2J‮"+strings.Repeat("z", 500))
	_, _, err = run(t, "review", "request")
	if cli.ExitCode(err) != 2 || err == nil || strings.ContainsAny(err.Error(), "\x1b‮") || len(err.Error()) > 400 {
		t.Errorf("YUGAO_LANE: code %d, %q", cli.ExitCode(err), err)
	}
}

// Every command that does not take the lane refuses --lane with exit code 2 (the web and
// the readers included), and a refused --lane is refused even with an empty value: it was
// given. (The root, tui and tui open take it since stage 2: the TUI's lane; web open since
// stage 3: the list narrowed, TestWebOpenLane.)
func TestAttackLaneRefusedWhereItMeansNothing(t *testing.T) {
	t.Setenv("YUGAO_LANE", "")
	for _, args := range [][]string{
		{"status", "--lane", "x"},
		{"status", "--lane="},
		{"web", "--lane", "x"},
		{"thread", "list", "--lane", "x"},
		{"events", "--lane", "x"},
		{"review", "start", "--lane", "x"},
		{"approval", "show", "--lane", "x"},
		{"version", "--lane", "-x"},
	} {
		out, _, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" {
			t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
		}
	}
}

// YUGAO_LANE of a form not accepted does not stop a command that does not read it (a
// folder with direnv's value still opens the TUI, shows the status, lists approvals), and
// the flag given to a command that reads it wins over a bad YUGAO_LANE, but a bad flag
// still stops it.
func TestAttackYugaoLaneOnlyWhereRead(t *testing.T) {
	t.Setenv("YUGAO_LANE", "-x")
	for _, args := range [][]string{
		{"version"}, {"status"}, {"approval", "list"}, {"approval", "show"}, {"events"}, {"thread", "list"},
	} {
		_, _, err := run(t, args...)
		if err != nil && strings.Contains(err.Error(), "YUGAO_LANE") {
			t.Errorf("%v read YUGAO_LANE: %v", args, err)
		}
	}
	// --lane given: YUGAO_LANE is not looked at, so the bad env does not stop it ("" is
	// given, so no lane and no env either).
	for _, args := range [][]string{
		{"review", "request", "--lane", ""},
		{"review", "request", "--lane", "ok"},
		{"approval", "group", "--file", "-", "--lane", "ok"},
	} {
		_, _, err := run(t, args...)
		if err != nil && strings.Contains(err.Error(), "YUGAO_LANE") {
			t.Errorf("%v: the flag did not win over YUGAO_LANE: %v", args, err)
		}
	}
	// An empty YUGAO_LANE is none.
	t.Setenv("YUGAO_LANE", "")
	_, _, err := run(t, "review", "request")
	if err != nil && strings.Contains(err.Error(), "YUGAO_LANE") {
		t.Errorf("empty YUGAO_LANE: %v", err)
	}
	// YUGAO_LANE at the bound: 64 goes, 65 stops, for a command that reads it.
	t.Setenv("YUGAO_LANE", strings.Repeat("a", 64))
	if _, _, err := run(t, "review", "request"); err != nil && strings.Contains(err.Error(), "YUGAO_LANE") {
		t.Errorf("64 bytes: %v", err)
	}
	t.Setenv("YUGAO_LANE", strings.Repeat("a", 65))
	if _, _, err := run(t, "review", "request"); cli.ExitCode(err) != 2 {
		t.Errorf("65 bytes: code %d, %v", cli.ExitCode(err), err)
	}
	// approval list does not read YUGAO_LANE even when it is good (it would narrow).
	t.Setenv("YUGAO_LANE", "abc")
	if _, _, err := run(t, "approval", "list", "--lane", "!"); cli.ExitCode(err) != 2 {
		t.Errorf("approval list bad flag: code %d", cli.ExitCode(err))
	}
}
