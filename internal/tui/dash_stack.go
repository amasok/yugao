package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The stacks on the dashboard (openspec/changes/stacked-prs design-tui.md 2・10 章): the
// lines that join a stack's rows (solid for a GitHub stack's joint, dotted for one that is
// only a base naming the lower head: told by their shape, with no colour), where a row is
// in its stack, the mark of one to be stacked again, the faint rows of the layers of
// another section, the legend, and the preview's list of the layers with what to do next.

var (
	tDashCountStack = i18n.NewN("%d 件 ・ 並び: %s (重なりはまとめて並べる)",
		"%d row, order: %s (stacks kept together)", "%d rows, order: %s (stacks kept together)")
	tStackLegend = i18n.New("┆ 点線: base でつないだだけ  薄い行: ほかのセクションの段 (数えない)",
		"┆ dotted: joined by its base only  faint rows: layers of another section (not counted)")
	tStackStale          = i18n.New("⚠ 下が変わった", "⚠ lower layer changed")
	tStackTrunkMoved     = i18n.New("⚠ 土台が進んだ", "⚠ trunk moved")
	tStackNotTaken       = i18n.New("まだ取り込んでいない", "not taken in")
	tStackNextTrunkMoved = i18n.New("土台が進んだ ・ b で積み直す", "the trunk moved · b stacks it again")
	tStackLocalNum       = i18n.New("手元", "local")
	tStackRefSec         = i18n.New("%d %s", "%d %s")
	tStackRefOther       = i18n.New("ほかの重なりの段", "of another stack")
	tStackRefMerged      = i18n.New("✓ merge 済み", "✓ merged")
	tStackRefNoRow       = i18n.New("この段は一覧にありません", "this layer has no row in the lists")
	tStackRefEnter       = i18n.New("enter この段を開く", "enter open this layer")
	tStackRefFaint       = i18n.New("ほかのセクションの段 (ここでは数えない)", "a layer of another section (not counted here)")

	tStackHead          = i18n.New("重なり %d/%d", "stack %d/%d")
	tStackHeadGitHub    = i18n.New("重なり %d/%d ・ GitHub の stack", "stack %d/%d · a GitHub stack")
	tStackHeadLoose     = i18n.New("重なり %d/%d ┆ つないだだけ", "stack %d/%d ┆ joined by base only")
	tStackHeadLooseTop  = i18n.NewN("重なり %d/%d ┆ 上の %d 枚はつないだだけ", "stack %d/%d ┆ top %d joined by base only", "stack %d/%d ┆ top %d joined by base only")
	tStackHeadLooseSome = i18n.NewN("重なり %d/%d ┆ %d か所はつないだだけ", "stack %d/%d ┆ %d joint by base only", "stack %d/%d ┆ %d joints by base only")
	tStackCut           = i18n.New("(これより上の段は出していません)", "(the layers above are not shown)")
	tStackNextName      = i18n.New("次", "next")

	tStackBeforePR  = i18n.New("PR の前", "before PR")
	tStackOpen      = i18n.New("レビュー待ち", "in review")
	tStackApproved  = i18n.New("✓ 承認済み", "✓ approved")
	tStackChanges   = i18n.New("変更の依頼", "changes asked")
	tStackMerged    = i18n.New("✓ merge 済み", "✓ merged")
	tStackClosed    = i18n.New("閉じた", "closed")
	tStackNotSeen   = i18n.New("まだ見ていない", "not looked at")
	tStackReviewing = i18n.New("レビュー中", "reviewing")
	// tStackYouApproved is your own approval of another person's layer (tasks 4b.5).
	tStackYouApproved = i18n.New("✓ 承認した", "✓ you approved")

	tStackNextAlign       = i18n.New("base が GitHub で変わった ・ b で合わせる", "the base changed on GitHub · b aligns it")
	tStackNextFixBase     = i18n.New("下の #%d は merge 済み ・ GitHub で base を変える", "#%d below is merged · change the base on GitHub")
	tStackNextFixBaseAny  = i18n.New("下の段は merge 済み ・ GitHub で base を変える", "the layer below is merged · change the base on GitHub")
	tStackNextRestack     = i18n.New("下の段が変わった ・ b で積み直す", "the lower layer changed · b stacks it again")
	tStackNextRestackNum  = i18n.New("下の #%d が変わった ・ b で積み直す", "#%d below changed · b stacks it again")
	tStackNextRestackOf   = i18n.New("下の #%d に積み直しが要る ・ b", "#%d below is to be stacked again · b")
	tStackNextRestackLow  = i18n.New("下の段に積み直しが要る ・ b", "a layer below is to be stacked again · b")
	tStackNextReply       = i18n.NewN("返事をしていない指摘が %d 件 (この段)", "%d comment not answered (this layer)", "%d comments not answered (this layer)")
	tStackNextReplyTheirs = i18n.NewN("#%d に返事が %d 件", "#%d has %d reply", "#%d has %d replies")
	tStackNextPublish     = i18n.New("PR を出す", "open the pull request")
	tStackNextPublishOn   = i18n.NewN("PR を出す (下の %d 枚は GitHub にある)", "open the PR (%d below is on GitHub)", "open the PR (%d below are on GitHub)")
	tStackNextPublishLow  = i18n.New("下の段 (%d/%d) から PR を出す", "open the pull requests from the layer below (%d/%d)")
	tStackNextWait        = i18n.New("下の #%d を待つ (承認・CI)", "waiting for #%d below (approval, CI)")
	tStackNextMerge       = i18n.New("merge できる (開いて M)", "ready to merge (open it, then M)")
	tStackNextMergeGitHub = i18n.New("GitHub で merge する", "merge on GitHub")
	tStackNextReviewLower = i18n.New("下の #%d をまだ見ていない", "#%d below is not looked at yet")
)

