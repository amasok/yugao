package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// findThread is the open change's thread id (nil when it is gone).
func (m *Model) findThread(id string) *readmodel.Thread {
	return threadOf(m.ov, id)
}

func threadOf(ov *readmodel.Overview, id string) *readmodel.Thread {
	if ov == nil {
		return nil
	}
	for i := range ov.Threads {
		if ov.Threads[i].ID == id {
			return &ov.Threads[i]
		}
	}
	// A line comment sent and copied back: in no list, but its screen may be open and the
	// agent tab has the records of its proposals.
	for i := range ov.SentLines {
		if ov.SentLines[i].ID == id {
			return &ov.SentLines[i]
		}
	}
	return nil
}

// openThread opens a thread: a GitHub thread's response screen, or a local thread's screen.
func (m *Model) openThread(id string) tea.Cmd {
	if th := m.findThread(id); th != nil && th.IsGitHub() {
		return m.openResponse(id)
	}
	m.pushView(&threadView{thread: id})
	return tea.Batch(m.markSeen(id), m.loadVersions())
}

// seeCard marks seen the thread an agent started on one's own change (a local one) once the
// cursor of the diff (or of the title and body's screen) is on it open: its frames there have
// all of its words, so that it was read (openspec/changes/local-canvas design-dash.md 2.1).
// A folded one is not. Update runs it after every message; each thread is written once.
func (m *Model) seeCard() tea.Cmd {
	if m.opt.Seen == nil || m.ov == nil || m.stopped(stopsSeen) {
		return nil
	}
	v, ok := topAs[rowsView](m)
	if !ok {
		return nil
	}
	if _, diff := v.(*diffView); diff && m.dview.treeFocus {
		return nil
	}
	v.build(m) // (made only when what they show changed)
	d := v.list()
	if d.cursor < 0 || d.cursor >= len(d.rows) || !d.rows[d.cursor].inThread() {
		return nil
	}
	th := m.findThread(d.rows[d.cursor].thread)
	if th == nil || !th.Unseen || th.Talk == nil || th.Role != string(review.RoleAgent) || !m.dview.threadOpen(m, *th) {
		return nil
	}
	k := m.changeID + "|" + th.ID
	if m.seenCards[k] {
		return nil
	}
	if m.seenCards == nil {
		m.seenCards = map[string]bool{}
	}
	m.seenCards[k] = true
	return m.markSeen(th.ID)
}

// versionsMsg is the versions kept of a thread's proposals as read.
type (
	versionsMsg struct {
		thread string
		late.Reply[changeTicket, versionsRead]
	}
	versionsRead struct {
		vs  []readmodel.ProposalVersion
		err error
	}
)

// loadVersions reads the versions kept of the proposals of the thread whose screen is on
// top (openspec/changes/archive/2026-12-22-review-layout design-thread.md 3 章); nil when none is.
func (m *Model) loadVersions() tea.Cmd {
	if tv, ok := m.top().(*threadView); ok {
		return m.readVersions(tv.thread)
	}
	return nil
}

// readVersions reads the versions kept of thread id's proposals.
func (m *Model) readVersions(id string) tea.Cmd {
	if m.opt.Query == nil {
		return nil
	}
	q, ctx, at := m.opt.Query, m.ctx, changeTicket(m.changeID)
	return func() tea.Msg {
		vs, err := q.ProposalVersions(ctx, me, id)
		return versionsMsg{thread: id, Reply: late.Of(at, versionsRead{vs: vs, err: err})}
	}
}

func (msg versionsMsg) apply(m *Model) tea.Cmd {
	m.gotVersions(msg)
	return m.versionDiffs(msg.thread)
}

// gotVersions keeps the versions read (none shown when the read failed: the thread's flow
// is whole without them).
func (m *Model) gotVersions(msg versionsMsg) {
	read, ok := msg.Take(m.changeSlot())
	if !ok {
		return
	}
	if m.versions == nil {
		m.versions = map[string][]readmodel.ProposalVersion{}
	}
	if read.err != nil {
		delete(m.versions, msg.thread)
		return
	}
	m.versions[msg.thread] = read.vs
}

