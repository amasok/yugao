package tui

// The agent tab as the list of the threads talked over with the agent (openspec/changes/
// archive/2026-12-22-review-layout design-agent.md 1・2 章, Issue #249): on the left the threads in four
// sections of their state (review.TalkState's names: a proposal waiting, open, awaiting
// the agent, resolved) and the change's whole talk last; on the right the thread picked,
// its lines and its flow of frames (threadcard.go), the proposal at the bottom.

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	// The sections (design-agent.md 1.2), in the order of local-canvas design-review.md 3 章.
	tAgentSecPlan     = i18n.New("案が受け入れ待ち %d", "proposals waiting %d")
	tAgentSecOpen     = i18n.New("未解決 %d", "open %d")
	tAgentSecAwaiting = i18n.New("agent の返事待ち %d", "awaiting the agent %d")
	tAgentSecResolved = i18n.New("解決 %d", "resolved %d")
	tAgentSecWhole    = i18n.New("変更全体", "the whole change")
	// The right of a thread's row: what waits, or the last move.
	tAgentReplyProp = i18n.New("返信案", "reply proposal")
	tAgentPlanProp  = i18n.New("対応案", "plan")
	tAgentAccPlan   = i18n.New("対応案を受け入れた", "plan accepted")
	tAgentFixed     = i18n.New("対応案を受け入れて直した", "plan accepted and fixed")
	tAgentNotFixed  = i18n.New("直さないことにした", "decided not to fix")
	tAgentAnswered  = i18n.New("答え %s", "answered %s")
	tAgentWrote     = i18n.New("書いて %s", "written %s")
	tAgentAcceptAgo = i18n.New("受け入れて %s", "accepted %s")
	tAgentDropAgo   = i18n.New("捨てて %s", "thrown away %s")
	tAgentAsked     = i18n.New("頼んだ", "asked")
	tAgentAccReply  = i18n.New("返信案を受け入れた", "reply proposal accepted")
	tAgentResolved  = i18n.New("解決", "resolved")
	tAgentLocal     = i18n.New("ローカル", "local")
	// The change's whole talk: its row and its flow's heading.
	tAgentWholeTalk = i18n.New("変更全体の会話", "the change's talk")
	tAgentWholeN    = i18n.New("(%d)", "(%d)")
	tAgentWholeLast = i18n.New("(%d) ・ 最後 %s", "(%d), last %s")
	tAgentNoThread  = i18n.New("案や会話のあるスレッドはありません", "no thread with a proposal or a talk")
	tAgentAccBody   = i18n.New("✓ 受け入れた", "✓ accepted")
)

// agentWholeID is the agent tab's pick of the change's whole talk (a thread's id is never it).
const agentWholeID = "-"

// agentStage is a section of the agent tab's list, in the order shown.
type agentStage int

const (
	stagePlan      agentStage = iota // a proposal waits for the user
	stageSuggested                   // withdrawing a draft accepted is suggested (suggested.go)
	stageAwaiting                    // the user moved last: the agent is to answer
	stageOpen                        // neither of the others: the user is to decide
	stageResolved                    // the thread is resolved
	stageWithdrawn                   // the drafts the agents withdrew (withdrawn.go)
	stageWhole                       // the change's whole talk
)

// agentEntry is a row of the agent tab's list.
type agentEntry struct {
	// id is the thread's (or the proposal's) id; agentWholeID for the whole talk, wdFoldID
	// and wdPrefix's for the withdrawn drafts.
	id    string
	stage agentStage
	th    *readmodel.Thread    // nil: no thread read (the review's body, the whole talk)
	prop  *readmodel.DraftItem // the proposal on it a, e and x act on (pickOf), nil: none
	// props are all its proposals: its reply proposal and its plan (design-thread.md 4 章).
	props []readmodel.DraftItem
	at    time.Time // its last move (the order in its section: newest first)
	right string    // the right of its first line
	// wd is the withdrawn draft of a row of stageWithdrawn (nil: the section's fold).
	wd *readmodel.WithdrawnDraft
	// sug is the suggestion of a row of stageSuggested.
	sug *readmodel.WithdrawSuggestion
}