// stackMark is the 2 cells before a row of a stack: on its first line, and on the lines
// under it.
type stackMark struct{ first, rest string }

// noStackMark is the 2 cells of a row in no stack, among rows that have the lines.
var noStackMark = stackMark{"  ", "  "}

// stackJoint is the line of a joint of kind link: dotted when it is only a base naming
// the lower head.
func stackJoint(link string) string {
	if link == review.StackLinkBase {
		return gl().Loose
	}
	return gl().Sep
}

// stackMarks are the lines of rows, by their IDs: nil when no two rows of one stack are
// next to each other. oneLine reports whether a row is drawn on one line: the mark of the
// row under it then says how the two are joined (it has no second line to say it).
func stackMarks(rows []readmodel.DashRow, oneLine func(readmodel.DashRow) bool) map[string]stackMark {
	var out map[string]stackMark
	link := func(r readmodel.DashRow) string {
		if l := r.Layer(); l != nil {
			return l.Link
		}
		return ""
	}
	for i, r := range rows {
		g := r.StackGroup()
		if g == "" {
			continue
		}
		above := i > 0 && rows[i-1].StackGroup() == g
		below := i+1 < len(rows) && rows[i+1].StackGroup() == g
		if !above && !below {
			continue
		}
		// The joint to the row above is drawn beside that row's second line; a row above of
		// one line has none, so this row's mark says it.
		unsaid := above && oneLine(rows[i-1])
		m := stackMark{first: gl().Square.TopLeft, rest: " "}
		switch {
		case above && below && unsaid:
			m.first = stackJoint(link(rows[i-1]))
		case above && below:
			m.first = gl().Tee
		case unsaid && link(rows[i-1]) == review.StackLinkBase:
			// The last row under a dotted joint not said yet: no corner is dotted.
			m.first = gl().Loose
		case above:
			m.first = gl().Square.BottomLeft
		}
		if below {
			m.rest = stackJoint(link(r))
		}
		m.first, m.rest = m.first+" ", m.rest+" "
		if out == nil {
			out = map[string]stackMark{}
		}
		out[r.ID()] = m
	}
	return out
}

