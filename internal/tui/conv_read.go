package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What of the conversation with the agent the user has not read, and since when the user
// waits for the agent's answer (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11 章): the
// dashboard's rows (✉N ⏳…) and the agent tab's line under its title. The TUI marks the
// conversation read when the agent tab is on show with it read; nothing else does (web, CLI
// and MCP never do).

var (
	tConvUnread   = i18n.New("未読 %s", "%s unread") // unreadCount's
	tConvAwaiting = i18n.New("返事待ち %s", "waiting %s for the answer")
	tWaitedNow    = i18n.New("1 分未満", "<1m")
	tWaitedMins   = i18n.New("%d 分", "%dm")
	tWaitedHours  = i18n.New("%d 時間", "%dh")
	tWaitedDays   = i18n.New("%d 日", "%dd")
)

// maxUnreadShown is the most unread words a row counts: past it, "99+".
const maxUnreadShown = 99

// unreadCount is n as a row shows it.
func unreadCount(n int) string {
	if n > maxUnreadShown {
		return itoa(maxUnreadShown) + "+"
	}
	return itoa(n)
}

// waited is how long the user has waited since since, in short words (a time ahead of now,
// a store's value, is no wait yet).
func waited(l i18n.Lang, now, since time.Time) string {
	d := max(now.Sub(since), 0)
	switch {
	case d < time.Minute:
		return tWaitedNow.In(l)
	case d < time.Hour:
		return tWaitedMins.F(l, int(d/time.Minute))
	case d < 24*time.Hour:
		return tWaitedHours.F(l, int(d/time.Hour))
	}
	return tWaitedDays.F(l, int(d/(24*time.Hour)))
}

// convMarks are a dashboard row's marks of the conversation: ✉N and ⏳ with the time
// waited, "" when there is neither.
func convMarks(l i18n.Lang, unread int, since *time.Time, now time.Time) string {
	var parts []string
	if unread > 0 {
		parts = append(parts, gl().Unread+unreadCount(unread))
	}
	if since != nil {
		parts = append(parts, gl().Awaiting+strings.ReplaceAll(waited(l, now, *since), " ", ""))
	}
	return strings.Join(parts, " ")
}

// convMarksLine is the agent tab's line under its title: 未読 2 ・ 返事待ち 3 分, "" when
// there is neither.
func convMarksLine(l i18n.Lang, unread int, since *time.Time, now time.Time) string {
	var parts []string
	if unread > 0 {
		parts = append(parts, tConvUnread.F(l, unreadCount(unread)))
	}
	if since != nil {
		parts = append(parts, tConvAwaiting.F(l, waited(l, now, *since)))
	}
	return strings.Join(parts, tSep.In(l))
}

// readMsg is the end of a ReadConversation: not a doneMsg, which reads everything again
// when it succeeds and so would read the conversation again to mark it again (11.2).
type readMsg struct {
	change string
	upTo   time.Time
	moved  bool
	err    error
}

// lastAgentSay is the time of the last of the agents' words (kind say) of msgs, those the
// store counts as unread (store.conversationMarks: a writer agent:*), zero for none.
func lastAgentSay(msgs []readmodel.Message) time.Time {
	var last time.Time
	for _, msg := range msgs {
		if msg.Kind == "say" && strings.HasPrefix(string(msg.Author), "agent:") && msg.CreatedAt.After(last) {
			last = msg.CreatedAt
		}
	}
	return last
}

// markShown marks read what is on show, nil when nothing is to be: the conversation on the
// agent tab, read (gotConv) or come to (a tab, a screen closed; agent-watch
// design-status.md 11.2), the thread the diff's cursor is on (seeCard), and the head of a
// change opened from outside. Update runs it after every message; opened from outside, it
// marks nothing till the user's first key (#255).
func (m *Model) markShown() tea.Cmd {
	if m.unlooked {
		return nil
	}
	var cmds []tea.Cmd
	if id := m.headLater; id != "" {
		m.headLater = ""
		if id == m.changeID {
			cmds = append(cmds, m.markHeadSeen(id))
		}
	}
	if c := m.readConv(); c != nil {
		cmds = append(cmds, c)
	}
	if c := m.seeCard(); c != nil {
		cmds = append(cmds, c)
	}
	return tea.Batch(cmds...)
}

