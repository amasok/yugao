package tui

// Writing on a thread where it is (openspec/changes/archive/2026-12-22-review-layout design-diff.md 4 章,
// design-thread.md 2 章, design-local.md 3・5 章): on a local thread of one's own change
// every word goes to the talk with the agent (r, and i the same); on a GitHub thread and on
// another person's pull request r is the reply to send and i the question to the agent,
// never sent. A thread the agent does not reach is shown to it only on the user's yes, and
// so are the drafts of the user's on a local thread: both asked before the input opens, so
// that nothing written is thrown away.

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

var (
	tConvAskThread = i18n.New("このスレッドのコメントを agent に見せて質問しますか (y/N)",
		"show this thread's comments to the agent and ask? (y/N)")
	tConvAskThreadHold = i18n.New("渡さない印を外して、このスレッドのコメントを agent に見せて質問しますか (y/N)",
		"take off the mark of not handing it, show this thread's comments to the agent and ask? (y/N)")
	tConvGiveFirst = i18n.NewN("このスレッドの下書き %d 件も agent に見せて書きますか (y/N)",
		"show this thread's %d draft to the agent too and write? (y/N)",
		"show this thread's %d drafts to the agent too and write? (y/N)")
	tConvTalkTitle = i18n.New("スレッド %s で agent と話す", "talk with the agent on thread %s")
	tConvAskTitle  = i18n.New("スレッド %s について agent に質問 (送りません)", "ask the agent about thread %s (not sent)")
	tThreadKeysOn  = i18n.New("スレッドの上で押します", "press it on a thread")
	tThreadNoOther = i18n.New("替える案はありません", "no other proposal to switch to")
	// tThreadUnfolded: a, e or x on a folded thread only opened it.
	tThreadUnfolded = i18n.New("畳んでいたスレッドを開きました。読んでから、もう一度押してください",
		"opened the folded thread: read it, then press the key again")
	// tPropOpened: a on a proposal not shown whole only opened it.
	tPropOpened = i18n.New("案の全文です。読んでから、もう一度 a を押すと受け入れます",
		"the whole proposal: read it, then press a again to accept it")
	// tPickWaiting: a on a thread whose plan is accepted, with a reply proposal waiting.
	tPickWaiting = i18n.New("返信案は受け入れ待ちです。tab で返信案に替えて、読んでから a を押してください",
		"the reply proposal waits: press tab to pick it, read it, then press a")
	tThreadToPlan  = i18n.New("a/e/x → 対応案", "a/e/x → the plan")
	tThreadToReply = i18n.New("a/e/x → 返信案", "a/e/x → the reply proposal")
	// The keys' line of a thread in the diff after review-layout's stage 3 (openspec
	// key-hints design-screens.md 1.4) and the thread screen's (1.7).
	tKeyTalk      = i18n.New("r 書く", "r write")
	tKeyAsk       = i18n.New("@ 聞く", "@ ask") // (i, the way without the window, is in ?)
	tKeyResolveX  = i18n.New("X 解決", "X resolve")
	tKeyReopenX   = i18n.New("X 開き直す", "X reopen")
	tKeyThisFix   = i18n.New("F このスレッドの修正だけ", "F its fixes only")
	tKeyEditDraft = i18n.New("e 下書きを直す", "e edit draft")
	// tab between a thread's reply proposal and its plan (design-thread.md 4 章).
	tKeySwitchProp = i18n.New("tab 案を替える", "tab switch proposal")
)

// userDrafts is how many drafts of the user's th has (local comments not handed yet).
func userDrafts(th readmodel.Thread) int {
	n := 0
	for _, c := range th.Comments {
		if c.Draft && c.AuthorKind == "user" {
			n++
		}
	}
	return n
}

// writeOn opens what the user writes on th: ask is i (the question to the agent), else r.
func (m *Model) writeOn(th readmodel.Thread, ask bool) tea.Cmd {
	if th.Talk == nil && !ask {
		return m.replyTo(th)
	}
	return m.sayAfterYes(th, func(show bool) tea.Cmd { return m.openSayOn(th, show, th.Talk == nil) })
}