// stackMark is the 2 cells before row r: empty when the list shows no stack's lines.
func (c *CrossModel) stackMark(r readmodel.DashRow) stackMark {
	if c.dash == nil || c.dash.marks == nil {
		return stackMark{}
	}
	if m, ok := c.dash.marks[r.ID()]; ok {
		return m
	}
	return noStackMark
}

// dimMark is a stack's mark dim (the spaces of a row with none as they are).
func dimMark(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	return stDim.Render(s)
}

// stackGutter is how many cells the stacks' lines take before the rows (0: none shown).
func (c *CrossModel) stackGutter() int {
	if c.dash == nil || c.dash.marks == nil {
		return 0
	}
	return 2
}

// stackWarn is the mark of a row to be stacked again ("" for the others; a base GitHub
// changed has dashBaseMoved's).
func stackWarn(l i18n.Lang, r readmodel.DashRow) string {
	if r.Kind == readmodel.DashStackRef || !r.Stack.Pos().Stale {
		return ""
	}
	if x := r.Layer(); x != nil && x.Stale == review.StaleTrunkMoved {
		return tStackTrunkMoved.In(l)
	}
	return tStackStale.In(l)
}

// stackNarrow is the width under which a stack's second line starts without the author
// and the branch (design-tui.md 10 章).
const stackNarrow = 100

// stackMeta is the second line of row r of a stack on w cells after indent: where it is in
// the stack, then the line's parts as the other rows have them, the trunk after the
// lowest layer's branch, and the mark of what is to be done about its base last. What has
// no room goes: the branch first, then the author (design-tui.md 10 章).
func (c *CrossModel) stackMeta(r readmodel.DashRow, repo, author, when, ci string, w int) (plain, warned string) {
	s := r.Stack
	sep := " " + gl().Dot + " "
	trunk := ""
	if s.Position == 1 && s.Trunk != "" {
		trunk = gl().RightArrow + " " + oneLine(s.Trunk)
	}
	var warn []string
	if bm := dashBaseMoved(c.lang, r); bm != "" {
		warn = append(warn, bm)
	}
	if sw := stackWarn(c.lang, r); sw != "" {
		warn = append(warn, sw)
	}
	build := func(withAuthor, withHead bool) string {
		var parts []string
		if s.Size >= 2 {
			parts = append(parts, itoa(s.Position)+"/"+itoa(s.Size))
		}
		for i, p := range []string{repo, author, when, ci} {
			if p != "" && (i != 1 || withAuthor) {
				parts = append(parts, p)
			}
		}
		switch head := oneLine(r.Head); {
		case withHead && head != "" && trunk != "":
			parts = append(parts, head+" "+trunk)
		case withHead && head != "":
			parts = append(parts, head)
		case trunk != "":
			parts = append(parts, trunk)
		}
		return strings.Join(parts, sep)
	}
	warned = strings.Join(warn, sep)
	room := w
	if warned != "" {
		room -= cellWidth(warned) + cellWidth(sep)
	}
	plain = build(false, false)
	if c.width >= stackNarrow {
		plain = build(true, true)
		if cellWidth(plain) > room {
			plain = build(true, false)
		}
		if cellWidth(plain) > room {
			plain = build(false, false)
		}
	}
	// A long trunk or repository gives way to the mark, which is what is to be acted on.
	if cellWidth(plain) > room {
		plain = cut(plain, max(room, 0))
	}
	return plain, warned
}

// stackReal is the row a key acts on for row r: of a faint row, the row it stands for.
func stackReal(r readmodel.DashRow) readmodel.DashRow {
	if r.Kind == readmodel.DashStackRef && r.Ref != nil {
		return *r.Ref
	}
	return r
}

