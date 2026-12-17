package readmodel

import (
	"encoding/json"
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
	cur := keys(EventCursorLine("e1_"))
	if len(cur) != 3 || cur["kind"] != "cursor" {
		t.Errorf("cursor line %v", cur)
	}
}
