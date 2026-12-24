package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The conversation with the agent and its proposals (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 1・2 章): the agent tab (5, R3-5) and the diff's side pane (A, R5). What
// is said is kept in the store (agent_messages) and read by the agent with list_messages; it
// is never sent to GitHub. Accepting, editing and throwing a proposal away are the user's.
// The tab lists the threads talked over (openspec/changes/archive/2026-12-22-review-layout design-agent.md,
// agent_list.go).

var (
	tConvTitle = i18n.New("agent との会話", "the conversation with the agent")
	// tConvProposals is the heading of the agent tab's list: how many threads it has.
	tConvProposals  = i18n.NewN("スレッド (%d)", "thread (%d)", "threads (%d)")
	tConvLoading    = i18n.New("会話を読み込み中…", "reading the conversation…")
	tConvEmpty      = i18n.New("まだ何も話していません (i で書く)", "nothing said yet (i writes)")
	tConvYou        = i18n.New("あなた", "you")
	tConvPoints     = i18n.New("%s:%d を指す", "points at %s:%d")
	tConvPointsLeft = i18n.New("%s:%d (LEFT) を指す", "points at %s:%d (LEFT)")
	tConvDiscarded  = i18n.New("✗ 捨てた提案", "✗ a proposal thrown away")
	tConvEdited     = i18n.New("直して受け入れた提案 (もとの文)", "a proposal edited and accepted (the agent's text)")
	tConvRequested  = i18n.New("@ agent に頼んだ", "@ asked the agent")
	tConvWaiting    = i18n.New("受け入れ待ち", "waiting")
	tConvWhole      = i18n.New("レビュー全体のコメント", "the review's body")
	tConvReply      = i18n.New("スレッドへの返事", "a reply to a thread")
	tConvKeyWrite   = i18n.New("i 書く", "i write")
	tAgentKeyDiff   = i18n.New("enter 差分へ", "enter to the diff")
	tAgentNotInDiff = i18n.New("このスレッドは差分の中にありません (PR 全体へのコメント)", "this thread is not in the diff (a comment on the whole pull request)")
	tAgentXLocal    = i18n.New("X はローカルのスレッドで効きます", "X works on a local thread")
	// The items of the keys' line (openspec key-hints design-screens.md 1.8, after
	// review-layout's stage 5).
	tConvHelp = i18n.New(" agent     j/k・]p/[p 次・前のスレッド (段の見出しは飛ばす)  enter/d 差分のこのスレッドへ  i 質問 (ローカルのスレッドと変更全体の会話では書く)  r 書く・返事\n"+
		"           a 案を受け入れる  e 直して受け入れる  x 案を捨てる (文は会話に残る)  tab 案を替える  X ローカルのスレッドを解決 / 開き直す\n"+
		"           w 取り下げの提案を全部取り下げる  取り下げの提案の行の x はこの 1 件を取り下げる・u は残す (提案を消す)・e は直す (あなたの文になる)\n"+
		"           u agent が取り下げた案を受け入れ待ちに戻す  z 取り下げた案を畳む・開く\n"+
		"           ctrl+d/ctrl+u・ctrl+f/ctrl+b 右の流れを送る (gg で最初へ、G で最後へ)",
		" agent     j/k, ]p/[p next/previous thread (the sections' headings passed over)  enter/d this thread in the diff  i ask (write, on a local thread and the change's talk)  r write, reply\n"+
			"           a accept the proposal  e edit and accept  x throw the proposal away (its text stays in the conversation)  tab switch proposals  X resolve / reopen a local thread\n"+
			"           w withdraw all the drafts suggested for withdrawal  on the row of one of them, x withdraws it, u keeps it (the suggestion goes), e edits it (it becomes your text)\n"+
			"           u restore a draft the agent withdrew, to wait for you  z fold / open the withdrawn drafts\n"+
			"           ctrl+d/ctrl+u, ctrl+f/ctrl+b scroll the flow on the right (gg to the start, G to the end)")
	tConvNoneHere = i18n.New("選んだ提案はありません", "no proposal is picked")
	// tConvNotShown: a, e or x on the pane's proposal, whose thread the diff on show has not.
	tConvNotShown = i18n.New("この差分には提案のスレッドが出ていません。agent タブで読んでから押してください",
		"the proposal's thread is not in this diff: read it on the agent tab first")
	tConvAcceptedOK = i18n.New("提案を受け入れました (送るのは、確かめて承認したときだけです)", "accepted the proposal (sent only once you approve it)")
	// (true too while no agent watches: it reads it later)
	tConvPlanAcceptedOK = i18n.New("対応案を受け入れました (agent が読んだら、直してコミットします)", "accepted the plan (once an agent reads it, it fixes and commits)")
	tConvAlready        = i18n.New("この提案は受け入れ済みです", "this proposal is accepted already")
	tConvDiscardOK      = i18n.New("提案を捨てました (文は会話に残ります)", "threw the proposal away (its text stays in the conversation)")
	// An accepted plan is thrown away only on the user's yes.
	tConvDropPlanAsk = i18n.New("受け入れた対応案を捨てます。よろしいですか (y/N)", "throw the accepted plan away? (y/N)")
	tConvSaid        = i18n.New("会話に置きました (agent は list_messages で読みます)", "said (the agent reads it with list_messages)")
	tConvEditOK      = i18n.New("提案を直して受け入れました", "edited and accepted the proposal")
	tConvSayHead     = i18n.New("agent に書く (保存するとすぐ agent に見えます。GitHub には送りません)", "write to the agent (seen by the agent once saved, never sent to GitHub)")
	tConvEditHead    = i18n.New("提案を直す (保存すると受け入れたことになります)", "edit the proposal (saving accepts it)")
	tConvNoLine      = i18n.New("この提案は差分の行を指していません", "this proposal points at no line of the diff")
	tConvLeftSide    = i18n.New("指せるのは head の側 (右) の行だけです。行を指さずに書きます", "only a line of the head's side can be pointed at: written without a line")
	tConvAskKey      = i18n.New("A agent との会話", "A the conversation with the agent")
	tConvPaneKeys    = i18n.New("i 今の行について書く  a/e/x 提案", "i write on this line  a/e/x the proposal")
)

