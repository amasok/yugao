package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What of the conversation with the agent the user has not read, and since when the user
// waits for the agent's answer (openspec/changes/agent-watch design-status.md 11 章): the
// dashboard's rows (✉N ⏳…) and the agent tab's line under its title. The TUI marks the
// conversation read when the agent tab is on show with it read; nothing else does (web, CLI
// and MCP never do).

var (
	tConvUnread   = i18n.New("未読 %d", "%d unread")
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
		parts = append(parts, tConvUnread.F(l, unread))
	}
	if since != nil {
		parts = append(parts, tConvAwaiting.F(l, waited(l, now, *since)))
	}
	return strings.Join(parts, " "+gl().Dot+" ")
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

// shownMsgs are the messages of the conversation the agent tab shows (a request's only on
// the dashboard's preview of it).
func (m *Model) shownMsgs() []readmodel.Message {
	if m.reqFilter == "" {
		return m.conv.msgs
	}
	var out []readmodel.Message
	for _, msg := range m.conv.msgs {
		if msg.Request == m.reqFilter {
			out = append(out, msg)
		}
	}
	return out
}

// readConv marks the open change's conversation read up to the last of the agents' words
// shown, when the agent tab is on show with the conversation read and those words are
// later than where the user read (Overview.ReadAt): only then, so that the write, which
// makes the screens read again, does not come back to write again.
func (m *Model) readConv() tea.Cmd {
	sn := m.opt.Seen
	if sn == nil || m.ov == nil || !m.convHere() || m.conv.err != "" || !onTop[*agentTab](m) {
		return nil
	}
	last := lastAgentSay(m.shownMsgs())
	if last.IsZero() || !last.After(m.ov.ReadAt) || (m.reading.change == m.changeID && !last.After(m.reading.upTo)) {
		return nil
	}
	id := m.changeID
	m.reading.change, m.reading.upTo = id, last
	return m.track(func() tea.Msg {
		moved, err := sn.ReadConversation(m.ctx, me, id, last)
		return readMsg{change: id, upTo: last, moved: moved, err: err}
	})
}

// gotRead puts what was marked read in the overview read, in place: where the user read and
// the unread count (of the conversation read), with nothing read again.
func (m *Model) gotRead(msg readMsg) tea.Cmd {
	if msg.err != nil {
		// The mark stays on its way: the same words are not tried again on every message
		// (newer words are).
		m.setErr(msg.err)
		return nil
	}
	if m.reading.change == msg.change && m.reading.upTo.Equal(msg.upTo) {
		m.reading = readState{}
	}
	if m.ov == nil || m.ov.ID != msg.change || !msg.upTo.After(m.ov.ReadAt) {
		return nil
	}
	m.ov.ReadAt = msg.upTo
	if m.convHere() {
		n := 0
		for _, c := range m.conv.msgs {
			if c.Kind == "say" && strings.HasPrefix(string(c.Author), "agent:") && c.CreatedAt.After(msg.upTo) {
				n++
			}
		}
		m.ov.Unread = n
	}
	return nil
}

// readState is the ReadConversation on its way (none when change is ""): another for the
// same words is not sent meanwhile.
type readState struct {
	change string
	upTo   time.Time
}
