package readmodel

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The events' lines and cursor (#197, openspec/changes/archive/2026-12-17-external-tools design.md 3.2・3.3).

func TestCursorRoundTrip(t *testing.T) {
	t.Parallel()
	c := Cursor{EventKey("acme/web"): {Epoch: "0123456789ab", Seq: 9}, EventKey("acme/api"): {Epoch: "ba9876543210", Seq: 0}}
	s := c.String()
	if !strings.HasPrefix(s, "e1_") || strings.Contains(s, "acme") {
		t.Fatalf("cursor %q", s)
	}
	got, err := ParseCursor(s)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != s || len(got) != 2 {
		t.Errorf("round trip: %q -> %v", s, got)
	}
	if EventKey("ACME/Api") != EventKey("acme/api") || len(EventKey("acme/api")) != 8 {
		t.Errorf("key %q", EventKey("ACME/Api"))
	}
	if e, err := ParseCursor("e1_"); err != nil || len(e) != 0 {
		t.Errorf("empty cursor: %v %v", e, err)
	}
}

func TestParseCursorRefuses(t *testing.T) {
	t.Parallel()
	ok := "e1_a1b2c3d4.3f9a0c1b2d4e.12"
	if _, err := ParseCursor(ok); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		"", "e2_", "../x", "e1_/a", "e1_a1b2c3d4.3f9a0c1b2d4e.12/..", "E1_a1b2c3d4.3f9a0c1b2d4e.12",
		"e1_a1b2c3d.3f9a0c1b2d4e.12",                            // key of 7
		"e1_a1b2c3d4.3f9a0c1b2d4.12",                            // epoch of 11
		"e1_a1b2c3d4.3f9a0c1b2d4ef.12",                          // epoch of 13
		"e1_a1b2c3dg.3f9a0c1b2d4e.12",                           // not hexadecimal
		"e1_a1b2c3d4.3f9a0c1b2d4e.012",                          // leading zero
		"e1_a1b2c3d4.3f9a0c1b2d4e.9223372036854775808",          // 2^63
		"e1_a1b2c3d4.3f9a0c1b2d4e.-1",                           // sign
		"e1_a1b2c3d4.3f9a0c1b2d4e",                              // no seq
		"e1_a1b2c3d4.3f9a0c1b2d4e.1_a1b2c3d4.3f9a0c1b2d4e.2",    // a key twice
		"e1_a1b2c3d4.3f9a0c1b2d4e.1_",                           // an empty part
		"e1_" + strings.Repeat("a1b2c3d4.3f9a0c1b2d4e.1_", 400), // past 8 KiB
		"e1_a1b2c3d4.3f9a0c1b2d4e.1\n",
	} {
		if _, err := ParseCursor(s); err == nil {
			t.Errorf("ParseCursor(%.40q) took it", s)
		}
	}
	if _, err := ParseCursor("e1_a1b2c3d4.3f9a0c1b2d4e.9223372036854775807"); err != nil {
		t.Errorf("2^63-1 refused: %v", err)
	}
}

// storeCursorOf is a cursor of the store's part only, exactly n bytes (n >= 26).
func storeCursorOf(t *testing.T, n int) string {
	t.Helper()
	var parts []string
	size := len(cursorPrefix)
	for i := 0; ; i++ {
		p := fmt.Sprintf("%08x.0123456789ab.1", i)
		add := len(p)
		if i > 0 {
			add++
		}
		if size+add+24 > n {
			// The last part takes the rest in its seq's digits.
			if i > 0 {
				size++
			}
			p = fmt.Sprintf("%08x.0123456789ab.1%s", i, strings.Repeat("0", n-size-len(p)))
			parts = append(parts, p)
			break
		}
		parts = append(parts, p)
		size += add
	}
	s := cursorPrefix + strings.Join(parts, "_")
	if len(s) != n {
		t.Fatalf("made %d bytes, not %d", len(s), n)
	}
	return s
}