// convState is the open change's conversation and drafts, read for key (the change and the
// overview read: every write moves it).
type convState struct {
	key, busy string
	change    string // the change it is of: another's is not shown
	msgs      []readmodel.Message
	drafts    []readmodel.DraftItem
	reqs      []readmodel.Request // the change's requests to the agents, in the order asked
	withdrawn readmodel.WithdrawnDrafts
	suggested []readmodel.WithdrawSuggestion // (suggested.go)
	err       string
}

type (
	convMsg  = late.Reply[keyTicket, convRead]
	convRead struct {
		msgs   readmodel.Messages
		drafts readmodel.Drafts
		reqs   readmodel.Requests
		wds    readmodel.WithdrawnDrafts
		sugs   []readmodel.WithdrawSuggestion
		err    error
	}
)

// convKey is what the conversation is read again on.
func (m *Model) convKey() string {
	if m.ov == nil {
		return ""
	}
	return m.changeID + "|" + itoa(m.ovGen)
}

// loadConv reads the conversation and the drafts when the overview was read again.
func (m *Model) loadConv() tea.Cmd {
	key := m.convKey()
	if key == "" || m.opt.Query == nil || key == m.conv.key || key == m.conv.busy {
		return nil
	}
	m.conv.busy = key
	id, q := m.changeID, m.opt.Query
	// (withdrawn or suggested on another person's pull request only, and not shown on the preview)
	wd := m.ov.Role == "theirs" && !m.peeking
	at := keyTicket(key)
	return func() tea.Msg {
		ms, err := q.Messages(m.ctx, me, id, "")
		if err != nil {
			return late.Of(at, convRead{err: err})
		}
		ds, err := q.Drafts(m.ctx, me, id)
		if err != nil {
			return late.Of(at, convRead{err: err})
		}
		rs, err := q.Requests(m.ctx, me, id)
		if err != nil {
			return late.Of(at, convRead{err: err})
		}
		var ws readmodel.WithdrawnDrafts
		var ss []readmodel.WithdrawSuggestion
		if wd {
			if ws, err = q.WithdrawnDrafts(m.ctx, me, id); err == nil {
				ss, err = q.WithdrawSuggestions(m.ctx, me, id)
			}
		}
		return late.Of(at, convRead{msgs: ms, drafts: ds, reqs: rs, wds: ws, sugs: ss, err: err})
	}
}