// threadTalkMsgs are the conversation's words said on each thread (the requests are not
// words), of the request filtered on when there is one.
func (m *Model) threadTalkMsgs() map[string][]readmodel.Message {
	out := map[string][]readmodel.Message{}
	for _, msg := range m.conv.msgs {
		if msg.Thread == "" || msg.Kind == "request" || (m.reqFilter != "" && msg.Request != m.reqFilter) {
			continue
		}
		out[msg.Thread] = append(out[msg.Thread], msg)
	}
	return out
}

// requested reports whether an open request (queued or taken) names thread id.
func (m *Model) requested(id string) bool {
	for _, r := range m.conv.reqs {
		if (r.State == "queued" || r.State == "taken") && slices.Contains(r.Threads, id) {
			return true
		}
	}
	return false
}

// agentEntries are the agent tab's rows (design-agent.md 1.2): the threads with a proposal
// or a talk, by section and newest first in each, then the change's whole talk. A proposal
// whose thread is not read (the review's body) has a row of its own while it waits. Before
// the whole talk are the withdrawn drafts, each when wdOpen, else their fold alone.
func agentEntries(m *Model, wdOpen bool) []agentEntry {
	if !m.convHere() || m.ov == nil {
		return nil
	}
	// A thread's proposals, both when it has a reply proposal and a plan (design-thread.md 4
	// 章): the reply proposal first, as threadProposals orders them.
	props := map[string][]readmodel.DraftItem{}
	ps := m.proposals()
	for _, p := range ps {
		props[p.Thread] = append(props[p.Thread], p)
	}
	for id := range props {
		slices.SortStableFunc(props[id], func(a, b readmodel.DraftItem) int { return cmpBool(isPlan(a), isPlan(b)) })
	}
	talk := m.threadTalkMsgs()
	out := m.suggestedEntries()
	suggested := map[string]bool{} // the threads of a suggestion's row
	for _, e := range out {
		suggested[e.sug.ThreadID] = true
	}
	seen := map[string]bool{}
	ths := make([]*readmodel.Thread, 0, len(m.ov.Threads)+len(m.ov.SentLines))
	for i := range m.ov.Threads {
		ths = append(ths, &m.ov.Threads[i])
	}
	for i := range m.ov.SentLines {
		// (in no other list: the texts of its proposals edited or thrown away are read here)
		ths = append(ths, &m.ov.SentLines[i])
	}
	for _, th := range ths {
		tp, ms := m.asDrawn(*th, props[th.ID]), talk[th.ID]
		if len(tp) == 0 && len(ms) == 0 && (m.reqFilter != "" || th.Messages == 0) {
			continue // no proposal nor talk: the comments' tab shows it
		}
		seen[th.ID] = true
		if suggested[th.ID] && len(ms) == 0 && th.Messages == 0 && !slices.ContainsFunc(tp, func(p readmodel.DraftItem) bool { return p.Proposal == "waiting" }) {
			continue // (the accepted draft alone: its row is the suggestion's)
		}
		out = append(out, m.threadEntry(th, tp, ms))
	}
	for i := range ps {
		p := &ps[i]
		if seen[p.Thread] || suggested[p.Thread] && p.Proposal != "waiting" || (p.Kind == "review_body" && p.Proposal != "waiting") {
			continue // (an accepted review's body is in the whole talk's flow)
		}
		e := agentEntry{id: p.Thread, stage: stagePlan, prop: p, props: []readmodel.DraftItem{*p}, right: proposalWord(m.lang, *p)}
		if p.Proposal != "waiting" {
			e.stage, e.right = stageResolved, acceptedWord(m.lang, *p)
		}
		out = append(out, e)
	}
	slices.SortStableFunc(out, func(a, b agentEntry) int {
		if a.stage != b.stage {
			return int(a.stage) - int(b.stage)
		}
		return b.at.Compare(a.at)
	})
	return append(append(out, m.withdrawnEntries(wdOpen)...), m.wholeEntry())
}

