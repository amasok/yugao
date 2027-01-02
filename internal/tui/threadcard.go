package tui

// A thread drawn as its flow of frames (openspec/changes/archive/2026-12-22-review-layout design-diff.md 2 章,
// 5 章): each comment in a frame of its writer's tone (boxLinesUpTo's frames), the plan where it
// was written and the draft to GitHub last, a proposal waiting for the user in a heavy frame.
// Under a diff's line the long threads are cut: the first comment, the last two, the last
// one by someone other than the user, the proposal, and a line for the rest (D4).

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	tCardLine     = i18n.New("%d 行目", "line %d")
	tCardLines    = i18n.New("%d〜%d 行目", "lines %d-%d")
	tCardLineAt   = i18n.New("%s の %d 行目", "line %[2]d of %[1]s")
	tCardFile     = i18n.New("ファイル", "file")
	tCardCount    = i18n.NewN("%d 件", "%d comment", "%d comments")
	tCardQuote    = i18n.New("%s「%s」", "%s \"%s\"")
	tCardProposal = i18n.New("◆ 案", "◆ proposal")
	// tCardFixed: a fix commit is linked to a local thread not resolved (headState).
	tCardFixed = i18n.New("+ 修正が入った", "+ fixed")
	// tCardReplying: an agent took what the user wrote and has not answered yet
	// (Model.replyingLine): its name, how long ago its wait returned.
	tCardReplying = i18n.New("%s が返事を書いています", "%s is replying")
	tCardTook     = i18n.New("%s前に受け取った", "took it %s ago")
	tCardMore     = i18n.NewN("⋯ ほか %d 件 (enter で全部)", "⋯ %d more (enter shows them all)", "⋯ %d more (enter shows them all)")
	tCardCut      = i18n.NewN("… 続き %d 行 (enter)", "… %d more line (enter)", "… %d more lines (enter)")
	// The words said on a thread (design-thread.md 2.2): a question and an answer on a thread
	// other than a local one's talk, a word that pointed at its line before, the records.
	tCardAsked        = i18n.New("質問", "question")
	tCardAnswered     = i18n.New("答え", "answer")
	tCardPointed      = i18n.New("(行を指した発言)", "(said on its line)")
	tCardRecDiscarded = i18n.New("✗ 捨てた返信案", "✗ reply proposal thrown away")
	tCardRecAccepted  = i18n.New("✓ 受け入れた返信案", "✓ reply proposal accepted")
	tCardRecEdited    = i18n.New("直して受け入れた返信案 (もとの文)", "reply proposal edited and accepted (the agent's text)")
	// The records of a plan (design-thread.md 3 章).
	tCardRecPlanDiscarded = i18n.New("✗ 捨てた対応案", "✗ plan thrown away")
	tCardRecPlanAccepted  = i18n.New("✓ 受け入れた対応案", "✓ plan accepted")
	tCardRecPlanEdited    = i18n.New("直して受け入れた対応案 (もとの文)", "plan edited and accepted (the agent's text)")
	// The thread's plan (design-thread.md 4 章): its heading, waiting or accepted.
	tCardPlan         = i18n.New("◆ 対応案", "◆ plan")
	tCardPlanWaiting  = i18n.New("受け入れ待ち", "waiting to be accepted")
	tCardPlanAccepted = i18n.New("✓ 受け入れた (%s)", "✓ accepted (%s)")
	tCardPlanYours    = i18n.New("あなたの対応案", "your plan")
	// The lines under an accepted plan (design-thread.md 4.3).
	tCardPlanFix       = i18n.New("この案のあとの修正: %s", "fix linked after this plan: %s")
	tCardPlanFixLost   = i18n.New("この案のあとの修正: %s (見つからない)", "fix linked after this plan: %s (not found)")
	tCardPlanUnwatched = i18n.New("agent は見張っていません", "no agent is watching")
	// The one of a thread's two proposals a, e and x act on (key-hints design.md 6 章).
	tCardPicked = i18n.New("(選んでいる)", "(picked)")
	// A version kept of a proposal (design-thread.md 3 章): folded to one line, enter opens.
	tCardVerReply = i18n.New("前の版 返信案", "earlier version, reply proposal")
	tCardVerPlan  = i18n.New("前の版 対応案", "earlier version, plan")
)