// gotConv keeps what was read, when it is of the change and the overview open now.
func (m *Model) gotConv(msg convMsg) tea.Cmd {
	readEnded(&m.conv.busy, msg)
	key := m.convKey()
	read, ok := msg.Take(keySlot(key))
	if !ok {
		return m.loadConv()
	}
	m.conv = convState{key: key, change: m.changeID}
	if read.err != nil {
		m.conv.err = errText(read.err)
		return nil
	}
	m.conv.msgs, m.conv.drafts, m.conv.reqs = read.msgs.Messages, read.drafts.Drafts, read.reqs.Requests
	m.conv.withdrawn, m.conv.suggested = read.wds, read.sugs
	return nil
}

// convHere reports whether the conversation read is the open change's.
func (m *Model) convHere() bool { return m.conv.change != "" && m.conv.change == m.changeID }

// proposals are the agents' drafts of the open change: waiting for the user, or accepted.
func (m *Model) proposals() []readmodel.DraftItem {
	if !m.convHere() {
		return nil
	}
	var out []readmodel.DraftItem
	for _, d := range m.conv.drafts {
		if d.Proposal != "" && (m.reqFilter == "" || d.Request == m.reqFilter) {
			out = append(out, d)
		}
	}
	return out
}

// agentTab is the agent tab (a view): the row picked (by its thread's id, so that a reread
// keeps it) and the flow's scroll on the right from its end.
type agentTab struct {
	// sel is the row picked: a thread's id, agentWholeID for the change's whole talk, ""
	// for the first.
	sel  string
	back int
	// listOff is the first line shown of the list (#206).
	listOff int
	// convRoom is how many lines of the flow were last shown: ctrl+d/ctrl+u move half of it
	// (#247).
	convRoom int
	// flow is what of the flow was last drawn, toProp the proposal (propKey) a opened, whose
	// first line the next drawing scrolls to ("" none).
	flow   flowDrawn
	toProp string
	// wdOpen: the withdrawn drafts are listed (withdrawn.go), folded at first. want is the
	// thread whose draft was just put back, picked once its row is read ("" none).
	wdOpen bool
	want   string
	// open is the thread the tab was opened on, until the row of a suggestion on it was
	// looked for once (openSuggested; "" none).
	open string
}

// flowDrawn is what flowLines drew: its lines, and for each proposal waiting shown whole
// (by propKey) the line after its last one.
type flowDrawn struct {
	lines int
	whole map[string]int
}

// readFirst is a on proposal p of the row picked: not shown whole (cut, or not all of it on
// the screen) and not opened yet, it is only opened from its first line, and true is
// returned: a never accepts a text not shown.
func (t *agentTab) readFirst(m *Model, p readmodel.DraftItem) bool {
	key := propKey(p)
	if _, ok := t.flow.whole[key]; ok || p.Proposal != "waiting" || m.propOpen[key] || m.staleProposal(p) {
		return false
	}
	m.openProp(p)
	t.toProp = key
	m.setStatus(tPropOpened.In(m.lang))
	return true
}

// current is the list's rows and the one picked (the first when none or a gone one is; -1
// before the conversation is read).
func (t *agentTab) current(m *Model) ([]agentEntry, int) {
	es := agentEntries(m, t.wdOpen)
	if len(es) == 0 {
		return nil, -1
	}
	if t.want != "" && slices.ContainsFunc(es, func(e agentEntry) bool { return e.id == t.want }) {
		t.sel, t.want = t.want, ""
	}
	t.openSuggested(m, es)
	for i, e := range es {
		if e.id == t.sel {
			return es, i
		}
	}
	for i, e := range es {
		if e.sug != nil && e.sug.ThreadID == t.sel {
			t.sel = e.id // (the thread's own row became the suggestion's)
			return es, i
		}
	}
	t.sel = es[0].id
	return es, 0
}

// picked is the proposal of the row picked (false when it has none).
func (t *agentTab) picked(m *Model) (readmodel.DraftItem, int, bool) {
	es, at := t.current(m)
	if at < 0 || es[at].prop == nil {
		return readmodel.DraftItem{}, -1, false
	}
	return *es[at].prop, at, true
}

func (*agentTab) title(m *Model) string { return tConvTitle.In(m.lang) }

