package wire

import (
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
)

// The record of the agents' waits (openspec/changes/agent-watch design-status.md 10 章):
// the state folder's agent-watch.json (approvalkey.AgentWatchFile), next to agent-seen.json.
// The waits write it (app.Query.WithWatch); get_status's and `yugao status`'s watchers and
// the TUI read it.

// WithWatchLane is the MCP server's lane (`yugao mcp --lane`) written with its waits: a
// hint for the screens, never a narrowing. The commands give none.
func WithWatchLane(lane review.Lane) Option {
	return func(o *options) { o.watchLane = lane }
}

// watchLogOf is the record in o's state folder, which must not be inside the repositories
// in; nil when there is no state folder (then nothing is written nor read).
func watchLogOf(o options, in []approvalkey.Inside) app.WatchLog {
	state, err := stateDirOf(o)
	if err != nil {
		return nil
	}
	return agentWatchLog{approvalkey.NewAgentWatches(filepath.Join(state, approvalkey.AgentWatchFile), in)}
}

// agentWatchLog makes approvalkey's record an app.WatchLog.
type agentWatchLog struct{ a *approvalkey.AgentWatches }

func (l agentWatchLog) Mark(w app.Watch) (bool, error) {
	now := w.Since
	if !w.Ended.IsZero() {
		now = w.Ended
	}
	return l.a.Mark(approvalkey.WatchRecord{Scope: w.Scope, Writer: w.Writer, Via: w.Via, Lane: string(w.Lane),
		Change: string(w.Change), ServerLane: string(w.ServerLane), Since: w.Since, Until: w.Until, Ended: w.Ended}, now)
}

func (l agentWatchLog) Watches() []app.Watch {
	rs := l.a.Read()
	out := make([]app.Watch, 0, len(rs))
	for _, r := range rs {
		out = append(out, app.Watch{Scope: r.Scope, Writer: r.Writer, Via: r.Via, Lane: review.Lane(r.Lane),
			Change: review.ChangeID(r.Change), ServerLane: review.Lane(r.ServerLane), Since: r.Since, Until: r.Until, Ended: r.Ended})
	}
	return out
}

var _ app.WatchLog = agentWatchLog{}