// How much of a long thread is drawn under a diff's line (design-diff.md 2.4).
const (
	cardBodyLines     = 12 // a comment's body
	cardProposalLines = 20 // a proposal's: read before it is accepted
)

// flowItem is one element of a thread's flow: a comment, a word said on it, a record of a
// proposal, or its draft to GitHub (the agent's proposal or the user's draft), last.
type flowItem struct {
	id    string // the element's id: "c:<comment id>", "m:<message id>", or "draft"
	block commentBlock
	// proposal: an agent's proposal waiting for the user (a heavy frame, cut later).
	proposal bool
	// other: a comment by someone other than the user (the last of them is not cut away).
	other bool
	// line: drawn as one grey line, its heading alone (a record of a proposal).
	line bool
	// tail: its draft to GitHub, what is sent next: always at the bottom and never cut away.
	tail bool
	// keep: its plan: where it was written among the words, and never cut away.
	keep bool
	// picked: of a thread's two proposals the one a, e and x act on (its heading is marked).
	picked bool
	at     time.Time // when it was written (the order of the flow)
	// notes are lines under its frame (an accepted plan's: planNotes).
	notes []flowNote
}

// flowNote is a line under an element's frame, of its own block id; fix: a fix commit's.
type flowNote struct {
	id, text string
	fix      bool
	warn     bool // not grey: something waits for the user (suggested.go)
}

// threadFlow is th's flow (openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.2): its
// comments, the words said on it (and the words that pointed at its lines before they were
// said on threads), the records of its proposals and its plan (4 章), in the order written,
// then its draft to GitHub. With both a proposal of the two is picked for a, e and x (tab):
// its heading is marked.
func threadFlow(m *Model, th readmodel.Thread) []flowItem {
	out := flowOf(m, th, true)
	want := m.pickedBlock(th)
	for i := range out {
		out[i].picked = want != "" && out[i].id == want
	}
	return out
}

// pickedBlock is the element of th's flow whose heading is marked as the one a, e and x act
// on: "draft" or "plan" when th has both a reply proposal and a plan, "" otherwise.
func (m *Model) pickedBlock(th readmodel.Thread) string {
	ps := threadProposals(th)
	p, ok := m.pickOf(th.ID, ps)
	switch {
	case !ok || len(ps) < 2:
		return ""
	case isPlan(p):
		return "plan"
	}
	return "draft"
}

// pickedHead is heading s marked as the one picked, in w cells: s is cut, not the mark.
func pickedHead(l i18n.Lang, s string, w int) string {
	pre, post := gl().Here+" ", " "+tCardPicked.In(l)
	if room := w - cellWidth(pre) - cellWidth(post); room >= cardPickedLeast {
		return pre + cut(s, room) + post
	}
	return pre + s // (too narrow for the words: the mark before it tells)
}

// cardPickedLeast is the least of a heading kept beside the words of its mark.
const cardPickedLeast = 12

// pickedLine is the first line of it drawn in w cells as the one picked, its body not
// drawn: the diff puts it over the line made with its rows (diffState.drawnRow).
func (m *Model) pickedLine(it flowItem, w int) string {
	it.picked = true
	it.block.src, it.block.body = "", func(string, int) []string { return nil }
	return m.cardBlockLines(it, w, 0, false)[0]
}