// asDrawn are th's proposals as its flow draws them (th's own, threadProposals), with the
// place and the request of the drafts read, ds. The overview and the conversation are two
// readings: a proposal rewritten between them must be acted on in the version shown (the
// store then refuses it as moved), never in one the user has not seen. A draft its thread
// does not show yet is left out until the overview is read again; with a request's filter,
// so is a proposal not among the request's.
func (m *Model) asDrawn(th readmodel.Thread, ds []readmodel.DraftItem) []readmodel.DraftItem {
	var out []readmodel.DraftItem
	for _, p := range threadProposals(th) {
		i := slices.IndexFunc(ds, func(d readmodel.DraftItem) bool { return isPlan(d) == isPlan(p) })
		switch {
		case i >= 0:
			p.Kind, p.Path, p.Line, p.Request = ds[i].Kind, ds[i].Path, ds[i].Line, ds[i].Request
		case m.reqFilter != "":
			continue
		}
		out = append(out, p)
	}
	return out
}

// threadEntry is th's row: its section (th.Stage, review.AgentStateOf: the same rule for
// every thread, design-agent.md 1.2), its proposals ps (threadProposals' order; the one a,
// e and x act on picked) and the words on its right.
func (m *Model) threadEntry(th *readmodel.Thread, ps []readmodel.DraftItem, ms []readmodel.Message) agentEntry {
	l := m.lang
	e := agentEntry{id: th.ID, th: th, props: ps}
	if p, ok := m.pickOf(th.ID, ps); ok {
		e.prop = &p
	}
	// The last moves, for the order in the section and the words on the right: the user's
	// (a word, a proposal accepted: its time on the draft or the plan, or the record of the
	// agent's text when it was edited) and the agents' (a word, a proposal waiting). A
	// proposal thrown away is not a move (design-agent.md 1.2).
	var userAt, agentAt, acceptedAt time.Time
	var last *readmodel.Message
	for i := range ms {
		msg := &ms[i]
		if last == nil || !msg.CreatedAt.Before(last.CreatedAt) {
			last = msg
		}
		switch {
		case msg.Kind == "edited" || msg.Kind == "accepted":
			// (kept as the agent's text, by the agent: the user's move all the same)
			acceptedAt = later(acceptedAt, msg.CreatedAt)
		case msg.Kind == "say" && msg.AuthorKind == "user":
			userAt = later(userAt, msg.CreatedAt)
		case msg.Kind == "say":
			agentAt = later(agentAt, msg.CreatedAt)
		}
	}
	if r := th.ReplyDraft; r != nil {
		switch r.Proposal {
		case "waiting":
			agentAt = later(agentAt, r.At)
		case "accepted":
			acceptedAt = later(acceptedAt, r.AcceptedAt)
		}
	}
	if pl := th.Plan; pl != nil {
		switch {
		case pl.State == "waiting":
			agentAt = later(agentAt, pl.At)
		case pl.AcceptedAt != nil:
			acceptedAt = later(acceptedAt, *pl.AcceptedAt)
		}
	}
	userAt = later(userAt, acceptedAt)
	e.at = later(userAt, agentAt)
	for _, c := range th.Comments {
		e.at = later(e.at, c.At)
	}
	e.stage = stageOf(th.Stage)
	switch e.stage {
	case stagePlan:
		var words []string
		for _, p := range ps {
			if p.Proposal == "waiting" {
				words = append(words, proposalWord(l, p))
			}
		}
		if len(words) == 0 { // (the drafts not read yet, or read before the thread)
			words = append(words, tAgentReplyProp.In(l))
		}
		e.right = strings.Join(words, tSep.In(l))
	case stageResolved:
		e.right = m.resolvedWord(th, ps, ms)
	default:
		if !acceptedAt.IsZero() && (last == nil || acceptedAt.After(last.CreatedAt)) {
			e.right = tAgentAcceptAgo.F(l, ago(l, m.opt.Now(), acceptedAt))
			break
		}
		e.right = m.lastMove(th, last)
	}
	return e
}

// resolvedWord is how resolved thread th ended (local-canvas design-review.md 3 章): its plan
// accepted and a fix commit linked after it; its plan thrown away, nothing decided on it
// since and no fix commit; else the proposal accepted, or that it is resolved.
func (m *Model) resolvedWord(th *readmodel.Thread, ps []readmodel.DraftItem, ms []readmodel.Message) string {
	l := m.lang
	if p := th.Plan; p != nil && p.State == "accepted" && anyFix(p.Fixes) {
		return tAgentFixed.In(l)
	}
	for _, p := range ps {
		if p.Proposal == "accepted" {
			return acceptedWord(l, p)
		}
	}
	var last *readmodel.Message // the last record of a proposal
	for i := range ms {
		switch ms[i].Kind {
		case "accepted", "edited", "discarded":
			if last == nil || !ms[i].CreatedAt.Before(last.CreatedAt) {
				last = &ms[i]
			}
		}
	}
	if last != nil && last.Kind == "discarded" && last.ProposalKind == kindPlan && th.Plan == nil && !anyFix(th.FixCommits) {
		return tAgentNotFixed.In(l)
	}
	return tAgentResolved.In(l)
}

