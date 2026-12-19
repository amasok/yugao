//go:build linux || darwin

package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tuiopen"
)

// Attacks on `yugao tui open --approvals [--approvals-lane]` (#221, approval-lane
// design-ui.md 2.1): its forms are 2, nothing given, one line of error on the standard
// error even though the command is SilenceErrors.

func TestAttackTUIOpenApprovalsForms(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "prj-a", true, d)
	pid := strconv.Itoa(os.Getpid())
	for _, args := range [][]string{
		{"--approvals=false"},                                   // no place at all
		{"--approvals-lane="},                                   // an empty lane is no --approvals
		{"--approvals=false", "--approvals-lane="},              // the same
		{"--approvals", "--approval", "--approvals-lane", "a"},  // approval with it
		{"--approvals", "--lane", "prj-a", "--to", pid},         // lane and to
		{"--approvals", "--to", "-1"},                           // a pid below 0
		{"--approvals", "--approvals-lane", "a", "acme/api:x"},  // a place with it
		{"--approvals-lane", "a", "--list"},                     // list with it
		{"--approvals-lane", "-"},                               // - is lane:'s, not a lane
		{"--approvals-lane", "a", "--approvals-lane", "../b"},   // the last one counts
		{"--approvals-lane", "a\nb"},                            // a newline
		{"--approvals-lane", "\x7f"},                            // DEL
		{"--approvals-lane", "ｐrj"},                             // full width
		{"--approvals-lane", strings.Repeat("l", 65), "--json"}, // too long, with --json
		{"--approvals", "--approval", "--json"},                 // forms in --json: still 2
	} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" || strings.Count(strings.TrimSuffix(errOut, "\n"), "\n") != 0 || errOut == "" ||
			strings.ContainsAny(errOut, "\x1b\x07\x7f") {
			t.Errorf("%q: code %d out %q err %q", args, code, out, errOut)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.places) != 0 {
		t.Errorf("given %+v", d.places)
	}
}

// --approvals gives section 4 to the TUI of --to, narrowed by the lane's own flag: the three
// choices of a TUI (--lane, --to, any) and --json say what was chosen.
func TestAttackTUIOpenApprovalsChosen(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	out, _, code := runTUIOpen(t, e, "--approvals", "--json", "--to", strconv.Itoa(os.Getpid()))
	var got readmodel.TUIOpened
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || !got.Delivered || got.State != "opened" || got.ChosenBy == "" {
		t.Fatalf("--to: %d %s", code, out)
	}
	// A pid that is not running: not running (3), nothing given.
	if _, _, code := runTUIOpen(t, e, "--approvals", "--to", "2147483646"); code != 3 {
		t.Errorf("no such pid: %d", code)
	}
	// No TUI of the lane: 3, with the lane in --json, not the approvals lane.
	out, _, code = runTUIOpen(t, e, "--approvals-lane", "prj-a", "--lane", "prj-z", "--json")
	got = readmodel.TUIOpened{}
	if code != 3 || json.Unmarshal([]byte(out), &got) != nil || got.Reason != "not_running" || got.Lane != "prj-z" {
		t.Errorf("--lane of none: %d %s", code, out)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.places) != 1 || d.places[0] != (tuiopen.Place{Approvals: true}) {
		t.Errorf("given %+v", d.places)
	}
}

// The TUI's refusals of section 4 are 2 too (off, too many, bad target), --json included.
func TestAttackTUIOpenApprovalsRefused(t *testing.T) {
	t.Parallel()
	for _, mark := range []string{tuiopen.RefOff, tuiopen.RefTooMany, tuiopen.RefBadTarget, tuiopen.RefBadRequest} {
		e := tuiOpenEnv(t)
		atServe(t, e, "r", true, &atDesk{refusal: mark})
		out, errOut, code := runTUIOpen(t, e, "--lane", "r", "--approvals-lane", "prj-a", "--json")
		var got readmodel.TUIOpened
		if code != 2 || json.Unmarshal([]byte(out), &got) != nil || got.Delivered || got.Reason != "refused" || got.Detail != strings.ReplaceAll(mark, " ", "_") || errOut != "" {
			t.Errorf("%s: %d %s %q", mark, code, out, errOut)
		}
	}
}