// flowOf is threadFlow with no proposal marked (the response screen's, where a, e and x are
// the reply's keys), without its plan when plan is false (a screen that has it apart).
//
// The plan is where its version of now was written (openspec/changes/local-canvas
// design-review.md 2.1): after the words before it and those of the same time, before what
// was said since. Accepting it does not move it; editing it does.
func flowOf(m *Model, th readmodel.Thread, plan bool) []flowItem {
	blocks := m.commentBlocks(th)
	out := make([]flowItem, 0, len(blocks)+1)
	var tail []flowItem
	for i, b := range blocks {
		if i < len(th.Comments) {
			c := th.Comments[i]
			other := c.AuthorKind != "user" && !c.Draft && (c.GitHub == nil || !c.GitHub.Mine)
			at := c.At
			if at.IsZero() { // (a comment made without the store's time)
				at, _ = time.Parse(time.RFC3339, c.CreatedAt)
			}
			out = append(out, flowItem{id: "c:" + c.ID, block: b, other: other, at: at})
			continue
		}
		r := ghDraft(th)
		it := flowItem{id: "draft", block: b, proposal: r != nil && r.Proposal == "waiting", tail: true}
		if r != nil && r.WithdrawSuggested {
			it.notes = []flowNote{{id: "suggested", text: tSugOnThread.In(m.lang), warn: true}}
		}
		tail = append(tail, it)
	}
	if th.Withdrawn && len(tail) == 0 {
		// Where the draft the agent withdrew was: the agent tab has it (withdrawn.go).
		tail = append(tail, flowItem{id: "withdrawn", line: true, tail: true,
			block: commentBlock{head: tWdOnThread.In(m.lang), tone: stDim}})
	}
	if says := m.threadSays(th); len(says) > 0 {
		for _, s := range says {
			out = append(out, m.sayItem(th, s.msg, s.pointed))
		}
		// The comments and the words in the order written (each kind is in order already).
		slices.SortStableFunc(out, func(a, b flowItem) int { return a.at.Compare(b.at) })
	}
	if plan && th.Plan != nil {
		it := m.planItem(th)
		at := len(out)
		for at > 0 && !it.at.IsZero() && out[at-1].at.After(it.at) {
			at--
		}
		out = slices.Insert(out, at, it)
	}
	return append(out, tail...) // what is sent next is always at the bottom
}

// planItem is th's plan in its flow (design-thread.md 4 章): headed by its version and who
// wrote it, waiting for the user (a heavy frame) or accepted and when.
func (m *Model) planItem(th readmodel.Thread) flowItem { return m.planItemOf(th, false) }

// planItemOf is planItem; whole: a rewrite of the title and body with the texts it puts, not
// what it changes of those of now (the thread's own screen).
func (m *Model) planItemOf(th readmodel.Thread, whole bool) flowItem {
	l := m.lang
	p := th.Plan
	sep := tSep.In(l)
	name, yours, waits := tCardPlan, tCardPlanYours, tCardPlanWaiting
	if p.Rewrite != nil {
		name, yours = tCardRewrite, tCardRewriteYours
		if m.staleRewrite(p.Rewrite) {
			waits = tCardRewriteStale
		}
	}
	head := name.In(l) + " v" + itoa(max(p.Version, 1))
	switch {
	case p.State == "waiting":
		head += sep + gl().Agent + " " + oneLine(p.WrittenBy) + sep + waits.In(l)
	case p.AuthorKind == "user" && p.AcceptedAt == nil:
		head += sep + yours.In(l)
	default:
		when := ""
		if p.AcceptedAt != nil {
			when = ago(l, m.opt.Now(), *p.AcceptedAt)
		}
		head += sep + tCardPlanAccepted.F(l, when)
	}
	tone := toneAgent
	if p.AuthorKind == "user" {
		tone = toneYou
	}
	body := p.Body
	// What the drawing leaves out is told, as on a reply (m shows it raw). Such a frame is not
	// kept: a comment of the same text has the same key, and no warning.
	hid := review.HiddenParts(body.String())
	waiting := p.State == "waiting" // (read to be accepted: nothing of it is left out)
	return flowItem{id: "plan", keep: true, proposal: p.State == "waiting", other: p.AuthorKind != "user", at: p.At,
		notes: m.planNotes(th),
		block: commentBlock{head: head, tone: tone, src: body, keep: len(hid) == 0 && p.Rewrite == nil, mdWhole: waiting,
			body: func(indent string, width int) []string {
				lines := mdLinesOf(m, body, indent, width, m.raw, waiting || !m.hides())
				if len(hid) > 0 {
					lines = append([]string{stWarn.Render(cut(indent+hiddenPartsWarn(l, hid), width))}, lines...)
				}
				if p.Rewrite != nil {
					warn, rows := m.planRewriteLines(th, max(width-cellWidth(indent), 1), whole)
					var head []string
					for _, s := range warn {
						head = append(head, stWarn.Render(cut(indent+s, width)))
					}
					lines = append(head, lines...)
					for _, s := range rows {
						lines = append(lines, indent+s)
					}
				}
				return lines
			}}}
}