// keys: design-screens.md 1.8 (after review-layout's stage 5), by the row picked.
func (t *agentTab) keys(m *Model) string {
	es, at := t.current(m)
	if at < 0 || es[at].stage == stageWhole {
		return hintJoin(m.lang, tConvKeyWrite)
	}
	e := es[at]
	if e.stage == stageWithdrawn {
		return t.withdrawnKeys(m, e)
	}
	if e.sug != nil {
		return t.suggestedKeys(m, e)
	}
	var items []i18n.Text
	waiting := e.prop != nil && e.prop.Proposal == "waiting"
	if waiting && m.staleProposal(*e.prop) {
		items = append(items, tKeyDropProposal)
	} else if waiting {
		items = append(items, tKeyAccept, tKeyEditIt, tKeyDropProposal)
	} else if e.prop != nil && isPlan(*e.prop) && e.prop.Rewrite == nil {
		items = append(items, tKeyDropProposal) // (an accepted plan: x throws it away)
	}
	if len(e.props) > 1 {
		items = append(items, tKeySwitchProp)
	}
	if e.th == nil {
		items = append(items, tConvKeyWrite)
		if e.prop != nil && e.prop.Path != "" && e.prop.Line > 0 {
			items = append(items, tAgentKeyDiff)
		}
		return hintJoin(m.lang, items...)
	}
	th := *e.th
	local := th.Talk != nil
	switch {
	case local:
		items = append(items, tKeyTalk)
		if !waiting && canResolve(th) {
			x := tKeyResolveX
			if th.State == "resolved" {
				x = tKeyReopenX
			}
			items = append(items, x)
		}
	case waiting:
		items = append(items, tKeyAsk)
	default:
		items = append(items, tKeyAsk)
		if canReply(th) {
			items = append(items, tKeyReplyIt)
		}
	}
	switch {
	case entryThreadPath(th) != "":
		items = append(items, tAgentKeyDiff)
	case th.About != nil:
		items = append(items, tBodyKeyOpen)
	}
	return hintJoin(m.lang, items...)
}

func (*agentTab) help(m *Model) []string { return strings.Split(tConvHelp.In(m.lang), "\n") }

func (t *agentTab) lines(m *Model, w, room int) []string {
	t.flow = flowDrawn{}
	if !m.convHere() {
		return []string{" " + tConvLoading.In(m.lang)}
	}
	if m.conv.err != "" {
		return []string{" " + cut(m.conv.err, w-2)}
	}
	// Under the title: 見張り中: … (watch.go, design-status.md 10.4), then 未読 2 ・ 返事待ち
	// 3 分 (conv_read.go, 11.3), on one line when they fit it.
	marks := ""
	if m.ov != nil {
		since := m.ov.AwaitingSince
		if beforePR(m.ov) {
			since = m.ov.LocalAwaiting // (as the dashboard and the overview have it)
		}
		marks = convMarksLine(m.lang, m.ov.Unread, since, m.opt.Now())
	}
	said := []string{m.watchShown(), marks}
	if one := said[0] + tSep.In(m.lang) + marks; said[0] != "" && marks != "" && cellWidth(one) <= w-2 {
		said = []string{one}
	}
	var head []string
	for _, s := range said {
		if s != "" && room-len(head) > 3 {
			head = append(head, " "+stDim.Render(cut(s, w-2)))
		}
	}
	return append(head, t.listAndFlow(m, w, room-len(head))...)
}

// listAndFlow are the list of threads and the flow of the one picked in room lines: side by
// side from a width of 100 (the list on the left, 2/5 of it), the list above under it
// (design-agent.md 1.1・1.3).
func (t *agentTab) listAndFlow(m *Model, w, room int) []string {
	es, at := t.current(m)
	if at < 0 {
		return []string{" " + tConvLoading.In(m.lang)}
	}
	if w < navWide {
		list := t.threadListLines(m, es, at, w-1, max(room/3, 4))
		t.convRoom = max(room-len(list)-1, 3)
		flow := t.flowLines(m, es[at], w-1, t.convRoom)
		return append(append(list, stDim.Render(strings.Repeat(gl().Rule, max(w-1, 1)))), flow...)
	}
	lw := max(w*2/5, 30)
	rw := w - lw - 3
	t.convRoom = room
	return sideBySide(t.threadListLines(m, es, at, lw, room), t.flowLines(m, es[at], rw, room), lw, rw, room)
}

// agentPointed are the lines (of the head's side) of file path the agents' messages and
// waiting proposals point at, as read (none before the conversation is).
func (m *Model) agentPointed(path termsafe.Text) map[int]bool {
	if !m.convHere() || path == "" {
		return nil
	}
	out := map[int]bool{}
	for _, msg := range m.conv.msgs {
		if msg.AuthorKind != "user" && msg.Path == path && msg.Line > 0 && !msg.OnLeft() {
			out[msg.Line] = true
		}
	}
	for _, p := range m.proposals() {
		if p.Proposal == "waiting" && p.Path == path && p.Line > 0 {
			out[p.Line] = true
		}
	}
	return out
}