// stageOf is the section of a thread's state of four (review.TalkState's names).
func stageOf(state string) agentStage {
	switch state {
	case "resolved":
		return stageResolved
	case "awaiting_agent":
		return stageAwaiting
	case "plan_waiting":
		return stagePlan
	}
	return stageOpen
}

// acceptedWord is the words of proposal p accepted: "返信案を受け入れた", "対応案を受け入れた".
func acceptedWord(l i18n.Lang, p readmodel.DraftItem) string {
	if p.Rewrite != nil {
		return tRewriteAccepted.In(l)
	}
	if isPlan(p) {
		return tAgentAccPlan.In(l)
	}
	return tAgentAccReply.In(l)
}

// cmpBool orders false before true.
func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// lastMove is a thread's last move in words: "答え 3 分前", "書いて 1 分前"; its state's
// words when nothing was said on it.
func (m *Model) lastMove(th *readmodel.Thread, last *readmodel.Message) string {
	l := m.lang
	if last == nil {
		if m.requested(th.ID) {
			return tAgentAsked.In(l)
		}
		return threadState(l, *th)
	}
	when := ago(l, m.opt.Now(), last.CreatedAt)
	switch {
	case last.Kind == "accepted" || last.Kind == "edited":
		return tAgentAcceptAgo.F(l, when)
	case last.Kind == "discarded":
		return tAgentDropAgo.F(l, when)
	case last.AuthorKind == kindAuto:
		return tAgentAsked.In(l) // yugao's own request: no agent answered
	case last.AuthorKind == "user":
		return tAgentWrote.F(l, when)
	}
	return tAgentAnswered.F(l, when)
}

// wholeMsgs are the words said on no thread (of the request filtered on).
func (m *Model) wholeMsgs() []readmodel.Message {
	var out []readmodel.Message
	for _, msg := range m.conv.msgs {
		if msg.Thread == "" && (m.reqFilter == "" || msg.Request == m.reqFilter) {
			out = append(out, msg)
		}
	}
	return out
}

// wholeEntry is the row of the change's whole talk: how many words, and when the last.
func (m *Model) wholeEntry() agentEntry {
	ms := m.wholeMsgs()
	e := agentEntry{id: agentWholeID, stage: stageWhole, right: tAgentWholeN.F(m.lang, len(ms))}
	if n := len(ms); n > 0 {
		e.at = ms[n-1].CreatedAt
		e.right = tAgentWholeLast.F(m.lang, n, ago(m.lang, m.opt.Now(), e.at))
	}
	return e
}

// agentMark is the mark of a row's section.
func agentMark(s agentStage) string {
	switch s {
	case stagePlan:
		return gl().Agent
	case stageSuggested:
		return "⚠"
	case stageOpen:
		return gl().New
	case stageAwaiting:
		return gl().Waiting
	case stageResolved:
		return "✓"
	}
	return " "
}

// sectionTitle is a section's heading's words.
func sectionTitle(l i18n.Lang, s agentStage, n int) string {
	switch s {
	case stagePlan:
		return tAgentSecPlan.F(l, n)
	case stageSuggested:
		return tSugSection.F(l, n)
	case stageOpen:
		return tAgentSecOpen.F(l, n)
	case stageAwaiting:
		return tAgentSecAwaiting.F(l, n)
	case stageResolved:
		return tAgentSecResolved.F(l, n)
	case stageWithdrawn:
		return tWdSection.F(l, n)
	}
	return tAgentSecWhole.In(l)
}

