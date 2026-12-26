package wire

import (
	"context"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
)

// The record of the agents' waits (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10 章):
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
	pane, socket := approvalkey.WatchTerminal(env.Get(o.env, "HERDR_PANE_ID"), env.Get(o.env, "HERDR_SOCKET_PATH"))
	if pane == "" {
		block, at, _ := rexSelf(o.env)
		pane, socket = approvalkey.WatchTerminal(block, at)
	}
	return agentWatchLog{a: approvalkey.NewAgentWatches(filepath.Join(state, approvalkey.AgentWatchFile), in), pane: pane, socket: socket}
}

// watchReaderOf is the record as the statuses read it (they write none).
func watchReaderOf(o options) app.WatchLog {
	return watchLogOf(o, approvalkey.NoRepo())
}

// storeScopeOf is the owner/name the store of common sends to (its repo_meta, as the waits
// write it: app.Query's watchStart), "" when it is not known. The store is opened only to
// read, never made nor migrated.
func storeScopeOf(common repopath.Common) func(context.Context) string {
	return func(ctx context.Context) string {
		ro, err := store.OpenReadOnly(ctx, common)
		if err != nil {
			return ""
		}
		defer ro.Close()
		var out string
		_ = ro.View(ctx, func(t *store.ReadTx) error {
			m, ok, err := t.RepoMeta()
			if err == nil && ok && m.Owner != "" && m.Name != "" {
				out = m.Owner + "/" + m.Name
			}
			return err
		})
		return out
	}
}

// agentWatchLog makes approvalkey's record an app.WatchLog. pane and socket are the herdr or
// rex screen this process runs in, as its environment says (#433, openspec/changes/archive/2026-12-26-agent-nudge
// design-agents.md 1.3; "" for none): written with its waits, only a mark on the screens.
type agentWatchLog struct {
	a            *approvalkey.AgentWatches
	pane, socket string
}

func (l agentWatchLog) Mark(w app.Watch) (bool, error) {
	now := w.Since
	if !w.Ended.IsZero() {
		now = w.Ended
	}
	return l.a.Mark(approvalkey.WatchRecord{Scope: w.Scope, Writer: w.Writer, Via: w.Via, Lane: string(w.Lane),
		Change: string(w.Change), ServerLane: string(w.ServerLane), Since: w.Since, Until: w.Until, Ended: w.Ended, Idle: w.Idle,
		Pane: l.pane, Socket: l.socket}, now)
}

func (l agentWatchLog) Watches() []app.Watch {
	rs := l.a.Read()
	out := make([]app.Watch, 0, len(rs))
	for _, r := range rs {
		w := app.Watch{Scope: r.Scope, Writer: r.Writer, Via: r.Via, Lane: review.Lane(r.Lane),
			ServerLane: review.Lane(r.ServerLane), Since: r.Since, Until: r.Until, Ended: r.Ended, Idle: r.Idle,
			Pane: r.Pane, Socket: r.Socket, Got: r.Got}
		if r.Change != "" {
			id, err := review.ParseChangeID(r.Change)
			if err != nil {
				continue // the record checked it; one that is not a change id is not shown
			}
			w.Change = id
		}
		out = append(out, w)
	}
	return out
}

var _ app.WatchLog = agentWatchLog{}