// msgLines are the last lines of msgs that fit room (back lines up from their end, none
// when back is nil). A back past the first line is brought down to it (gg, then ctrl+d
// moves at once).
func (m *Model) msgLines(msgs []readmodel.Message, w, room int, backp *int) []string {
	back := 0
	if backp != nil {
		back = max(*backp, 0)
	}
	// From the end, only the messages that can be on show (2,000 of 64 KiB are not all
	// wrapped on every frame).
	var all []string
	for i := len(msgs) - 1; i >= 0 && len(all) < room+back; i-- {
		all = append(m.messageLines(msgs[i], w), all...)
	}
	if backp != nil && len(all) < room+back {
		// Every message is read: back stops at the first line.
		back = min(back, max(len(all)-room, 0))
		*backp = back
	}
	if len(all) == 0 {
		return []string{" " + stDim.Render(tConvEmpty.In(m.lang))}
	}
	end := max(len(all)-back, min(room, len(all)))
	return all[max(end-room, 0):end]
}

// messageLines is one message: who and when, what it is, then its text.
func (m *Model) messageLines(msg readmodel.Message, w int) []string {
	head := " " + msgWriter(m.lang, msg) + " " + msg.CreatedAt.Local().Format("01/02 15:04")
	switch msg.Kind {
	case "discarded":
		head += "  " + tConvDiscarded.In(m.lang)
	case "edited":
		head += "  " + tConvEdited.In(m.lang)
	case "request":
		head += "  " + tConvRequested.In(m.lang)
	}
	out := []string{stHeader.Render(cut(head, w))}
	if msg.Path != "" && msg.Line > 0 {
		points := tConvPoints
		if msg.OnLeft() {
			points = tConvPointsLeft
		}
		out = append(out, stDim.Render(cut("   "+points.F(m.lang, oneLine(msg.Path), msg.Line), w)))
	}
	return append(out, wrap(msg.Body, "   ", w)...)
}

// proposalWhere is where a proposal goes: its line, or what it is.
func proposalWhere(m *Model, p readmodel.DraftItem) string {
	switch {
	case p.Path != "" && p.Line > 0:
		return oneLine(p.Path) + ":" + itoa(p.Line)
	case p.Kind == "review_body":
		return tConvWhole.In(m.lang)
	case p.Rewrite != nil:
		return tRewriteProp.In(m.lang)
	case isPlan(p):
		return tAgentPlanProp.In(m.lang)
	}
	return tConvReply.In(m.lang)
}

// key takes the agent tab's keys (design.md 4.2, design-agent.md 3 章).
func (t *agentTab) key(m *Model, s string) tea.Cmd {
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		// The flow on the right scrolls by half of it (ctrl+f/ctrl+b: all of it; back counts
		// up from its end; the rendering stops it at the first line).
		t.back = max(t.back-pageStep(max(t.convRoom, 2), s), 0)
		return nil
	case "home": // (gg is handed as home, motion.go)
		t.back = 1 << 30
		return nil
	case "G", "end":
		t.back = 0
		return nil
	}
	es, at := t.current(m)
	if at < 0 {
		if s == "i" {
			return m.openSay(app.SayInput{})
		}
		return nil
	}
	e := es[at]
	if e.stage == stageWithdrawn {
		if cmd, ok := t.withdrawnKey(m, e, s); ok {
			return cmd
		}
	}
	if e.sug != nil {
		if cmd, ok := t.suggestedKey(m, es, at, s); ok {
			return cmd
		}
	}
	switch s {
	case "w":
		m.setStatus(tSugNotOne.In(m.lang))
		return nil
	case "u":
		m.setStatus(tWdNotOne.In(m.lang))
		return nil
	case "z": // (folds the withdrawn drafts, on one of their rows)
		return nil
	case "j", "down", "]p", "k", "up", "[p":
		// The rows are picked with j/k as with ]p/[p (#247); the sections' headings are not
		// rows. Another row's flow shows from its end (its proposal).
		next := at - 1
		if s == "j" || s == "down" || s == "]p" {
			next = at + 1
		}
		next, t.want, t.open = min(max(next, 0), len(es)-1), "", ""
		if es[next].id != t.sel {
			t.sel, t.back, t.toProp = es[next].id, 0, ""
			t.wantCode(m, es[next])
		}
		return nil
	case "enter", "d":
		switch {
		case e.th != nil:
			return m.threadToDiff(*e.th)
		case e.prop != nil && e.prop.Path != "" && e.prop.Line > 0:
			return m.lineToDiff(e.prop.Path, e.prop.Line)
		case e.prop != nil:
			m.setStatus(tConvNoLine.In(m.lang))
		}
		return nil // (the change's whole talk: nothing)
	case "i":
		if e.th != nil {
			return m.writeOn(*e.th, true)
		}
		return m.openSay(app.SayInput{})
	case "r":
		if e.th == nil {
			m.setStatus(tThreadKeysOn.In(m.lang))
			return nil
		}
		cmd, _ := m.threadKey(*e.th, s)
		return cmd
	case "X":
		if e.th == nil || e.th.Talk == nil {
			m.setStatus(tAgentXLocal.In(m.lang))
			return nil
		}
		return m.resolveThread(*e.th)
	case "tab":
		if e.th == nil {
			m.setStatus(tThreadNoOther.In(m.lang))
			return nil
		}
		cmd, _ := m.threadKey(*e.th, s)
		return cmd
	case "a", "e", "x":
		switch p := e.prop; {
		case p != nil && (p.Proposal == "waiting" || e.th == nil || s == "x"):
			if s == "a" && t.readFirst(m, *p) {
				return nil
			}
			return m.actOnProposal(s, *p)
		case e.th != nil:
			if q, ok := m.threadProposal(*e.th); ok && q.Proposal == "waiting" {
				break // not among the row's: of no request the list is narrowed to (reqFilter)
			}
			cmd, _ := m.threadKey(*e.th, s)
			return cmd
		}
		m.setStatus(tConvNoneHere.In(m.lang))
	}
	return nil
}

