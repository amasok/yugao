package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The agents watching (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.4): the agent tab's
// line under its title, the dashboard's lanes watched on its top line, and the mark of the
// f screen's column of lanes. Here they are shown only; app.NudgeDesk also holds back the line
// it puts in a terminal by them (#433).

var (
	tWatchOn       = i18n.New("見張り中: %s (%s)", "watching: %s (%s)")
	tWatchLaneFor  = i18n.New("lane: %s・%s前から", "lane: %s, for %s")
	tWatchFor      = i18n.New("%s前から", "for %s")
	tWatchReplying = i18n.New("返事を書いています・%s前", "replying, %s ago")
	tWatchIdle     = i18n.New("待ちを終えました・%s前", "its wait ended %s ago")
	tWatchIdleOn   = i18n.New("待ちを終えました: %s (%s前)", "its wait ended: %s (%s ago)")
	tWatchMore     = i18n.New(" ほか %d", " and %d more")
	tWatchNone     = i18n.New("見張っているエージェントはいません", "no agent is watching")
	tWatchLast     = i18n.New("見張っているエージェントはいません (最後: %s前)", "no agent is watching (last: %s ago)")
	tWatchSecs     = i18n.New("%d 秒", "%d s")
	tWatchMins     = i18n.New("%d 分", "%d min")
	tWatchHours    = i18n.New("%d 時間", "%d h")
	tWatchDash     = i18n.New("見張り:", "watching:")
	tWatchAll      = i18n.New("全体", "all")
	tWatchAllOf    = i18n.New("全体 (%s)", "all (%s)")
	tWatchDashMore = i18n.New("+%d", "+%d")

	tAgentOnVia     = i18n.New("agent: つながっている (%s、%s前)", "agent: connected (%s, %s ago)")
	tAgentOn        = i18n.New("agent: つながっている (%s前)", "agent: connected (%s ago)")
	tAgentWritesVia = i18n.New("agent: つながっている (%s、返事を書いています)", "agent: connected (%s, writing its answer)")
	tAgentWrites    = i18n.New("agent: つながっている (返事を書いています)", "agent: connected (writing its answer)")
	tAgentIdleVia   = i18n.New("agent: 待ちを終えた (%s、%s前)", "agent: its wait ended (%s, %s ago)")
	tAgentIdle      = i18n.New("agent: 待ちを終えた (%s前)", "agent: its wait ended (%s ago)")
)

// watchMark is the mark of a lane watched.
const watchMark = "◉"

// maxLaneShown is how many cells of a lane, or of an agent's name, the dashboard shows.
const maxLaneShown = 24

// watchFor is how long d is, in seconds, minutes or hours.
func watchFor(l i18n.Lang, d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return tWatchSecs.F(l, int(d/time.Second))
	case d < time.Hour:
		return tWatchMins.F(l, int(d/time.Minute))
	}
	return tWatchHours.F(l, int(d/time.Hour))
}

// endedText is the words of a wait that ended ago: the agent writes its answer, or was given
// nothing to answer (idle).
func endedText(l i18n.Lang, idle bool, ago time.Duration) string {
	if idle {
		return tWatchIdle.F(l, watchFor(l, ago))
	}
	return tWatchReplying.F(l, watchFor(l, ago))
}

// watchLine is the agent tab's line of the watchers w at now.
func watchLine(l i18n.Lang, w readmodel.ChangeWatchers, now time.Time) string {
	if len(w.Watchers) == 0 {
		if !w.Last.IsZero() {
			return tWatchLast.F(l, watchFor(l, now.Sub(w.Last)))
		}
		return tWatchNone.In(l)
	}
	x := w.Watchers[0]
	on, how := tWatchOn, ""
	switch {
	case x.State == readmodel.WatchStateReplying && x.Ended != nil && x.Idle:
		on, how = tWatchIdleOn, watchFor(l, now.Sub(*x.Ended))
	case x.State == readmodel.WatchStateReplying && x.Ended != nil:
		how = endedText(l, false, now.Sub(*x.Ended))
	case x.Lane != "":
		how = tWatchLaneFor.F(l, oneLine(termsafe.Visible(x.Lane)), watchFor(l, now.Sub(x.Since)))
	default:
		how = tWatchFor.F(l, watchFor(l, now.Sub(x.Since)))
	}
	s := on.F(l, oneLine(termsafe.Visible(x.Writer)), how)
	if n := len(w.Watchers) - 1; n > 0 {
		s += tWatchMore.F(l, n)
	}
	return s
}

