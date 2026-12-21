package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The agents watching on the screens, attacked (design-status.md 10.4, 10.6): narrow widths,
// control characters in what the record held, the clock's skew.

func TestDashWatchAttackNarrowAndControl(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 30, 50, 80, 160} {
		c := dashModel(t, w, 30)
		now := reposNow
		c.watches = []app.Watch{
			{Scope: "acme/api", Writer: "agent:mcp:a", Lane: review.Lane("prj\x1b[2J\n-x"), Since: now, Until: now.Add(time.Minute)},
			{Scope: "acme/api", Writer: "agent:mcp:b", Since: now, Until: now.Add(time.Minute), ServerLane: review.Lane("srv\x1b]0;t\x07")},
			{Scope: "acme/web", Writer: "agent:mcp:c", Lane: review.Lane(strings.Repeat("長い", 40)), Since: now, Until: now.Add(time.Minute)},
		}
		raw := c.View().Content
		if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]0;") {
			t.Errorf("w=%d: a control sequence reached the screen", w)
		}
		for i, line := range strings.Split(ansi.Strip(raw), "\n") {
			if cw := ansi.StringWidth(line); cw > w {
				t.Errorf("w=%d line %d is %d cells wide: %q", w, i, cw, line)
			}
		}
	}
}

func TestDashWatchAttackClockSkewAndEmpty(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 160, 30)
	now := reposNow
	// A record from the future (a clock set back) and one with no lane or change.
	c.watches = []app.Watch{
		{Scope: "acme/api", Writer: "agent:mcp:a", Lane: "future", Since: now.Add(24 * time.Hour), Until: now.Add(24*time.Hour + time.Minute)},
		{Scope: "acme/api", Writer: "agent:mcp:b", Lane: "prj-a", Since: now, Until: now.Add(time.Minute), Ended: now.Add(-time.Hour)},
	}
	s := crossScreen(c)
	if strings.Contains(s, "future ◉") {
		t.Errorf("a watch that has not begun is shown as watching:\n%s", s)
	}
}

func TestAgentTabWatchAttackLine(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	for name, w := range map[string]readmodel.ChangeWatchers{
		"future since":   {Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateWatching, Since: future}}},
		"future ended":   {Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateReplying, Ended: &future}}},
		"future last":    {Last: future},
		"hours":          {Last: now.Add(-59 * time.Minute)},
		"bidi and nul":   {Watchers: []readmodel.Watcher{{Writer: "agent:mcp:‮evil\x00\x1b[31m", State: readmodel.WatchStateWatching, Since: now}}},
		"replying no at": {Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateReplying, Since: now}}},
	} {
		s := watchLine(i18n.Ja, w, now)
		if strings.ContainsAny(s, "\x00\x1b‮") {
			t.Errorf("%s: control characters: %q", name, s)
		}
		if strings.Contains(s, "%!") || strings.Contains(s, " -") {
			t.Errorf("%s: a negative or broken number: %q", name, s)
		}
	}
}