// stackSection is the dashboard's section of a layer's section (0: not known).
func stackSection(section string) readmodel.DashSection {
	switch section {
	case readmodel.StackSectionReview:
		return readmodel.DashReview
	case readmodel.StackSectionMine:
		return readmodel.DashMine
	case readmodel.StackSectionLocal:
		return readmodel.DashLocal
	}
	return 0
}

// stackRefWord says where the layer of faint row r is: merged, the section it is in, or
// in another stack.
func (c *CrossModel) stackRefWord(r readmodel.DashRow) string {
	l := r.Layer()
	if l == nil {
		return ""
	}
	if l.State == readmodel.StackMerged {
		return tStackRefMerged.In(c.lang)
	}
	if sec := stackSection(l.Section); sec != 0 && sec != r.Section && c.dash != nil {
		return tStackRefSec.F(c.lang, int(sec), c.dash.sectionName(c.lang, sec))
	}
	return tStackRefOther.In(c.lang)
}

// stackRefNum is the number of faint row r: its pull request, or that it is only here.
func (c *CrossModel) stackRefNum(r readmodel.DashRow, hash bool) string {
	switch {
	case r.Number <= 0:
		return tStackLocalNum.In(c.lang)
	case hash:
		return "#" + itoa(r.Number)
	}
	return itoa(r.Number)
}

// stackRefLine is faint row r of sections 1 and 2 on one line of w cells, whatever the
// other rows' height: the number, the title and where the layer is.
func (c *CrossModel) stackRefLine(k dashCols, r readmodel.DashRow, w int, tall bool) string {
	head := "  " + c.stackMark(r).first
	if !tall && k.repo > 0 {
		head += fit("", k.repo) + " "
	}
	num := c.stackRefNum(r, tall)
	nw := k.num
	if tall {
		nw = max(k.num+1, cellWidth(num))
	}
	head += fit(num, nw) + " "
	word := c.stackRefWord(r)
	tw := max(w-cellWidth(head)-cellWidth(word)-2, 8)
	return stDim.Render(cut(head+fit(oneLine(r.Title), tw)+"  "+word, w))
}

// stackRefLocal is faint row r of section 3: the branch, the number before the title, and
// where the layer is in the agent's column.
func (c *CrossModel) stackRefLocal(k localCols, r readmodel.DashRow, w int) string {
	title := oneLine(r.Title)
	if r.Number > 0 {
		title = "#" + itoa(r.Number) + " " + title
	}
	return stDim.Render(cut(k.row(c.stackMark(r).first, "", oneLine(r.Head), title, c.stackRefWord(r)), w))
}

// stackState is the state of layer l of a stack seen from a layer of section from: of
// another person's stack, as you see it (taken in or not).
func stackState(lang i18n.Lang, l readmodel.StackLayer, from string) string {
	theirs := from == readmodel.StackSectionReview && l.Section == readmodel.StackSectionReview
	switch l.State {
	case readmodel.StackBeforePR:
		return tStackBeforePR.In(lang)
	case readmodel.StackMerged:
		return stAdd.Render(tStackMerged.In(lang))
	case readmodel.StackClosed:
		return tStackClosed.In(lang)
	}
	// GitHub's decision is everyone's, not yours: of another person's stack only what you
	// did here is said.
	switch {
	case theirs && l.ChangeID == "":
		return tStackNotSeen.In(lang)
	case theirs && l.Yours == readmodel.StackYoursApproved:
		return stAdd.Render(tStackYouApproved.In(lang))
	case theirs:
		return tStackReviewing.In(lang)
	case l.ChangeID == "" && l.Number > 0:
		return tStackNotTaken.In(lang)
	case l.State == readmodel.StackApproved:
		return stAdd.Render(tStackApproved.In(lang))
	case l.State == readmodel.StackChangesRequested:
		return stDel.Render(tStackChanges.In(lang))
	}
	return tStackOpen.In(lang)
}