// watchMsg is the watchers of a change read.
type (
	watchMsg  = late.Reply[changeTicket, watchRead]
	watchRead struct {
		w   readmodel.ChangeWatchers
		err error
	}
)

// loadWatch reads the watchers of the open change (every tick: the file is read again only
// when it changed).
func (m *Model) loadWatch() tea.Cmd {
	if m.opt.Watchers == nil || m.changeID == "" || m.watchBusy {
		return nil
	}
	m.watchBusy = true
	id, read, ctx := m.changeID, m.opt.Watchers, m.ctx
	return func() tea.Msg {
		w, err := read(ctx, id)
		return late.Of(changeTicket(id), watchRead{w: w, err: err})
	}
}

// gotWatch keeps the watchers read, when they are of the change open.
func (m *Model) gotWatch(msg watchMsg) {
	m.watchBusy = false
	read, ok := msg.Take(m.changeSlot())
	if !ok {
		m.watch, m.watchOf = readmodel.ChangeWatchers{}, ""
		return
	}
	if read.err != nil {
		return // the line keeps what it had: it is shown only
	}
	m.watch, m.watchOf = read.w, m.changeID
}

// watchShown is the agent tab's line, "" when none was read for the open change.
func (m *Model) watchShown() string {
	if m.opt.Watchers == nil || m.watchOf == "" || m.watchOf != m.changeID {
		return ""
	}
	return watchLine(m.lang, m.watch, m.opt.Now())
}

// unwatched reports whether no agent watches the open change nor replies, as last read
// (false when none was read).
func (m *Model) unwatched() bool { return m.watchShown() != "" && len(m.watch.Watchers) == 0 }

// replying is the agent whose wait on the open change ended a moment ago and that has not
// waited again (it writes its answer), the newest, as last read (nil: none). One given
// nothing to answer is not (Idle).
func (m *Model) replying() *readmodel.Watcher {
	if m.watchShown() == "" {
		return nil
	}
	for i, w := range m.watch.Watchers {
		if w.State == readmodel.WatchStateReplying && w.Ended != nil && !w.Idle {
			return &m.watch.Watchers[i]
		}
	}
	return nil
}

// crossWatchMsg is the watches read for the dashboard, and whether yugao asks the agents by
// itself.
type crossWatchMsg struct {
	ws   []app.Watch
	auto bool
}

// readWatches reads the watches (CrossOptions.Watches) and CrossOptions.AutoRequest, each
// tick.
func (c *CrossModel) readWatches() tea.Cmd {
	read, auto := c.opt.Watches, c.opt.AutoRequest
	if read == nil && auto == nil {
		return nil
	}
	return func() tea.Msg {
		var msg crossWatchMsg
		if read != nil {
			msg.ws = read()
		}
		msg.auto = auto != nil && auto()
		return msg
	}
}

// watchedLanes are the lanes watched now, as the dashboard's top line says them
// (design-status.md 10.4): a watch's lane, the lane of the change it watches (none when it
// is not known), or 全体 (with the MCP server's lane, when it has one) for a watch of a
// whole repository. Only the registered repositories' (the one of the dashboard, when it is
// narrowed to one) are counted. The order is the newest watch's first.
func (c *CrossModel) watchedLanes() []string {
	var out []string
	for _, w := range c.watchesHere() {
		var lane string
		switch {
		case w.Lane != "":
			lane = string(w.Lane)
		case w.Change != "":
			lane = c.changeLane(w)
			if lane == "" {
				continue
			}
		case w.ServerLane != "":
			lane = tWatchAllOf.F(c.lang, string(w.ServerLane))
		default:
			lane = tWatchAll.In(c.lang)
		}
		if !slices.Contains(out, lane) {
			out = append(out, lane)
		}
	}
	return out
}

// watchesHere are the watches on now, or ended a moment ago (app.WatchState), of the
// registered repositories (the one of the dashboard, when it is narrowed to one), the
// newest first.
func (c *CrossModel) watchesHere() []app.Watch {
	if len(c.watches) == 0 {
		return nil
	}
	var scopes []string
	one := ""
	if c.dash != nil {
		one = c.dash.oneRepo()
	}
	for _, r := range c.reg.Repos {
		if r.GitHub != "" && (one == "" || r.RepoKey() == one) {
			scopes = append(scopes, r.GitHub)
		}
	}
	if c.opt.Here != nil && (one == "" || one == c.opt.Here.Key) {
		if s := c.scopeOf(c.opt.Here.Key); s != "" {
			scopes = append(scopes, s)
		}
	}
	for k, r := range c.repos {
		if r.LocalWatch != "" && (one == "" || k == one) {
			scopes = append(scopes, r.LocalWatch)
		}
	}
	now := c.opt.Now()
	ws := slices.DeleteFunc(slices.Clone(c.watches), func(w app.Watch) bool {
		return app.WatchState(w, now) == "" || !slices.ContainsFunc(scopes, func(s string) bool { return app.SameScope(s, w.Scope) })
	})
	slices.SortStableFunc(ws, func(a, b app.Watch) int { return b.Since.Compare(a.Since) })
	return ws
}