// sayAfterYes is what comes before a word said to the agent on th: then runs at once, or on
// the user's yes (show) where th's comments or drafts are shown to the agent with it.
func (m *Model) sayAfterYes(th readmodel.Thread, then func(show bool) tea.Cmd) tea.Cmd {
	l := m.lang
	if th.Talk != nil {
		// A local thread of one's own change: r and i write in its talk. Its drafts of
		// before are shown with the first word, on the user's yes (design-local.md 5 章).
		if n := userDrafts(th); n > 0 {
			m.ask(tConvGiveFirst.N(l, n, n), func() tea.Cmd { return then(true) })
			return nil
		}
		return then(false)
	}
	if th.Reached {
		return then(false)
	}
	// Not handed to the agent: its comments are shown with the question, on the user's
	// yes (design-thread.md 2.3; a thread of outsiders' comments alone is refused then).
	q := tConvAskThread
	if g := th.GitHub; g != nil && g.Hold == string(review.HoldHold) {
		q = tConvAskThreadHold
	}
	m.ask(q.In(l), func() tea.Cmd { return then(true) })
	return nil
}

// openSayOn opens the input of a word said on th (show: what it needs first is the user's
// yes), drawn under the thread's frames in the diff.
func (m *Model) openSayOn(th readmodel.Thread, show, ask bool) tea.Cmd {
	if m.ov == nil {
		return nil
	}
	title := tConvTalkTitle.F(m.lang, short(th.ID))
	if ask {
		title = tConvAskTitle.F(m.lang, short(th.ID))
	}
	return m.underThread(th.ID, m.openInput(inputState{kind: inSay, say: app.SayInput{Change: m.ov.ID, Thread: th.ID, Show: show},
		title: title, header: tConvSayHead.In(m.lang)}))
}

// threadProposals are th's proposals (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章):
// its reply proposal by the agent (waiting or accepted), then its plan (waiting, accepted,
// or the user's own, accepted).
func threadProposals(th readmodel.Thread) []readmodel.DraftItem {
	var out []readmodel.DraftItem
	if r := th.Draft(); r != nil && r.Proposal != "" {
		out = append(out, readmodel.DraftItem{Thread: th.ID, ReplyID: r.ID, Kind: "thread_reply", Body: r.Body, WrittenBy: r.WrittenBy,
			AuthorKind: r.AuthorKind, Proposal: r.Proposal, Picked: r.Picked, Memo: r.Memo, Version: r.Version})
	}
	if th.Plan != nil {
		out = append(out, planProposal(th))
	}
	return out
}

// planProposal is th's plan (there is one) as a proposal, with the title and body it puts.
func planProposal(th readmodel.Thread) readmodel.DraftItem {
	p := th.Plan
	return readmodel.DraftItem{Thread: th.ID, Kind: kindPlan, Body: p.Body, WrittenBy: p.WrittenBy,
		AuthorKind: p.AuthorKind, Proposal: p.State, Version: p.Version, Request: p.Request, Rewrite: p.Rewrite}
}

// kindPlan is DraftItem.Kind of a thread's plan.
const kindPlan = "plan"

// isPlan reports whether proposal p is a thread's plan (not a draft to GitHub).
func isPlan(p readmodel.DraftItem) bool { return p.Kind == kindPlan }

// pickOf is the proposal of ps (a thread's, as threadProposals orders them) that a, e and x
// act on: the kind tab picked on the thread (Model.propPick) when it has one of it, else
// the first waiting, else the first. false when ps is empty.
func (m *Model) pickOf(thread string, ps []readmodel.DraftItem) (readmodel.DraftItem, bool) {
	if len(ps) == 0 {
		return readmodel.DraftItem{}, false
	}
	if k, ok := m.propPick[thread]; ok {
		for _, p := range ps {
			if isPlan(p) == (k == kindPlan) {
				return p, true
			}
		}
	}
	for _, p := range ps {
		if p.Proposal == "waiting" {
			return p, true
		}
	}
	return ps[0], true
}