// planNotes are the lines under th's accepted plan (design-thread.md 4.3): the fix commits
// linked after it was accepted (when yugao linked them, not when they were made), and that
// no agent watches the change, so that none is told of it now: not once a fix is linked
// after it (an agent was told), nor on a resolved thread.
func (m *Model) planNotes(th readmodel.Thread) []flowNote {
	p := th.Plan
	if p == nil || p.State != "accepted" || p.Rewrite != nil { // (a rewrite is in already)
		return nil
	}
	l := m.lang
	var out []flowNote
	for _, fc := range p.Fixes {
		s := shortOID(fc.OID)
		if fc.Subject != "" {
			s += " " + oneLine(fc.Subject)
		}
		t := tCardPlanFix
		if fc.Lost {
			t = tCardPlanFixLost
		}
		out = append(out, flowNote{id: "planfix:" + fc.OID, text: "+ " + t.F(l, s), fix: true})
	}
	resolved := th.State == "resolved" || th.GitHub != nil && th.GitHub.Resolved
	if !anyFix(p.Fixes) && !resolved && m.unwatched() {
		out = append(out, flowNote{id: notePlanUnwatched, text: tCardPlanUnwatched.In(l)})
	}
	return out
}

// The blocks of the lines that come and go with the agents watching.
const (
	notePlanUnwatched = "plan-unwatched"
	noteReplying      = "replying"
)

// versionItems are the versions kept of th's proposals (Model.versions, read when its
// screen opened), each folded to one grey line; enter on one opens it (Model.verOpen).
// Its thread screen's only (design-thread.md 3 章).
func (m *Model) versionItems(th readmodel.Thread) []flowItem {
	l := m.lang
	sep := tSep.In(l)
	var out []flowItem
	for _, v := range m.versions[th.ID] {
		word := tCardVerReply
		if v.Kind == kindPlan {
			word = tCardVerPlan
		}
		if v.Rewrite != nil {
			word = tCardVerRewrite
		}
		id := "v:" + v.Kind + ":" + itoa(v.Version)
		who := tConvYou.In(l)
		if v.AuthorKind != "user" {
			who = gl().Agent + " " + oneLine(v.WrittenBy)
		}
		head := word.In(l) + " v" + itoa(v.Version) + sep + who + sep + ago(l, m.opt.Now(), v.At)
		if !m.verOpen[th.ID+"\x00"+id] {
			out = append(out, flowItem{id: id, line: true, at: v.At,
				block: commentBlock{head: gl().Folded + " " + head + " " + tCardQuote.F(l, "", oneLine(v.Body)), tone: stDim}})
			continue
		}
		body, rw := v.Body, v.Rewrite
		out = append(out, flowItem{id: id, at: v.At, block: commentBlock{head: gl().Unfold + " " + head, tone: stDim, src: body, keep: rw == nil,
			body: func(indent string, width int) []string {
				lines := mdLines(m, body, indent, width, m.raw)
				if rw != nil {
					for _, s := range m.rewriteTexts(rw, tRewriteChange, max(width-cellWidth(indent), 1), true) {
						lines = append(lines, indent+s)
					}
				}
				return lines
			}}})
	}
	return out
}