// wantCode asks for the lines row e's flow shows that are read (an outdated thread's where
// it was made), so that the read starts with the key (diffCodeCmd).
func (t *agentTab) wantCode(m *Model, e agentEntry) {
	if e.th != nil && isOutdated(*e.th) && e.th.Anchor != nil && m.opt.Query != nil {
		m.dview.codeOf(m, codeOrigin, e.th.ID)
	}
}

// threadToDiff goes to thread th in the diff's tab (design-agent.md 3 章): the cursor on its
// heading, the thread opened when it was folded; an outdated thread and one outside the
// hunks too, where the diff shows them. One about the title or the body is on their own
// screen, opened over the tab (esc comes back to it).
func (m *Model) threadToDiff(th readmodel.Thread) tea.Cmd {
	if th.About != nil {
		m.openBody(th.ID)
		return nil
	}
	path := entryThreadPath(th)
	if path == "" {
		m.setStatus(tAgentNotInDiff.In(m.lang))
		return nil
	}
	tabs, ok := topAs[*tabsView](m)
	if !ok {
		return nil
	}
	cmd := tabs.switchTo(m, tabDiff)
	m.dview.setOpen(m, th.ID, true)
	m.dview.want = &navPlace{kind: navDiff, change: m.changeID, file: path, thread: th.ID}
	m.applyDiffWant()
	return cmd
}

// lineToDiff goes to line of path in the diff's tab (a proposal of no thread read).
func (m *Model) lineToDiff(path termsafe.Text, line int) tea.Cmd {
	tabs, ok := topAs[*tabsView](m)
	if !ok {
		return nil
	}
	cmd := tabs.switchTo(m, tabDiff)
	m.dview.want = &navPlace{kind: navDiff, change: m.changeID, file: path, line: line}
	m.applyDiffWant()
	return cmd
}

