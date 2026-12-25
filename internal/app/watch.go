package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The waits a Watch says (Watch.Via): the MCP tools' names, which the commands (`yugao
// agent wait`, `review wait`, `agent messages --wait`) share.
const (
	WatchViaRequest  = "wait_for_request"
	WatchViaReview   = "wait_for_review"
	WatchViaMessages = "list_messages"
)

// WatchReplying is how long after its wait ended an agent is still shown, as answering
// before it waits again (design-status.md 10.3).
const WatchReplying = 2 * time.Minute

// WatchLastShown is how long the screens say when the last watcher left.
const WatchLastShown = time.Hour

// Watch is one agent's wait (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.2): who waits
// (Writer), on what (Scope, the repository's owner/name or LocalWatchScope; Lane and Change
// narrow it, "" for none), through what (Via) and when. ServerLane is the MCP server's lane,
// a hint for the screens. Ended is zero while it waits; Idle is an end with nothing given to
// the agent (its time ran out, or it was stopped). It is the agents' word: it is shown, and
// may only hold back what yugao does by itself (nudge.go, the cleanup of a worktree), never
// choose where or what.
//
// Pane and Socket are the terminal the agent said it runs in ("" for not known; #433), never
// given to the agents (WatcherOf leaves them out). Got is when a wait of the same writer,
// way, narrowing and terminal last gave the agent something (the log keeps it).
type Watch struct {
	Scope, Writer, Via string
	Lane               review.Lane
	Change             review.ChangeID
	ServerLane         review.Lane
	Since, Until       time.Time
	Ended              time.Time
	Idle               bool
	Pane, Socket       string
	Got                time.Time
}

// MergeWatches are ws as the screens and the statuses show them: one for the same writer on
// the same narrowing, though the log keeps one for each way of waiting and terminal (#433):
// one still waiting at now, else the newest. The order of the first of each stays.
func MergeWatches(ws []Watch, now time.Time) []Watch {
	type key struct {
		scope, writer string
		lane          review.Lane
		change        review.ChangeID
	}
	at := map[key]int{}
	out := make([]Watch, 0, len(ws))
	for _, w := range ws {
		k := key{w.Scope, w.Writer, w.Lane, w.Change}
		i, ok := at[k]
		if !ok {
			at[k] = len(out)
			out = append(out, w)
			continue
		}
		on, was := WatchState(w, now) == readmodel.WatchStateWatching, WatchState(out[i], now) == readmodel.WatchStateWatching
		if on && !was || on == was && w.Since.After(out[i].Since) {
			out[i] = w
		}
	}
	return out
}

// LocalWatchScope is the Watch.Scope of a repository without GitHub's owner/name, by its
// store's epoch ("" for none): of an owner/name's form, but no owner of GitHub's has a dot.
func LocalWatchScope(epoch string) string {
	if epoch == "" {
		return ""
	}
	return ".local/" + epoch
}

// repoWatchScope is the Watch.Scope of the repository tx reads ("" when it is not known).
func repoWatchScope(tx ReadTx) (string, error) {
	m, _, err := tx.RepoMeta()
	if err != nil || m.Repo() != "" {
		return m.Repo(), err
	}
	epoch, err := tx.EventEpoch()
	return LocalWatchScope(epoch), err
}

// WatchLog keeps the watches outside the stores (the state folder's agent-watch.json;
// wire gives approvalkey's). Mark answers false when it did not write a wait's start (the
// same agent and narrowing began less than 10 seconds ago): then no end is written either.
// Watches are every repository's.
type WatchLog interface {
	Mark(w Watch) (bool, error)
	Watches() []Watch
}

// WatchState is the state of w at now (design-status.md 10.3): watching while it waits
// (not one that begins after now: a clock gone back),
// replying for WatchReplying after it ended, else "".
func WatchState(w Watch, now time.Time) string {
	switch {
	case w.Ended.IsZero() && w.Until.After(now) && !w.Since.After(now):
		return readmodel.WatchStateWatching
	case !w.Ended.IsZero() && now.Sub(w.Ended) <= WatchReplying:
		return readmodel.WatchStateReplying
	}
	return ""
}

// WatchCovers reports whether w watches the change c of lane on its repository: its
// change is c, or it names no change and no lane or lane (design-status.md 10.3).
func WatchCovers(w Watch, c review.ChangeID, lane review.Lane) bool {
	if w.Change != "" {
		return w.Change == c
	}
	return w.Lane == "" || w.Lane == lane
}

// SameScope reports whether two owner/names are the same repository (GitHub's names are
// of no case).
func SameScope(a, b string) bool { return a != "" && strings.EqualFold(a, b) }

