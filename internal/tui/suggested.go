package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The drafts the user accepted whose withdrawing an agent suggests (#318, openspec/changes/
// archive/2026-12-24-withdraw-accepted design-screen.md): a section of the agent tab after
// the proposals waiting, where the user withdraws them all (w), one (x), or keeps one (u);
// and on the screen to send, a mark on their rows, why, w, and a question before y sends one.

var (
	tSugSection = i18n.New("取り下げの提案 %d", "withdrawal suggested %d")
	tSugWord    = i18n.New("取り下げの提案", "withdrawal suggested")
	tSugTaken   = i18n.New("あなたが受け入れた案", "accepted by you")
	tSugWhyHead = i18n.New("取り下げを提案する理由 (agent の申告)", "why it suggests withdrawing (the agent says)")
	tSugBy      = i18n.New("%[1]sに %[2]s が提案", "suggested %[1]s by %[2]s")
	tSugHeads   = i18n.New("書いたときの版 %s → 提案したときの版 %s", "written at %s, suggested at %s")
	tSugMoved   = i18n.New("提案のあとに PR が更新されています", "the pull request was updated after this was suggested")
	// tSugOnThread is the line under a thread's draft (threadcard.go, comments.go).
	tSugOnThread = i18n.New("⚠ 取り下げの提案 (agent タブの w・x・u で決めます)", "⚠ withdrawal suggested (decide with w, x or u on the agent tab)")

	tSugKeyAll  = i18n.New("w まとめて取り下げ", "w withdraw all")
	tSugKeyOne  = i18n.New("x この 1 件", "x this one")
	tSugKeyKeep = i18n.New("u 残す", "u keep")

	tSugNotOne = i18n.New("取り下げの提案の行で押します", "press it on a suggested withdrawal")
	tSugFirst  = i18n.New("受け入れ済みです。残すなら u、取り下げるなら x", "accepted already: u keeps it, x withdraws it")
	tSugDone   = i18n.NewN("%d 件を取り下げました。下の「見直しで取り下げた」の u で戻せます",
		"withdrew %d draft. u under \"withdrawn in a re-review\" restores it", "withdrew %d drafts. u under \"withdrawn in a re-review\" restores them")
	tSugKept     = i18n.New("残しました (送るに入ったままです)", "kept (still to be sent)")
	tSugKeptMemo = i18n.New("残しました", "kept")

	// The screen to send.
	tSugWhy      = i18n.New("⚠ 取り下げの提案 (agent の申告)", "⚠ withdrawal suggested (the agent says)")
	tSugNone     = i18n.New("取り下げの提案はありません", "no withdrawal is suggested")
	tSugSendDone = i18n.NewN("%d 件を取り下げました (agent タブの u で戻せます)",
		"withdrew %d draft (u on the agent tab restores it)", "withdrew %d drafts (u on the agent tab restores them)")
	tSugSendAsk = i18n.NewN("取り下げの提案がある %d 件も送ります。よろしいですか (y/N)",
		"%d draft suggested for withdrawal will be sent too. Send it? (y/N)", "%d drafts suggested for withdrawal will be sent too. Send them? (y/N)")
	tSugStackAsk = i18n.NewN("取り下げの提案がある %d 件も下書きのレビューに積みます。よろしいですか (y/N)",
		"%d draft suggested for withdrawal will be stacked too. Stack it? (y/N)", "%d drafts suggested for withdrawal will be stacked too. Stack them? (y/N)")
	tSugReread = i18n.New("画面を読み直したので、まだ承認していません。見てから、もう一度 y を押してください", "not approved: the screen was read again. Look at it, then press y again")
	tSugGroup  = i18n.New("⚠ 取り下げの提案がある案も送る件: %s", "⚠ items that send drafts suggested for withdrawal: %s")
)

// sugPrefix is before the reply's id in the id of a row of the section (its thread may have a
// row of its own).
const sugPrefix = "suggest:"

// suggestedShown are the suggestions the tab lists, the newest first: of the request the list
// is narrowed to when there is one. None on the dashboard's preview, which takes no key.
func (m *Model) suggestedShown() []readmodel.WithdrawSuggestion {
	if m.peeking || !m.convHere() {
		return nil
	}
	if m.reqFilter == "" {
		return m.conv.suggested
	}
	var out []readmodel.WithdrawSuggestion
	for _, s := range m.conv.suggested {
		if s.Request == m.reqFilter {
			out = append(out, s)
		}
	}
	return out
}

// suggestedEntries are the section's rows.
func (m *Model) suggestedEntries() []agentEntry {
	ss := m.suggestedShown()
	out := make([]agentEntry, 0, len(ss))
	for i := range ss {
		s := &ss[i]
		out = append(out, agentEntry{id: sugPrefix + s.ID, stage: stageSuggested, th: m.findThread(s.ThreadID), sug: s, at: s.At,
			right: ago(m.lang, m.opt.Now(), s.At)})
	}
	return out
}

// openSuggested picks, of the thread the tab was opened on (t.open), the row of the
// suggestion on it: once, when the conversation as it is now is read. Its draft is what a key
// then acts on, never the first row's for want of the thread's own.
func (t *agentTab) openSuggested(m *Model, es []agentEntry) {
	if t.open == "" {
		return
	}
	for _, e := range es {
		if e.sug != nil && e.sug.ThreadID == t.open {
			t.sel, t.open = e.id, ""
			return
		}
	}
	if m.conv.key == m.convKey() {
		t.open = ""
	}
}

// suggestedRow are the lines of a row of the section: its place and when, and (tall) the
// head of the draft and of why.
func (m *Model) suggestedRow(e agentEntry, tall bool, w int) []string {
	l := m.lang
	room := max(w-cellWidth(e.right)-2, 4)
	const mark = " ⚠ "
	at := cut(cutFront(m.entryWhere(e), max(room-cellWidth(mark), 1)), max(room-cellWidth(mark), 1))
	pad := strings.Repeat(" ", max(w-cellWidth(mark)-cellWidth(at)-cellWidth(e.right), 1))
	out := []string{stWarn.Render(mark) + at + pad + stDim.Render(e.right)}
	if !tall {
		return out
	}
	return append(out, metaLine("   ", w, tCardQuote.F(l, "", firstBodyLine(e.sug.Body.String()))),
		metaLine("   ", w, tWdWhy.F(l, oneLine(e.sug.Reason))))
}

// suggestedFlow are the right of a suggestion: its heading, its thread's lines, the draft in
// the frame it has in what to send, why in a grey one, who suggested it and when, and the
// heads then.
func (t *agentTab) suggestedFlow(m *Model, e agentEntry, w, room int) []string {
	l, s := m.lang, e.sug
	d := reasonedDraft{thread: s.ThreadID, word: stWarn.Render(tSugWord.In(l)), by: s.WrittenBy, version: s.Version, state: tSugTaken.In(l),
		tone: toneDraft, body: s.Body, whyHead: tSugWhyHead.In(l), why: s.Reason,
		foot: []string{tSugBy.F(l, ago(l, m.opt.Now(), s.At), oneLine(s.SuggestedBy)), tSugHeads.F(l, shortOID(s.Head), shortOID(s.SuggestedHead))}}
	if s.Moved {
		d.foot = append(d.foot, tSugMoved.In(l))
	}
	return t.reasonedFlow(m, e, d, w, room)
}

// suggestedKeys is the keys' line on a row of the section.
func (t *agentTab) suggestedKeys(m *Model, e agentEntry) string {
	items := []i18n.Text{tSugKeyAll, tSugKeyOne, tSugKeyKeep}
	if e.th != nil {
		items = append(items, tKeyEditIt, tAgentKeyDiff)
	}
	return hintJoin(m.lang, items...)
}

// suggestedKey takes the keys of a row of the section (design-screen.md 1.2); false: the key
// is the tab's own.
func (t *agentTab) suggestedKey(m *Model, es []agentEntry, at int, s string) (tea.Cmd, bool) {
	e := es[at]
	switch s {
	case "w":
		var seen []review.SuggestionSeen
		for _, x := range m.suggestedShown() {
			seen = append(seen, x.Seen())
		}
		return t.takeSuggested(m, seen, wdFoldID), true
	case "x":
		next := nextSuggested(es, at)
		if next == "" {
			next = wdFoldID
		}
		return t.takeSuggested(m, []review.SuggestionSeen{e.sug.Seen()}, next), true
	case "u":
		told := tSugKept
		if e.sug.Memo {
			told = tSugKeptMemo
		}
		rv, seen, next := m.opt.Review, e.sug.Seen(), nextSuggested(es, at)
		return m.write(told.In(m.lang), func(ctx context.Context) error {
			return rv.KeepSuggested(ctx, me, seen)
		}, func(*Model) { t.sel, t.want, t.back = next, "", 0 }), true
	case "e":
		if e.th == nil {
			m.setStatus(tThNoDraftEdit.In(m.lang))
			return nil, true
		}
		// As the screen to send's e: saved, the text is the user's and the suggestion is gone.
		id := e.sug.ThreadID
		return m.underThread(id, m.openInput(inputState{kind: inGHReply, thread: id, title: m.kindName(sendLine) + " (" + m.entryWhere(e) + ")",
			initial: e.sug.Body.String(), header: tSendDraftHeader.In(m.lang)})), true
	case "enter", "d":
		if e.th == nil {
			m.setStatus(tAgentNotInDiff.In(m.lang))
			return nil, true
		}
		return m.threadToDiff(*e.th), true
	case "i":
		if e.th == nil {
			return m.openSay(app.SayInput{}), true
		}
		return m.writeOn(*e.th, true), true
	case "a", "r", "X", "tab":
		m.setStatus(tSugFirst.In(m.lang))
		return nil, true
	}
	return nil, false
}

// nextSuggested is the id of the suggestion's row after es[at], else the one before it (""
// none).
func nextSuggested(es []agentEntry, at int) string {
	for _, i := range []int{at + 1, at - 1} {
		if i >= 0 && i < len(es) && es[i].sug != nil {
			return es[i].id
		}
	}
	return ""
}

// takeSuggested withdraws the drafts of the suggestions seen, all or none, then picks the
// row next.
func (t *agentTab) takeSuggested(m *Model, seen []review.SuggestionSeen, next string) tea.Cmd {
	rv, change := m.opt.Review, m.changeID
	return m.write(tSugDone.N(m.lang, len(seen), len(seen)), func(ctx context.Context) error {
		return rv.TakeSuggestions(ctx, me, change, seen)
	}, func(*Model) { t.want, t.back = next, 0 })
}

// suggestion is the suggestion to withdraw the row's draft (nil: none).
func (r sendRow) suggestion() *readmodel.WithdrawSuggestion {
	if r.item == nil {
		return nil
	}
	return r.item.Suggested
}

// suggested reports whether a row of the screen has a suggestion.
func (ss *sendAllView) suggested() bool {
	if ss.rev == nil {
		return false
	}
	seen, _ := ss.rev.SuggestionsSeen()
	return len(seen) > 0
}

// suggestionLines are why withdrawing row r's draft is suggested, in at most room lines: 3 of
// the reason at most, and without room for one of them only that it is suggested.
func (m *Model) suggestionLines(r sendRow, w, room int) []string {
	s := r.suggestion()
	if s == nil {
		return nil
	}
	l := m.lang
	why := wrap(s.Reason, "   ", w)
	n := min(len(why), room-1, 3)
	if n <= 0 {
		return []string{stWarn.Render(cut(" ⚠ "+tSugWord.In(l), w))}
	}
	if n < len(why) {
		why = why[:n:n]
		why[n-1] = cut(why[n-1], max(w-cellWidth(gl().Ellipsis), 1)) + gl().Ellipsis
	}
	head := " " + tSugWhy.In(l)
	return append([]string{stWarn.Render(cut(head, w)) + stDim.Render(cut(tSep.In(l)+ago(l, m.opt.Now(), s.At), max(w-cellWidth(head), 0)))}, why...)
}

// withdraw takes back the drafts of all the suggestions the screen shows (w), then reads the
// screen again as after e: what was put in or out, the way and the kind are kept, and y waits.
func (ss *sendAllView) withdraw(m *Model) tea.Cmd {
	if ss.loading {
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	if !ss.suggested() {
		m.setStatus(tSugNone.In(m.lang))
		return nil
	}
	seen, _ := ss.rev.SuggestionsSeen()
	rv, ctx, change, told := m.opt.Review, m.ctx, ss.changeID(), tSugSendDone.N(m.lang, len(seen), len(seen))
	ss.loading = true
	return m.track(func() tea.Msg {
		err := rv.TakeSuggestions(ctx, me, change, seen)
		return groupMsg{fn: func(m *Model) tea.Cmd { return m.withdrewOnSend(change, told, err) }}
	})
}

// withdrewOnSend is the end of w on the screen to send of change: told, or why not (err).
func (m *Model) withdrewOnSend(change, told string, err error) tea.Cmd {
	v := confirmOn[*sendAllView](m, change)
	if v != nil {
		v.loading = v.reads > 0
	}
	moved := errors.Is(err, review.ErrSuggestionMoved) || errors.Is(err, review.ErrReplySending)
	switch {
	case err != nil && (!moved || v == nil):
		m.setErr(err)
		return m.reload()
	case v == nil:
		m.setStatus(told)
		return m.reload()
	case err != nil:
		return v.again(m, i18n.Message(m.lang, err))
	}
	v.told = told
	return v.again(m, "")
}

// askSuggested asks once before y sends the drafts put in whose withdrawing is suggested
// (n of them): yes approves the screen the question was asked on, never one read again
// meanwhile, which the user is to look at first.
func (ss *sendAllView) askSuggested(m *Model, n int) {
	text := tSugSendAsk
	if ss.pending() {
		text = tSugStackAsk
	}
	m.ask(text.N(m.lang, n, n), func() tea.Cmd {
		top, ok := m.top().(*sendAllView)
		switch {
		case !ok || top.changeID() != ss.changeID():
			return nil
		case top != ss:
			m.setStatus(tSugReread.In(m.lang))
			return nil
		}
		return ss.approveAll(m, true)
	})
}

// sendsSuggested reports whether item p of a group sends a draft whose withdrawing is
// suggested.
func (p groupPrepared) sendsSuggested() bool {
	pv, ok := p.pv.(readmodel.ReviewPreview)
	if !ok {
		return false
	}
	_, n := pv.SuggestionsSeen()
	return n > 0
}