// threadSay is a word of the conversation in a thread's flow: said on it, or (pointed) said
// on a line of its range before words were said on threads.
type threadSay struct {
	msg     readmodel.Message
	pointed bool
}

// threadSays are the conversation's words in th's flow (design-thread.md 2.2): those said on
// it and the records of its proposals, and the words with no thread that point at a line of
// its range, when it is the first thread made whose range has that line (one thread shows
// each). The requests are not words.
func (m *Model) threadSays(th readmodel.Thread) []threadSay {
	if !m.convHere() || m.ov == nil {
		return nil
	}
	var out []threadSay
	for _, msg := range m.conv.msgs {
		switch {
		case msg.Kind == "request":
		case acceptedNow(th, msg): // (the plan's frame says it)
		case msg.Thread == th.ID:
			out = append(out, threadSay{msg: msg})
		case msg.Thread == "" && msg.Kind == "say" && msg.Path != "" && msg.Line > 0 && m.pointedThread(msg) == th.ID:
			out = append(out, threadSay{msg: msg, pointed: true})
		}
	}
	return out
}

// acceptedNow reports whether msg is the record that th's plan of now was accepted as it
// was: the plan's own frame shows the same version, text and time. The record of a plan
// edited has the agent's text, which the frame has not, so it stays.
func acceptedNow(th readmodel.Thread, msg readmodel.Message) bool {
	p := th.Plan
	return p != nil && p.State == "accepted" && msg.Thread == th.ID && msg.Kind == "accepted" &&
		msg.ProposalKind == kindPlan && msg.ProposalVersion == p.Version
}

// pointedThread is the thread a word with no thread that points at a line shows in: the
// first made (the overview's order) whose range on the head has the line ("" for none).
func (m *Model) pointedThread(msg readmodel.Message) string {
	for _, th := range m.ov.Threads {
		a := th.Anchor
		if a == nil || a.Current == nil || a.Side == "LEFT" || a.Current.Path != msg.Path {
			continue
		}
		start := a.Current.StartLine
		if start <= 0 {
			start = a.Current.Line
		}
		if msg.Line >= start && msg.Line <= a.Current.Line {
			return th.ID
		}
	}
	return ""
}

// sayItem is msg in th's flow: a word in a frame headed by who said it (from its author
// column, never from its body) and when, "質問" or "答え" on a thread other than a local
// one's talk (design-thread.md 2.2, design-local.md 8 章); a record of a proposal on a grey
// line.
func (m *Model) sayItem(th readmodel.Thread, msg readmodel.Message, pointed bool) flowItem {
	l := m.lang
	sep := tSep.In(l)
	when := ago(l, m.opt.Now(), msg.CreatedAt)
	user := msg.AuthorKind == "user"
	who := msgWriter(l, msg)
	id := "m:" + msg.ID
	switch msg.Kind {
	case "discarded", "accepted", "edited":
		word := tCardRecDiscarded
		switch rewrite := th.About != nil && msg.ProposalKind == kindPlan; {
		case rewrite && msg.Kind == "accepted":
			word = tCardRecRewriteAccepted
		case rewrite && msg.Kind == "edited":
			word = tCardRecRewriteEdited
		case rewrite:
			word = tCardRecRewriteDiscarded
		case msg.Kind == "accepted" && msg.ProposalKind == kindPlan:
			word = tCardRecPlanAccepted
		case msg.Kind == "edited" && msg.ProposalKind == kindPlan:
			word = tCardRecPlanEdited
		case msg.ProposalKind == kindPlan:
			word = tCardRecPlanDiscarded
		case msg.Kind == "accepted":
			word = tCardRecAccepted
		case msg.Kind == "edited":
			word = tCardRecEdited
		}
		head := word.In(l)
		if msg.ProposalVersion > 0 {
			head += " v" + itoa(msg.ProposalVersion) // (the version, design-thread.md 3 章)
		}
		head += sep + who + sep + when + " " + tCardQuote.F(l, "", oneLine(msg.Body))
		return flowItem{id: id, line: true, at: msg.CreatedAt, block: commentBlock{head: head, tone: stDim}}
	}
	head := who + sep + when
	if th.Talk == nil {
		if user || msg.AuthorKind == kindAuto {
			head += sep + tCardAsked.In(l)
		} else {
			head += sep + tCardAnswered.In(l)
		}
	}
	if pointed {
		head += sep + tCardPointed.In(l)
	}
	tone := toneAgent
	if user {
		tone = toneYou
	}
	body := msg.Body
	return flowItem{id: id, at: msg.CreatedAt, other: !user, block: commentBlock{head: head, tone: tone, src: body, keep: true,
		body: func(indent string, width int) []string { return commentLines(m, body, indent, width) }}}
}