// stackHeadLine is the heading of the preview's list of stack s: where the layer is, and
// how the layers are joined.
func stackHeadLine(l i18n.Lang, s *readmodel.Stack) string {
	loose, top := 0, 0 // the joints that are only a base, and those of them from the top down
	run := true
	for _, x := range s.Layers {
		switch {
		case x.Link == review.StackLinkBase:
			loose++
			if run {
				top++
			}
		case x.Link != "":
			run = false
		}
	}
	switch {
	case s.GitHub != 0:
		return tStackHeadGitHub.F(l, s.Position, s.Size)
	case loose == 0:
		return tStackHead.F(l, s.Position, s.Size)
	case loose >= s.Size-1:
		return tStackHeadLoose.F(l, s.Position, s.Size)
	case top == loose:
		return tStackHeadLooseTop.N(l, loose, s.Position, s.Size, loose)
	}
	return tStackHeadLooseSome.N(l, loose, s.Position, s.Size, loose)
}

// stackHereStale is why the layer stack s is seen from is to be stacked again ("": it is not).
func stackHereStale(s *readmodel.Stack) string {
	for _, x := range s.Layers {
		if x.Here {
			return x.Stale
		}
	}
	return ""
}

// stackNextText is what to do next on stack s, seen from its layer ("" for nothing).
func stackNextText(l i18n.Lang, s *readmodel.Stack) string {
	n := s.Next
	here := n.Layer == s.Position
	switch n.Kind {
	case readmodel.NextAlignBase:
		return tStackNextAlign.In(l)
	case readmodel.NextFixBase:
		for _, x := range s.Layers {
			if x.Position == s.Position-1 && x.Number > 0 {
				return tStackNextFixBase.F(l, x.Number)
			}
		}
		return tStackNextFixBaseAny.In(l)
	case readmodel.NextRestack:
		switch {
		case here && s.Pos().Stale && stackHereStale(s) == review.StaleTrunkMoved:
			return tStackNextTrunkMoved.In(l)
		case here:
			if below := stackLayerAt(s, s.Position-1); below != nil && below.Number > 0 {
				return tStackNextRestackNum.F(l, below.Number)
			}
			return tStackNextRestack.In(l)
		case n.Number > 0:
			return tStackNextRestackOf.F(l, n.Number)
		}
		return tStackNextRestackLow.In(l)
	case readmodel.NextReply:
		for _, x := range s.Layers {
			if x.Here && x.Section == readmodel.StackSectionReview && n.Number > 0 {
				return tStackNextReplyTheirs.N(l, n.Count, n.Number, n.Count)
			}
		}
		return tStackNextReply.N(l, n.Count, n.Count)
	case readmodel.NextPublish:
		if !here {
			return tStackNextPublishLow.F(l, n.Layer, s.Size)
		}
		on := 0
		for _, x := range s.Layers {
			if x.Position < s.Position && x.Number > 0 {
				on++
			}
		}
		if on > 0 {
			return tStackNextPublishOn.N(l, on, on)
		}
		return tStackNextPublish.In(l)
	case readmodel.NextWaitLower:
		return tStackNextWait.F(l, n.Number)
	case readmodel.NextMerge:
		if s.GitHub != 0 {
			return tStackNextMergeGitHub.In(l)
		}
		return tStackNextMerge.In(l)
	case readmodel.NextReviewLower:
		return tStackNextReviewLower.F(l, n.Number)
	}
	return ""
}

// stackLines are the preview's lines of row r's stack on w cells (design-tui.md 2.1): the
// layers from the top down, the trunk, then what to do next; of a change alone that is to
// be stacked again, what to do only. nil for a row in no stack.
func (c *CrossModel) stackLines(r readmodel.DashRow, w int) []string {
	return stackListLines(c.lang, r.Stack, w, stackListOpt{ci: true})
}

// stackListOpt is how stackListLines draws: ci with the checks' column (where there is
// room), here with the word that marks the layer seen from, next what to do next when it
// is not what stackNextText says ("" for that).
type stackListOpt struct {
	ci   bool
	here string
	next string
}

