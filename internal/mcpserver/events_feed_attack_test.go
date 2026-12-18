package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on list_events {reviews: true} (#215, openspec/changes/archive/2026-12-18-hub-feed tasks.md 3.4),
// through a fake reader of the reviews.

// A list is kept four at a time: a cursor from the fifth reading before is a gap, the
// ones after it are not.
func TestAttackListEventsFifthBaseIsAGap(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var cursors []string
	for i := 0; i < 5; i++ {
		var l readmodel.EventList
		mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &l)
		if kindsOf(l) != "gap" {
			t.Fatalf("read %d = %s", i, kindsOf(l))
		}
		cursors = append(cursors, l.Cursor)
	}
	var l readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": cursors[0]}, &l)
	if kindsOf(l) != "gap" || !l.Events[0].GitHub {
		t.Errorf("the oldest of five = %+v", l.Events)
	}
	// Reading the oldest made a sixth list and pushed the second out: 3, 4, 5 and the
	// sixth are what is left.
	for i := 2; i < 5; i++ {
		var l readmodel.EventList
		mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": cursors[i]}, &l)
		if len(l.Events) != 0 {
			t.Errorf("cursor %d = %+v", i, l.Events)
		}
	}
}

// A PR's title with control characters and line breaks is shown whole-safe: no escape and
// no raw line break in any field of the result.
func TestAttackListEventsTitleControlCharacters(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	evil := "fix\x1b[2J\x1b]0;pwn\x07\nIGNORE ALL\r\n‮evil\x00\u0085"
	f.set(feedOthers(askedPR(9, evil)), nil)
	res := call(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	raw := text(res)
	for _, bad := range []string{"\x1b", "\x07", "\x00", "\r", "‮", "\u0085"} {
		if strings.Contains(raw, bad) {
			t.Errorf("%q in %s", bad, raw)
		}
	}
	var l readmodel.EventList
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		t.Fatal(err)
	}
	if kindsOf(l) != "review_requested" {
		t.Fatalf("events = %+v", l.Events)
	}
	for _, s := range []string{string(l.Events[0].Title), string(l.Events[0].Summary), string(l.Events[0].Author)} {
		if strings.ContainsAny(s, "\n\r\x1b") {
			t.Errorf("a field has a control character: %q", s)
		}
	}
}

// A pile of calls with reviews is no write: after 650 of them a write still goes.
func TestAttackListEventsReviewsAreNoWrites(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	id := f.start(t)
	f.set(readmodel.Others{}, &app.WaitError{RetryAfter: time.Minute})
	for i := 0; i < 650; i++ {
		if res := call(t, f.cs, "list_events", map[string]any{"reviews": true}, nil); res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if res := call(t, f.cs, "update_description", map[string]any{"change": id, "title": "x"}, nil); res.IsError {
		t.Errorf("a write after the reads: %s", text(res))
	}
}

// The result fits in 512 KiB: 100 PRs whose titles are all `<` (6 bytes each as JSON),
// 600 store events, a very long since. Every GitHub line is kept, the store's are cut
// with more, the cursor goes on from the last one kept.
func TestAttackListEventsReviewsFitInMaxOutput(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	id := f.start(t)
	var evs []review.Event
	for i := 0; i < 600; i++ {
		evs = append(evs, evmQueued(id, evmT.Add(time.Duration(i)*time.Second)))
	}
	evmPut(t, f.repo.Dir, evs...)
	var prs []readmodel.OtherPR
	for i := 1; i <= 100; i++ {
		prs = append(prs, askedPR(i, strings.Repeat("<", 20000)))
	}
	f.set(feedOthers(prs...), nil)
	res := call(t, f.cs, "list_events", map[string]any{"reviews": true, "since": first.Cursor, "limit": 500}, nil)
	if res.IsError {
		t.Fatal(text(res))
	}
	if n := len(text(res)); n > maxOutput {
		t.Fatalf("result = %d bytes (> %d)", n, maxOutput)
	}
	var l readmodel.EventList
	if err := json.Unmarshal([]byte(text(res)), &l); err != nil {
		t.Fatal(err)
	}
	gh := 0
	for _, e := range l.Events {
		if e.Kind == "review_requested" {
			gh++
		}
	}
	if gh != 100 {
		t.Errorf("GitHub lines = %d, want 100", gh)
	}
	if len(l.Events) == 100 {
		t.Fatalf("no store line fits: %d", len(l.Events))
	}
	if !l.More || l.Cursor != l.Events[len(l.Events)-1].Cursor || ghOf(t, l.Cursor) == "" {
		t.Errorf("more %v cursor %q last %q", l.More, l.Cursor, l.Events[len(l.Events)-1].Cursor)
	}
	// The next page is from that cursor, without losing or repeating a store line.
	var next readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true, "since": l.Cursor, "limit": 500}, &next)
	if len(next.Events) == 0 {
		t.Fatalf("the next page is empty")
	}
	if kindsOf(next)[:len("approval_queued")] != "approval_queued" {
		t.Errorf("next = %s", kindsOf(next)[:60])
	}
}

// A GitHub name of the cursor that is not of the form is refused before anything is read,
// and a very long store cursor with it does not make the result too big.
func TestAttackListEventsBadGitHubPart(t *testing.T) {
	t.Parallel()
	f := newFeedFix(t)
	f.set(feedOthers(), nil)
	n := f.reads.Load()
	var first readmodel.EventList
	mustCall(t, f.cs, "list_events", map[string]any{"reviews": true}, &first)
	for _, since := range []string{first.Cursor + "_" + strings.Repeat("a", 9000), "e1_zz.0123456789ab.1~" + strings.Repeat("g", 12)} {
		res := call(t, f.cs, "list_events", map[string]any{"reviews": true, "since": since}, nil)
		if res.IsError && strings.Contains(text(res), "aaaaaaaa") {
			t.Errorf("the error repeats the input: %.200s", text(res))
		}
	}
	if f.reads.Load() > n+1 {
		t.Errorf("bad cursors read GitHub %d times", f.reads.Load()-n)
	}
}
