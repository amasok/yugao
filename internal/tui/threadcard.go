package tui

// A thread drawn as its flow of frames (openspec/changes/review-layout design-diff.md 2 章,
// 5 章): each comment in a frame of its writer's tone (boxLines' frames), the draft to
// GitHub or the agent's proposal last, a proposal waiting for the user in a heavy frame.
// Under a diff's line the long threads are cut: the first comment, the last two, the last
// one by someone other than the user, the proposal, and a line for the rest (D4).

import (
	"slices"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

var (
	tCardLine     = i18n.New("%d 行目", "line %d")
	tCardLines    = i18n.New("%d〜%d 行目", "lines %d-%d")
	tCardLineAt   = i18n.New("%s の %d 行目", "line %[2]d of %[1]s")
	tCardFile     = i18n.New("ファイル", "file")
	tCardCount    = i18n.NewN("%d 件", "%d comment", "%d comments")
	tCardQuote    = i18n.New("%s「%s」", "%s \"%s\"")
	tCardProposal = i18n.New("◆ 案", "◆ proposal")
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
	at   time.Time // when it was written (the order of the flow)
}

// threadFlow is th's flow (openspec/changes/review-layout design-thread.md 2.2): its
// comments, the words said on it (and the words that pointed at its lines before they were
// said on threads) and the records of its proposals, in the order written, then its draft to
// GitHub. Plans come with stage 6.
func threadFlow(m *Model, th readmodel.Thread) []flowItem {
	blocks := m.commentBlocks(th)
	out := make([]flowItem, 0, len(blocks))
	var draft *flowItem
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
		draft = &flowItem{id: "draft", block: b, proposal: r != nil && r.Proposal == "waiting"}
	}
	if says := m.threadSays(th); len(says) > 0 {
		for _, s := range says {
			out = append(out, m.sayItem(th, s.msg, s.pointed))
		}
		// The comments and the words in the order written (each kind is in order already).
		slices.SortStableFunc(out, func(a, b flowItem) int { return a.at.Compare(b.at) })
	}
	if draft != nil {
		out = append(out, *draft) // what is to be decided now is always at the bottom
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
		case msg.Thread == th.ID:
			out = append(out, threadSay{msg: msg})
		case msg.Thread == "" && msg.Kind == "say" && msg.Path != "" && msg.Line > 0 && m.pointedThread(msg) == th.ID:
			out = append(out, threadSay{msg: msg, pointed: true})
		}
	}
	return out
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
	who := tConvYou.In(l)
	if !user {
		who = gl().Agent + " " + oneLine(msg.Author)
	}
	id := "m:" + msg.ID
	switch msg.Kind {
	case "discarded", "accepted", "edited":
		word := tCardRecDiscarded
		switch msg.Kind {
		case "accepted":
			word = tCardRecAccepted
		case "edited":
			word = tCardRecEdited
		}
		head := word.In(l) + sep + who + sep + when + " " + tCardQuote.F(l, "", oneLine(msg.Body))
		return flowItem{id: id, line: true, at: msg.CreatedAt, block: commentBlock{head: head, tone: stDim}}
	}
	head := who + sep + when
	if th.Talk == nil {
		if user {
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
		// The proposal is always last (threadFlow) and always shown.
		n := len(flow)
		if flow[n-1].proposal {
			shown[n-1] = true
			n--
		}
		for i := 0; i < n; i++ {
			shown[i] = i == 0 || i >= n-2
		}
		for i := n - 1; i >= 0; i-- {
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
			}
		}
		for j, l := range m.cardBlockLines(it, opt.width, limit, it.id == opt.sel) {
			out = append(out, cardLine{text: l, block: it.id, nth: j})
		}
	}
	more("")
	return out
}

// cardBlockLines is one element framed in w cells (a proposal waiting or the one selected:
// heavy), its body cut to limit lines (0: whole) with a line telling how many more. Below
// boxMin: no frame, as blockLines. A record is one grey line.
func (m *Model) cardBlockLines(it flowItem, w, limit int, selected bool) []string {
	b := it.block
	if it.line {
		mark := " "
		if selected {
			mark = gl().Here
		}
		return []string{stDim.Render(cut(mark+b.head, max(w-1, 1)))}
	}
	if w < boxMin {
		body := b.body("   ", w-1)
		if limit > 0 && len(body) > limit {
			rest := len(body) - limit
			body = append(body[:limit:limit], stDim.Render(cut("   "+tCardCut.N(m.lang, rest, rest), w-1)))
		}
		return append([]string{" " + cut(b.head, w-2)}, body...)
	}
	rows := m.framedBody(b, w)
	if limit > 0 && len(rows) > limit {
		rest := len(rows) - limit
		rows = append(rows[:limit:limit], panelRow(stDim.Render(tCardCut.N(m.lang, rest, rest)), w, true))
	}
	e, tone := gl().Round, b.tone
	if it.proposal || selected {
		e, tone = gl().Heavy, tone.Bold(true)
	}
	return frameRows(e, tone, stHeader.Inherit(b.tone), b.head, rows, w, len(rows)+2, true)
}

// cardWhere is the line a thread is on, in words: "7 行目", "41〜42 行目", "5246227 の 7 行目"
// for an outdated one (where it was commented), "ファイル" for a file's.
func cardWhere(l i18n.Lang, th readmodel.Thread) string {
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

// waitingProposal reports whether th has an agent's proposal waiting for the user.
func waitingProposal(th readmodel.Thread) bool {
	r := ghDraft(th)
	return r != nil && r.Proposal == "waiting"
}

// cardFolded is a folded thread's one line of w cells at most (design-diff.md 3 章): its id,
// its line, who wrote first and the head of what they wrote, how many comments, its state,
// and a mark when a proposal waits. The head of the first comment takes the room the rest
// leaves, so that the state is not cut away.
func cardFolded(l i18n.Lang, th readmodel.Thread, w int) string {
	sep := tSep.In(l)
	n := wordCount(th)
	state := threadState(l, th)
	if s := statusMarks(th); s != "" {
		state = s + " " + state
	}
	head := short(th.ID) + sep + cardWhere(l, th) + sep
	if waitingProposal(th) {
		// Before the words that may be cut off: a proposal waits for the user.
		head += tCardProposal.In(l) + sep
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
		room := max(min(w-cellWidth(head)-cellWidth(rest)-cellWidth(sep)-cellWidth(tCardQuote.F(l, writer, "")), 30), 12)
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