// cardOpt is how a thread's flow is drawn.
type cardOpt struct {
	width int  // the frames' width
	fold  bool // folded: no frame at all
	cut   bool // a long thread cut (design-diff.md 2.4), each body cut to its lines
	// sel is the element selected (the thread screen's n/p): framed heavy ("": none).
	sel string
	// fixKey: F shows the fix commits' diff here (said on their lines under a plan).
	fixKey bool
}

// cardGap starts the block of the line of the elements left out (cardLine.block): it is not
// a frame (its rows are not marked as the frame the cursor is in).
const cardGap = "gap:"

// cardLine is one line of a thread's frames: what it shows, the flow element it is of
// (cardGap and the next element's id for the line of the elements left out) and its place
// in that element's lines.
type cardLine struct {
	text  string
	block string
	nth   int
	// cut: of a proposal waiting whose body is not drawn whole.
	cut bool
}

// cardLines are th's flow drawn as frames, one element after another.
func cardLines(m *Model, th readmodel.Thread, flow []flowItem, opt cardOpt) []cardLine {
	if opt.fold || len(flow) == 0 {
		return nil
	}
	shown := make([]bool, len(flow))
	for i := range shown {
		shown[i] = !opt.cut
	}
	if opt.cut {
		// The draft and the plan are always shown: the first, the last two and the last by
		// another are of the rest.
		var rest []int
		for i, it := range flow {
			shown[i] = it.tail || it.keep
			if !shown[i] {
				rest = append(rest, i)
			}
		}
		for j, i := range rest {
			shown[i] = j == 0 || j >= len(rest)-2
		}
		for _, i := range slices.Backward(rest) {
			if flow[i].other {
				shown[i] = true
				break
			}
		}
	}
	var out []cardLine
	hidden := 0
	// The line of the elements left out is told apart by the element after it (a thread may
	// have two such lines), so that the cursor on it stays there when the rows are made again.
	more := func(next string) {
		if hidden > 0 {
			out = append(out, cardLine{text: stDim.Render(cut(" "+tCardMore.N(m.lang, hidden, hidden), opt.width)), block: cardGap + next})
			hidden = 0
		}
	}
	for i, it := range flow {
		if !shown[i] {
			hidden++
			continue
		}
		more(it.id)
		limit := 0
		if opt.cut {
			limit = cardBodyLines
			if it.proposal {
				limit = cardProposalLines
				if m.propOpened(th, it.id) {
					limit = 0
				}
			}
		}
		lines, short := m.cardBlock(it, opt.width, limit, it.id == opt.sel)
		for j, l := range lines {
			out = append(out, cardLine{text: l, block: it.id, nth: j, cut: short && it.proposal})
		}
		for _, n := range it.notes {
			s := " " + n.text
			if n.fix && opt.fixKey {
				s += tFixLineKey.In(m.lang)
			}
			st := stDim
			if n.warn {
				st = stWarn
			}
			out = append(out, cardLine{text: st.Render(cut(s, opt.width)), block: n.id})
		}
	}
	more("")
	return out
}

