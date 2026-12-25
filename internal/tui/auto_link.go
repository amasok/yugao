package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Linking the user's own changes to their pull requests without asking (#419,
// openspec/changes/send-all design-link.md 2 章): when the TUI looks (a change opened, an
// agent's proposal found, ctrl+r, P), and what the overview says of it. The conditions, and
// how often GitHub is read, are app.Sync.AutoLink's.

// autoLinks are what the TUI knows of it.
type autoLinks struct {
	// asked are the changes looked at since they were opened, with what they were then.
	asked map[string]autoAsked
	// found are the pull requests found and not linked, by change.
	found map[string]app.AutoLinkResult
	// told is the link just made, said on the screen it was made on (at) while it is on show.
	told struct {
		at     startPlace
		change string
		number int
		title  termsafe.Text
	}
	// busy: a look nobody pressed a key for is on its way (one at a time).
	busy bool
}

// autoLinkMsg is the end of a look at change id's pull requests. then goes on with the key
// that asked for it at at, when nothing was found (nil: no key waits).
type autoLinkMsg struct {
	id   string
	auto bool // autoLinks.busy
	res  app.AutoLinkResult
	err  error
	at   *asked
	then func(*Model) tea.Cmd
	// group is Model.fromGroup when the key was pressed: then runs with it, and with at's band.
	group bool
}

// autoAsked is what a change was looked at with: another base or proposal is looked at anew.
type autoAsked struct{ base, proposal string }

// linkableAlone reports whether it is a change AutoLink looks at: one's own, open and of no
// pull request.
func linkableAlone(it readmodel.ChangeSummary) bool {
	return it.State == string(review.StateOpen) && it.Role == string(review.RoleMine) && it.PRNumber == 0
}

// autoLook looks at change id now.
func (m *Model) autoLook(msg autoLinkMsg, force bool) tea.Cmd {
	sy, ctx := m.opt.Sync, m.ctx
	return func() tea.Msg {
		msg.res, msg.err = sy.AutoLink(ctx, me, msg.id, force)
		return msg
	}
}

// autoDue looks at the open change once each time it is opened, else at a change with an
// agent's proposal not looked at yet: one at a time.
func (m *Model) autoDue() tea.Cmd {
	if m.opt.Sync == nil || m.auto.busy {
		return nil
	}
	look := func(it readmodel.ChangeSummary) tea.Cmd {
		key := autoAsked{base: it.Base.String()}
		if it.LinkProposal != nil {
			key.proposal = itoa(it.LinkProposal.PRNumber) + " " + it.LinkProposal.ProposedAt.String()
		}
		was, looked := m.auto.asked[it.ID]
		if !linkableAlone(it) || looked && was.base == key.base && (was == key || key.proposal == "") {
			return nil
		}
		if m.auto.asked == nil {
			m.auto.asked = map[string]autoAsked{}
		}
		m.auto.asked[it.ID] = key
		if looked && was.base != key.base {
			delete(m.auto.found, it.ID) // (its reasons were of the base before)
		}
		m.auto.busy = true
		return m.autoLook(autoLinkMsg{id: it.ID, auto: true}, false)
	}
	if m.ov != nil && m.ov.ID == m.changeID {
		if cmd := look(m.ov.ChangeSummary); cmd != nil {
			return cmd
		}
	}
	for _, it := range m.board {
		if it.LinkProposal == nil {
			continue
		}
		if cmd := look(it.ChangeSummary); cmd != nil {
			return cmd
		}
	}
	return nil
}

// autoFirst looks for the pull request of the open change's head before then goes on (P): a
// second pull request is not made of a head that has one.
func (m *Model) autoFirst(then func(*Model) tea.Cmd) tea.Cmd {
	if m.opt.Sync == nil || !linkableAlone(m.ov.ChangeSummary) {
		return then(m)
	}
	m.setStatus(tAutoLooking.In(m.lang))
	return m.autoLook(autoLinkMsg{id: m.ov.ID, at: m.askedHere(), then: then, group: m.fromGroup}, true)
}

func (m *Model) gotAutoLink(msg autoLinkMsg) tea.Cmd {
	if msg.auto {
		m.auto.busy = false
	}
	delete(m.auto.found, msg.id)
	res := msg.res
	switch {
	case msg.err != nil:
		// Not said: it is looked at again (design-link.md 2 章). What the key does reads GitHub
		// itself, and says why it cannot.
	case res.Linked:
		m.gh.init()
		m.gh.synced[msg.id] = m.opt.Now()
		cmd := m.gotSync(syncMsg{id: msg.id, res: res.Sync, err: res.SyncErr})
		if m.changeID == msg.id {
			m.status = ""
			m.auto.told.at, m.auto.told.change, m.auto.told.number, m.auto.told.title = m.startPlace(), msg.id, res.Number, res.Title
			if !onTop[*overviewView](m) {
				m.setStatus(m.autoToldText())
			}
		} else {
			m.setStatus(tAutoLinkedN.N(m.lang, 1, 1))
		}
		if res.SyncErr != nil {
			cmd = tea.Batch(cmd, m.reload()) // (linked all the same)
		}
		return cmd
	case res.Found():
		if m.auto.found == nil {
			m.auto.found = map[string]app.AutoLinkResult{}
		}
		m.auto.found[msg.id] = res
	}
	if msg.then == nil {
		return nil
	}
	if res.Found() && !m.linkProposed() && m.changeID == msg.id {
		m.status, m.isErr = tAutoHere.F(m.lang, res.Number), true
		return nil
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		m.status = ""
		// Asked for from outside or from the agent's group, it still is (askTakeBack, the
		// screen's band).
		m.remoteConfirm, m.fromGroup = at.band, msg.group
		defer func() { m.fromGroup = false }()
		cmd := m.askedFrom(at, msg.then)
		if cmd == nil {
			m.remoteConfirm = "" // no screen is on its way
		}
		return cmd
	})
}

func (m *Model) autoToldText() string {
	t := m.auto.told
	return "✓ " + tAutoLinked.F(m.lang, t.number, oneLine(t.title))
}

// missWords are the conditions ms in l, in one clause.
func missWords(l i18n.Lang, ms []review.AutoLinkMiss) string {
	out := make([]string, len(ms))
	for i, x := range ms {
		out[i] = x.In(l)
	}
	return strings.Join(out, tAutoAnd.In(l))
}

// autoLinkLines are the overview's line of the link just made without asking, or of the
// pull request found and not linked (design-link.md 5.1, 5.3); none for most changes.
func (m *Model) autoLinkLines(w int) []string {
	if t := m.auto.told; t.number > 0 && t.change == m.ov.ID && t.number == m.ov.PRNumber && t.at == m.startPlace() {
		return wrap(m.autoToldText(), "  ", w)
	}
	r, ok := m.auto.found[m.ov.ID]
	if !ok || !linkableAlone(m.ov.ChangeSummary) {
		return nil
	}
	var out []string
	for _, s := range wrap("⚠ "+tAutoNot.F(m.lang, r.Number, missWords(m.lang, r.Misses)), "  ", w) {
		out = append(out, stWarn.Render(s))
	}
	return out
}

// autoSendNote is the line under the heading of what is sent to a pull request linked
// without asking, until something was sent to it (design-link.md 5.1), "" otherwise.
func (m *Model) autoSendNote(change string) string {
	if m.ov == nil || m.ov.ID != change || m.ov.AutoLinked == nil || m.ov.AutoLinked.Sent {
		return ""
	}
	return tAutoSend.In(m.lang)
}
