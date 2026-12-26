package tui

import (
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The agent tab's keys (keyTable): what the key list says of each, and the words of the
// keys' line (openspec key-hints design-screens.md 1.8, after review-layout's stage 5). The
// words other screens have too are by theirs.
var (
	tAgentKeysName = i18n.New("agent", "agent")

	tAgentDoesMove    = i18n.New("次・前のスレッド (段の見出しは飛ばす)", "next/previous thread (the sections' headings passed over)")
	tAgentDoesDiff    = i18n.New("差分のこのスレッドへ", "this thread in the diff")
	tAgentDoesAsk     = i18n.New("質問 (ローカルのスレッドと変更全体の会話では書く)", "ask (write, on a local thread and the change's talk)")
	tAgentDoesWrite   = i18n.New("書く・返事", "write, reply")
	tAgentDoesAccept  = i18n.New("案を受け入れる", "accept the proposal")
	tAgentDoesEdit    = i18n.New("直して受け入れる", "edit and accept")
	tAgentDoesDrop    = i18n.New("案を捨てる (文は会話に残る)", "throw the proposal away (its text stays in the conversation)")
	tAgentDoesSwitch  = i18n.New("案を替える", "switch proposals")
	tAgentDoesResolve = i18n.New("ローカルのスレッドを解決 / 開き直す", "resolve / reopen a local thread")
	tAgentDoesTakeAll = i18n.New("取り下げの提案を全部取り下げる", "withdraw all the drafts suggested for withdrawal")
	tAgentNoteOne     = i18n.New("取り下げの提案の行の x はこの 1 件を取り下げる・u は残す (提案を消す)・e は直す (あなたの文になる)",
		"on the row of one of them, x withdraws it, u keeps it (the suggestion goes), e edits it (it becomes your text)")
	tAgentDoesRestore = i18n.New("agent が取り下げた案を受け入れ待ちに戻す", "restore a draft the agent withdrew, to wait for you")
	tAgentDoesFold    = i18n.New("取り下げた案を畳む・開く", "fold / open the withdrawn drafts")
	tAgentDoesScroll  = i18n.New("右の流れを送る (gg で最初へ、G で最後へ)", "scroll the flow on the right (gg to the start, G to the end)")

	tConvKeyWrite = i18n.New("i 書く", "i write")
	tAgentKeyDiff = i18n.New("enter 差分へ", "enter to the diff")
)

var agentKeys = keyTable[agentPlace]{name: tAgentKeysName, col: 11, lines: [][]keyRow[agentPlace]{
	{
		{keys: "j/k, ]p/[p", does: tAgentDoesMove},
		{keys: "enter/d", does: tAgentDoesDiff, foot: []footKey[agentPlace]{
			{150, tAgentKeyDiff, func(p agentPlace) bool { return p.toDiff }},
			{160, tBodyKeyOpen, func(p agentPlace) bool { return p.toBody }},
			{180, tWdKeyClose, func(p agentPlace) bool { return p.on == onWdFold && p.wdOpen }},
			{190, tWdKeyOpen, func(p agentPlace) bool { return p.on == onWdFold && !p.wdOpen }},
		}},
		{keys: "i", does: tAgentDoesAsk, foot: []footKey[agentPlace]{
			{80, tConvKeyWrite, func(p agentPlace) bool { return p.on == onWhole || p.on == onProposal }},
			{120, tKeyAsk, func(p agentPlace) bool { return p.on == onGitHub }},
		}},
		{keys: "r", does: tAgentDoesWrite, foot: []footKey[agentPlace]{
			{90, tKeyTalk, func(p agentPlace) bool { return p.on == onLocal }},
			{130, tKeyReplyIt, func(p agentPlace) bool { return p.on == onGitHub && !p.waiting && p.canReply }},
		}},
	},
	{
		{keys: "a", does: tAgentDoesAccept, foot: []footKey[agentPlace]{
			{40, tKeyAccept, func(p agentPlace) bool { return p.waiting && !p.stale }},
		}},
		{keys: "e", does: tAgentDoesEdit, foot: []footKey[agentPlace]{
			{50, tKeyEditIt, func(p agentPlace) bool { return p.waiting && !p.stale || p.on == onSuggested && p.thread }},
		}},
		{keys: "x", does: tAgentDoesDrop, foot: []footKey[agentPlace]{
			{20, tSugKeyOne, func(p agentPlace) bool { return p.on == onSuggested }},
			{60, tKeyDropProposal, func(p agentPlace) bool { return p.waiting || p.planAccepted }},
		}},
		{keys: "tab", does: tAgentDoesSwitch, foot: []footKey[agentPlace]{
			{70, tKeySwitchProp, func(p agentPlace) bool { return p.proposals > 1 }},
		}},
		{keys: "X", does: tAgentDoesResolve, foot: []footKey[agentPlace]{
			{100, tKeyResolveX, func(p agentPlace) bool { return p.on == onLocal && !p.waiting && p.canResolve && !p.resolved }},
			{110, tKeyReopenX, func(p agentPlace) bool { return p.on == onLocal && !p.waiting && p.canResolve && p.resolved }},
		}},
	},
	{
		{keys: "w", does: tAgentDoesTakeAll, foot: []footKey[agentPlace]{
			{10, tSugKeyAll, func(p agentPlace) bool { return p.on == onSuggested }},
		}},
		{does: tAgentNoteOne},
	},
	{
		{keys: "u", does: tAgentDoesRestore, foot: []footKey[agentPlace]{
			{30, tSugKeyKeep, func(p agentPlace) bool { return p.on == onSuggested }},
			{140, tWdKeyRestore, func(p agentPlace) bool { return p.on == onWithdrawn }},
		}},
		{keys: "z", does: tAgentDoesFold, foot: []footKey[agentPlace]{
			{170, tWdKeyFold, func(p agentPlace) bool { return p.on == onWithdrawn }},
		}},
	},
	{
		{keys: "ctrl+d/ctrl+u, ctrl+f/ctrl+b", does: tAgentDoesScroll},
	},
}}

// agentOn is what the row picked in the agent tab is.
type agentOn int

const (
	onWhole     agentOn = iota // the change's whole talk, or nothing read yet
	onLocal                    // a thread of yugao's own
	onGitHub                   // a thread to be answered on GitHub
	onProposal                 // a proposal whose thread is not read (the review's body)
	onSuggested                // a suggestion to withdraw a draft
	onWdFold                   // the withdrawn drafts' fold
	onWithdrawn                // a withdrawn draft
)

// agentPlace is the row picked, as far as the keys' line is told by it.
type agentPlace struct {
	on     agentOn
	thread bool // its thread is read
	toDiff bool // enter goes to the diff
	toBody bool // d goes to the title and body
	wdOpen bool // the withdrawn drafts are listed

	// Of a thread or a proposal (onLocal, onGitHub, onProposal).
	waiting      bool // the proposal a, e and x act on waits
	stale        bool // it is a rewrite of texts that changed since
	planAccepted bool // it is a plan accepted, no rewrite: x throws it away
	proposals    int
	canReply     bool
	canResolve   bool
	resolved     bool
}

// place is where the tab is now.
func (t *agentTab) place(m *Model) agentPlace {
	es, at := t.current(m)
	if at < 0 || es[at].stage == stageWhole {
		return agentPlace{on: onWhole}
	}
	e := es[at]
	p := agentPlace{thread: e.th != nil, wdOpen: t.wdOpen}
	switch {
	case e.foldRow():
		p.on = onWdFold
		return p
	case e.stage == stageWithdrawn:
		p.on, p.toDiff = onWithdrawn, p.thread
		return p
	case e.sug != nil:
		p.on, p.toDiff = onSuggested, p.thread
		return p
	}
	p.proposals = len(e.props)
	if d := e.prop; d != nil {
		p.waiting, p.stale = d.Proposal == "waiting", m.staleProposal(*d)
		p.planAccepted = !p.waiting && isPlan(*d) && d.Rewrite == nil
	}
	if e.th == nil {
		p.on, p.toDiff = onProposal, e.prop != nil && e.prop.Path != "" && e.prop.Line > 0
		return p
	}
	th := *e.th
	p.on = onGitHub
	if th.Talk != nil {
		p.on = onLocal
	}
	p.toDiff = entryThreadPath(th) != ""
	p.toBody = !p.toDiff && th.About != nil
	p.canReply, p.canResolve, p.resolved = canReply(th), canResolve(th), th.State == "resolved"
	return p
}

// keys are the table's, with gn last while an agent has not taken what it was given: it is on
// every screen of a change, and only when [agent] notify is in use (nudge.go).
func (t *agentTab) keys(m *Model) string {
	keys := agentKeys.foot(m.lang, t.place(m))
	if !m.nudgeKeyHere() || !m.agentHasTo() {
		return keys
	}
	word, _ := m.nudgeKeyWord()
	items := hintItems(keys)
	return strings.Join(append(items[:min(len(items), hintMax-2)], word.In(m.lang)), "  ")
}

// agentHasTo reports whether the open change waits for an agent: its turn, or a request not
// taken.
func (m *Model) agentHasTo() bool {
	if m.ov != nil && m.ov.Turn == "agent" {
		return true
	}
	return m.requestQueued()
}

// requestQueued reports whether the open change has a request no agent has taken.
func (m *Model) requestQueued() bool {
	return m.convHere() && slices.ContainsFunc(m.conv.reqs, func(r readmodel.Request) bool {
		return r.State == string(review.RequestQueued)
	})
}

func (*agentTab) help(m *Model) []string { return agentKeys.help(m.lang) }
