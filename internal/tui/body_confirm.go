package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The title and body's screen opened from the confirmation screens that send them (P's
// pubView and E's editView; #253, openspec/changes/archive/2026-12-23-body-threads design-screens.md 4・5 章):
// c opens it, back from it the screen is read again whatever was done there, and while a
// thread about them is not resolved y asks once more.

var (
	tBodyNoteOpen = i18n.New("%s (c で開く)", "%s (c opens it)")
	tBodySendAsk  = i18n.NewN("題・本文に未解決のスレッドが %d 件あります。このまま送りますか? (y/N)",
		"%d thread on the title or body is not resolved. Send anyway? (y/N)", "%d threads on the title or body are not resolved. Send anyway? (y/N)")
	tBodyReading  = i18n.New("読み直しています。新しい内容が出てから、もう一度押してください", "reading again; press it again once the new content shows")
	tGroupSumBody = i18n.New("題・本文に未解決 %d", "%d unresolved on the title and body")
	// tBodySendShort: where tBodySendAsk would be cut before its (y/N).
	tBodySendShort  = i18n.NewN("未解決のスレッドが %d 件。送りますか? (y/N)", "%d unresolved thread. Send anyway? (y/N)", "%d unresolved threads. Send anyway? (y/N)")
	tGroupLostTyped = i18n.New("a で足したレビュアーは引き継げません。enter でこの件を開いて、もう一度足してください",
		"the reviewer added with a cannot be carried over: open the item with enter and add it again")
)

var errGroupLostTyped = i18n.Errorf(tGroupLostTyped)

// rereading reports whether what the screen shows is about to be replaced: it is read again,
// or will be as the title and body's screen was opened from it, or could not be (unread).
func (ps *pubView) rereading() bool  { return ps.stale || ps.reads > 0 || ps.unread }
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

// bodyGist is what groupGist puts before the titles for the n threads about the title and
// the body not resolved: after them the end of the line could cut it.
func bodyGist(l i18n.Lang, n int) string {
	if n == 0 {
		return ""
	}
	return tGroupSumBody.F(l, n) + tSep.In(l)
}

// pickAgain is what the group's screen keeps of an item's confirmation screen closed while
// it was read again: what it showed is not what is there now, so the item's is made again
// with the user's choices on it (keep; nil without any).
type pickAgain struct{ keep *pubKeep }

// on is pv, an item's screen just made, with the choices.
func (p pickAgain) on(pv readmodel.Screen) (readmodel.Screen, error) {
	pub, ok := pv.(readmodel.PublishPreview)
	if !ok || p.keep == nil {
		return pv, nil
	}
	ps := &pubView{pv: pub, draft: pub.Draft, taskOff: pub.TaskOff}
	p.keep.put(ps)
	if ps.lostTyped(p.keep.typed) {
		return nil, errGroupLostTyped
	}
	return ps.chosenPreview(), nil
}
