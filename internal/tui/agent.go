package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The conversation with the agent and its proposals (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 1・2 章): the agent tab (5, R3-5) and the diff's side pane (A, R5). What
// is said is kept in the store (agent_messages) and read by the agent with list_messages; it
// is never sent to GitHub. Accepting, editing and throwing a proposal away are the user's.

var (
	tConvTitle      = i18n.New("agent との会話", "the conversation with the agent")
	tConvProposals  = i18n.NewN("提案 (%d ・ 受け入れ待ち %d)", "proposal (%d, %d waiting)", "proposals (%d, %d waiting)")
	tConvLoading    = i18n.New("会話を読み込み中…", "reading the conversation…")
	tConvEmpty      = i18n.New("まだ何も話していません (i で書く)", "nothing said yet (i writes)")
	tConvNoProposal = i18n.New("提案はありません", "no proposal")
	tConvPicked     = i18n.New("選んだ提案", "the proposal picked")
	tConvYou        = i18n.New("あなた", "you")
	tConvPoints     = i18n.New("%s:%d を指す", "points at %s:%d")
	tConvDiscarded  = i18n.New("✗ 捨てた提案", "✗ a proposal thrown away")
	tConvEdited     = i18n.New("直して受け入れた提案 (もとの文)", "a proposal edited and accepted (the agent's text)")
	tConvRequested  = i18n.New("@ agent に頼んだ", "@ asked the agent")
	tConvWaiting    = i18n.New("受け入れ待ち", "waiting")
	tConvAccepted   = i18n.New("✓ 受け入れた", "✓ accepted")
	tConvWhole      = i18n.New("レビュー全体のコメント", "the review's body")
	tConvReply      = i18n.New("スレッドへの返事", "a reply to a thread")
	// The items of the keys' line (openspec key-hints design-screens.md 1.8).
	tConvKeyWrite = i18n.New("i 書く", "i write")
	tConvKeyLine  = i18n.New("d 差分のその行へ", "d its line in the diff")
	tConvHelp     = i18n.New(" agent     i 書く (会話に置く。agent は list_messages で読む)  a 提案を受け入れる  e 直して受け入れる  x 捨てる (文は会話に残る)\n"+
		"           j/k・]p/[p 次・前の提案  d 差分のその行へ  ctrl+d/ctrl+u・ctrl+f/ctrl+b 会話をスクロール (gg で最初へ、G で最後へ)",
		" agent     i write (kept in the conversation; the agent reads it with list_messages)  a accept a proposal  e edit and accept  x throw it away (its text stays in the conversation)\n"+
			"           j/k, ]p/[p next/previous proposal  d its line in the diff  ctrl+d/ctrl+u, ctrl+f/ctrl+b scroll the conversation (gg to the start, G to the end)")
	tConvNoneHere   = i18n.New("選んだ提案はありません", "no proposal is picked")
	tConvAcceptedOK = i18n.New("提案を受け入れました (送るのは、確かめて承認したときだけです)", "accepted the proposal (sent only once you approve it)")
	tConvAlready    = i18n.New("この提案は受け入れ済みです", "this proposal is accepted already")
	tConvDiscardOK  = i18n.New("提案を捨てました (文は会話に残ります)", "threw the proposal away (its text stays in the conversation)")
	tConvSaid       = i18n.New("会話に置きました (agent は list_messages で読みます)", "said (the agent reads it with list_messages)")
	tConvEditOK     = i18n.New("提案を直して受け入れました", "edited and accepted the proposal")
	tConvSayHead    = i18n.New("agent に書く (会話に置くだけで、GitHub には送りません)", "write to the agent (kept in the conversation, never sent to GitHub)")
	tConvEditHead   = i18n.New("提案を直す (保存すると受け入れたことになります)", "edit the proposal (saving accepts it)")
	tConvNoLine     = i18n.New("この提案は差分の行を指していません", "this proposal points at no line of the diff")
	tConvLeftSide   = i18n.New("指せるのは head の側 (右) の行だけです。行を指さずに書きます", "only a line of the head's side can be pointed at: written without a line")
	tConvAskKey     = i18n.New("A agent との会話", "A the conversation with the agent")
	tConvPaneKeys   = i18n.New("i 今の行について書く  a/e/x 提案", "i write on this line  a/e/x the proposal")
)

// convState is the open change's conversation and drafts, read for key (the change and the
// overview read: every write moves it).
type convState struct {
	key, busy string
	change    string // the change it is of: another's is not shown
	msgs      []readmodel.Message
	drafts    []readmodel.DraftItem
	reqs      []readmodel.Request // the change's requests to the agents, in the order asked
	err       string
}