// WatcherOf is w as the screens and get_status show it, in state.
func WatcherOf(w Watch, state string) readmodel.Watcher {
	out := readmodel.Watcher{Repo: termsafe.Visible(w.Scope), Writer: termsafe.Visible(w.Writer), Via: w.Via,
		Lane: string(w.Lane), Change: string(w.Change), ServerLane: string(w.ServerLane), State: state,
		Since: w.Since.UTC(), Until: w.Until.UTC(), Idle: w.Idle}
	if !w.Ended.IsZero() {
		e := w.Ended.UTC()
		out.Ended = &e
	}
	return out
}

// WatchRank orders the watchers on the screens, the least first: watching, writing an
// answer, given nothing (idle).
func WatchRank(state string, idle bool) int {
	switch {
	case state == readmodel.WatchStateWatching:
		return 0
	case !idle:
		return 1
	}
	return 2
}

// sortWatchers puts them by WatchRank, then the newest first.
func sortWatchers(ws []readmodel.Watcher) {
	slices.SortStableFunc(ws, func(a, b readmodel.Watcher) int {
		if d := WatchRank(a.State, a.Idle) - WatchRank(b.State, b.Idle); d != 0 {
			return d
		}
		return b.Since.Compare(a.Since)
	})
}

// WithWatch makes the waits (Wait, WaitRequests, WaitThreadMessages) write who waits in log, with
// the MCP server's lane serverLane ("" for none). nil writes nothing.
func (q *Query) WithWatch(log WatchLog, serverLane review.Lane) *Query {
	q.watch, q.watchLane = log, serverLane
	return q
}

// watchStart writes that viewer waits, through via, on the change c (or the lane) for
// timeout, and returns what writes its end (idle: with nothing given to viewer). Nothing is
// written for a writer not an agent, without a log or a repository's scope, and a failure is
// let be: the wait's answer is the same (design-status.md 10.2).
func (q *Query) watchStart(ctx context.Context, viewer actor.Actor, via string, lane review.Lane, c review.ChangeID, timeout time.Duration) func(idle bool) {
	if q.watch == nil || !viewer.IsAgent() {
		return func(bool) {}
	}
	var scope string
	if err := q.store.View(ctx, func(tx ReadTx) (err error) {
		scope, err = repoWatchScope(tx)
		return err
	}); err != nil || scope == "" {
		return func(bool) {}
	}
	now := q.now()
	w := Watch{Scope: scope, Writer: string(viewer), Via: via, Lane: lane, Change: c, ServerLane: q.watchLane,
		Since: now, Until: now.Add(timeout)}
	if ok, err := q.watch.Mark(w); err != nil || !ok {
		return func(bool) {}
	}
	return func(idle bool) {
		w.Ended, w.Idle = q.now(), idle
		if w.Ended.Before(w.Since) {
			w.Ended = w.Since
		}
		_, _ = q.watch.Mark(w)
	}
}

// ChangeWatchers are the agents watching the change changeRef names, or answering after
// they did (design-status.md 10.3; the TUI's agent tab): none without a log or a
// repository's scope. It writes nothing.
func (q *Query) ChangeWatchers(ctx context.Context, changeRef string) (readmodel.ChangeWatchers, error) {
	out := readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{}}
	if q.watch == nil {
		return out, nil
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	var scope string
	var lane review.Lane
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if scope, err = repoWatchScope(tx); err != nil {
			return err
		}
		c, err := tx.Change(id)
		lane = review.LaneOf(string(c.Lane))
		return err
	})
	if err != nil || scope == "" {
		return out, err
	}
	now := q.now()
	for _, w := range MergeWatches(q.watch.Watches(), now) {
		if !SameScope(w.Scope, scope) || !WatchCovers(w, id, lane) {
			continue
		}
		if st := WatchState(w, now); st != "" {
			out.Watchers = append(out.Watchers, WatcherOf(w, st))
			continue
		}
		last := w.Ended
		if last.IsZero() {
			last = w.Until
		}
		if now.Sub(last) <= WatchLastShown && last.After(out.Last) {
			out.Last = last
		}
	}
	sortWatchers(out.Watchers)
	return out, nil
}

// watchersOf are the watchers, watching or replying, of the repositories scopes, read from
// log at now (get_status's watchers).
func watchersOf(log WatchLog, scopes []string, now time.Time) []readmodel.Watcher {
	out := []readmodel.Watcher{}
	if log == nil {
		return out
	}
	for _, w := range MergeWatches(log.Watches(), now) {
		if !slices.ContainsFunc(scopes, func(s string) bool { return SameScope(s, w.Scope) }) {
			continue
		}
		if st := WatchState(w, now); st != "" {
			out = append(out, WatcherOf(w, st))
		}
	}
	sortWatchers(out)
	return out
}