// screenFlow is th's flow on its screen: threadFlow with the versions kept of its proposals
// each before the version of now (design-thread.md 3 章).
func (m *Model) screenFlow(th readmodel.Thread) []flowItem {
	flow := threadFlow(m, th)
	if th.Plan != nil && th.Plan.Rewrite != nil {
		// The texts it puts, whole (body-threads design-screens.md 6 章).
		for i := range flow {
			if flow[i].keep {
				flow[i] = m.planItemOf(th, true)
			}
		}
	}
	vs := m.versionItems(th)
	if len(vs) == 0 {
		return flow
	}
	// The plan's before the plan, the others (and a plan's thrown away) before the draft.
	plan := slices.ContainsFunc(flow, func(it flowItem) bool { return it.keep })
	var plans, rest []flowItem
	for _, v := range vs {
		if plan && strings.HasPrefix(v.id, "v:"+kindPlan+":") {
			plans = append(plans, v)
		} else {
			rest = append(rest, v)
		}
	}
	out := make([]flowItem, 0, len(flow)+len(vs))
	for _, it := range flow {
		switch {
		case it.keep:
			out = append(out, plans...)
		case it.tail:
			out, rest = append(out, rest...), nil
		}
		out = append(out, it)
	}
	return append(out, rest...)
}

// toggleVersion opens or folds the version kept selected on th's screen (enter): false
// when the element selected is not one.
func (m *Model) toggleVersion(th readmodel.Thread, sel int) bool {
	flow := m.screenFlow(th)
	if sel < 0 || sel >= len(flow) || !strings.HasPrefix(flow[sel].id, "v:") {
		return false
	}
	if m.verOpen == nil {
		m.verOpen = map[string]bool{}
	}
	k := th.ID + "\x00" + flow[sel].id
	m.verOpen[k] = !m.verOpen[k]
	return true
}

// The list of the threads is the comments' tab of the review screen (comments.go,
// tasks.md 4.4).

// Thread.

// threadView is a local thread's screen (a view, an mdView, an underView and an agentView, view.go):
// the thread and the scroll.
type threadView struct {
	thread string
	off    int
	// sel is the comment selected (n/p), spans where each comment's lines were last drawn.
	sel   int
	spans [][2]int
}

func (*threadView) asksAgent() {}

func (*threadView) showsMD(*Model) bool { return true }

func (*threadView) hidesMD(*Model) bool { return true }

func (tv *threadView) keys(m *Model) string { return m.threadKeys(m.findThread(tv.thread)) }

func (*threadView) help(m *Model) []string { return helpOf(m, tThreadHelp) }

func (tv *threadView) title(m *Model) string {
	th := m.findThread(tv.thread)
	if th == nil {
		return short(tv.thread)
	}
	return m.threadHeader(*th)
}

func (tv *threadView) lines(m *Model, w, room int) []string {
	th := m.findThread(tv.thread)
	if th == nil {
		return []string{tThreadGone.In(m.lang)}
	}
	tv.sel = max(min(tv.sel, len(m.screenFlow(*th))-1), 0)
	out, spans := m.threadBody(*th, w, tv.sel)
	tv.spans = spans
	return scrolled(out, &tv.off, room)
}

// stepComment selects the next (d 1) or previous (d -1) comment and scrolls to its top.
func (tv *threadView) stepComment(m *Model, d int) {
	i := tv.sel + d
	if i < 0 || i >= len(tv.spans) {
		m.setStatus(tComNoNext.In(m.lang))
		return
	}
	tv.sel, tv.off = i, tv.spans[i][0]
}

// under are the thread's last lines, shown above the input of r or e.
func (tv *threadView) under(m *Model, w, room int) []string {
	th := m.findThread(tv.thread)
	if th == nil {
		return nil
	}
	out := m.threadLines(*th, w)
	if len(out) > room {
		out = out[len(out)-room:]
	}
	return out
}

func (m *Model) threadKeys(th *readmodel.Thread) string {
	l := m.lang
	if th == nil {
		return "" // (gone: q goes back, in ?)
	}
	if th.Talk != nil {
		// A local thread of one's own change (design-screens.md 1.7 after review-layout's
		// stage 3): r writes in its talk with the agent (its drafts of before shown with it).
		x := tKeyResolveX
		if th.State == "resolved" {
			x = tKeyReopenX
		}
		if onlyDrafts(*th) && th.Talk.Says == 0 {
			return hintJoin(l, tThKeyEditDraft, tThKeyDelDraft, tKeyTalk, tKeyRaw)
		}
		items := []i18n.Text{tKeyTalk}
		if hasDraft(*th) {
			items = append(items, tThKeyEditDraft, tThKeyDelDraft)
		}
		items = append(items, x)
		if len(th.FixCommits) > 0 {
			items = append(items, tKeyFixCommits)
		}
		if len(m.versions[th.ID]) > 0 {
			items = append(items, tKeyVersions)
		}
		if len(items) < hintMax-1 {
			items = append(items, tKeyRaw)
		}
		return hintJoin(l, items...)
	}
	// design-screens.md 1.7: a thread of drafts only takes neither r nor X.
	if onlyDrafts(*th) {
		return hintJoin(l, tThKeyEditDraft, tThKeyDelDraft, tKeyRaw)
	}
	items := []i18n.Text{tThKeyReply}
	if hasDraft(*th) {
		items = append(items, tThKeyEditDraft, tThKeyDelDraft)
	}
	if th.State == "resolved" {
		items = append(items, tKeyReopenX)
	} else {
		items = append(items, tKeyResolveX)
	}
	if len(th.FixCommits) > 0 {
		items = append(items, tKeyFixCommits)
	}
	if len(m.versions[th.ID]) > 0 {
		items = append(items, tKeyVersions)
	}
	// Five keys and "? all keys" fill the line (design.md 2 章): m waits in ?.
	if len(items) < hintMax-1 {
		items = append(items, tKeyRaw)
	}
	return hintJoin(l, items...)
}