// threadProposal is the proposal of th a, e and x act on (pickOf). false when it has none.
func (m *Model) threadProposal(th readmodel.Thread) (readmodel.DraftItem, bool) {
	return m.pickOf(th.ID, threadProposals(th))
}

// switchProposal is tab on a thread with proposals ps: a, e and x go to the other one (its
// reply proposal and its plan). Nothing to switch to with one or none.
func (m *Model) switchProposal(thread string, ps []readmodel.DraftItem) {
	cur, ok := m.pickOf(thread, ps)
	if !ok || len(ps) < 2 {
		m.setStatus(tThreadNoOther.In(m.lang))
		return
	}
	if m.propPick == nil {
		m.propPick = map[string]string{}
	}
	if isPlan(cur) {
		m.propPick[thread] = "reply"
		m.setStatus(tThreadToReply.In(m.lang))
		return
	}
	m.propPick[thread] = kindPlan
	m.setStatus(tThreadToPlan.In(m.lang))
}

// proposalWord is what proposal p is, with its version: "返信案 v2", "対応案 v1".
func proposalWord(l i18n.Lang, p readmodel.DraftItem) string {
	w := tAgentReplyProp.In(l)
	switch {
	case p.Rewrite != nil:
		w = tRewriteProp.In(l)
	case isPlan(p):
		w = tAgentPlanProp.In(l)
	}
	if p.Version > 0 {
		w += " v" + itoa(p.Version)
	}
	return w
}

// unfoldFirst opens th when it is folded in the diff, the cursor on its heading, and reports
// whether it was: a, e and x never act on a proposal or a draft whose text is not shown.
func (m *Model) unfoldFirst(th readmodel.Thread) bool {
	return m.unfoldIn(&m.dview.rowList, func() {
		if m.shown() != nil {
			m.dview.build(m)
		}
	}, th)
}

// unfoldIn is unfoldFirst on the rows d of a screen, build making them again.
func (m *Model) unfoldIn(d *rowList, build func(), th readmodel.Thread) bool {
	if m.dview.threadOpen(m, th) {
		return false
	}
	m.dview.setOpen(m, th.ID, true)
	if p, ok := m.threadProposal(th); ok && p.Proposal == "waiting" && !m.staleProposal(p) {
		// Read whole at once: the next press acts on it. One made on other texts is drawn
		// without its lines, so it is not read yet should they come back.
		m.openProp(p)
	}
	d.anchor = -1
	build()
	if i := d.find(rowID{kind: rowThread, thread: th.ID}); i >= 0 {
		d.cursor = i
	}
	m.setStatus(tThreadUnfolded.In(m.lang))
	return true
}

// propKey tells proposal p from the others and from its other versions: one rewritten is to
// be read again.
func propKey(p readmodel.DraftItem) string {
	kind := "reply"
	if isPlan(p) {
		kind = kindPlan
	}
	key := p.Thread + "\x00" + kind + "\x00" + itoa(max(p.Version, 1)) + "\x00" + p.Body.String()
	if rw := p.Rewrite; rw != nil {
		// What it puts, and on what: the lines it changes are drawn from both.
		key += fmt.Sprintf("\x00%s\x00%t=%s\x00%t=%s", rw.Base, rw.Title, rw.ToTitle.String(), rw.Body, rw.ToBody.String())
	}
	return key
}

// propBlock is the element of its thread's flow proposal p is drawn as (flowItem.id).
func propBlock(p readmodel.DraftItem) string {
	if isPlan(p) {
		return "plan"
	}
	return "draft"
}

// openProp has proposal p drawn whole from now on.
func (m *Model) openProp(p readmodel.DraftItem) {
	if m.propOpen == nil {
		m.propOpen = map[string]bool{}
	}
	m.propOpen[propKey(p)] = true
}