// entryWhere is a row's place: the thread's line, or what it is.
func (m *Model) entryWhere(e agentEntry) string {
	switch {
	case e.stage == stageWhole:
		return tAgentWholeTalk.In(m.lang)
	case e.th != nil && fileThread(*e.th):
		return oneLine(e.th.GitHub.Path)
	case e.th != nil:
		return where(m.lang, *e.th)
	case e.prop != nil:
		return proposalWhere(m, *e.prop)
	case e.wd != nil:
		return short(e.wd.ThreadID) // (its thread is not read)
	case e.sug != nil:
		return short(e.sug.ThreadID)
	}
	return ""
}

// entrySecond is a row's second line: who started the thread and the head of what they
// wrote first (a proposal's: its text's first line), and a local thread told.
func (m *Model) entrySecond(e agentEntry) []string {
	l := m.lang
	th := e.th
	if th == nil {
		if e.prop != nil {
			return []string{firstBodyLine(string(e.prop.Body))}
		}
		return nil
	}
	writer := ""
	if len(th.Comments) > 0 {
		writer = cardWriter(l, th.Comments[0])
	} else if f := firstSay(*th); f != nil {
		writer = sayWriter(l, *f)
	}
	var out []string
	if first := firstLine(*th); first != "" {
		out = append(out, tCardQuote.F(l, writer, first))
	}
	switch {
	case th.Question:
		out = append(out, tQuestionOnly.In(l))
	case th.Talk != nil:
		out = append(out, tAgentLocal.In(l))
	}
	return out
}

// threadListLines are the list of room lines w cells wide: its heading, then each section's
// heading and rows, the row picked (at in es) marked. A row takes 2 lines with room for it.
func (t *agentTab) threadListLines(m *Model, es []agentEntry, at, w, room int) []string {
	threads, height := 0, 0 // (the whole talk's row, the withdrawn drafts' and the suggestions' are not threads)
	for _, e := range es {
		switch {
		case e.foldRow():
			height++
		case e.stage == stageWithdrawn, e.stage == stageSuggested:
			height += 3
		case e.stage == stageWhole:
			height += 2
		default:
			threads++
			height += 2
		}
	}
	_, withdrawn := m.withdrawnShown()
	out := []string{stHeader.Render(cut(" "+tConvProposals.N(m.lang, threads, threads), w))}
	if threads == 0 {
		out = append(out, " "+stDim.Render(cut(tAgentNoThread.In(m.lang), w-2)))
	}
	listRoom := max(room-len(out), 1)
	heads := 0
	for i := range es {
		if i == 0 || es[i].stage != es[i-1].stage {
			heads++
		}
	}
	tall := height+heads <= listRoom || tallRows(listRoom)
	var items itemLines
	cur := -1
	for i, e := range es {
		if i == 0 || e.stage != es[i-1].stage {
			n := 0
			for _, o := range es {
				if o.stage == e.stage {
					n++
				}
			}
			if e.stage == stageWithdrawn {
				n = withdrawn // (all of them, listed or not)
			}
			items.addHead(stDim.Render(cut(" "+band(sectionTitle(m.lang, e.stage, n), max(w-2, 1)), w)))
		}
		if i == at {
			cur = len(items.starts)
		}
		if e.sug != nil {
			items.add(m.suggestedRow(e, tall, w)...)
			continue
		}
		if e.stage == stageWithdrawn {
			items.add(m.withdrawnRow(e, t.wdOpen, tall, w)...)
			if ws, _ := m.withdrawnShown(); e.wd != nil && es[i+1].stage != stageWithdrawn && withdrawn > len(ws) {
				rest := withdrawn - len(ws)
				items.addHead(stDim.Render(cut("    "+tWdMore.N(m.lang, rest, rest), w)))
			}
			continue
		}
		mark, at := agentMark(e.stage), m.entryWhere(e)
		switch e.stage {
		case stagePlan:
			mark = stProposal.Render(mark)
		case stageOpen:
			mark = stThread.Render(mark) // (not resolved: the user's turn)
		}
		mark = " " + mark + " "
		right, second := e.right, m.entrySecond(e)
		if e.th != nil && e.th.Unread > 0 {
			// How many words are not read: after the last move, or on the second line.
			unread := stNew.Render(tConvUnread.F(m.lang, unreadCount(e.th.Unread)))
			if with := right + tSep.In(m.lang) + unread; !tall || cellWidth(mark+at)+2+cellWidth(with) <= w {
				right = with
			} else {
				second = append([]string{unread}, second...)
			}
		}
		room := max(w-cellWidth(right)-2, 4)
		if e.th != nil && e.th.Anchor != nil {
			at = cutFront(at, max(room-cellWidth(mark), 1)) // (the line's number is kept)
		}
		first := spread(cut(mark+at, room), right, w)
		if tall {
			items.add(first, metaLine("   ", w, second...))
			continue
		}
		items.add(first)
	}
	return append(out, items.view(&t.listOff, cur, listRoom, w)...)
}