// The GitHub part of a cursor (#215, hub-feed design.md 2.2).
func TestParseFeedCursor(t *testing.T) {
	t.Parallel()
	const id = "9c0d1e2f3a4b"
	store := "e1_a1b2c3d4.3f9a0c1b2d4e.124"
	for s, want := range map[string]struct {
		gh   string
		keys int
	}{
		"e1_gh." + id:         {id, 0},
		store + "_gh." + id:   {id, 1},
		store:                 {"", 1},
		"e1_":                 {"", 0},
		WithGitHub(store, id): {id, 1},
		WithGitHub("e1_", id): {id, 0},
		WithGitHub("", id):    {id, 0},
		WithGitHub(store, ""): {"", 1},
	} {
		c, gh, err := ParseFeedCursor(s)
		if err != nil || gh != want.gh || len(c) != want.keys {
			t.Errorf("ParseFeedCursor(%q) = %v %q %v", s, c, gh, err)
		}
		// ParseCursor takes it and leaves the GitHub part out.
		pc, err := ParseCursor(s)
		if err != nil || len(pc) != want.keys || strings.Contains(pc.String(), "gh") {
			t.Errorf("ParseCursor(%q) = %v %v", s, pc, err)
		}
	}
	if WithGitHub(store, id) != store+"_gh."+id || WithGitHub("e1_", id) != "e1_gh."+id || WithGitHub(store, "") != store {
		t.Errorf("WithGitHub")
	}
	for _, s := range []string{
		"e1_gh." + id + "_gh." + id,           // two
		"e1_gh." + id + "_" + store[3:],       // in the middle
		store + "_gh." + id + "_" + store[3:], // in the middle after the store's part
		store + "_gh.9c0d1e2f3a4",             // 11
		store + "_gh.9c0d1e2f3a4bc",           // 13
		store + "_gh.9C0D1E2F3A4B",            // upper case
		store + "_GH." + id,                   // upper case
		store + "_gh.9c0d1e2f3a4g",            // not hexadecimal
		store + "_gh.",                        // empty
		"e1__gh." + id,                        // an empty store's part
		"e1_gh_" + id,                         // not the form
		"gh." + id,                            // no prefix
		store + "_gh." + id + "\n",            // a newline
		store + "_gh." + id + "_",             // after it
		"e1_gh." + id + "." + "1",             // a seq on it
		store + "_gh.../../" + id,             // a path
	} {
		if _, _, err := ParseFeedCursor(s); err == nil {
			t.Errorf("ParseFeedCursor(%q) took it", s)
		}
		if _, err := ParseCursor(s); err == nil {
			t.Errorf("ParseCursor(%q) took it", s)
		}
	}
}

func TestParseFeedCursorBounds(t *testing.T) {
	t.Parallel()
	const id = "9c0d1e2f3a4b"
	full := storeCursorOf(t, MaxCursorBytes)
	if _, err := ParseCursor(full); err != nil {
		t.Fatalf("8 KiB store's part refused: %v", err)
	}
	// The store's part of 8 KiB and the GitHub part: taken (the server gives such ones).
	withGH := WithGitHub(full, id)
	if len(withGH) != MaxCursorBytes+16 {
		t.Fatalf("len %d", len(withGH))
	}
	if c, gh, err := ParseFeedCursor(withGH); err != nil || gh != id || len(c) == 0 {
		t.Fatalf("8 KiB + gh refused: %v", err)
	}
	if _, err := ParseCursor(withGH); err != nil {
		t.Fatalf("ParseCursor 8 KiB + gh refused: %v", err)
	}
	// One byte more of the store's part: refused, with or without the GitHub part.
	over := storeCursorOf(t, MaxCursorBytes+1)
	for _, s := range []string{over, WithGitHub(over, id), storeCursorOf(t, MaxCursorBytes+16)} {
		if _, _, err := ParseFeedCursor(s); err == nil {
			t.Errorf("%d bytes taken", len(s))
		}
	}
	// A long one is refused before it is read through.
	if _, _, err := ParseFeedCursor("e1_" + strings.Repeat("a", 10<<20)); err == nil {
		t.Error("10 MiB taken")
	}
}