// lastUserMove is when the user last said something on th or accepted its plan, as far as
// it is read (zero: not known).
func (m *Model) lastUserMove(th readmodel.Thread) time.Time {
	var at time.Time
	if p := th.Plan; p != nil && p.AcceptedAt != nil {
		at = *p.AcceptedAt
	}
	if m.convHere() {
		for _, msg := range m.conv.msgs {
			if msg.Thread == th.ID && msg.Kind == "say" && msg.AuthorKind == "user" && msg.CreatedAt.After(at) {
				at = msg.CreatedAt
			}
		}
	}
	return at
}

// replyingLine is the last line under th in w cells while an agent writes its answer: on
// a local thread awaiting the agent, when an agent's wait on the change ended a moment ago,
// after the user's last move on the thread ("" otherwise). The watches do not name a thread,
// so every thread awaiting one has it.
func (m *Model) replyingLine(th readmodel.Thread, w int) string {
	if th.Talk == nil || th.Talk.State != string(review.TalkAwaitingAgent) {
		return ""
	}
	x := m.replying()
	if x == nil || m.lastUserMove(th).After(*x.Ended) {
		return "" // (what was written since is not what it took)
	}
	name := oneLine(termsafe.Visible(strings.TrimPrefix(x.Writer, "agent:mcp:")))
	s := cut(" "+gl().Agent+" "+tCardReplying.F(m.lang, name), w)
	took := tSep.In(m.lang) + tCardTook.F(m.lang, watchFor(m.lang, m.opt.Now().Sub(*x.Ended)))
	if room := w - cellWidth(s); room > 0 {
		return toneAgent.Render(s) + stDim.Render(cut(took, room))
	}
	return toneAgent.Render(s)
}

// cardBlockLines is one element framed in w cells (a proposal waiting or the one selected:
// heavy), its body cut to limit lines (0: whole) with a line telling how many more. Below
// boxMin: no frame, as blockLines. A record is one grey line.
func (m *Model) cardBlockLines(it flowItem, w, limit int, selected bool) []string {
	lines, _ := m.cardBlock(it, w, limit, selected)
	return lines
}

// cardBlock is cardBlockLines, and whether the body was cut.
func (m *Model) cardBlock(it flowItem, w, limit int, selected bool) (lines []string, short bool) {
	b := it.block
	if it.line {
		mark := " "
		if selected {
			mark = gl().Here
		}
		return []string{stDim.Render(cut(mark+b.head, max(w-1, 1)))}, false
	}
	if it.picked {
		b.head = pickedHead(m.lang, b.head, w-6) // (the cells of a frame's heading: frameRows)
	}
	if w < boxMin {
		body := hardwrapWidest(b.body("   ", w-1), w-1)
		if limit > 0 && len(body) > limit {
			rest := len(body) - limit
			short = true
			body = append(body[:limit:limit], stDim.Render(cut("   "+tCardCut.N(m.lang, rest, rest), w-1)))
		}
		return append([]string{" " + cut(b.head, w-2)}, body...), short
	}
	rows := m.framedBody(b, w)
	if limit > 0 && len(rows) > limit {
		rest := len(rows) - limit
		short = true
		rows = append(rows[:limit:limit], panelRow(stDim.Render(tCardCut.N(m.lang, rest, rest)), w, true))
	}
	e, tone := gl().Round, b.tone
	if it.proposal || selected {
		e, tone = gl().Heavy, tone.Bold(true)
	}
	st, title := b.title(w)
	return frameRows(e, tone, st, title, rows, w, len(rows)+2, true), short
}

// cardWhere is the line a thread is on, in words: "7 行目", "41〜42 行目", "5246227 の 7 行目"
// for an outdated one (where it was commented), "ファイル" for a file's, "本文 3 行目" for one
// about the body (aboutWhere).
func cardWhere(l i18n.Lang, th readmodel.Thread) string {
	if th.About != nil {
		return aboutWhere(l, th.About)
	}
	a := th.Anchor
	if a == nil {
		return tCardFile.In(l)
	}
	side := ""
	if a.Side == "LEFT" {
		side = " (LEFT)"
	}
	if isOutdated(th) && a.CommitOID != "" {
		return tCardLineAt.F(l, shortOID(a.CommitOID), a.Line) + side
	}
	start, line := a.StartLine, a.Line
	if a.Current != nil {
		start, line = a.Current.StartLine, a.Current.Line
	}
	if start > 0 && start != line {
		return tCardLines.F(l, start, line) + side
	}
	return tCardLine.F(l, line) + side
}

