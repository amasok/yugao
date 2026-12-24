package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The drafts an agent withdrew when it reviewed again (#316, openspec/changes/
// withdraw-proposals design-screen.md): a section of the agent tab between the resolved
// threads and the change's talk, folded at first, where the user reads them and puts one
// back with u.

var (
	tWdSection = i18n.New("見直しで取り下げた %d", "withdrawn in a re-review %d")
	tWdFold    = i18n.NewN("取り下げた案 %d 件 (戻せます)", "%d withdrawn draft (can be restored)", "%d withdrawn drafts (can be restored)")
	tWdMore    = i18n.NewN("ほか %d 件", "%d more", "%d more")
	tWdRow     = i18n.New("取り下げた案", "withdrawn draft")
	tWdWhy     = i18n.New("理由: %s", "why: %s")
	tWdWhyHead = i18n.New("取り下げた理由 (agent の申告)", "why it was withdrawn (the agent says)")
	tWdBy      = i18n.New("%[1]sに %[2]s が取り下げ", "withdrawn %[1]s by %[2]s")
	// tWdByYou is one the user withdrew as the agent suggested (suggested.go).
	tWdByYou = i18n.New("%[1]sにあなたが取り下げ (%[2]s の提案)", "withdrawn %[1]s by you (suggested by %[2]s)")
	tWdHeads = i18n.New("書いたときの版 %s → 取り下げたときの版 %s", "written at %s, withdrawn at %s")
	// tWdOnThread is a thread's line where its draft was (threadcard.go).
	tWdOnThread = i18n.New("取り下げた案 (agent タブの u で戻せます)", "withdrawn draft (u on the agent tab restores it)")
	tWdRestored = i18n.New("戻した案", "restored")

	tWdKeyRestore = i18n.New("u 戻す", "u restore")
	tWdKeyOpen    = i18n.New("enter 開く", "enter open")
	tWdKeyClose   = i18n.New("enter 畳む", "enter fold")
	tWdKeyFold    = i18n.New("z 畳む", "z fold")

	tWdPickOne  = i18n.New("戻す案を選んでください", "pick the draft to restore")
	tWdNotOne   = i18n.New("取り下げた案ではありません", "this is not a withdrawn draft")
	tWdFirst    = i18n.New("u で戻してから選びます", "restore it with u first")
	tWdRestores = i18n.New("案を受け入れ待ちに戻しました (%s)。送るには a で受け入れます", "the draft waits for you again (%s). Accept it with a to send it")
)

// The ids of the section's rows in the agent tab's pick: the fold's, and before a
// withdrawn draft's reply id (its thread may have a row of its own, or two drafts here).
const (
	wdFoldID = "withdrawn"
	wdPrefix = "withdrawn:"
)

// withdrawnShown are the withdrawn drafts the tab lists, and how many there are: of the
// request the list is narrowed to when there is one. None on the dashboard's preview, which
// does not take the keys that put one back.
func (m *Model) withdrawnShown() ([]readmodel.WithdrawnDraft, int) {
	if m.peeking || !m.convHere() {
		return nil, 0
	}
	ws := m.conv.withdrawn
	if m.reqFilter == "" {
		return ws.Drafts, ws.Total
	}
	var out []readmodel.WithdrawnDraft
	for _, w := range ws.Drafts {
		if w.Request == m.reqFilter {
			out = append(out, w)
		}
	}
	return out, len(out)
}

// withdrawnEntries are the section's rows: its fold, and once it is open each draft.
func (m *Model) withdrawnEntries(open bool) []agentEntry {
	ws, total := m.withdrawnShown()
	if total == 0 {
		return nil
	}
	out := []agentEntry{{id: wdFoldID, stage: stageWithdrawn}}
	if !open {
		return out
	}
	for i := range ws {
		w := &ws[i]
		out = append(out, agentEntry{id: wdPrefix + w.ID, stage: stageWithdrawn, th: m.findThread(w.ThreadID), wd: w, at: w.At,
			right: ago(m.lang, m.opt.Now(), w.At)})
	}
	return out
}

// restoredDraft reports whether r is a withdrawn draft put back, still waiting for the user
// as it was (the agent did not write it again).
func restoredDraft(r *readmodel.ReplyDraft) bool {
	return r != nil && r.Restored && r.Proposal == "waiting"
}

// foldRow reports whether e is the fold of the section.
func (e agentEntry) foldRow() bool { return e.stage == stageWithdrawn && e.wd == nil }

// withdrawnRow are the lines of a row of the section, all dim: the fold's one, a draft's
// place and when, and (tall) the head of its text and of why.
func (m *Model) withdrawnRow(e agentEntry, open, tall bool, w int) []string {
	l := m.lang
	if e.foldRow() {
		mark := gl().Folded
		if open {
			mark = gl().Unfold
		}
		_, n := m.withdrawnShown()
		return []string{stDim.Render(cut(" "+mark+" "+tWdFold.N(l, n, n), w))}
	}
	room := max(w-cellWidth(e.right)-2, 4)
	const indent = "    "
	out := []string{stDim.Render(spread(cut(indent+cutFront(m.entryWhere(e), max(room-len(indent), 1)), room), e.right, w))}
	if !tall {
		return out
	}
	return append(out, metaLine(indent+" ", w, tCardQuote.F(l, "", firstBodyLine(e.wd.Body.String()))),
		metaLine(indent+" ", w, tWdWhy.F(l, oneLine(e.wd.Reason))))
}

// withdrawnFlow are the right of a withdrawn draft: its heading, its thread's lines, its
// text and why in grey frames, who withdrew it and when, and the heads then and now.
func (t *agentTab) withdrawnFlow(m *Model, e agentEntry, w, room int) []string {
	l, d := m.lang, e.wd
	who := tWdBy.F(l, ago(l, m.opt.Now(), d.At), oneLine(d.WithdrawnBy))
	if d.ByUser {
		who = tWdByYou.F(l, ago(l, m.opt.Now(), d.At), oneLine(d.WithdrawnBy))
	}
	return t.reasonedFlow(m, e, reasonedDraft{thread: d.ThreadID, word: stHeader.Render(tWdRow.In(l)), by: d.WrittenBy, version: d.Version,
		state: tWdRow.In(l), tone: stDim, body: d.Body, whyHead: tWdWhyHead.In(l), why: d.Reason,
		foot: []string{who, tWdHeads.F(l, shortOID(d.Head), shortOID(d.WithdrawnHead))}}, w, room)
}

// reasonedDraft is a draft drawn with an agent's reason about it: one withdrawn, or one whose
// withdrawing is suggested (suggested.go).
type reasonedDraft struct {
	thread, word string // its heading: the thread's id, and what it is (drawn)
	by           termsafe.Text
	version      int
	state        string // the last words of its frame's heading
	tone         lipgloss.Style
	body         termsafe.Text
	whyHead      string
	why          termsafe.Text
	foot         []string // under the frames
}

// reasonedFlow is d of row e drawn: its heading, its thread's lines, its text and why in a
// frame each, and the lines under them.
func (t *agentTab) reasonedFlow(m *Model, e agentEntry, d reasonedDraft, w, room int) []string {
	l := m.lang
	sep := tSep.In(l)
	at := cut(" "+strings.Join([]string{m.entryWhere(e), short(d.thread), ""}, sep), w)
	head := []string{stHeader.Render(at) + truncCells(d.word, max(w-cellWidth(at), 0), gl().Ellipsis)}
	var body []string
	if th := e.th; th != nil {
		if isOutdated(*th) && th.Anchor != nil {
			body = m.originLines(*th, w)
		} else {
			body = m.codeLines(*th, w)
		}
	}
	text := commentBlock{head: gl().Agent + " " + oneLine(d.by) + " v" + itoa(max(d.version, 1)) + sep + d.state, tone: d.tone, mdWhole: true,
		body: func(indent string, width int) []string {
			var b []string
			if parts := review.HiddenParts(d.body.String()); len(parts) > 0 {
				b = append(b, stWarn.Render(cut(indent+hiddenPartsWarn(l, parts), width)))
			}
			return append(b, mdLinesWhole(m, d.body, indent, width, m.raw)...)
		}}
	why := commentBlock{head: d.whyHead, tone: stDim,
		body: func(indent string, width int) []string { return wrap(d.why, indent, width) }}
	for _, b := range []commentBlock{text, why} {
		for _, s := range m.cardBlockLines(flowItem{block: b}, max(w-1, 1), 0, false) {
			body = append(body, " "+s)
		}
	}
	for _, s := range d.foot {
		body = append(body, " "+stDim.Render(cut(s, max(w-1, 1))))
	}
	return append(head, t.scrollFlow(body, max(room-1, 1), len(head), nil)...)
}

// withdrawnKeys is the keys' line on a row of the section.
func (t *agentTab) withdrawnKeys(m *Model, e agentEntry) string {
	switch {
	case !e.foldRow() && e.th == nil:
		return hintJoin(m.lang, tWdKeyRestore, tWdKeyFold)
	case !e.foldRow():
		return hintJoin(m.lang, tWdKeyRestore, tAgentKeyDiff, tWdKeyFold)
	case t.wdOpen:
		return hintJoin(m.lang, tWdKeyClose)
	}
	return hintJoin(m.lang, tWdKeyOpen)
}

// withdrawnKey takes the keys of a row of the section (design-screen.md 2 章); false: the
// key is the tab's own.
func (t *agentTab) withdrawnKey(m *Model, e agentEntry, s string) (tea.Cmd, bool) {
	switch s {
	case "u":
		if e.wd == nil {
			m.setStatus(tWdPickOne.In(m.lang))
			return nil, true
		}
		return t.restore(m, e), true
	case "enter", "d":
		if !e.foldRow() {
			if e.th == nil {
				m.setStatus(tAgentNotInDiff.In(m.lang))
				return nil, true
			}
			return m.threadToDiff(*e.th), true
		}
		t.wdOpen = !t.wdOpen
		return nil, true
	case "z":
		t.wdOpen = !t.wdOpen
		t.sel, t.back = wdFoldID, 0
		return nil, true
	case "a", "e", "x", "r", "X", "tab":
		m.setStatus(tWdFirst.In(m.lang))
		return nil, true
	case "i":
		if e.th == nil {
			return m.openSay(app.SayInput{}), true
		}
		return m.writeOn(*e.th, true), true
	}
	return nil, false
}

// restore puts the withdrawn draft of row e back to wait for the user (u), and picks its
// thread's row once it is read.
func (t *agentTab) restore(m *Model, e agentEntry) tea.Cmd {
	rv, id, thread := m.opt.Review, e.wd.ID, e.wd.ThreadID
	return m.write(tWdRestores.F(m.lang, m.entryWhere(e)), func(ctx context.Context) error {
		_, err := rv.RestoreDraft(ctx, me, id)
		return err
	}, func(*Model) { t.want, t.back = thread, 0 })
}