// propOpened reports whether the proposal drawn as element block of th's flow was opened.
func (m *Model) propOpened(th readmodel.Thread, block string) bool {
	if len(m.propOpen) == 0 {
		return false
	}
	for _, p := range threadProposals(th) {
		if propBlock(p) == block {
			return m.propOpen[propKey(p)]
		}
	}
	return false
}

// readFirst is a on proposal p of th in the diff: cut there, or not all of it on the
// screen, and not opened yet, it is only opened whole, the cursor on its heading, and true is
// returned: a never accepts a text not shown.
func (m *Model) readFirst(th readmodel.Thread, p readmodel.DraftItem) bool {
	return m.readIn(&m.dview.rowList, m.dview.shownRows(m), func() { m.dview.build(m) }, th, p)
}

// readIn is readFirst on the rows d of a screen that shows room of them, build making them
// again.
func (m *Model) readIn(d *rowList, room int, build func(), th readmodel.Thread, p readmodel.DraftItem) bool {
	if p.Proposal != "waiting" || m.propOpen[propKey(p)] || m.staleProposal(p) {
		return false // (one made on other texts is refused, not read)
	}
	block := propBlock(p)
	// span is the proposal's rows: from its first to before end (from -1: none); text is its
	// text's, as they were made (its heading may be drawn another way).
	var text []string
	span := func() (from, end int, short bool) {
		from, text = -1, nil
		for i, r := range d.rows {
			if r.kind == rowCard && r.thread == th.ID && r.block == block {
				if from < 0 {
					from = i
				} else {
					text = append(text, r.text)
				}
				end, short = i+1, short || r.cut
			}
		}
		return from, end, short
	}
	off := d.shownFrom(room)[0]
	switch from, end, short := span(); {
	case from < 0:
		// In the conversation read, not in the thread's yet: nowhere to read it here.
		m.setStatus(tConvNotShown.In(m.lang))
		return true
	case d.shownWhole(from, end, room) && !short && m.inSight(text):
		return false
	}
	m.openProp(p)
	m.dview.foldGen++
	d.anchor = -1
	build()
	if from, end, _ := span(); from >= 0 {
		d.cursor, d.off = from, scrollSpan(off, from, end, room, len(d.rows)) // (side by side, the cursor alone says it)
		d.settle()
	}
	m.setStatus(tPropOpened.In(m.lang))
	return true
}

// threadKey takes the keys of the thread at the diff's cursor (design-diff.md 4 章): r, i,
// a, e, x, tab, X. took is false for another key.
func (m *Model) threadKey(th readmodel.Thread, s string) (tea.Cmd, bool) {
	l := m.lang
	switch s {
	case "r":
		if !canReply(th) {
			m.setErr(review.ErrCannotReply)
			return nil, true
		}
		return m.underThread(th.ID, m.writeOn(th, false)), true
	case "i":
		return m.underThread(th.ID, m.writeOn(th, true)), true
	case "X":
		return m.resolveThread(th), true
	case "tab":
		// Its reply proposal and its plan: a, e and x go to the other (design-thread.md 4 章).
		m.switchProposal(th.ID, threadProposals(th))
		return nil, true
	case "a", "e", "x":
		// a and e act on a proposal waiting to be accepted only: an accepted reply proposal
		// is the user's draft now, which a puts in the send and e edits (design-local.md 3
		// 章); x throws an accepted plan away too.
		if p, ok := m.threadProposal(th); ok && (p.Proposal == "waiting" || s == "x") {
			return m.actOnProposal(s, p), true
		}
		switch {
		case s == "a" && th.GitHub != nil && th.Draft() != nil:
			// The user's own reply: put in the send or taken out (the response screen's a).
			if !canReply(th) {
				m.setErr(review.ErrCannotReply)
				return nil, true
			}
			return m.pickDraft(th.ID, *th.Draft()), true
		case s == "e":
			// No proposal: the user's own draft (the thread screen's e).
			if d := myDraft(th); d != nil {
				return m.underThread(th.ID, m.openInput(inputState{kind: inEdit, comment: d.ID, thread: th.ID,
					title: tThEditTitle.F(l, short(th.ID)), initial: d.Body.String()})), true
			}
			if th.Draft() != nil && canReply(th) {
				return m.underThread(th.ID, m.replyTo(th)), true
			}
			m.setStatus(tThNoDraftEdit.In(l))
			return nil, true
		}
		m.setStatus(tConvNoneHere.In(l))
		return nil, true
	}
	return nil, false
}