// actOnProposal accepts (a), edits (e) or throws away (x) proposal p: the user's only.
func (m *Model) actOnProposal(s string, p readmodel.DraftItem) tea.Cmd {
	rv, lane := m.opt.Review, m.opt.Lane
	if p.Rewrite != nil && (s != "x" || p.Proposal == "accepted") {
		// A rewrite of the title and body (rewritecard.go).
		switch {
		case p.Proposal == "accepted" && s == "x":
			m.setStatus(tRewriteIsIn.In(m.lang))
		case p.Proposal == "accepted":
			m.setStatus(tConvAlready.In(m.lang))
		case !m.rewriteShown(p):
			m.setStatus(tConvNotShown.In(m.lang))
		case m.staleProposal(p):
			m.setStatus(tRewriteCannot.In(m.lang))
		case s == "e":
			return m.openInput(m.rewriteInput(p))
		case s == "a":
			return m.acceptRewrite(p)
		}
		return nil
	}
	switch s {
	case "a":
		if p.Proposal == "accepted" {
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		ok := tConvAcceptedOK
		if isPlan(p) {
			ok = tConvPlanAcceptedOK // (never sent to GitHub)
		}
		return m.write(ok.In(m.lang), func(ctx context.Context) error {
			// As it was read: a proposal rewritten since is refused (the screen reads it again).
			if isPlan(p) {
				_, err := rv.AcceptPlan(ctx, me, lane, p.Thread, p.Body.String(), p.Version)
				return err
			}
			_, err := rv.AcceptSeen(ctx, me, p.Thread, p.Body.String(), p.Version)
			return err
		}, nil)
	case "e":
		if p.Proposal == "accepted" {
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		return m.openInput(inputState{kind: inAcceptEdit, thread: p.Thread, initial: p.Body.String(), version: p.Version, plan: isPlan(p),
			title: proposalWhere(m, p), header: tConvEditHead.In(m.lang)})
	case "x":
		if p.Proposal == "accepted" && !isPlan(p) {
			// (an accepted reply is the user's draft now: D on its thread deletes it)
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		if p.Proposal == "accepted" {
			// An accepted plan is thrown away too, so that the agent can put another, but
			// asked first: a second x after a reply proposal's comes here.
			m.ask(tConvDropPlanAsk.In(m.lang), func() tea.Cmd { return m.discardProposal(p) })
			return nil
		}
		return m.discardProposal(p)
	}
	return nil
}

// discardProposal throws away proposal p as the version it was read: a reply proposal
// waiting, or a plan (an accepted one only once the user said yes to it).
func (m *Model) discardProposal(p readmodel.DraftItem) tea.Cmd {
	rv := m.opt.Review
	return m.write(tConvDiscardOK.In(m.lang), func(ctx context.Context) error {
		switch {
		case isPlan(p) && p.Proposal == "accepted":
			return rv.DiscardAcceptedPlan(ctx, me, p.Thread, p.Version)
		case isPlan(p):
			// Refused when it was accepted since this screen was read (a, then x at once).
			return rv.DiscardPlan(ctx, me, p.Thread, p.Version)
		}
		return rv.Discard(ctx, me, p.Thread, p.Version)
	}, nil)
}

// openSay opens the input of what is said to the agent, on in's line (if any).
func (m *Model) openSay(in app.SayInput) tea.Cmd {
	if m.ov == nil {
		return nil
	}
	in.Change = m.ov.ID
	title := tConvTitle.In(m.lang)
	if in.Path != "" {
		title = in.Path + ":" + itoa(in.Line)
	}
	return m.openInput(inputState{kind: inSay, say: in, title: title, header: tConvSayHead.In(m.lang)})
}

// askKey is the A of the key list (?): the conversation.
func (m *Model) askKey() string { return tConvAskKey.In(m.lang) }

// askChange opens the agent tab of the open change (A on the overview, a thread, a response).
func (m *Model) askChange() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	if tabs, ok := topAs[*tabsView](m); ok {
		return tabs.switchTo(m, tabAgent)
	}
	tabs := m.newTabs(tabAgent)
	m.pushView(tabs)
	return m.loadConv()
}

// askThread opens the agent tab with thread id picked (if it is in the list).
func (m *Model) askThread(id string) tea.Cmd {
	cmd := m.askChange()
	if tabs, ok := topAs[*tabsView](m); ok {
		tabs.agent.sel, tabs.agent.back, tabs.agent.open = id, 0, id
	}
	return cmd
}

// askFromDiff shows or hides the conversation beside the diff (A on the diff, R5).
func (m *Model) askFromDiff() tea.Cmd {
	m.convPane = !m.convPane
	if m.convPane {
		return m.loadConv()
	}
	return nil
}

// convPaneW is the width from which the side pane is on the diff's right (below it under).
const convPaneW = 120

// withConvPane is the diff's lines with the conversation beside or below them.
func (m *Model) withConvPane(d *diffView, w, room int) []string {
	dw, dh := besideConvPane(w, room)
	if w >= convPaneW {
		rw := w / 3
		return sideBySide(d.lines(m, dw, dh), m.paneLines(rw, room), dw, rw, room)
	}
	top := d.lines(m, dw, dh)
	return append(append(top, stDim.Render(strings.Repeat(gl().Rule, max(w-1, 1)))), m.paneLines(w-1, convPaneH(room))...)
}

// convPaneH is how many lines the pane under the diff takes of room.
func convPaneH(room int) int { return max(room/3, 4) }

// besideConvPane is the width and the lines the pane leaves the diff of w cells and room
// lines: no more than room, or the cursor's row could be drawn below the screen (#270).
func besideConvPane(w, room int) (dw, dh int) {
	if w >= convPaneW {
		return w - w/3 - 3, room
	}
	return w, min(max(room-convPaneH(room)-1, 3), room)
}

// paneFile is the path of the diff's file on show ("" for none).
func (m *Model) paneFile() termsafe.Text {
	if f := m.diffFile(); f != nil {
		return f.Path
	}
	return ""
}

// paneEntries are the rows the side pane lists (design-agent.md 5 章): the threads of the
// file on show whose proposal waits for the user.
func (m *Model) paneEntries() []agentEntry {
	file := m.paneFile()
	if file == "" {
		return nil
	}
	var out []agentEntry
	for _, e := range agentEntries(m, false) {
		if e.stage != stagePlan || e.prop == nil || e.prop.Proposal != "waiting" {
			continue
		}
		path := e.prop.Path
		if e.th != nil {
			path = entryThreadPath(*e.th)
		}
		if path == file {
			out = append(out, e)
		}
	}
	return out
}

// paneProposal is the proposal the pane's a/e/x act on: its first row's (the one marked),
// none when it lists none.
func (m *Model) paneProposal() (readmodel.DraftItem, bool) {
	es := m.paneEntries()
	if len(es) == 0 {
		return readmodel.DraftItem{}, false
	}
	return *es[0].prop, true
}

// paneLines are the side pane (design-agent.md 5 章): the threads of the file on show whose
// proposal waits, a line each (their flows are in the diff; the first, which a/e/x act on,
// marked), then the change's whole talk.
func (m *Model) paneLines(w, room int) []string {
	out := []string{stHeader.Render(cut(" "+tConvTitle.In(m.lang)+"  "+tConvPaneKeys.In(m.lang), w))}
	if !m.convHere() {
		return append(out, " "+tConvLoading.In(m.lang))
	}
	if m.conv.err != "" {
		return append(out, " "+cut(m.conv.err, w-2))
	}
	for i, e := range m.paneEntries() {
		if len(out) > max(room/3, 2) {
			break
		}
		mark := " "
		if i == 0 {
			mark = gl().Here
		}
		out = append(out, spread(cut(mark+gl().Agent+" "+m.entryWhere(e), max(w-cellWidth(e.right)-2, 4)), e.right, w))
	}
	out = append(out, stDim.Render(cut(" "+band(tAgentWholeTalk.In(m.lang), max(w-2, 1)), w)))
	return append(out, m.msgLines(m.wholeMsgs(), w, max(room-len(out), 1), nil)...)
}

// paneKey takes the side pane's keys on the diff: i writes on the line under the cursor,
// a/e/x act on the pane's proposal.
func (m *Model) paneKey(s string) (tea.Cmd, bool) {
	if !m.convPane {
		return nil, false
	}
	switch s {
	case "i":
		return m.sayOnLine(), true
	case "a", "e", "x":
		p, ok := m.paneProposal()
		if !ok {
			m.setStatus(tConvNoneHere.In(m.lang))
			return nil, true
		}
		// A thread the diff has no rows for (the fix commits' diff has none, a narrowed one
		// not all) can not be read here: its proposal is not acted on however often pressed.
		th := m.findThread(p.Thread)
		if th == nil || m.dview.find(rowID{kind: rowThread, thread: th.ID}) < 0 {
			m.setStatus(tConvNotShown.In(m.lang))
			return nil, true
		}
		if m.unfoldFirst(*th) || s == "a" && m.readFirst(*th, p) {
			return nil, true
		}
		return m.actOnProposal(s, p), true
	}
	return nil, false
}

// sayOnLine opens what is said on the diff's line under the cursor (its head's side).
func (m *Model) sayOnLine() tea.Cmd {
	d := m.dview
	f := m.diffFile()
	if f == nil || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine || f.PathAltered {
		return m.openSay(app.SayInput{})
	}
	side, _, line := m.pickLines()
	if side != "RIGHT" || line == 0 {
		cmd := m.openSay(app.SayInput{})
		m.setStatus(tConvLeftSide.In(m.lang))
		return cmd
	}
	d.anchor = -1
	return m.openSay(app.SayInput{Path: f.Path.String(), Line: line})
}