// watchRank is app.WatchRank of w at now.
func watchRank(w app.Watch, now time.Time) int { return app.WatchRank(app.WatchState(w, now), w.Idle) }

// watchOn reports whether w is on the repository key: written with its owner/name, or with
// its store's own scope (CrossRepo.LocalWatch).
func (c *CrossModel) watchOn(w app.Watch, key string) bool {
	return app.SameScope(c.scopeOf(key), w.Scope) || app.SameScope(c.repos[key].LocalWatch, w.Scope)
}

// agentText is the dashboard's word of an agent connected (openspec/changes/local-canvas
// design-dash.md 3): the newest wait on now, else the newest ended a moment ago (the agent
// writes its answer, or was given nothing); "" for none, which says nothing of an agent that
// does not wait.
func (c *CrossModel) agentText() string {
	ws := c.watchesHere()
	if len(ws) == 0 {
		return ""
	}
	now := c.opt.Now()
	// (the newest of the least rank)
	w := slices.MinFunc(ws, func(a, b app.Watch) int { return watchRank(a, now) - watchRank(b, now) })
	on := app.WatchState(w, now) == readmodel.WatchStateWatching
	via := ""
	switch {
	case strings.HasPrefix(w.Writer, "agent:mcp:"):
		via = "MCP"
	case w.Writer == "agent:cli":
		via = "CLI"
	}
	since := watchFor(c.lang, now.Sub(w.Since))
	switch {
	case on && via != "":
		return tAgentOnVia.F(c.lang, via, since)
	case on:
		return tAgentOn.F(c.lang, since)
	case w.Idle && via != "":
		return tAgentIdleVia.F(c.lang, via, watchFor(c.lang, now.Sub(w.Ended)))
	case w.Idle:
		return tAgentIdle.F(c.lang, watchFor(c.lang, now.Sub(w.Ended)))
	case via != "":
		return tAgentWritesVia.F(c.lang, via)
	}
	return tAgentWrites.In(c.lang)
}

// rowWatch is the watch that covers row r's change (app.WatchCovers): by app.WatchRank,
// then the newest; ok false when no agent watches it.
func (c *CrossModel) rowWatch(r readmodel.DashRow) (w app.Watch, ok bool) {
	if r.Change == nil || len(c.watches) == 0 {
		return w, false
	}
	id, err := review.ParseChangeID(r.ChangeID)
	if err != nil {
		return w, false
	}
	now := c.opt.Now()
	for _, x := range c.watches {
		if app.WatchState(x, now) == "" || !c.watchOn(x, r.Key) || !app.WatchCovers(x, id, r.Change.Lane) {
			continue
		}
		if d := watchRank(x, now) - watchRank(w, now); !ok || d < 0 || d == 0 && x.Since.After(w.Since) {
			w, ok = x, true
		}
	}
	return w, ok
}

// changeLane is the lane of the change w watches, from the dashboard's rows ("" when it is
// not there or has none).
func (c *CrossModel) changeLane(w app.Watch) string {
	for _, rows := range c.dashAll() {
		for _, r := range rows {
			if r.ChangeID == string(w.Change) && r.Change != nil && c.watchOn(w, r.Key) {
				return string(r.Change.Lane)
			}
		}
	}
	return ""
}

// laneWatched reports whether lane is watched now (the f screen's mark).
func (c *CrossModel) laneWatched(lane string) bool {
	return lane != "" && slices.Contains(c.watchedLanes(), lane)
}

// watchDashText is the dashboard's words of the lanes watched, at most 4 and +N: "" for none.
func (c *CrossModel) watchDashText() string {
	lanes := c.watchedLanes()
	if len(lanes) == 0 {
		return ""
	}
	shown := lanes[:min(len(lanes), 4)]
	parts := make([]string, 0, len(shown)+2)
	parts = append(parts, tWatchDash.In(c.lang))
	for _, l := range shown {
		parts = append(parts, cut(termsafe.Visible(l), maxLaneShown)+" "+watchMark)
	}
	if n := len(lanes) - len(shown); n > 0 {
		parts = append(parts, tWatchDashMore.F(c.lang, n))
	}
	return strings.Join(parts, " ")
}