// pickDraft puts thread id's reply draft r in what to send, or takes it out, as it is on
// the screen: another in its place since is refused. A proposal waiting is not put in here:
// picking it would accept it, not read (readFirst).
func (m *Model) pickDraft(id string, r readmodel.ReplyDraft) tea.Cmd {
	if r.Proposal == "waiting" {
		m.setStatus(tPickWaiting.In(m.lang))
		return nil
	}
	on, status := !r.Picked, tRespPutIn.In(m.lang)
	if !on {
		status = tRespTakenOut.In(m.lang)
	}
	return m.write(status, func(ctx context.Context) error {
		_, err := m.opt.Review.PickSeen(ctx, me, id, r.Body.String(), r.Version, on)
		return err
	}, nil)
}

// underThread draws the input cmd opened (if it did) under thread id's frames in the diff
// (design-diff.md 4 章) and on the title and body's screen.
func (m *Model) underThread(id string, cmd tea.Cmd) tea.Cmd {
	if in := m.input; in != nil && onTop[rowsView](m) {
		in.thread = id
		if in.under == "" {
			in.under = in.title
		}
	}
	return cmd
}

// threadHints are the keys' line of an open thread at the diff's cursor (key-hints
// design-screens.md 1.4, after review-layout's stage 3).
func (m *Model) threadHints(th readmodel.Thread) []i18n.Text {
	local := th.Talk != nil
	write := tKeyReplyIt
	if local {
		write = tKeyTalk
	}
	var out []i18n.Text
	add := func(on bool, t ...i18n.Text) {
		if on {
			out = append(out, t...)
		}
	}
	reply := canReply(th)
	x := tKeyResolveX
	if local && th.State == "resolved" {
		x = tKeyReopenX
	}
	ps := threadProposals(th)
	if p, ok := m.pickOf(th.ID, ps); ok && (p.Proposal == "waiting" || isPlan(p) && p.Rewrite == nil) {
		if m.staleProposal(p) {
			return append(out, tKeyDropProposal, write, x, tKeyFold) // (a rewrite: on a local thread)
		}
		if local && p.Proposal != "waiting" && th.Plan != nil && anyFix(th.Plan.Fixes) {
			// The plan accepted and fixed since (not by a fix linked before it): the fix is
			// looked at and the thread resolved.
			out = append(out, x, tKeyTalk, tKeyThisFix, tKeyFold)
			add(th.State != "resolved", tKeyDropProposal)
			return out
		}
		if p.Proposal == "waiting" {
			out = append(out, tKeyAccept, tKeyEditIt)
		}
		out = append(out, tKeyDropProposal)
		if len(ps) > 1 {
			out = append(out, tKeySwitchProp)
		}
		add(!local, tKeyAsk)
		add(reply, write)
		add(local, x)
		add(p.Proposal != "waiting", tKeyFold)
		return out
	}
	if !local && th.GitHub != nil && th.Draft() != nil {
		add(len(ps) > 1, tKeySwitchProp) // (both accepted: tab, then x throws the plan away)
		add(reply, tRespKeysPick, tKeyEditDraft, tKeyReplyIt)
		out = append(out, tKeyAsk)
		add(canResolve(th), x)
		return out
	}
	if local && userDrafts(th) > 0 {
		out = append(out, tKeyEditDraft, tKeyTalk)
		add(canResolve(th), x)
		return append(out, tKeyFold)
	}
	add(reply, write)
	add(!local, tKeyAsk)
	add(canResolve(th), x)
	return append(out, tKeyFold, tKeyReadAll)
}
