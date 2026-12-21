//go:build linux || darwin

package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/tuiopen"
)

// Combinations of --tab with the other flags: lane and to keep working, an odd value or
// a flag from the other forms ends with 2 and nothing given.
func TestTUIOpenTabCombos(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "prj", true, d)
	for _, args := range [][]string{
		{"--tab", "agent", "--approval", "--json", "acme/api:x"},
		{"--tab", "agent", "--approvals", "--approvals-lane", "prj", "acme/api:x"},
		{"--tab", "agent", "acme/api:x", "acme/api:y"},
		{"--tab", " agent", "acme/api:x"},
		{"--tab", "agent ", "acme/api:x"},
		{"--tab", "AGENT", "acme/api:x"},
		{"--tab", strings.Repeat("a", 5000), "acme/api:x"},
		{"--tab", "agent\n", "acme/api:x"},
		{"--tab", "agent", "x"},
		{"--tab", "agent", "acme/api#0"},
		{"--tab", "agent", "--lane", "prj", "--to", "1", "acme/api:x"},
	} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%.80q: %d %.80q %.80q", args, code, out, errOut)
		}
		if strings.Contains(errOut, strings.Repeat("a", 100)) {
			t.Errorf("the long value was echoed")
		}
	}
	d.mu.Lock()
	if len(d.places) != 0 {
		t.Errorf("given %+v", d.places)
	}
	d.mu.Unlock()

	if _, errOut, code := runTUIOpen(t, e, "--lane", "prj", "--tab", "agent", "acme/api#42"); code != 0 {
		t.Fatalf("lane: %d %q", code, errOut)
	}
	// Repeated --tab: the last one wins; a bad last one is refused.
	if _, _, code := runTUIOpen(t, e, "--tab", "agent", "--tab", "spec", "acme/api:x"); code != 2 {
		t.Errorf("repeated: %d", code)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.places) != 1 || d.places[0] != (tuiopen.Place{Target: "acme/api#42", Tab: "agent"}) {
		t.Errorf("given %+v", d.places)
	}
}

// A TUI that answers bad request to a place with a tab is an old one: said as refused,
// exit code 2, and with --json its detail old_tui; without a tab it stays bad_request.
func TestTUIOpenTabOldTUI(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{refusal: tuiopen.RefBadRequest}
	atServe(t, e, "", true, d)
	out, errOut, code := runTUIOpen(t, e, "--json", "--tab", "agent", "acme/api:x")
	if code != 2 || !strings.Contains(out, `"detail":"old_tui"`) {
		t.Errorf("old: %d %q %q", code, out, errOut)
	}
	_, errOut, code = runTUIOpen(t, e, "--tab", "agent", "acme/api:x")
	if code != 2 || errOut == "" || !strings.Contains(errOut, "--tab") {
		t.Errorf("old, text: %d %q", code, errOut)
	}
	out, _, code = runTUIOpen(t, e, "--json", "acme/api:x")
	if code != 2 || strings.Contains(out, "old_tui") || !strings.Contains(out, `"detail":"bad_request"`) {
		t.Errorf("no tab: %d %q", code, out)
	}
}