type convMsg struct {
	key    string
	msgs   readmodel.Messages
	drafts readmodel.Drafts
	reqs   readmodel.Requests
	err    error
}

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
	return func() tea.Msg {
		ms, err := q.Messages(m.ctx, me, id, "")
		if err != nil {
			return convMsg{key: key, err: err}
		}
		ds, err := q.Drafts(m.ctx, me, id)
		if err != nil {
			return convMsg{key: key, err: err}
		}
		rs, err := q.Requests(m.ctx, me, id)
		return convMsg{key: key, msgs: ms, drafts: ds, reqs: rs, err: err}
	}
}

// gotConv keeps what was read, when it is of the change and the overview open now.
func (m *Model) gotConv(msg convMsg) tea.Cmd {
	if m.conv.busy == msg.key {
		m.conv.busy = ""
	}
	if msg.key != m.convKey() {
		return m.loadConv()
	}
	m.conv = convState{key: msg.key, change: m.changeID}
	if msg.err != nil {
		m.conv.err = errText(msg.err)
		return nil
	}
	m.conv.msgs, m.conv.drafts, m.conv.reqs = msg.msgs.Messages, msg.drafts.Drafts, msg.reqs.Requests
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

// agentTab is the agent tab (a view): the proposal picked (by its thread, so that a reread
// keeps it) and the conversation's scroll from its end.
type agentTab struct {
	sel  string
	back int
	// propOff is the first line shown of the proposals' list (#206).
	propOff int
	// convRoom is how many lines of the conversation were last shown: ctrl+d/ctrl+u move
	// half of it (#247).
	convRoom int
}

// picked is the proposal picked (the first when none or a gone one is).
func (t *agentTab) picked(m *Model) (readmodel.DraftItem, int, bool) {
	ps := m.proposals()
	for i, p := range ps {
		if p.Thread == t.sel {
			return p, i, true
		}
	}
	if len(ps) == 0 {
		return readmodel.DraftItem{}, -1, false
	}
	t.sel = ps[0].Thread
	return ps[0], 0, true
}

func (*agentTab) title(m *Model) string { return tConvTitle.In(m.lang) }

// keys: design-screens.md 1.8, by the proposal picked.
func (t *agentTab) keys(m *Model) string {
	p, _, ok := t.picked(m)
	var items []i18n.Text
	if ok && p.Proposal == "waiting" {
		items = append(items, tKeyAccept, tKeyEditIt, tKeyDropProposal)
	}
	items = append(items, tConvKeyWrite)
	if ok && p.Path != "" && p.Line > 0 {
		items = append(items, tConvKeyLine)
	}
	return hintJoin(m.lang, items...)
}

func (*agentTab) help(m *Model) []string { return strings.Split(tConvHelp.In(m.lang), "\n") }

func (t *agentTab) lines(m *Model, w, room int) []string {
	if !m.convHere() {
		return []string{" " + tConvLoading.In(m.lang)}
	}
	if m.conv.err != "" {
		return []string{" " + cut(m.conv.err, w-2)}
	}
	// Under the title: 見張り中: … (watch.go, design-status.md 10.4), then 未読 2 ・ 返事待ち
	// 3 分 (conv_read.go, 11.3).
	var head []string
	if s := m.watchShown(); s != "" && room > 3 {
		head = append(head, " "+stDim.Render(cut(s, w-2)))
	}
	if m.ov != nil && room-len(head) > 3 {
		if s := convMarksLine(m.lang, m.ov.Unread, m.ov.AwaitingSince, m.opt.Now()); s != "" {
			head = append(head, " "+stDim.Render(cut(s, w-2)))
		}
	}
	return append(head, t.convAndProposals(m, w, room-len(head))...)
}

// convAndProposals are the conversation and the proposals in room lines.
func (t *agentTab) convAndProposals(m *Model, w, room int) []string {
	if w < navWide {
		right := t.proposalLines(m, w-1, max(room/2, 3))
		t.convRoom = max(room-len(right)-1, 3)
		left := m.convLines(w-1, t.convRoom, &t.back)
		return append(append(right, stDim.Render(strings.Repeat(gl().Rule, max(w-1, 1)))), left...)
	}
	rw := max(w*2/5, 30)
	lw := w - rw - 3
	t.convRoom = room
	return sideBySide(m.convLines(lw, room, &t.back), t.proposalLines(m, rw, room), lw, rw, room)
}

// agentPointed are the lines (of the head's side) of file path the agents' messages and
// waiting proposals point at, as read (none before the conversation is).
func (m *Model) agentPointed(path termsafe.Text) map[int]bool {
	if !m.convHere() || path == "" {
		return nil
	}
	out := map[int]bool{}
	for _, msg := range m.conv.msgs {
		if msg.AuthorKind != "user" && msg.Path == path && msg.Line > 0 {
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

// convLines are the conversation's last lines that fit room (back lines up from its end;
// back is brought down to the conversation's first line when it goes past it).
func (m *Model) convLines(w, room int, back *int) []string {
	if !m.convHere() {
		return m.msgLines(nil, w, room, back)
	}
	if m.reqFilter != "" {
		// The request's messages only (the dashboard's preview of a request).
		var msgs []readmodel.Message
		for _, msg := range m.conv.msgs {
			if msg.Request == m.reqFilter {
				msgs = append(msgs, msg)
			}
		}
		return m.msgLines(msgs, w, room, back)
	}
	return m.msgLines(m.conv.msgs, w, room, back)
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
	who := tConvYou.In(m.lang)
	if msg.AuthorKind != "user" {
		who = gl().Agent + " " + oneLine(msg.Author)
	}
	head := " " + who + " " + msg.CreatedAt.Local().Format("01/02 15:04")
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
		out = append(out, stDim.Render(cut("   "+tConvPoints.F(m.lang, oneLine(msg.Path), msg.Line), w)))
	}
	return append(out, wrap(msg.Body, "   ", w)...)
}

// proposalLines are the proposals, the picked one marked, then its whole text.
func (t *agentTab) proposalLines(m *Model, w, room int) []string {
	ps := m.proposals()
	waiting := 0
	for _, p := range ps {
		if p.Proposal == "waiting" {
			waiting++
		}
	}
	out := []string{stHeader.Render(cut(" "+tConvProposals.N(m.lang, len(ps), len(ps), waiting), w))}
	if len(ps) == 0 {
		return append(out, " "+stDim.Render(tConvNoProposal.In(m.lang)))
	}
	sel, at, _ := t.picked(m)
	// The list takes half the room at most and scrolls, so that the one picked and some of
	// its whole text below always show. With room for it, a proposal takes 2 lines (#206):
	// its number, where it goes and its state, then dim its text's first line.
	listRoom := max(min(len(ps)*2, (room-2)/2), 1)
	tall := 2*len(ps) <= listRoom || tallRows(listRoom)
	if !tall {
		listRoom = max(min(len(ps), (room-2)/2), 1)
	}
	var items itemLines
	for i, p := range ps {
		state := tConvWaiting.In(m.lang)
		if p.Proposal == "accepted" {
			state = tConvAccepted.In(m.lang)
		}
		if tall {
			items.add(spread(cut("  "+itoa(i+1)+" "+proposalWhere(m, p), max(w-cellWidth(state)-2, 4)), state, w),
				metaLine("    ", w, firstBodyLine(string(p.Body))))
			continue
		}
		line := "  " + itoa(i+1) + " " + proposalWhere(m, p) + " " + oneLine(p.Body)
		items.add(spread(cut(line, max(w-cellWidth(state)-2, 4)), state, w))
	}
	out = append(out, items.view(&t.propOff, at, listRoom, w)...)
	out = append(out, stDim.Render(cut(" "+gl().Rule+gl().Rule+" "+tConvPicked.In(m.lang)+" "+gl().Rule+gl().Rule+" "+proposalWhere(m, sel), w)))
	out = append(out, wrap(sel.Body, "  ", w)...)
	if len(out) > room {
		out = out[:room]
	}
	return out
}

// proposalWhere is where a proposal goes: its line, or what it is.
func proposalWhere(m *Model, p readmodel.DraftItem) string {
	switch {
	case p.Path != "" && p.Line > 0:
		return oneLine(p.Path) + ":" + itoa(p.Line)
	case p.Kind == "review_body":
		return tConvWhole.In(m.lang)
	}
	return tConvReply.In(m.lang)
}

func (t *agentTab) key(m *Model, s string) tea.Cmd {
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "i":
		return m.openSay(app.SayInput{})
	case "j", "down", "]p", "k", "up", "[p":
		// The proposals on the right are picked with j/k as with ]p/[p (#247).
		ps := m.proposals()
		_, at, ok := t.picked(m)
		if !ok {
			return nil
		}
		if s == "j" || s == "down" || s == "]p" {
			at = min(at+1, len(ps)-1)
		} else {
			at = max(at-1, 0)
		}
		t.sel = ps[at].Thread
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		// The conversation scrolls by half of it (ctrl+f/ctrl+b: all of it; back counts up
		// from its end; the rendering stops it at the first line).
		t.back = max(t.back-pageStep(max(t.convRoom, 2), s), 0)
		return nil
	case "home": // (gg is handed as home, motion.go)
		t.back = 1 << 30
		return nil
	case "G", "end":
		t.back = 0
		return nil
	case "a", "e", "x":
		p, _, ok := t.picked(m)
		if !ok {
			m.setStatus(tConvNoneHere.In(m.lang))
			return nil
		}
		return m.actOnProposal(s, p)
	case "d":
		p, _, ok := t.picked(m)
		if !ok || p.Path == "" || p.Line <= 0 {
			m.setStatus(tConvNoLine.In(m.lang))
			return nil
		}
		tabs, ok := topAs[*tabsView](m)
		if !ok {
			return nil
		}
		cmd := tabs.switchTo(m, tabDiff)
		m.dview.want = &navPlace{kind: navDiff, change: m.changeID, file: p.Path, line: p.Line}
		m.applyDiffWant()
		return cmd
	}
	return nil
}

// actOnProposal accepts (a), edits (e) or throws away (x) proposal p: the user's only.
func (m *Model) actOnProposal(s string, p readmodel.DraftItem) tea.Cmd {
	rv := m.opt.Review
	switch s {
	case "a":
		if p.Proposal == "accepted" {
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		return m.write(tConvAcceptedOK.In(m.lang), func(ctx context.Context) error {
			// As it was read: a proposal rewritten since is refused (the screen reads it again).
			_, err := rv.AcceptSeen(ctx, me, p.Thread, p.Body.String())
			return err
		}, nil)
	case "e":
		if p.Proposal == "accepted" {
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		return m.openInput(inputState{kind: inAcceptEdit, thread: p.Thread, initial: p.Body.String(),
			title: proposalWhere(m, p), header: tConvEditHead.In(m.lang)})
	case "x":
		if p.Proposal == "accepted" {
			// (an accepted one is the user's draft now: D on its thread deletes it)
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		return m.write(tConvDiscardOK.In(m.lang), func(ctx context.Context) error {
			return rv.Discard(ctx, me, p.Thread)
		}, nil)
	}
	return nil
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

// askThread opens the agent tab with thread id's proposal picked (if it has one).
func (m *Model) askThread(id string) tea.Cmd {
	cmd := m.askChange()
	if tabs, ok := topAs[*tabsView](m); ok {
		tabs.agent.sel = id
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
	if w >= convPaneW {
		rw := w / 3
		lw := w - rw - 3
		return sideBySide(d.lines(m, lw, room), m.paneLines(rw, room), lw, rw, room)
	}
	ph := max(room/3, 4)
	top := d.lines(m, w, max(room-ph-1, 3))
	return append(append(top, stDim.Render(strings.Repeat(gl().Rule, max(w-1, 1)))), m.paneLines(w-1, ph)...)
}

// paneProposal is the proposal the pane's a/e/x act on: the first waiting one of the file
// on show, else the first waiting one.
func (m *Model) paneProposal() (readmodel.DraftItem, bool) {
	var file termsafe.Text
	if f := m.diffFile(); f != nil {
		file = f.Path
	}
	var first *readmodel.DraftItem
	ps := m.proposals()
	for i := range ps {
		if ps[i].Proposal != "waiting" {
			continue
		}
		if file != "" && ps[i].Path == file {
			return ps[i], true
		}
		if first == nil {
			first = &ps[i]
		}
	}
	if first == nil {
		return readmodel.DraftItem{}, false
	}
	return *first, true
}

// paneLines are the side pane: the proposal a/e/x act on, then the conversation's end.
func (m *Model) paneLines(w, room int) []string {
	out := []string{stHeader.Render(cut(" "+tConvTitle.In(m.lang)+"  "+tConvPaneKeys.In(m.lang), w))}
	if !m.convHere() {
		return append(out, " "+tConvLoading.In(m.lang))
	}
	if m.conv.err != "" {
		return append(out, " "+cut(m.conv.err, w-2))
	}
	if p, ok := m.paneProposal(); ok {
		out = append(out, stDim.Render(cut(" "+gl().Here+" "+proposalWhere(m, p)+"  "+tConvWaiting.In(m.lang), w)))
		body := wrap(p.Body, "   ", w)
		if len(body) > max(room/3, 2) {
			body = body[:max(room/3, 2)]
		}
		out = append(out, body...)
	}
	// The messages of the file on show first (design-agent.md), then the others' end.
	var file termsafe.Text
	if f := m.diffFile(); f != nil {
		file = f.Path
	}
	var here, rest []readmodel.Message
	for _, msg := range m.conv.msgs {
		if file != "" && msg.Path == file {
			here = append(here, msg)
		} else {
			rest = append(rest, msg)
		}
	}
	if len(here) > 0 {
		out = append(out, m.msgLines(here, w, max((room-len(out))/2, 2), nil)...)
		if len(rest) == 0 {
			return out
		}
		out = append(out, stDim.Render(strings.Repeat(gl().Rule, max(w-1, 1))))
	}
	return append(out, m.msgLines(rest, w, max(room-len(out), 1), nil)...)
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
