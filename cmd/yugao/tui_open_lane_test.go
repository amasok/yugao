//go:build linux || darwin

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao tui open --approvals` and --lane (#221, approval-lane design-ui.md 2.1,
// design-rename.md 6 章).

// --approvals-lane alone gives section 4 narrowed to it; --approvals alone, not narrowed.
// A TUI started inside another repository takes it too (it names no repository).
func TestTUIOpenApprovals(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	if _, errOut, code := runTUIOpen(t, e, "--approvals-lane", "prj-a"); code != 0 || !strings.Contains(errOut, "の承認待ちを開きました") {
		t.Fatalf("--approvals-lane: %d %q", code, errOut)
	}
	if _, _, code := runTUIOpen(t, e, "--approvals"); code != 0 {
		t.Fatalf("--approvals: %d", code)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	want := []tuiopen.Place{{Approvals: true, ApprovalsLane: "prj-a"}, {Approvals: true}}
	if len(d.places) != 2 || d.places[0] != want[0] || d.places[1] != want[1] {
		t.Errorf("given %+v", d.places)
	}
}

// --approvals with a place or --approval, a lane of a wrong form, --list with them: 2,
// nothing given.
func TestTUIOpenApprovalsForms(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	for _, args := range [][]string{
		{"--approvals", "acme/api#1"}, {"--approvals-lane", "prj-a", "acme/api#1"}, {"--approvals", "--approval"},
		{"--approvals-lane", "../x"}, {"--approvals-lane=-x"}, {"--approvals-lane", ".x"}, {"--approvals-lane", "a\x1b[31m"},
		{"--approvals-lane", strings.Repeat("l", 65)}, {"--list", "--approvals"}, {"--list", "--approvals-lane", "prj-a"},
		{"--lane", "a b", "--approvals"},
	} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" || errOut == "" || strings.Contains(errOut, "\x1b") {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.places) != 0 {
		t.Errorf("given %+v", d.places)
	}
}

// --lane: the socket and lock are l-<key>, the answer's lane and chosen_by are lane's, and
// one of no such lane is not running with that lane.
func TestTUIOpenByLane(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "prj-a", true, d)
	dir := tuiopen.Dir(xdg.StateDir(e))
	for _, f := range []string{"l-" + tuiopen.LaneKey("prj-a") + ".sock", "l-" + tuiopen.LaneKey("prj-a") + ".lock"} {
		if _, err := os.Lstat(filepath.Join(dir, f)); err != nil {
			t.Errorf("no %s: %v", f, err)
		}
	}
	out, _, code := runTUIOpen(t, e, "--lane", "prj-a", "--json", "acme/api:x")
	var got readmodel.TUIOpened
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.V != 1 || got.Lane != "prj-a" || got.ChosenBy != "lane" ||
		got.TUI == nil || got.TUI.Lane != "prj-a" || !strings.Contains(out, `"lane":"prj-a"`) || strings.Contains(out, `"name"`) {
		t.Errorf("by lane: %d %s", code, out)
	}
	out, _, code = runTUIOpen(t, e, "--lane", "prj-b", "--json", "acme/api:x")
	if code != 3 || strings.TrimSpace(out) != `{"v":1,"delivered":false,"reason":"not_running","lane":"prj-b","candidates":0}` {
		t.Errorf("no such lane: %d %s", code, out)
	}
	// --lane chooses the TUI, --approvals-lane narrows: both together.
	if _, _, code := runTUIOpen(t, e, "--lane", "prj-a", "--approvals-lane", "prj-c"); code != 0 {
		t.Errorf("--lane with --approvals-lane: %d", code)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.places); n != 2 || d.places[1] != (tuiopen.Place{Approvals: true, ApprovalsLane: "prj-c"}) {
		t.Errorf("given %+v", d.places)
	}
}
