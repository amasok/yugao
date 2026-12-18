package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216) tasks.md 3.2: a store's line has the change's references with a value
// (refs), checked again; GitHub's lines and the others never have them; v stays 1.

func eventJSON(t *testing.T, l EventLine) (string, map[string]any) {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return string(b), m
}

func TestEventLineRefs(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	ev := review.Event{At: at, Kind: review.EventApprovalQueued, ChangeID: "c_x", Approval: review.EventPublishPR, By: review.EventByAgent}
	// None: no field.
	if raw, m := eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x"})); m["refs"] != nil || strings.Contains(raw, "refs") {
		t.Errorf("none = %s", raw)
	}
	// Only a row the user cleared: no field.
	cleared := review.Refs{{Key: "jira", By: actor.KindUser}}
	if raw, _ := eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x", Refs: cleared})); strings.Contains(raw, "refs") || strings.Contains(raw, "jira") {
		t.Errorf("cleared = %s", raw)
	}
	refs := review.Refs{
		{Key: "asana", Value: "https://app.asana.com/0/1/2", By: actor.KindAgent},
		{Key: "jira", By: actor.KindUser},
		{Key: "prj", Value: "prj-sec", By: actor.KindUser},
	}
	l := EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x", Refs: refs})
	raw, m := eventJSON(t, l)
	got, _ := m["refs"].(map[string]any)
	if l.V != 1 || len(got) != 2 || got["asana"] != "https://app.asana.com/0/1/2" || got["prj"] != "prj-sec" ||
		strings.Contains(raw, "jira") || strings.Contains(raw, "refs_by") || strings.Contains(raw, `"user"`) {
		t.Errorf("line = %s", raw)
	}
	// Rows not of the form (a store rewritten) are left out; the others stay.
	bad := review.Refs{
		{Key: "a", Value: "x\x1b[2J", By: actor.KindAgent},
		{Key: "b", Value: "1\n2", By: actor.KindAgent},
		{Key: "c", Value: "desk:‮a", By: actor.KindAgent},
		{Key: "d", Value: strings.Repeat("a", 201), By: actor.KindAgent},
		{Key: "e", Value: "a b", By: actor.KindAgent},
		{Key: "Up", Value: "v", By: actor.KindAgent},
		{Key: "f", Value: "v", By: "ghost"},
		{Key: "prj", Value: "prj-sec", By: actor.KindUser},
	}
	raw, m = eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x", Refs: bad}))
	got, _ = m["refs"].(map[string]any)
	if len(got) != 1 || got["prj"] != "prj-sec" || strings.Contains(raw, `\u001b`) || strings.Contains(raw, "aaaaaaaa") {
		t.Errorf("rewritten = %s", raw)
	}
	// The lines that are not of a change never have refs.
	for name, l := range map[string]EventLine{
		"review_requested": EventReviewRequestedLine(at, "acme/api", 3, "t", "bob", false, ""),
		"pr_opened":        EventPROpenedLine(at, "acme/api", 3, "t", "bob"),
		"my_pr_activity":   EventMyPRActivityLine(at, "acme/api", 3, "t", 1, 1),
		"wait":             EventWaitLine(at, time.Minute),
		"interval":         EventIntervalLine(at, 5*time.Minute, time.Minute),
		"more":             EventMoreLine(at, 2),
		"github gap":       EventGitHubGapLine(at, time.Minute),
		"unavailable":      EventUnavailableLine(at, ReviewsFailed),
		"gap":              EventGapLine("acme/api", "e1_", at),
		"cursor":           EventCursorLine("e1_"),
	} {
		if raw, _ := eventJSON(t, l); strings.Contains(raw, "refs") || l.V != 1 {
			t.Errorf("%s = %s", name, raw)
		}
	}
}
