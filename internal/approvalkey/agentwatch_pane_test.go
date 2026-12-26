package approvalkey

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A wait's record by its way and its terminal (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md 2
// 章, design-agents.md 1.3).

// Another way of waiting, and another screen, does not wipe a record.
func TestAgentWatchKeepsEachWayAndScreen(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a socket's path of unix")
	}
	a, _ := newWatches(t)
	w := aWatch("agent:mcp:claude-code", "", watchT0)
	w.Via, w.Pane, w.Socket = WatchViaReview, "w1:p1", "/run/h.sock"
	other := w
	other.Via = WatchViaMessages
	pane := w
	pane.Pane = "w1:p2"
	for _, r := range []WatchRecord{w, other, pane} {
		if ok, err := a.Mark(r, watchT0); !ok || err != nil {
			t.Fatalf("%+v: %v %v", r, ok, err)
		}
	}
	if got := a.Read(); len(got) != 3 || got[0].Pane == "" || got[0].Socket != "/run/h.sock" {
		t.Errorf("read = %+v", got)
	}
}

// What it was last given is kept by the starts after, and not changed by an end that gave
// nothing; what the caller says of it is not taken.
func TestAgentWatchGot(t *testing.T) {
	t.Parallel()
	a, _ := newWatches(t)
	at := func(s int) time.Time { return watchT0.Add(time.Duration(s) * time.Second) }
	round := func(start, end int, idle bool) {
		t.Helper()
		w := aWatch("agent:mcp:x", "", at(start))
		w.Got = at(9999)
		if ok, err := a.Mark(w, w.Since); !ok || err != nil {
			t.Fatal(ok, err)
		}
		w.Ended, w.Idle = at(end), idle
		if ok, err := a.Mark(w, w.Ended); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	got := func() time.Time { return a.Read()[0].Got }
	round(0, 10, true)
	if !got().IsZero() {
		t.Errorf("given nothing: %v", got())
	}
	round(20, 30, false)
	if !got().Equal(at(30)) {
		t.Errorf("given: %v", got())
	}
	round(40, 50, true)
	if !got().Equal(at(30)) {
		t.Errorf("given nothing after: %v", got())
	}
}

// A record of an earlier yugao is read, and a terminal not of its form is left out of the
// record, not the record.
func TestAgentWatchTerminalForm(t *testing.T) {
	t.Parallel()
	a, p := newWatches(t)
	l := lineOf(aWatch("agent:mcp:x", "", watchT0))
	b, _ := json.Marshal(watchDoc{V: 1, Watches: []watchLine{l}})
	if strings.Contains(string(b), "pane") || strings.Contains(string(b), "got") {
		t.Errorf("not told, yet written: %s", b)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, p, b, 0o600)
	if got := a.Read(); len(got) != 1 || got[0].Pane != "" {
		t.Errorf("an earlier yugao's: %+v", got)
	}
	for _, tc := range [][2]string{
		{"-p", "/s"}, {"w1 p1", "/s"}, {"", "/s"}, {strings.Repeat("a", 65), "/s"},
		{"w1:p1", ""}, {"w1:p1", "rel.sock"}, {"w1:p1", "/" + strings.Repeat("a", 256)}, {"w1:p1", "/a\x1b"},
	} {
		w := aWatch("agent:mcp:y", "", watchT0)
		w.Pane, w.Socket = tc[0], tc[1]
		if ok, err := NewAgentWatches(p+"x", NoRepo()).Mark(w, watchT0.Add(time.Hour)); !ok || err != nil {
			t.Errorf("%q: %v %v", tc, ok, err)
		}
		if got := NewAgentWatches(p+"x", NoRepo()).Read(); len(got) != 1 || got[0].Pane != "" || got[0].Socket != "" {
			t.Errorf("%q: %+v", tc, got)
		}
		l.Pane, l.Socket = tc[0], tc[1]
		if r, ok := l.record(); !ok || r.Pane != "" || r.Socket != "" {
			t.Errorf("read %q: %+v %v", tc, r, ok)
		}
	}
}
