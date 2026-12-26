package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
)

// The title and body's screen opened from the confirmation screens that send them (P's
// pubView and E's editView; #253, openspec/changes/archive/2026-12-23-body-threads design-screens.md 4・5 章):
// c opens it, back from it the screen is read again whatever was done there, and while a
// thread about them is not resolved y asks once more.

var (
	tBodyNoteOpen = i18n.New("%s (c で開く)", "%s (c opens it)")
	tBodySendAsk  = i18n.NewN("題・本文に未解決のスレッドが %d 件あります。このまま送りますか? (y/N)",
		"%d thread on the title or body is not resolved. Send anyway? (y/N)", "%d threads on the title or body are not resolved. Send anyway? (y/N)")
	tBodyReading = i18n.New("読み直しています。新しい内容が出てから、もう一度押してください", "reading again; press it again once the new content shows")
	// tBodySendShort: where tBodySendAsk would be cut before its (y/N).
	tBodySendShort = i18n.NewN("未解決のスレッドが %d 件。送りますか? (y/N)", "%d unresolved thread. Send anyway? (y/N)", "%d unresolved threads. Send anyway? (y/N)")
)

// rereadCmd reads the confirmation screen on show again once it is back from the title and
// body's screen (after every message: that one closes in many ways). It waits for the writes
// still running, so that what they wrote is in what is read; an error of theirs is kept.
func (m *Model) rereadCmd() tea.Cmd {
	if len(m.stack) == 0 || m.inflight > 0 {
		return nil
	}
	v, ok := m.top().(rereader)
	if !ok || !v.base().stale {
		return nil
	}
	note := ""
	if m.isErr {
		note = m.status
	}
	cmd := v.reread(m, note)
	if cmd != nil {
		v.base().stale = false // (reads holds it from here)
	}
	return cmd
}

func (ps *pubView) reread(m *Model, note string) tea.Cmd {
	return m.prepare(ps.pv.Reapprove, m.keepPub(), note)
}

func (ev *editView) reread(m *Model, note string) tea.Cmd { return m.prepareEdit(note) }

// askUnresolved runs yes, asking first when n threads about the title or the body are not
// resolved: only for v, the screen the question was asked on.
func (m *Model) askUnresolved(n int, v view, yes func() tea.Cmd) tea.Cmd {
	if n <= 0 {
		return yes()
	}
	text := tBodySendAsk.N(m.lang, n, n)
	if cellWidth(text)+1 > m.width {
		text = tBodySendShort.N(m.lang, n, n)
	}
	m.ask(text, func() tea.Cmd {
		if m.top() != v {
			return nil
		}
		return yes()
	})
	return nil
}

// confirmNoteLines are the lines of the notes of a confirmation screen (none without any);
// the first is of the threads about the title and the body when there are some (body), and
// says which key opens them.
func confirmNoteLines(l i18n.Lang, notes []string, body, w int) []string {
	if len(notes) == 0 {
		return nil
	}
	out := []string{rule(tPubNotesRule.In(l), w)}
	for i, n := range notes {
		if i == 0 && body > 0 {
			n = tBodyNoteOpen.F(l, n)
		}
		for _, s := range wrap(n, "   ", w) {
			out = append(out, stWarn.Render(s))
		}
	}
	return out
}

// noteStatus says note as an error, or ("") clears the line below the screen.
func (m *Model) noteStatus(note string) {
	if note == "" {
		m.status = ""
		return
	}
	m.setErr(errors.New(note))
}
