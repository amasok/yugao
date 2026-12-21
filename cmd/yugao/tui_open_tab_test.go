//go:build linux || darwin

package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/tuiopen"
)

// `yugao tui open --tab agent` (agent-watch design-status.md 12 章): the tab is given with
// a change or a pull request; another value, --approval, --approvals(-lane), --list or no
// place end with 2, nothing given.
func TestTUIOpenTab(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	for _, args := range [][]string{
		{"--tab", "spec", "acme/api:x"}, {"--tab", "Agent", "acme/api:x"}, {"--tab=", "acme/api:x"},
		{"--tab", "agent", "--approval", "acme/api:x"}, {"--tab", "agent", "--approvals"},
		{"--tab", "agent", "--approvals-lane", "prj-a"}, {"--tab", "agent"}, {"--list", "--tab", "agent"},
		{"--tab", "a\x1b[31m", "acme/api:x"},
	} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" || errOut == "" || strings.Contains(errOut, "\x1b") {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
	}
	d.mu.Lock()
	if len(d.places) != 0 {
		t.Errorf("given %+v", d.places)
	}
	d.mu.Unlock()

	for _, target := range []string{"acme/api:x", "acme/api#42"} {
		if _, errOut, code := runTUIOpen(t, e, "--tab", "agent", target); code != 0 {
			t.Fatalf("%s: %d %q", target, code, errOut)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	want := []tuiopen.Place{{Target: "acme/api:x", Tab: "agent"}, {Target: "acme/api#42", Tab: "agent"}}
	if len(d.places) != 2 || d.places[0] != want[0] || d.places[1] != want[1] {
		t.Errorf("given %+v", d.places)
	}
}

// The TUI's bad tab is said as a refusal (2), with --json its detail.
func TestTUIOpenTabRefused(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{refusal: tuiopen.RefBadTab}
	atServe(t, e, "", true, d)
	out, _, code := runTUIOpen(t, e, "--json", "--tab", "agent", "acme/api:x")
	if code != 2 || !strings.Contains(out, `"detail":"bad_tab"`) {
		t.Errorf("bad tab: %d %q", code, out)
	}
}