func TestEventGitHubLines(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	gap := EventGitHubGapLine(at, 60*time.Second)
	b, _ := json.Marshal(gap)
	if got := string(b); !strings.Contains(got, `"kind":"gap"`) || !strings.Contains(got, `"github":true`) ||
		!strings.Contains(got, `"retry_after_sec":60`) || strings.Contains(got, `"repo"`) || strings.Contains(got, `"cursor"`) || gap.Summary == "" {
		t.Errorf("gap = %s", got)
	}
	if l := EventGitHubGapLine(at, 0); l.RetryAfterSec != 1 {
		t.Errorf("gap 0 = %d", l.RetryAfterSec)
	}
	for reason, want := range map[string]string{ReviewsUnavailable: ReviewsUnavailable, ReviewsFailed: ReviewsFailed, "secret text": ReviewsFailed} {
		l := EventUnavailableLine(at, reason)
		b, _ := json.Marshal(l)
		if l.Kind != EventKindUnavailable || l.Reason != want || l.GitHub || l.Summary == "" || strings.Contains(string(b), "secret") {
			t.Errorf("unavailable %q = %s", reason, b)
		}
	}
	// A store's line has no github field.
	if b, _ := json.Marshal(EventGapLine("acme/web", "e1_", at)); strings.Contains(string(b), "github") {
		t.Errorf("store gap = %s", b)
	}
}

func TestEventLineFields(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	keys := func(l EventLine) map[string]any {
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	sent := keys(EventLineOf(EventIn{Event: review.Event{At: at, Kind: review.EventApprovalSent, ChangeID: "c_x",
		Approval: review.EventRespondPR, Count: 3, By: review.EventByUser}, Repo: "acme/api", Change: "feat/x", Number: 42, Cursor: "e1_"}))
	for _, k := range []string{"v", "kind", "cursor", "at", "repo", "change", "number", "approval", "count", "by", "summary"} {
		if _, ok := sent[k]; !ok {
			t.Errorf("approval_sent has no %s: %v", k, sent)
		}
	}
	for _, k := range []string{"reason", "request", "request_kind"} {
		if _, ok := sent[k]; ok {
			t.Errorf("approval_sent has %s", k)
		}
	}
	queued := keys(EventLineOf(EventIn{Event: review.Event{At: at, Kind: review.EventApprovalQueued, ChangeID: "c_x",
		Approval: review.EventPublishPR, By: review.EventByAgent}, Repo: "acme/api", Change: "c_x"}))
	for _, k := range []string{"count", "number"} {
		if _, ok := queued[k]; ok {
			t.Errorf("approval_queued has %s: %v", k, queued)
		}
	}
	// The user's message and a plan accepted: the message's id, no count (#263).
	const msg = "msg_01J0000000000000000000000A"
	for kind, summary := range map[review.EventKind]string{review.EventUserMessage: "ユーザーが会話に書きました",
		review.EventPlanAccepted: "対応案が受け入れられました"} {
		l := keys(EventLineOf(EventIn{Event: review.Event{At: at, Kind: kind, ChangeID: "c_x", Message: msg, By: review.EventByUser},
			Repo: "acme/api", Change: "feat/x", Number: 42, Lane: "prj-a", Cursor: "e1_"}))
		want := map[string]any{"v": 1.0, "kind": string(kind), "cursor": "e1_", "at": "2026-12-16T09:00:00Z", "repo": "acme/api",
			"change": "feat/x", "number": 42.0, "message": msg, "by": "user", "lane": "prj-a", "summary": summary}
		if !maps.Equal(l, want) {
			t.Errorf("%s = %v, want %v", kind, l, want)
		}
	}
	if _, ok := sent["message"]; ok {
		t.Errorf("approval_sent has message")
	}
	cur := keys(EventCursorLine("e1_"))
	if len(cur) != 3 || cur["kind"] != "cursor" {
		t.Errorf("cursor line %v", cur)
	}
}
