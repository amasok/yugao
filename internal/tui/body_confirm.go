package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The title and body's screen opened from the confirmation screens that send them (P's
// pubView and E's editView; #253, openspec/changes/body-threads design-screens.md 4・5 章):
// c opens it, back from it the screen is read again whatever was done there, and while a
// thread about them is not resolved y asks once more.

var (
	tBodyNoteOpen = i18n.New("%s (c で開く)", "%s (c opens it)")
	tBodySendAsk  = i18n.NewN("題・本文に未解決のスレッドが %d 件あります。このまま送りますか? (y/N)",
		"%d thread on the title or body is not resolved. Send anyway? (y/N)", "%d threads on the title or body are not resolved. Send anyway? (y/N)")
	tBodyReading  = i18n.New("読み直しています。新しい内容が出てから、もう一度押してください", "reading again; press it again once the new content shows")
	tGroupSumBody = i18n.New("題・本文に未解決 %d", "%d unresolved on the title and body")
)

// rereading reports whether what the screen shows is about to be replaced: it is read again,
// or will be as the title and body's screen was opened from it.
func (ps *pubView) rereading() bool  { return ps.stale || ps.reads > 0 }
func (ev *editView) rereading() bool { return ev.stale || ev.reads > 0 }

// rereadCmd reads the confirmation screen on show again once it is back from the title and
// body's screen (after every message: that one closes in many ways). It waits for the writes
// still running, so that what they wrote is in what is read; an error of theirs is kept.
func (m *Model) rereadCmd() tea.Cmd {
	if len(m.stack) == 0 || m.inflight > 0 {
		return nil
	}
	note := ""
	if m.isErr {
		note = m.status
	}
	var cmd tea.Cmd
	switch v := m.top().(type) {
	case *pubView:
		if v.stale {
			if cmd = m.prepare(v.pv.Reapprove, m.keepPub(), note); cmd != nil {
				v.stale = false // (reads holds it from here)
			}
		}
	case *editView:
		if v.stale {
			if cmd = m.prepareEdit(note); cmd != nil {
				v.stale = false
			}
		}
	}
	return cmd
}

// askUnresolved runs yes, asking first when n threads about the title or the body are not
// resolved: only for v, the screen the question was asked on.
func (m *Model) askUnresolved(n int, v view, yes func() tea.Cmd) tea.Cmd {
	if n <= 0 {
		return yes()
	}
	m.ask(tBodySendAsk.N(m.lang, n, n), func() tea.Cmd {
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

// bodyGist is what groupGist adds for the threads about the title and the body not resolved.
func bodyGist(l i18n.Lang, pv any) string {
	n := 0
	switch v := pv.(type) {
	case readmodel.PublishPreview:
		n = v.BodyThreads
	case readmodel.EditPreview:
		n = v.BodyThreads
	}
	if n == 0 {
		return ""
	}
	return tSep.In(l) + tGroupSumBody.F(l, n)
}