// cutFront is s in w cells, its beginning cut: the end of a path tells it apart.
func cutFront(s string, w int) string {
	if cellWidth(s) <= w {
		return s
	}
	rs := lastRunes(s, w)
	for len(rs) > 0 && cellWidth(gl().Ellipsis+string(rs)) > w {
		rs = rs[1:]
	}
	return gl().Ellipsis + string(rs)
}

// lastRunes are the last n characters of s: what w cells can hold is found from them, not
// from the whole of a long path measured again for each character left out.
func lastRunes(s string, n int) []rune {
	rs := []rune(s)
	return rs[max(len(rs)-max(n, 0), 0):]
}

// flowLines are the right of the row picked, w cells wide: its heading, the lines it points
// at (an outdated thread's where it was made) and its flow of frames, the proposal last; the
// whole talk's words. room and t.back scroll it from its end; what is shown is kept in
// t.flow.
func (t *agentTab) flowLines(m *Model, e agentEntry, w, room int) (out []string) {
	l := m.lang
	back := &t.back
	t.flow = flowDrawn{}
	defer func() {
		// In too few lines for its heading too, the flow goes without it: what it is scrolled
		// to is in sight.
		if over := min(len(out)-room, 1); over > 0 {
			out = out[over:]
			for k, p := range t.flow.whole {
				p.end -= over
				t.flow.whole[k] = p
			}
		}
		t.flow.lines = len(out)
	}()
	sep := tSep.In(l)
	switch {
	case e.stage == stageWhole:
		head := []string{stHeader.Render(cut(" "+tAgentWholeTalk.In(l), w))}
		for _, p := range m.proposals() {
			if p.Kind == "review_body" && p.Proposal == "accepted" {
				head = append(head, stDim.Render(cut(" "+tAgentAccBody.In(l)+sep+tConvWhole.In(l)+" "+tCardQuote.F(l, "", oneLine(p.Body)), w)))
			}
		}
		return append(head, m.msgLines(m.wholeMsgs(), w, max(room-len(head), 1), back)...)
	case e.foldRow():
		_, n := m.withdrawnShown()
		return []string{stHeader.Render(cut(" "+tWdFold.N(l, n, n), w))}
	case e.wd != nil:
		return t.withdrawnFlow(m, e, w, room)
	case e.sug != nil:
		return t.suggestedFlow(m, e, w, room)
	case e.th == nil && e.prop != nil:
		// A proposal of no thread read (the review's body): its text whole.
		head := []string{stHeader.Render(cut(" "+proposalWhere(m, *e.prop), w))}
		body := hardwrapWidest(wrap(e.prop.Body, "  ", w), w)
		return append(head, t.scrollFlow(body, max(room-1, 1), len(head), []flowProp{{key: propKey(*e.prop), to: len(body)}})...)
	case e.th == nil:
		return nil
	}
	th := *e.th
	parts := []string{m.entryWhere(e), short(th.ID)}
	if r := roleWord(l, th.Role); r != "" && th.Talk == nil { // (a local thread's frames say it)
		parts = append(parts, r)
	}
	// (a question only thread's mark last, in short before it would be cut away)
	title := " " + strings.Join(append(parts, headState(l, th)), sep) + questionMark(l, th, true)
	if cellWidth(title) > w {
		title = " " + strings.Join(append(parts, headStateShort(l, th)), sep) + questionMark(l, th, false)
	}
	head := []string{stHeader.Render(cut(title, w))}
	var body []string
	if isOutdated(th) && th.Anchor != nil {
		body = m.originLines(th, w)
	} else {
		body = m.codeLines(th, w)
	}
	var props []flowProp
	for _, p := range threadProposals(th) {
		if p.Proposal == "waiting" {
			props = append(props, flowProp{key: propKey(p), block: propBlock(p), from: -1})
		}
	}
	for _, c := range cardLines(m, th, threadFlow(m, th), cardOpt{width: max(w-1, 1), cut: true}) {
		for i := range props {
			if p := &props[i]; p.block == c.block {
				if p.from < 0 {
					p.from = len(body)
				}
				p.to, p.cut = len(body)+1, c.cut
			}
		}
		body = append(body, " "+c.text)
	}
	if s := m.replyingLine(th, max(w-1, 1)); s != "" {
		body = append(body, " "+s)
	}
	return append(head, t.scrollFlow(body, max(room-1, 1), len(head), props)...)
}

