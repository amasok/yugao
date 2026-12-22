package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/charmbracelet/x/ansi"
)

// The agents watching on the screens (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.4).

func watchAt(m *Model, w readmodel.ChangeWatchers) {
	m.opt.Watchers = func(context.Context, string) (readmodel.ChangeWatchers, error) { return w, nil }
	m.watchBusy = false
	navPump(m, m.loadWatch())
}

func TestAgentTabWatchLine(t *testing.T) {
	t.Parallel()
	m, _, _, _ := convReadModel(t, tabAgent)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	m.opt.Now = func() time.Time { return now }
	m.width = 100
	ended := now.Add(-30 * time.Second)
	for _, tc := range []struct {
		name string
		w    readmodel.ChangeWatchers
		want string
	}{
		{"a lane", readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{
			{Writer: "agent:mcp:claude-code", Lane: "prj-a", State: readmodel.WatchStateWatching, Since: now.Add(-12 * time.Second)},
			{Writer: "agent:cli", State: readmodel.WatchStateWatching, Since: now.Add(-time.Minute)}}},
			"見張り中: agent:mcp:claude-code (lane: prj-a・12 秒前から) ほか 1"},
		{"replying", readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{
			{Writer: "agent:cli", State: readmodel.WatchStateReplying, Since: now.Add(-time.Minute), Ended: &ended}}},
			"見張り中: agent:cli (返事を書いています・30 秒前)"},
		// Given nothing: it writes no answer (#260).
		{"idle", readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{
			{Writer: "agent:cli", State: readmodel.WatchStateReplying, Since: now.Add(-time.Minute), Ended: &ended, Idle: true}}},
			"待ちを終えました: agent:cli (30 秒前)"},
		{"none", readmodel.ChangeWatchers{}, "見張っているエージェントはいません"},
		{"none lately", readmodel.ChangeWatchers{Last: now.Add(-5 * time.Minute)}, "見張っているエージェントはいません (最後: 5 分前)"},
	} {
		watchAt(m, tc.w)
		if s := screenOf(m); !strings.Contains(s, tc.want) {
			t.Errorf("%s: no %q:\n%s", tc.name, tc.want, s)
		}
	}
	// The user's other marks stay under it.
	if s := screenOf(m); !strings.Contains(s, "未読 2") {
		t.Errorf("the read marks are gone:\n%s", s)
	}
}

func TestAgentTabWatchLineCleanAndNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 40, 80} {
		m, _, _, _ := convReadModel(t, tabAgent)
		m.width = w
		watchAt(m, readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{
			Writer: "agent:mcp:\x1b[2J\nevil" + strings.Repeat("長", 60), Lane: "prj-a", State: readmodel.WatchStateWatching, Since: time.Now()}}})
		s := m.render()
		if strings.Contains(s, "\x1b[2J") {
			t.Errorf("w=%d: a control sequence of the writer reached the screen", w)
		}
		for i, line := range strings.Split(ansi.Strip(s), "\n") {
			if cw := ansi.StringWidth(line); cw > w {
				t.Errorf("w=%d line %d is %d cells wide: %q", w, i, cw, line)
			}
		}
	}
}

func TestAgentTabWatchNoneWithoutReader(t *testing.T) {
	t.Parallel()
	m, _, _, _ := convReadModel(t, tabAgent)
	m.width = 100
	if s := screenOf(m); strings.Contains(s, "見張") {
		t.Errorf("a watch line without a reader:\n%s", s)
	}
}

func TestDashWatchedLanes(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 160, 30)
	now := reposNow
	c.watches = []app.Watch{
		{Scope: "acme/api", Writer: "agent:mcp:a", Lane: "prj-a", Since: now.Add(-3 * time.Second), Until: now.Add(time.Minute)},
		{Scope: "acme/web", Writer: "agent:mcp:b", Since: now.Add(-2 * time.Second), Until: now.Add(time.Minute), ServerLane: "prj-b"},
		{Scope: "ACME/API", Writer: "agent:mcp:c", Since: now.Add(-time.Second), Until: now.Add(time.Minute)},
		// A change only, not on the dashboard: its lane is not known, nothing is shown.
		{Scope: "acme/api", Writer: "agent:mcp:d", Change: "chg_none0000000000000000001", Since: now, Until: now.Add(time.Minute)},
		// Gone, and of a repository not registered.
		{Scope: "acme/api", Writer: "agent:mcp:e", Lane: "old", Since: now.Add(-time.Hour), Until: now.Add(-50 * time.Minute)},
		{Scope: "else/where", Writer: "agent:mcp:f", Lane: "else", Since: now, Until: now.Add(time.Minute)},
	}
	s := crossScreen(c)
	if !strings.Contains(s, "見張り: 全体 ◉ 全体 (prj-b) ◉ prj-a ◉") {
		t.Errorf("no watched lanes:\n%s", s)
	}
	for _, not := range []string{"old ◉", "else ◉", "+"} {
		if strings.Contains(strings.SplitN(s, "\n", 3)[1], not) {
			t.Errorf("%q shown:\n%s", not, s)
		}
	}
	// The f screen's column of lanes marks a lane watched.
	if !c.laneWatched("prj-a") || c.laneWatched("old") || c.laneWatched("") {
		t.Error("laneWatched")
	}
	opts := c.pickLanes(&dashPick{}, []readmodel.DashRow{{Section: readmodel.DashApprovals, Kind: readmodel.DashApproval, Lane: "prj-a"}})
	marked := false
	for _, o := range opts {
		marked = marked || o.val == "prj-a" && strings.HasSuffix(o.label, " "+watchMark)
	}
	if !marked {
		t.Errorf("prj-a not marked in the f screen: %+v", opts)
	}
	// More than 4: +N.
	for _, l := range []string{"l1", "l2", "l3", "l4"} {
		c.watches = append(c.watches, app.Watch{Scope: "acme/api", Writer: "agent:mcp:" + l, Lane: review.Lane("x" + l[1:]), Since: now, Until: now.Add(time.Minute)})
	}
	if s := crossScreen(c); !strings.Contains(s, "+3") {
		t.Errorf("no +3:\n%s", s)
	}
	// Nothing watching: nothing said.
	c.watches = nil
	if s := crossScreen(c); strings.Contains(s, "見張り:") {
		t.Errorf("watching said with none:\n%s", s)
	}
}
