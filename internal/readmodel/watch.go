package readmodel

import "time"

// The states of a watcher (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.3).
const (
	// WatchStateWatching: it waits now.
	WatchStateWatching = "watching"
	// WatchStateReplying: it ended its wait less than 2 minutes ago (it answers, before it
	// waits again).
	WatchStateReplying = "replying"
)

// Watcher is an agent that waits on a repository (wait_for_request, wait_for_review,
// list_messages' wait_sec and their commands): get_status's watchers and `yugao status
// --watchers` (design-status.md 10.5), and the TUI's line of the agent tab. It is shown
// only; nothing is decided by it. Writer is the agent's own name, cleaned (termsafe.Visible).
type Watcher struct {
	Repo   string `json:"repo"`
	Writer string `json:"writer"`
	Via    string `json:"via"`
	Lane   string `json:"lane"`
	Change string `json:"change"`
	// ServerLane is the MCP server's lane (`yugao mcp --lane`; "" for none): a hint, not a
	// narrowing.
	ServerLane string     `json:"server_lane,omitempty"`
	State      string     `json:"state"`
	Since      time.Time  `json:"since"`
	Until      time.Time  `json:"until"`
	Ended      *time.Time `json:"ended,omitempty"`
	// Idle: it ended its wait with nothing given to it, so it answers nothing (the TUI's
	// words only: not in the JSON).
	Idle bool `json:"-"`
}

// ChangeWatchers are the watchers of one change (the TUI's agent tab): those watching or
// replying, the newest first, and when the last of the others ended (zero: none in the last
// hour).
type ChangeWatchers struct {
	Watchers []Watcher
	Last     time.Time
}
