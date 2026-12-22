package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// The state of the changes and their operations, read only (`yugao status`, MCP
// get_status; openspec/changes/archive/2026-12-05-status-jsondesign.md 4 章). Its repositories and rows are
// the cross-repo view's CrossRepo and CrossRow; the keys and the sets of values are a
// promise to other screens for as long as StatusSchemaVersion stays (status_test.go fixes
// them).

// StatusSchemaVersion is the version of the promised shape.
const StatusSchemaVersion = 1

// The modes of a status: the repository it ran in, or the folder's registered ones.
const (
	StatusRepo   = "repo"
	StatusFolder = "folder"
)

// Status is what `yugao status --json` and get_status give.
type Status struct {
	SchemaVersion int           `json:"schema_version"`
	Mode          string        `json:"mode"`
	ReadAt        time.Time     `json:"read_at"`
	Note          termsafe.Text `json:"note"`
	Totals        StatusTotals  `json:"totals"`
	Repos         []CrossRepo   `json:"repos"`
	// Reviews are there only when asked for (--reviews, get_status {reviews: true}).
	Reviews *StatusReviews `json:"reviews,omitempty"`
	// Planned are there only when asked for (--planned, get_status {planned: true}).
	Planned *StatusPlanned `json:"planned,omitempty"`
	// Filter is there only while one is on (--repo, --author, get_status {author}):
	// repos, totals, reviews and planned are then of what passes it.
	Filter *StatusFilter `json:"filter,omitempty"`
	// Watchers are there only when asked for (--watchers, get_status {watchers: true}): the
	// agents waiting on the repositories read (openspec/changes/archive/2026-12-22-agent-watch design-status.md
	// 10.5), an empty list when none.
	Watchers []Watcher `json:"watchers,omitzero"`
	// AutoRequest is the user's setting [agent] auto_request (#257): AutoRequestReply, yugao
	// asks the watching agent for replies to new comments by itself, or AutoRequestOff.
	AutoRequest string `json:"auto_request"`
}

// The values of Status.AutoRequest, the setting's.
const (
	AutoRequestOff   = "off"
	AutoRequestReply = "reply"
)

// StatusTotals are the rows read counted by their marks.
type StatusTotals struct {
	Changes  int `json:"changes"`   // rows (not More)
	NeedsYou int `json:"needs_you"` // user + held + failed: to open in the TUI
	User     int `json:"user"`
	Agent    int `json:"agent"`
	Sending  int `json:"sending"`
	Held     int `json:"held"`
	Failed   int `json:"failed"`
	PRClosed int `json:"pr_closed"`
	Awaiting int `json:"awaiting"` // GitHub's threads waiting for an answer
	More     int `json:"more"`     // live changes beyond the rows
	// ReposUnread are the repositories whose status is not ok.
	ReposUnread int `json:"repos_unread"`
}

// StatusOf is the status of repos read at readAt, with their totals.
func StatusOf(mode string, repos []CrossRepo, readAt time.Time, note string) Status {
	if repos == nil {
		repos = []CrossRepo{}
	}
	s := Status{SchemaVersion: StatusSchemaVersion, Mode: mode, ReadAt: readAt.UTC(), Note: termsafe.TextOf(note), Repos: repos,
		AutoRequest: AutoRequestOff}
	t := &s.Totals
	for i := range repos {
		r := &repos[i]
		r.Stale = false // a status reads once: no last reading is kept
		r.ReadAt = r.ReadAt.UTC()
		if r.Rows == nil {
			r.Rows = []CrossRow{}
		}
		switch {
		case r.Status != CrossOK:
			t.ReposUnread++
		case r.DashMany:
			// Too many threads to count: not counted (no threads), not 0.
			r.Threads = nil
		default:
			var n ThreadStateCounts
			for _, row := range r.Rows {
				n = n.Plus(row.ThreadStates)
			}
			for _, th := range r.TheirsOpen {
				n = n.Plus(th.ThreadStates)
			}
			r.Threads = &n
		}
		t.More += r.More
		for _, row := range r.Rows {
			t.Changes++
			t.Awaiting += row.Awaiting
			if NeedsYou(row.Mark) {
				t.NeedsYou++
			}
			switch row.Mark {
			case MarkUser:
				t.User++
			case MarkAgent:
				t.Agent++
			case MarkSending:
				t.Sending++
			case MarkHeld:
				t.Held++
			case MarkFailed:
				t.Failed++
			case MarkPRClosed:
				t.PRClosed++
			}
		}
	}
	return s
}
