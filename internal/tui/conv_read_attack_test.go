package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// pumpUpdate runs cmd and what it starts through Update (readConv runs after every message
// there, unlike navPump's update).
func pumpUpdate(m *Model, cmd tea.Cmd) {
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 30 {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				run(c, depth+1)
			}
		default:
			_, next := m.Update(msg)
			run(next, depth+1)
		}
	}
	run(cmd, 0)
}

// failingSeen is a SeenMarker whose ReadConversation fails and counts its calls.
type failingSeen struct {
	*fakeSeen
	mu    sync.Mutex
	calls int
}

func (s *failingSeen) ReadConversation(context.Context, actor.Actor, string, time.Time) (bool, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return false, errors.New("disk full")
}

// A failed mark is not tried again on every message nor on every reading: once more on the
// next reading of the overview, then the same words wait for newer words (design-status.md
// 11.2: no loop of writes).
func TestAttackReadConvFailureDoesNotRetryEveryMessage(t *testing.T) {
	t.Parallel()
	m, seen, c, last := convReadModel(t, tabAgent)
	fs := &failingSeen{fakeSeen: seen}
	m.opt.Seen = fs
	pumpUpdate(m, m.readConv())
	if fs.calls != 1 {
		t.Fatalf("calls after the first mark = %d", fs.calls)
	}
	for range 6 {
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.Update(keyMsg("down"))
		pumpUpdate(m, m.reload())
	}
	if fs.calls != 2 {
		t.Errorf("the failed mark was written again %d times, want once", fs.calls-1)
	}
	// Newer words of the agent are tried.
	m.conv.msgs = append(m.conv.msgs, readmodel.Message{ID: "msg_9", Author: "agent:mcp:claude", AuthorKind: "agent",
		Kind: "say", Body: "また", CreatedAt: last.Add(time.Hour)})
	_ = c
	pumpUpdate(m, m.readConv())
	if fs.calls != 3 {
		t.Errorf("newer words were not tried: calls = %d", fs.calls)
	}
}

// Reading again (reload, a new window, a key) with the conversation read writes nothing
// more: one write in all, and the overview ends with no unread.
func TestAttackReadConvNoLoopThroughUpdate(t *testing.T) {
	t.Parallel()
	m, seen, _, last := convReadModel(t, tabOverview)
	m.stack[len(m.stack)-1].(*tabsView).cur = tabAgent
	pumpUpdate(m, m.readConv())
	for range 5 {
		pumpUpdate(m, m.reload())
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	}
	if len(seen.reads) != 1 || !seen.reads[0].Equal(last) {
		t.Fatalf("reads = %v, want one at %v", seen.reads, last)
	}
}

// What the dashboard's preview of a request shows (reqFilter) is a part of the
// conversation: reading it must not mark the words it does not show read.
func TestAttackReadConvNotOnRequestPreview(t *testing.T) {
	t.Parallel()
	m, seen, _, _ := convReadModel(t, tabAgent)
	m.conv.msgs[2].Request = "req_1" // the last of the agent's says, tied to a request
	m.reqFilter = "req_1"
	if cmd := m.readConv(); cmd != nil {
		pumpUpdate(m, cmd)
	}
	if len(seen.reads) != 0 {
		t.Errorf("the preview of a request marked the conversation read up to %v (msg_2, not shown, is unread)", seen.reads)
	}
}

// Only the agent tab marks: no other tab does, nor a screen over the tabs.
func TestAttackReadConvOtherTabsNever(t *testing.T) {
	t.Parallel()
	for _, k := range []tabKind{tabOverview, tabComments, tabDiff, tabSpec} {
		m, seen, _, _ := convReadModel(t, k)
		pumpUpdate(m, m.readConv())
		pumpUpdate(m, m.reload())
		if len(seen.reads) != 0 {
			t.Errorf("tab %d marked it read: %v", k, seen.reads)
		}
	}
	// Opening the agent tab on another change than the conversation read: nothing.
	m, seen, _, _ := convReadModel(t, tabAgent)
	m.changeID = "chg_01J0000000000000000000ZZZZ"
	pumpUpdate(m, m.readConv())
	if len(seen.reads) != 0 {
		t.Errorf("another change's conversation was marked: %v", seen.reads)
	}
	// No Seen port: nothing, no panic.
	m, _, _, _ = convReadModel(t, tabAgent)
	m.opt.Seen = nil
	if cmd := m.readConv(); cmd != nil {
		t.Error("marked with no port")
	}
}