// codeLines are the lines of the diff a thread points at, with two lines before them.
func (m *Model) codeLines(th readmodel.Thread, w int) []string {
	return m.codeLinesIn(th, w, m.look())
}

// codeLinesIn is codeLines drawn with look (nil: the lines added and removed in their colours).
func (m *Model) codeLinesIn(th readmodel.Thread, w int, look *codeLook) []string {
	a := th.Anchor
	if a == nil || a.Current == nil || m.diff == nil {
		return nil
	}
	path := threadPath(th)
	var out []string
	for fi := range m.diff.Files {
		f := &m.diff.Files[fi]
		if f.Path != path {
			continue
		}
		var spans codeSpans
		if look != nil {
			spans = m.fileCode(f)
		}
		for hi, h := range f.Hunks {
			for li, l := range h.Lines {
				n := l.New
				if a.Side == "LEFT" {
					if l.Kind == "add" {
						continue
					}
					n = l.Old
				} else if l.Kind == "del" {
					continue
				}
				if n < a.Current.StartLine-2 || n > a.Current.Line {
					continue
				}
				mark := "  "
				if n >= a.Current.StartLine {
					mark = gl().Bar + " "
				}
				sign := " "
				switch l.Kind {
				case "add":
					sign = "+"
				case "del":
					sign = "-"
				}
				if look != nil {
					out = append(out, " "+look.line(l.Kind, mark+fmtNum(n)+" ", sign+" ", l.Text, spans.at(hi, li), w-1))
					continue
				}
				text := cut(mark+fmtNum(n)+" "+sign+" "+expandTabs(l.Text), w-1)
				switch l.Kind {
				case "add":
					text = stAdd.Render(text)
				case "del":
					text = stDel.Render(text)
				}
				out = append(out, " "+text)
			}
		}
	}
	return out
}

func fmtNum(n int) string {
	s := itoa(n)
	for len(s) < 5 {
		s = " " + s
	}
	return s
}

// threadLines are the thread screen's body: the code, then the thread's whole flow (its
// comments, the words said on it and its records, threadcard.go) in frames headed by the
// writer's mark from the author column (spec: 書き手の印は記録から描く) and the time, none
// selected.
func (m *Model) threadLines(th readmodel.Thread, w int) []string {
	out, _ := m.threadBody(th, w, -1)
	return out
}

// threadBody is threadLines with the sel-th element of the flow framed as selected (-1:
// none), and where each element's lines are (#204: every comment whole, in a frame;
// openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.2: the flow is not cut here).
func (m *Model) threadBody(th readmodel.Thread, w, sel int) (out []string, spans [][2]int) {
	if code := m.codeLines(th, w); len(code) > 0 {
		out = append(out, code...)
		out = append(out, rule("", w))
	}
	flow := m.screenFlow(th)
	selID := ""
	if sel >= 0 && sel < len(flow) {
		selID = flow[sel].id
	}
	at := make(map[string]int, len(flow))
	for i, it := range flow {
		at[it.id] = i
	}
	spans = make([][2]int, len(flow))
	for _, l := range cardLines(m, th, flow, cardOpt{width: w - 2, sel: selID}) {
		if i, ok := at[l.block]; ok {
			if spans[i][1] == 0 {
				spans[i][0] = len(out)
			}
			spans[i][1] = len(out) + 1
		}
		out = append(out, " "+l.text)
	}
	for _, fc := range th.OtherFixes() { // (those linked after its plan are under the plan)
		out = append(out, cut(" "+fixLine(m.lang, fc)+" ("+fc.Source+")", w-1))
	}
	if s := m.replyingLine(th, w-2); s != "" {
		out = append(out, " "+s)
	}
	return out, spans
}