// stackListLines are the lines of stack s on w cells: the heading, the layers from the
// top down, the trunk, then what to do next; of a change alone that is to be stacked
// again, what to do only. nil for nil. The dashboard's preview and the overview (design-tui.md
// 2.1・4 章) draw the same list.
func stackListLines(l i18n.Lang, s *readmodel.Stack, w int, opt stackListOpt) []string {
	if s == nil {
		return nil
	}
	var out []string
	if s.Size >= 2 {
		out = append(out, " "+rule(cut(stackHeadLine(l, s), max(w-6, 1)), w-1))
		from := ""
		for _, x := range s.Layers {
			if x.Here {
				from = x.Section
			}
		}
		states := make([]string, len(s.Layers))
		sw := 0
		for i, x := range s.Layers {
			states[i] = stackState(l, x, from)
			if x.Stale != "" || x.BaseMoved {
				states[i] += " " + stWarn.Render("⚠")
			}
			sw = max(sw, cellWidth(states[i]))
		}
		const ciW = 4
		numW := 5
		for _, x := range s.Layers {
			if x.Number > 0 {
				numW = max(numW, 1+len(itoa(x.Number)))
			}
		}
		hw := 0 // the room of the word after the layer seen from
		if opt.here != "" {
			hw = 2 + cellWidth(opt.here)
		}
		tw := w - 3 - numW - 1 - 1 - sw - 1 - ciW - hw
		ci := opt.ci
		if !ci {
			tw += 1 + ciW
		} else if tw < 12 {
			ci = false
			tw += 1 + ciW
		}
		tw = max(tw, 4)
		if s.Cut {
			out = append(out, stDim.Render(" "+cut("  "+tStackCut.In(l), w-1)))
		}
		for i, x := range s.Layers {
			num := tStackLocalNum.In(l)
			if x.Number > 0 {
				num = "#" + itoa(x.Number)
			}
			bar := " "
			if x.Here {
				bar = stRowBar.Render(gl().Bar)
			}
			line := " " + bar + " " + fit(num, numW) + " " + fit(oneLine(x.Title), tw) + " " + padStyled(states[i], sw)
			m := dashCI(x.CI)
			if ci && m != "" {
				line += " CI " + m
			}
			if x.Here && opt.here != "" {
				if ci && m == "" {
					line += strings.Repeat(" ", 1+ciW)
				}
				line += "  " + stHeader.Render(opt.here)
			}
			out = append(out, fitStyled(line, w))
		}
		if s.Trunk != "" {
			out = append(out, stDim.Render(" "+cut(strings.Repeat(" ", 2+numW+1)+oneLine(s.Trunk), w-1)))
		}
	}
	next := opt.next
	if next == "" {
		next = stackNextText(l, s)
	}
	if next != "" {
		out = append(out, previewLine(tStackNextName.In(l), stThread.Render(next), w))
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	return out
}

// padStyled is s, which may hold colours, with spaces after it up to w cells.
func padStyled(s string, w int) string {
	return s + strings.Repeat(" ", max(w-cellWidth(s), 0))
}

// stackRefPreview is the preview of faint row r, w cells wide: the layer, its stack, and
// what enter opens.
func (c *CrossModel) stackRefPreview(r readmodel.DashRow, w int) []string {
	l := c.lang
	out := []string{" " + stHeader.Render(cut(r.Title, w-1))}
	head := c.repoLabel(r.Key, r.Repo)
	if r.Number > 0 {
		head += " #" + itoa(r.Number)
	}
	if r.Head != "" {
		head += tSep.In(l) + oneLine(r.Head)
	}
	out = append(out, " "+cut(head, w-1), stDim.Render(" "+cut(tStackRefFaint.In(l), w-1)), "")
	out = append(out, c.stackLines(r, w)...)
	enter := tStackRefEnter.In(l)
	if r.Ref == nil {
		enter = tStackRefNoRow.In(l)
	}
	return append(out, stDim.Render(" "+cut(enter, w-1)))
}
