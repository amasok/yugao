package review

import (
	"testing"
	"time"
)

// Where the user's wait begins (openspec/changes/local-canvas design-dash.md 2.4), at the
// ties and with clocks ahead.
func TestLocalAwaitingBoundaries(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t1, far := t0.Add(time.Nanosecond), t0.AddDate(100, 0, 0)
	var zero time.Time
	for name, tc := range map[string]struct {
		thread, request, user, agent time.Time
		since                        time.Time
		on                           PlaceKind
	}{
		"nothing":                       {},
		"a thread":                      {thread: t0, since: t0, on: PlaceLine},
		"a request at the same time":    {thread: t0, request: t0, since: t0, on: PlaceLine},
		"a request a moment later":      {thread: t0, request: t1, since: t1, on: PlaceRequest},
		"the whole talk at the same":    {request: t0, user: t0, since: t0, on: PlaceRequest},
		"the whole talk later":          {thread: t0, user: t1, since: t1, on: PlaceWhole},
		"the agent answered":            {user: t0, agent: t1},
		"the agent answered at once":    {user: t0, agent: t0},
		"the user said after":           {user: t1, agent: t0, since: t1, on: PlaceWhole},
		"the agent alone":               {agent: t0},
		"the answer leaves the threads": {thread: t0, user: t0, agent: t1, since: t0, on: PlaceLine},
		"a clock ahead":                 {thread: t0, request: far, since: far, on: PlaceRequest},
	} {
		n := DashCount{WaitingAt: tc.thread, OpenRequestAt: tc.request}
		if tc.thread != zero {
			n.WaitingThread = "th_x"
		}
		got := LocalAwaiting(n, ConversationMarks{WholeUserAt: tc.user, WholeAgentAt: tc.agent})
		if !got.Since.Equal(tc.since) || got.On != tc.on || (got.On == PlaceLine) != (got.Thread != "") {
			t.Errorf("%s: %+v, want since %v on %q", name, got, tc.since, tc.on)
		}
	}
}