// waitingProposal reports whether th has an agent's proposal waiting for the user: its reply
// proposal or its plan.
func waitingProposal(th readmodel.Thread) bool {
	r := ghDraft(th)
	return r != nil && r.Proposal == "waiting" || th.Plan != nil && th.Plan.State == "waiting"
}

// cardFolded is a folded thread's one line of w cells at most (design-diff.md 3 章): its id,
// its line, who wrote first and the head of what they wrote, how many comments, its state,
// and a mark when a proposal waits. The head of the first comment takes the room the rest
// leaves, so that the state is not cut away.
func cardFolded(l i18n.Lang, th readmodel.Thread, w int) string {
	return cardFoldedAt(l, th, cardWhere(l, th), w)
}

// cardFoldedAt is cardFolded with at for its line.
func cardFoldedAt(l i18n.Lang, th readmodel.Thread, at string, w int) string {
	sep := tSep.In(l)
	n := wordCount(th)
	state := headState(l, th)
	head := short(th.ID) + sep + at + sep
	if waitingProposal(th) {
		// Before the words that may be cut off: a proposal waits for the user.
		head += tCardProposal.In(l) + sep
	}
	if th.Unread > 0 {
		head += gl().New + " " + tConvUnread.F(l, unreadCount(th.Unread)) + sep
	}
	rest := tCardCount.N(l, n, n) + sep + state
	if first := firstLine(th); first != "" {
		writer := ""
		if len(th.Comments) > 0 {
			writer = cardWriter(l, th.Comments[0])
		} else if f := firstSay(th); f != nil {
			writer = sayWriter(l, *f)
		}
		// 12 cells at least: what the thread is about matters more than its state's words.
		left := w - cellWidth(head) - cellWidth(rest) - cellWidth(sep) - cellWidth(tCardQuote.F(l, writer, ""))
		if th.Question {
			// That it is never sent, in short when the words quoted would have no room.
			mark := tQuestionOnly.In(l) + sep
			if left-cellWidth(mark) < 12 {
				mark = tQuestionOnlyShort.In(l) + sep
			}
			head, left = head+mark, left-cellWidth(mark)
			if left < 12 {
				// Then without its number, and at last without the words: its state is not cut.
				number := tCardCount.N(l, n, n) + sep
				rest, left = strings.TrimPrefix(rest, number), left+cellWidth(number)
			}
			if left < 12 {
				return head + rest
			}
		}
		if left < 12 && saysFixed(th) {
			if cellWidth(head)+cellWidth(rest) <= w {
				return head + rest // (that it was fixed is not cut off; the words are read open)
			}
			// No room even without the words (an outdated line): the mark alone, before them.
			fixed := sep + tCardFixed.In(l)
			head, rest = head+"+"+sep, strings.TrimSuffix(rest, fixed)
			left += cellWidth(fixed) - cellWidth("+"+sep)
		}
		if left < 12 && th.Unread > 0 {
			// What is not read, and its state, before the words quoted; then before their number.
			if cellWidth(head)+cellWidth(rest) > w {
				rest = strings.TrimPrefix(rest, tCardCount.N(l, n, n)+sep)
			}
			return head + rest
		}
		room := max(min(left, 30), 12)
		return head + tCardQuote.F(l, writer, cut(first, room)) + sep + rest
	}
	return head + rest
}

// cardWriter is who wrote c, from its author column (never from its body): @login for
// another person's GitHub comment, as writerName for the others.
func cardWriter(l i18n.Lang, c readmodel.Comment) string {
	if c.AuthorKind == "github" && (c.GitHub == nil || !c.GitHub.Mine) {
		return "@" + writerName(l, c)
	}
	return writerName(l, c)
}
