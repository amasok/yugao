package tui

// A thread drawn as its flow of frames (openspec/changes/review-layout design-diff.md 2 章,
// 5 章): each comment in a frame of its writer's tone (boxLines' frames), the draft to
// GitHub or the agent's proposal last, a proposal waiting for the user in a heavy frame.
// Under a diff's line the long threads are cut: the first comment, the last two, the last
// one by someone other than the user, the proposal, and a line for the rest (D4).

import (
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
)

// How much of a long thread is drawn under a diff's line (design-diff.md 2.4).
const (
	cardBodyLines     = 12 // a comment's body
	cardProposalLines = 20 // a proposal's: read before it is accepted
)

// flowItem is one element of a thread's flow: a comment, or its draft to GitHub (the
// agent's proposal or the user's draft), last.
type flowItem struct {
	id    string // the element's id: "c:<comment id>", or "draft"
	block commentBlock
	// proposal: an agent's proposal waiting for the user (a heavy frame, cut later).
	proposal bool
	// other: a comment by someone other than the user (the last of them is not cut away).
	other bool
}

// threadFlow is th's flow: its comments in order, then its draft to GitHub. Stage 1 of
// review-layout has no conversation in it (stage 3) nor plans (stage 6).
func threadFlow(m *Model, th readmodel.Thread) []flowItem {
	blocks := m.commentBlocks(th)
	out := make([]flowItem, 0, len(blocks))
	for i, b := range blocks {
		if i < len(th.Comments) {
			c := th.Comments[i]
			other := c.AuthorKind != "user" && !c.Draft && (c.GitHub == nil || !c.GitHub.Mine)
			out = append(out, flowItem{id: "c:" + c.ID, block: b, other: other})
			continue
		}
		r := ghDraft(th)
		out = append(out, flowItem{id: "draft", block: b, proposal: r != nil && r.Proposal == "waiting"})
	}
	return out
}

// cardOpt is how a thread's flow is drawn.
type cardOpt struct {
	width int  // the frames' width
	fold  bool // folded: no frame at all
	cut   bool // a long thread cut (design-diff.md 2.4), each body cut to its lines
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
		for j, l := range m.cardBlockLines(it, opt.width, limit) {
			out = append(out, cardLine{text: l, block: it.id, nth: j})
		}
	}
	more("")
	return out
}

// cardBlockLines is one element framed in w cells (a proposal waiting: heavy), its body cut
// to limit lines (0: whole) with a line telling how many more. Below boxMin: no frame, as
// blockLines.
func (m *Model) cardBlockLines(it flowItem, w, limit int) []string {
	b := it.block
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
	if it.proposal {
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