// flowProp is a proposal waiting among the lines of a flow: from its first to before to
// (from -1: not drawn), cut when its body is not drawn whole.
type flowProp struct {
	key, block string
	from, to   int
	cut        bool
}

// scrollFlow is the room of body t.back scrolls to (scrollEnd), at the first line of the
// proposal just opened (t.toProp) when there is one. The proposals props all of whose lines
// are shown are kept in t.flow, under a heading of head lines.
func (t *agentTab) scrollFlow(body []string, room, head int, props []flowProp) []string {
	for _, p := range props {
		if t.toProp != "" && p.key == t.toProp && p.from >= 0 {
			from := p.from
			if p.block != "" && room < 3 {
				from++ // (no room for the frame's heading over the text)
			}
			t.back, t.toProp = max(len(body)-from-room, 0), ""
		}
	}
	out := scrollEnd(body, room, &t.back)
	top := len(body) - t.back - len(out)
	for _, p := range props {
		if !p.cut && p.from >= top && p.to <= top+len(out) {
			if t.flow.whole == nil {
				t.flow.whole = map[string]flowWhole{}
			}
			rows := body[p.from:p.to]
			if p.block != "" {
				rows = rows[1:] // (a frame's heading is no part of the text)
			}
			t.flow.whole[p.key] = flowWhole{end: head + p.to - top, rows: rows}
		}
	}
	return out
}

// scrollEnd is the last room of lines, back lines up from their end (back is brought down
// to the first line when it goes past it).
func scrollEnd(lines []string, room int, back *int) []string {
	b := 0
	if back != nil {
		b = min(max(*back, 0), max(len(lines)-room, 0))
		*back = b
	}
	end := len(lines) - b
	return lines[max(end-room, 0):end]
}

// originLines are an outdated thread's lines where it was made (design-diff.md 2.6, read
// as the diff reads them: diffCodeCmd starts the read).
func (m *Model) originLines(th readmodel.Thread, w int) []string {
	a := th.Anchor
	if m.opt.Query == nil || a == nil {
		return nil
	}
	l := m.lang
	out := []string{stDim.Render(cut(" "+tDiffOriginTitle.F(l, shortOID(a.CommitOID), oneLine(a.Path)), w))}
	code := m.dview.codeOf(m, codeOrigin, th.ID)
	switch {
	case code == nil:
		return append(out, stDim.Render(cut(" "+tDiffOriginReading.In(l), w)))
	case code.Missing != "":
		return append(out, stDim.Render(cut(" "+tDiffOriginMissing.F(l, code.Missing), w)))
	}
	bar := threadShape(th).style().Render(gl().RangeBar)
	look, spans := m.look(), m.linesCode(a.Path, code.Lines)
	for i, c := range code.Lines {
		if look != nil {
			mark := " "
			if c.Target {
				mark = bar
			}
			out = append(out, " "+mark+look.origin(c, "   ", spans.at(0, i), max(w-2, 1)))
			continue
		}
		text := cut(fmtNum(c.N)+"   "+expandTabs(c.Text), max(w-2, 1))
		if c.Target {
			out = append(out, " "+bar+text)
		} else {
			out = append(out, "  "+stDim.Render(text))
		}
	}
	return out
}

// entryThreadPath is where in the diff thread th is: its file ("" for none: a comment on
// the whole pull request).
func entryThreadPath(th readmodel.Thread) termsafe.Text {
	switch {
	case th.Anchor != nil:
		return threadPath(th)
	case fileThread(th):
		return th.GitHub.Path
	}
	return ""
}