// readConv marks the open change's conversation read up to the last of the agents' words,
// when the agent tab is on show with the whole conversation read (not a request's part on
// the dashboard's preview) and those words are later than where the user read
// (Overview.ReadAt): only then, so that the write, which makes the screens read again, does
// not come back to write again. Update runs it after every message: the last of the
// agents' words is found once a conversation read (the conv's key). Under what covers the
// screen (?, a question) it waits.
func (m *Model) readConv() tea.Cmd {
	sn := m.opt.Seen
	if sn == nil || m.ov == nil || m.reqFilter != "" || !m.convHere() || m.conv.err != "" || !onTop[*agentTab](m) || m.stopped(stopsRead) {
		return nil
	}
	if k := m.conv.key + "|" + itoa(len(m.conv.msgs)); m.reading.lastKey != k {
		m.reading.lastKey, m.reading.last = k, lastAgentSay(m.conv.msgs)
	}
	last := m.reading.last
	if last.IsZero() || !last.After(m.ov.ReadAt) {
		return nil
	}
	retry := false
	if m.reading.change == m.changeID && !last.After(m.reading.upTo) {
		// On its way, or failed: a failed one is tried once more, once the overview is read
		// again (ovGen moved), never on every message nor on every reading.
		if !m.reading.failed || m.reading.retried || m.reading.gen == m.ovGen {
			return nil
		}
		retry = true
	}
	id := m.changeID
	m.reading.change, m.reading.upTo, m.reading.failed, m.reading.gen = id, last, false, m.ovGen
	m.reading.retried = retry
	return m.track(func() tea.Msg {
		moved, err := sn.ReadConversation(m.ctx, me, id, last)
		return readMsg{change: id, upTo: last, moved: moved, err: err}
	})
}

func (msg readMsg) apply(m *Model) tea.Cmd { return m.gotRead(msg) }

// gotRead puts what was marked read in the overview read, in place: where the user read and
// the unread count (of the conversation read), with nothing read again.
func (m *Model) gotRead(msg readMsg) tea.Cmd {
	same := m.reading.change == msg.change && m.reading.upTo.Equal(msg.upTo)
	if msg.err != nil {
		// The mark stays, failed: the same words are tried once more on the next reading of
		// the overview, not on every message (newer words are tried at once).
		if same {
			m.reading.failed = true
		}
		m.setErr(msg.err)
		return nil
	}
	if same {
		m.reading.change, m.reading.upTo, m.reading.failed, m.reading.retried = "", time.Time{}, false, false
	}
	if m.ov == nil || m.ov.ID != msg.change || !msg.upTo.After(m.ov.ReadAt) {
		return nil
	}
	m.ov.ReadAt = msg.upTo
	if m.convHere() {
		n, by := 0, map[string]int{}
		for _, c := range m.conv.msgs {
			if c.Kind == "say" && strings.HasPrefix(string(c.Author), "agent:") && c.CreatedAt.After(msg.upTo) {
				n++
				by[c.Thread]++
			}
		}
		m.ov.Unread = n
		for i := range m.ov.Threads {
			m.ov.Threads[i].Unread = by[m.ov.Threads[i].ID]
		}
	}
	return nil
}

// readState is the ReadConversation on its way or failed (none when change is ""): another
// for the same words is not sent meanwhile; a failed one is sent once more when the
// overview of a generation other than gen is read. lastKey and last are the last of the agents' words
// of the conversation read for that key.
type readState struct {
	change  string
	upTo    time.Time
	failed  bool
	retried bool // the failed one was tried once more already: newer words only now
	gen     int
	lastKey string
	last    time.Time
}
