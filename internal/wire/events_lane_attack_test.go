//go:build unix

package wire

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// agent-watch (#250) design.md 14 attacks: the lane on the events' lines, read through the
// ReadOnly reader of stores that are many, big or rewritten.

func (x *evxFx) setLane(t *testing.T, scope, id, lane string) {
	t.Helper()
	x.rewrite(t, scope, `UPDATE changes SET lane = '`+lane+`' WHERE id = '`+id+`'`)
}

// Two repositories with a change of the same id: each line has its own store's lane.
func TestEventsLaneAttackStoresDoNotMix(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web", "acme/none")
	start := x.read(t, "", 1).Cursor
	for _, s := range []string{"acme/api", "acme/web", "acme/none"} {
		x.chg(t, s, nil, map[string]string{evrA: "feat/a"})
		x.put(t, s, evrEvent(evrA, evxT))
	}
	x.setLane(t, "acme/api", evrA, "api-lane")
	x.setLane(t, "acme/web", evrA, "web-lane")
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 3 {
		t.Fatalf("lines = %d", len(lines))
	}
	want := map[string]string{"acme/api": "api-lane", "acme/web": "web-lane", "acme/none": ""}
	for _, l := range lines {
		if l.Lane != want[l.Repo] {
			t.Errorf("%s lane = %q", l.Repo, l.Lane)
		}
	}
}

// More than 200 changes (the batch of EventChanges): each line has its own change's lane,
// also at the edges of the batches.
func TestEventsLaneAttackBatchesOver200(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	const total = 450
	id := func(i int) string { return fmt.Sprintf("chg_01J00000000000000%09d", i) }
	heads := map[string]string{}
	var evs []review.Event
	var stmts []string
	for i := range total {
		heads[id(i)] = fmt.Sprintf("feat/%d", i)
		evs = append(evs, evrEvent(id(i), evxT))
		if i%3 != 1 {
			stmts = append(stmts, fmt.Sprintf(`UPDATE changes SET lane = 'ln-%d' WHERE id = '%s'`, i, id(i)))
		}
	}
	x.chg(t, "acme/api", nil, heads)
	x.rewrite(t, "acme/api", stmts...)
	x.put(t, "acme/api", evs...)
	lines, _ := x.drain(t, start, 500)
	if len(lines) != total {
		t.Fatalf("lines = %d", len(lines))
	}
	for _, l := range lines {
		var i int
		if _, err := fmt.Sscanf(l.Change, "feat/%d", &i); err != nil {
			t.Fatalf("change %q", l.Change)
		}
		want := fmt.Sprintf("ln-%d", i)
		if i%3 == 1 {
			want = ""
		}
		if l.Lane != want {
			t.Errorf("%d lane = %q, want %q", i, l.Lane, want)
		}
	}
}

// A store rewritten from outside: a lane too long, with a control character, a space,
// non-ASCII or not a text is not on the line, and the rest of the line is read.
func TestEventsLaneAttackRewrittenStore(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	bad := []string{
		`'` + strings.Repeat("x", 65) + `'`,
		`'` + strings.Repeat("x", 129) + `'`,
		`'` + strings.Repeat("x", 4000) + `'`,
		`'a' || char(27) || '[2J'`,
		`'a' || char(10) || 'b'`,
		`'a' || char(0) || 'b'`,
		`'a b'`,
		`'caf' || char(233)`,
		`'-a'`,
		`'a' || char(8238)`,
		`X'6162'`,
		`char(27)`,
	}
	heads := map[string]string{}
	var evs []review.Event
	var stmts []string
	for i, b := range bad {
		id := fmt.Sprintf("chg_01J00000000000000%09d", i)
		heads[id] = fmt.Sprintf("feat/%d", i)
		evs = append(evs, evrEvent(id, evxT))
		stmts = append(stmts, `UPDATE changes SET lane = `+b+` WHERE id = '`+id+`'`)
	}
	x.chg(t, "acme/api", nil, heads)
	x.rewrite(t, "acme/api", stmts...)
	x.put(t, "acme/api", evs...)
	lines, _ := x.drain(t, start, 50)
	if len(lines) != len(bad) {
		t.Fatalf("lines = %d", len(lines))
	}
	for _, l := range lines {
		// The store's driver takes control characters out first: what is left is none or a
		// clean lane of its form, never a control character.
		if !strings.HasPrefix(l.Change, "feat/") || (l.Lane != "" && !review.ValidLane(l.Lane)) {
			t.Errorf("line = %+v", l)
		}
		var i int
		fmt.Sscanf(l.Change, "feat/%d", &i)
		if i < 3 || i == 6 || i == 7 || i == 8 || i == 11 { // no control character in the row
			if l.Lane != "" {
				t.Errorf("%d lane = %q", i, l.Lane)
			}
		}
	}
	out, _, err := x.cli(t, "--jsonl", "--since", start)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, `\u001b`) {
		t.Errorf("cli: %q", out)
	}
}

// A lane of the longest form is kept; one more character is none.
func TestEventsLaneAttackEdgeLength(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	x.chg(t, "acme/api", nil, map[string]string{evrA: "feat/a", evrB: "feat/b"})
	x.put(t, "acme/api", evrEvent(evrA, evxT), evrEvent(evrB, evxT))
	x.setLane(t, "acme/api", evrA, strings.Repeat("a", 64))
	x.setLane(t, "acme/api", evrB, strings.Repeat("a", 65))
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	for _, l := range lines {
		switch l.Change {
		case "feat/a":
			if l.Lane != strings.Repeat("a", 64) {
				t.Errorf("64 = %q", l.Lane)
			}
		case "feat/b":
			if l.Lane != "" {
				t.Errorf("65 = %q", l.Lane)
			}
		}
	}
}

// --follow: a line has the lane as it is when printed; the lane changed between two lines is
// the next line's.
func TestEventsLaneAttackFollow(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &lockedBuf{}
	done := make(chan error, 1)
	go func() { done <- x.runCLI(c, out, &lockedBuf{}, "--jsonl", "--follow") }()
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"kind":"cursor"`) }) {
		t.Fatalf("no cursor line: %q", out.String())
	}
	x.chg(t, "acme/api", nil, map[string]string{evrA: "feat/a"})
	x.setLane(t, "acme/api", evrA, "first")
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"lane":"first"`) }) {
		t.Fatalf("no lane on the followed line: %q", out.String())
	}
	x.setLane(t, "acme/api", evrA, "second")
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"lane":"second"`) }) {
		t.Fatalf("no new lane: %q", out.String())
	}
	cancel()
	<-done
	for _, l := range evxJSON(t, out.String()) {
		if l["kind"] != "approval_queued" && l["lane"] != nil {
			t.Errorf("lane on %v", l)
		}
	}
}
