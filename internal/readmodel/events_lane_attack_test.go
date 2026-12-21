package readmodel

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// agent-watch (#250) design.md 14 attacks: EventLineOf checks the lane again; GitHub's
// lines never have one.
func TestEventLineLaneAttack(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for _, k := range []review.EventKind{review.EventApprovalQueued, review.EventApprovalSent, review.EventAgentRequest} {
		ev := review.Event{At: at, Kind: k, ChangeID: "c_x", Approval: review.EventPublishPR, By: review.EventByAgent, Count: 1}
		raw, m := eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x", Lane: "prj-a"}))
		if m["lane"] != "prj-a" || m["v"] != float64(1) || strings.Contains(m["summary"].(string), "prj-a") {
			t.Errorf("%s = %s", k, raw)
		}
		if raw, _ := eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x"})); strings.Contains(raw, "lane") {
			t.Errorf("%s none = %s", k, raw)
		}
		for _, bad := range []review.Lane{"a b", "a\x1b[2J", "a\nb", "-a", review.Lane(strings.Repeat("x", 65)), "café", "a‮b", "\x00"} {
			if raw, _ := eventJSON(t, EventLineOf(EventIn{Event: ev, Repo: "acme/api", Change: "c_x", Lane: bad})); strings.Contains(raw, "lane") {
				t.Errorf("%s bad %q = %s", k, bad, raw)
			}
		}
	}
	for name, l := range map[string]EventLine{
		"requested": EventReviewRequestedLine(at, "o/r", 1, "t", "a", true, "team"),
		"opened":    EventPROpenedLine(at, "o/r", 1, "t", "a"),
		"activity":  EventMyPRActivityLine(at, "o/r", 1, "t", 1, 2),
		"wait":      EventWaitLine(at, time.Second),
		"unavail":   EventUnavailableLine(at, ReviewsFailed),
	} {
		if raw, _ := eventJSON(t, l); strings.Contains(raw, `"lane"`) {
			t.Errorf("%s has a lane: %s", name, raw)
		}
	}
}