func (m *Model) threadHeader(th readmodel.Thread) string {
	id, s := short(th.ID)+"  ", ""
	if a := th.Anchor; a != nil {
		s += oneLine(a.Path) + ":" + itoa(a.StartLine)
		if a.Line != a.StartLine {
			s += "-" + itoa(a.Line)
		}
		s += " (" + a.Side + ")  " + tThFrom.F(m.lang, shortOID(a.CommitOID))
		switch {
		case a.Outdated || a.Current == nil:
			s += "  " + tThNowOutdated.In(m.lang)
		default:
			at := ""
			if m.ov != nil {
				at = shortOID(m.ov.HeadOID)
			}
			p := ""
			if a.Current.Path != a.Path {
				p = oneLine(a.Current.Path) + " "
			}
			if at != "" {
				s += "  " + tThNowAt.F(m.lang, at, p, a.Current.Line)
			} else {
				s += "  " + tThNow.F(m.lang, p, a.Current.Line)
			}
		}
	} else if a := th.About; a != nil {
		s += aboutWhere(m.lang, a)
	} else {
		s += tThWhole.In(m.lang)
	}
	state, w := threadState(m.lang, th), max(m.width, 20)-1
	if !th.Question {
		return spread(id+s, state, w)
	}
	// Its mark, in short in little room, and its state stay: where it was made is cut.
	mark := tQuestionOnly.In(m.lang) + "  "
	if cellWidth(id+mark+s)+2+cellWidth(state) > w && w < navWide {
		mark = tQuestionOnlyShort.In(m.lang) + "  "
	}
	return spreadCut(id+mark+s, state, w)
}

// myDraft is the user's last draft in th.
func myDraft(th readmodel.Thread) *readmodel.Comment {
	for i := len(th.Comments) - 1; i >= 0; i-- {
		if th.Comments[i].Draft {
			return &th.Comments[i]
		}
	}
	return nil
}

func (tv *threadView) key(m *Model, s string) tea.Cmd {
	th := m.findThread(tv.thread)
	if cmd, ok := m.sendKey(s, sendThreadKey+tv.thread); ok {
		return cmd
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "@":
		return m.openAskOn("", spotOn(th))
	case "j", "down":
		tv.off++
		return nil
	case "k", "up":
		tv.off = max(tv.off-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		tv.off = max(tv.off+pageStep(m.frameRoom(tv.keys(m)), s), 0)
		return nil
	case "home":
		tv.off = 0
		return nil
	case "G", "end":
		tv.off = 1 << 30
		return nil
	case "n":
		tv.stepComment(m, 1)
		return nil
	case "p":
		tv.stepComment(m, -1)
		return nil
	case "m":
		toggleRaw(m)
		return nil
	}
	if th == nil {
		return nil
	}
	if s == "enter" {
		// A version kept, selected with n/p: opened or folded (design-thread.md 3 章).
		if !m.toggleVersion(*th, tv.sel) {
			m.setStatus(tThNoVersion.In(m.lang))
		}
		return nil
	}
	id := th.ID
	switch s {
	case "A":
		return m.askThread(id)
	case "F":
		return m.showFixes(id, true)
	case "r", "i":
		// A local thread of one's own change: its talk with the agent, i the same (design-local.md
		// 3 章). Another (a line draft's of another person's pull request): r replies, i asks.
		if th.Talk != nil || s == "i" {
			return m.writeOn(*th, s == "i")
		}
		return m.openInput(inputState{kind: inReply, thread: id, title: tThReplyTitle.F(m.lang, short(id))})
	case "e":
		d := myDraft(*th)
		if d == nil {
			m.setStatus(tThNoDraftEdit.In(m.lang))
			return nil
		}
		return m.openInput(inputState{kind: inEdit, comment: d.ID, title: tThEditTitle.F(m.lang, short(id)), initial: d.Body.String()})
	case "D":
		d := myDraft(*th)
		if d == nil {
			m.setStatus(tThNoDraftDelete.In(m.lang))
			return nil
		}
		cm := d.ID
		m.ask(tThAskDelete.In(m.lang), func() tea.Cmd {
			var gone bool
			return m.write(tThDeleted.In(m.lang), func(ctx context.Context) error {
				var err error
				gone, err = m.opt.Review.DeleteDraft(ctx, me, cm)
				return err
			}, func(m *Model) {
				if t, ok := m.top().(*threadView); gone && ok && t.thread == id {
					m.pop()
				}
			})
		})
	case "X":
		return m.resolveThread(*th) // resolved or opened again, as on the diff
	case "x":
		// Nothing: x throws a proposal away on the other screens, and was X here before.
		moved := tThMovedResolve
		if slices.ContainsFunc(threadProposals(*th), func(p readmodel.DraftItem) bool { return p.Proposal == "waiting" }) {
			moved = tThMovedResolveProp
		}
		m.setStatus(moved.In(m.lang))
	}
	return nil
}