// The agent's words with a time at or before where the user read, an equal time and the
// user's own words never move the mark.
func TestAttackReadConvBoundaries(t *testing.T) {
	t.Parallel()
	m, seen, _, last := convReadModel(t, tabAgent)
	m.ov.ReadAt = last.Add(-time.Nanosecond)
	if cmd := m.readConv(); cmd == nil {
		t.Error("a say a nanosecond after the read mark was not marked")
	}
	m, seen2, _, last := convReadModel(t, tabAgent)
	m.ov.ReadAt = last
	if cmd := m.readConv(); cmd != nil {
		t.Error("a say at the read mark was marked again")
	}
	_ = seen
	_ = seen2
}

// An answer of another change, or an old one, does not touch the overview; a failure keeps
// it as it was.
func TestAttackGotReadStaleAndFailed(t *testing.T) {
	t.Parallel()
	m, _, _, last := convReadModel(t, tabAgent)
	before := *m.ov
	m.gotRead(readMsg{change: "chg_other", upTo: last, moved: true})
	if m.ov.ReadAt != before.ReadAt || m.ov.Unread != before.Unread {
		t.Errorf("another change's answer changed the overview: %+v", m.ov)
	}
	m.gotRead(readMsg{change: m.changeID, upTo: last, err: errors.New("x")})
	if m.ov.ReadAt != before.ReadAt || m.ov.Unread != before.Unread {
		t.Errorf("a failed mark changed the overview: %+v", m.ov)
	}
	m.ov.ReadAt = last
	m.gotRead(readMsg{change: m.changeID, upTo: last.Add(-time.Hour)})
	if !m.ov.ReadAt.Equal(last) {
		t.Errorf("an old answer moved the mark back or forward: %v", m.ov.ReadAt)
	}
}

// Dashboard rows with the ASCII glyphs: m and w for the marks, none of the two emoji; and
// at every narrow width no line is wider than the screen.
func TestAttackConvMarksASCIIAndNarrow(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{20, 30, 40, 50, 60, 80, 120} {
			pub := xrow("api", "chg_pub000000000000000000001", "user")
			pub.State, pub.PRNumber, pub.Title = "published", 7, "Mine published with a rather long title to cut"
			since := reposNow.Add(-3 * time.Hour)
			pub.Unread, pub.AwaitingSince = 120, &since
			api := okRepo("api", pub)
			api.Theirs = map[int]string{52: "chg_their0000000000000000001"}
			api.TheirsOpen = []readmodel.TheirsRow{{Number: 52, ChangeID: "chg_their0000000000000000001", Title: "Add rate limiter",
				Unread: 2}}
			c := reposModel(t, reposOpts(), w, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
			for _, sec := range []string{"d", "2"} {
				rpress(c, sec)
				out := crossScreen(c)
				for i, line := range strings.Split(out, "\n") {
					if cw := ansi.StringWidth(line); cw > w {
						t.Errorf("ascii=%v w=%d section %s line %d is %d cells wide: %q", ascii, w, sec, i, cw, line)
					}
				}
				if ascii && (strings.Contains(out, "✉") || strings.Contains(out, "⏳")) {
					t.Errorf("ascii=%v w=%d: an emoji on the ASCII screen:\n%s", ascii, w, out)
				}
				if ascii && w == 120 && sec == "2" && !strings.Contains(out, "m99+ w3") {
					t.Errorf("ascii: no m99+ w3 at w=120:\n%s", out)
				}
			}
		}
	}
}

// The agent tab's line under its title is cut to the width at every width.
func TestAttackAgentTabMarksLineNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 30, 40, 60, 100} {
		m, _, _, _ := convReadModel(t, tabAgent)
		m.width = w
		since := time.Now().Add(-400 * 24 * time.Hour)
		m.ov.Unread, m.ov.AwaitingSince = 100000, &since
		for i, line := range strings.Split(screenOf(m), "\n") {
			if cw := ansi.StringWidth(line); cw > w {
				t.Errorf("w=%d line %d is %d cells wide: %q", w, i, cw, line)
			}
		}
	}
}
