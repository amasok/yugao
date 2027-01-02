package tui

// How the list of what to send is drawn, and what became of the last y
// (openspec/changes/archive/2026-12-26-send-all design.md 2.1・2.4): while it is sent the rows are its
// operations; what was held or failed stays as a row to approve again, with why.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// sendKindWord is the kind of a row in a word.
func sendKindWord(k readmodel.SendKind) i18n.Text {
	switch k {
	case readmodel.SendRowPush:
		return tToSendPush
	case readmodel.SendRowPublish:
		return tToSendPublish
	case readmodel.SendRowReview:
		return tToSendReview
	case readmodel.SendRowLine:
		return tToSendLine
	case readmodel.SendRowEdit:
		return tToSendEdit
	case readmodel.SendRowReply, readmodel.SendRowComment:
		return tToSendReply
	case readmodel.SendRowResolve:
		return tToSendResolve
	case readmodel.SendRowRequest:
		return tToSendRequest
	case readmodel.SendRowArtifact:
		return tToSendArtifact
	case readmodel.SendRowLink:
		return tToSendLink
	case readmodel.SendRowStack:
		return tToSendStack
	}
	return tToSendOther
}

// kindCells is the width of the kinds' column, the same for every pull request.
func (v *sendView) kindCells(l i18n.Lang) int {
	w := 0
	for _, p := range v.parts {
		w = max(w, v.as(p).partCells(l))
	}
	return w
}

func (v *sendView) partCells(l i18n.Lang) int {
	kinds := []i18n.Text{tToSendPush, tToSendEdit, tToSendReply, tToSendResolve, tToSendRequest, tToSendArtifact}
	switch {
	case v.list.Review != nil:
		kinds = []i18n.Text{tToSendReview, tToSendLine, tToSendReply, tToSendResolve}
	case v.before():
		kinds = []i18n.Text{tToSendPush, tToSendPublish, tToSendRequest}
	}
	for _, r := range v.list.Rows {
		kinds = append(kinds, sendKindWord(r.Kind))
	}
	if v.list.Sending.Active { // (else they are not on show)
		for _, o := range v.list.Sending.Ops {
			kinds = append(kinds, sendKindWord(o.Kind))
		}
	}
	w := 0
	for _, t := range kinds {
		w = max(w, cellWidth(t.In(l)))
	}
	return w
}

// prName is the pull request the list is of, as the headings name it: under a width of 100
// without the owner.
func (v *sendView) prName(m *Model) string {
	repo, n := oneLine(v.list.Repo), v.list.Number
	if ov := v.overview(m); repo == "" && ov != nil {
		repo, n = oneLine(ov.Repo), ov.PRNumber
	}
	if max(m.width, 20) < navWide {
		if _, name, ok := strings.Cut(repo, "/"); ok {
			repo = name
		}
	}
	if n == 0 {
		return repo
	}
	return repo + " #" + itoa(n)
}

// title is where it all goes: the pull request's number and title always, then as whom and
// when GitHub was read as there is room.
func (v *sendView) title(m *Model) string {
	l := m.lang
	w := max(m.width, 20) - 1
	if c := m.opt.Crumb; c != "" {
		w -= cellWidth(c) + 1
	}
	if len(v.parts) > 1 {
		return v.partsTitle(m, w)
	}
	head := tToSendTitle.In(l) + " " + gl().Rule + " " + v.prName(m)
	name := oneLine(v.list.Title)
	if name == "" && m.ov != nil && m.ov.PR != nil {
		name = oneLine(m.ov.PR.Title)
	}
	// Whose it is, or that there is no pull request, stays when the title is cut.
	tail := ""
	switch {
	case v.before() && !v.theirs(m):
		tail = " " + tToSendNoPRYet.In(l)
	case v.theirs(m) && m.ov != nil && m.ov.PR != nil && m.ov.PR.Author != nil:
		tail = " (@" + oneLine(m.ov.PR.Author.Login) + ")"
	}
	const least = 16 // cells of the title kept
	need := cellWidth(head) + 1 + min(cellWidth(name), least) + cellWidth(tail)
	named := func(room int) string {
		return head + " " + cut(name, max(room-cellWidth(head)-1-cellWidth(tail), 1)) + tail
	}
	as := ""
	if v.list.Viewer != "" {
		as = tToSendAs.F(l, oneLine(v.list.Viewer))
	}
	rights := []string{as}
	if v.list.Offline != nil {
		rights = []string{tToSendAway.In(l)}
	} else if as != "" {
		rights = []string{as + tSep.In(l) + tToSendReadAt.F(l, ago(l, m.opt.Now(), v.readAt)), as}
	}
	for _, r := range rights {
		if r != "" && w >= navWide-1 && need+cellWidth(r)+3 <= w {
			return spreadCut(named(w-cellWidth(r)-2), r, w)
		}
	}
	return cut(named(w), w)
}

// branches are what the pull request puts where, in w cells: of a name too long the base's
// is the last to be cut.
func (v *sendView) branches(w int) string {
	if v.list.Head == "" {
		return ""
	}
	to := " " + gl().RightArrow + " " + oneLine(v.list.Base)
	return cut(cut(oneLine(v.list.Head), max(w-cellWidth(to), 8))+to, w)
}

// lead is under the title: the branches, how much y sends and what it does not. The branches
// are always there (design-follow.md 6 章), on a line of their own when they do not fit.
func (v *sendView) lead(m *Model, w int) []string {
	if len(v.parts) > 1 { // (each has its own branches)
		return []string{cut(" "+v.partsSays(m, w), w)}
	}
	says := v.leadSays(m, w)
	from := v.branches(w - 1)
	switch {
	case from == "":
		return []string{cut(" "+says, w)}
	case says == "":
		return []string{" " + from}
	case 1+cellWidth(oneLine(v.list.Head)+" "+gl().RightArrow+" "+oneLine(v.list.Base)+tSep.In(m.lang)+says) <= w:
		return []string{" " + from + tSep.In(m.lang) + says}
	}
	return []string{" " + from, cut(" "+says, w)}
}

// leadSays is how much y sends, and what it does not.
func (v *sendView) leadSays(m *Model, w int) string {
	l := m.lang
	wide := w >= navWide
	var parts []string
	n, picked := v.list.Count(), v.picked()
	switch {
	case v.list.Sending.Active:
		done, all := v.list.Sending.Count()
		parts = append(parts, tToSendRunning.F(l, done, all))
	case v.list.Offline != nil:
		if !wide {
			parts = append(parts, tToSendAway.In(l))
		}
	case len(v.shown()) == 0:
	case n.Held+n.Failed > 0:
		left := n.Held + n.Failed
		again := tToSendLeftAgain
		if done, _ := v.list.Sending.Count(); done == 0 {
			again = tToSendLeftOnly // (nothing arrived)
		}
		parts = append(parts, tToSendLeft.N(l, left, left), again.N(l, picked, picked))
	case v.stacks():
		parts = append(parts, tToSendPickedShort.F(l, picked))
		if s := v.stacked(); s > 0 && v.list.Review != nil {
			parts = append(parts, tToSendStackedAny.N(l, s, s))
		} else if s > 0 {
			parts = append(parts, tToSendStacked.N(l, s, s))
		} else {
			parts = append(parts, tToSendStackedNone.In(l))
		}
	case v.list.Publish != nil && picked == 0:
		parts = append(parts, tToSendNonePicked.In(l))
		if wide {
			parts = append(parts, tToSendReadPublish.In(l))
		}
	default:
		if wide {
			parts = append(parts, tToSendPicked.N(l, picked, picked))
		} else {
			parts = append(parts, tToSendPickedShort.F(l, picked))
		}
		if n.Unseen > 0 {
			parts = append(parts, tToSendNotSeen.N(l, n.Unseen, n.Unseen))
		} else {
			parts = append(parts, tToSendAllSeen.In(l))
		}
	}
	return strings.Join(parts, tSep.In(l))
}

// lines are the lead, the list and, from a width of 100, the contents of the cursor's row.
func (v *sendView) lines(m *Model, w, room int) []string {
	var out []string
	for _, p := range v.parts {
		if s := m.autoSendNote(p.change); s != "" {
			if len(v.parts) > 1 {
				s = p.partName() + " " + s
			}
			out = append(out, stWarn.Render(cut(" "+s, w)))
		}
	}
	out = append(out, v.lead(m, w)...)
	room = max(room-len(out), 1)
	if v.add != nil {
		add := v.add.lines(m.lang, w)
		out = append(out, add...)
		room = max(room-len(add), 1)
	}
	if w < navWide {
		return append(out, inPanel("", w, room, true, func(w, room int) []string { return v.listLines(m, w, room) })...)
	}
	lw := w * 57 / 100
	left := inPanel("", lw, room, true, func(w, room int) []string { return v.listLines(m, w, room) })
	right := inPanel("", w-lw, room, false, func(w, room int) []string { return v.right(m, w, room) })
	return append(out, besides(left, lw, right)...)
}

// right is the right side: the row's contents, or how the sending goes.
func (v *sendView) right(m *Model, w, room int) []string {
	l := m.lang
	if v.list.Sending.Active {
		var out []string
		for _, o := range v.list.Sending.Ops {
			if o.State == string(outbox.Sending) {
				out = append(out, stHeader.Render(cut(" "+sendKindWord(o.Kind).In(l)+tSep.In(l)+v.opWhat(l, o), w)))
				break
			}
		}
		out = append(out, stHeader.Render(cut(" "+tToSendNow.In(l), w)), "")
		out = append(out, wrap(tToSendOnce.In(l), " ", w)...)
		return append(out, wrap(tToSendNet.In(l), " ", w)...)
	}
	r := v.row()
	if r == nil {
		if v.sel == keptKey {
			return wrap(v.kept(m), " ", w)
		}
		return nil
	}
	return v.contents(m, r, w, room, false)
}

// listLines are the rows and, always in sight, the lines under them.
func (v *sendView) listLines(m *Model, w, room int) []string {
	foot := v.under(m, w)
	if len(foot)+2 > room {
		foot = foot[:max(room-2, 0)]
	}
	h := room - len(foot)
	if len(v.parts) > 1 && !v.confirmBase.unread {
		t, cur := v.partLines(m, w)
		list := t.view(&v.off, cur, h, w)
		for len(list) < h && len(foot) > 0 && len(list) < len(t.lines) {
			list = append(list, "")
		}
		return append(list, foot...)
	}
	if v.list.Sending.Active {
		out, now := v.opLines(m, w)
		from := max(min(now-1, len(out)-h), 0) // (the one being sent stays in sight)
		return append(out[from:min(from+h, len(out))], foot...)
	}
	rows := v.shown()
	if len(rows) == 0 && v.confirmBase.unread {
		return append(wrap(tToSendUnread.In(m.lang), " ", w), foot...)
	}
	if len(rows) == 0 && v.list.Offline == nil {
		return append(v.none(m, w), foot...)
	}
	top := v.reasonHead(m, w)
	top = top[:min(len(top), max(h-4, 0))]
	h -= len(top)
	if s := v.sentLine(m, w); s != "" && h > 4 {
		top = append(top, s)
		h--
	}
	if v.list.Why != nil && v.list.Offline == nil && (v.before() || v.theirs(m)) {
		// Only what an approval left is there: why nothing else is comes first.
		why := warnLines(hang(" "+readmodel.MessageText(m.lang, v.list.Why).String(), w))
		why = why[:min(len(why), max(h-2, 0))]
		top, h = append(top, why...), h-len(why)
	}
	var t itemLines
	cur := -1
	for i, r := range rows {
		if r.Key == v.sel {
			cur = i
		}
		t.add(append(v.rowLines(m, *r, w), v.mateLines(m, i, w)...)...)
	}
	list := t.view(&v.off, cur, h, w)
	for len(list) < h && len(foot) > 0 && len(top)+len(list) < len(t.lines) {
		list = append(list, "")
	}
	return slices.Concat(top, list, foot)
}

// under are the lines under the rows: whether it can be merged, and what is not sent.
func (v *sendView) under(m *Model, w int) []string {
	l := m.lang
	kw := v.kindCells(l) + 2
	out := []string{rule("", w)}
	many := len(v.parts) > 1
	for _, p := range v.parts {
		if p.list.Sending.Active {
			continue
		}
		for _, s := range v.as(p).sceneNotes(l) {
			if many {
				s = p.partName() + " " + s
			}
			out = append(out, stWarn.Render(cut("   ⚠ "+oneLine(termsafe.TextOf(s)), w)))
		}
	}
	switch {
	case many:
		if s := v.partsMerge(m); s != "" {
			out = append(out, stDim.Render(cut("     "+fit(tToSendMerge.In(l), kw)+s, w)))
		}
	case v.theirs(m):
		out = append(out, stDim.Render(cut("     "+fit("merge", kw)+tToSendMergeOthers.In(l), w)))
	case v.before():
		out = append(out, stDim.Render(cut("     "+fit("merge", kw)+tToSendMergeLater.In(l), w)))
	}
	if !many && v.stackIsLeft() {
		out = append(out, stDim.Render(cut("     "+fit("merge", kw)+tToSendStackMerge.In(l), w)))
	} else if ov := v.overview(m); !many && ov != nil && ov.Merge != nil {
		st := ov.Merge
		s := tToSendMergeCan.In(l)
		if !st.Ready {
			s = tToSendMergeNo.In(l)
			if len(st.Why) > 0 {
				s = tToSendMergeNot.F(l, strings.Join(textStrings(st.Why), tSep.In(l)))
			}
		}
		more := "  " + tToSendMergeMore.In(l)
		out = append(out, cut("     "+fit("merge", kw)+oneLine(s), w-cellWidth(more))+stDim.Render(more))
	}
	if k := v.kept(m); k != "" {
		s := "     " + fit(tToSendKept.In(l), max(kw, cellWidth(tToSendKept.In(l))+1)) + k
		if v.sel == keptKey {
			out = append(out, selLine(cut(s, w), w, true))
		} else {
			out = append(out, stDim.Render(cut(s, w)))
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// rowLines are r's lines: the box, the kind, what, who wrote it and whether it was read,
// then its warnings, a line each.
func (v *sendView) rowLines(m *Model, r readmodel.SendRow, w int) []string {
	l := m.lang
	wide := max(m.width, 20) >= navWide
	box := check(r.Picked)
	if r.Why != nil || r.NeedsPush && !v.pushPicked() {
		box = " " + gl().Dot + " "
	}
	left := " " + box + " " + fit(sendKindWord(r.Kind).In(l), v.kindCells(l)+2)
	by, state, st := v.whoShort(m, r), "", stDim
	switch {
	case r.Memo:
		state = tToSendMemo.In(l)
	case !r.AllSeen():
		state, st = tToSendUnseen.In(l), stWarn
	case r.Item != "" && (r.Agent || r.Kind == readmodel.SendRowPush):
		state = tToSendSeen.In(l)
	}
	if v.stacks() && !r.Memo && r.AllSeen() && r.Kind != readmodel.SendRowStack {
		state = tToSendAtOnce.In(l)
		if v.inReview(r) {
			state = tToSendStacks.In(l)
		}
	}
	what := v.what(m, r)
	paint := func(s string) string { return s }
	if v.approves(r) {
		paint = func(s string) string { return stAdd.Render(s) }
	}
	const byCells = 9
	sw := cellWidth(tToSendUnseen.In(l)) + 1
	if v.stacks() {
		sw = max(sw, cellWidth(tToSendAtOnce.In(l))+1)
	}
	right := st.Render(padLeft(state, sw))
	if wide {
		right = fit(by, byCells) + right
	} else if r.Agent {
		what = gl().Agent + " " + what
	}
	rw := sw
	if wide {
		rw += byCells
	}
	room := max(w-cellWidth(left)-rw-1, 4)
	if pv := v.list.Publish; r.Kind == readmodel.SendRowPublish && pv != nil && pv.Draft {
		// The title is what is cut: that it is a draft is always said.
		what = tToSendTitleDraft.F(l, cut(what, max(room-cellWidth(tToSendTitleDraft.F(l, "")), 1)))
	}
	out := []string{left + paint(fit(what, room)) + " " + right}
	pad := strings.Repeat(" ", 5)
	line := func(s string) { out = append(out, stWarn.Render(cut(pad+s, w))) }
	if r.Op != nil {
		out = append(out, opWhyLines(l, *r.Op, w)...)
	} else if r.Why != nil && r.Kind != readmodel.SendRowStack { // (stackUnder)
		out = append(out, stDim.Render(cut(pad+oneLine(readmodel.MessageText(l, r.Why)), w)))
	}
	if r.Threads > 0 {
		line("⚠ " + tToSendWarnBody.N(l, r.Threads, r.Threads))
	}
	if r.RunsDigest != "" {
		line("⚠ " + v.runsWarn(l))
	}
	if r.NeedsPush && !v.pushPicked() && r.Why == nil {
		line("⚠ " + tToSendNeedsPush.In(l))
	}
	if s := r.Suggested; s != nil {
		for _, x := range wrap("⚠ "+tToSendSuggests.F(l, s.Reason.String()), "", max(w-5, 10)) {
			line(x)
		}
	}
	if r.NeedsReview && r.Why == nil {
		out = append(out, stDim.Render(cut(pad+tToSendNeedsReview.In(l), w)))
	}
	switch {
	case r.Kind == readmodel.SendRowPublish && r.Why == nil:
		s := tToSendTogether
		if r.Picked {
			s = tToSendNotified
		}
		out = append(out, stDim.Render(cut(pad+s.In(l), w)))
	case r.Kind == readmodel.SendRowLink && r.Why == nil:
		out = append(out, stDim.Render(cut(pad+tToSendLinkAlone.In(l), w)))
	case r.Kind == readmodel.SendRowReview:
		out = append(out, v.reviewUnder(m, r, w)...)
	case r.Kind == readmodel.SendRowStack:
		out = append(out, v.stackUnder(l, r, w)...)
	case r.Kind == readmodel.SendRowRequest && r.Picked && !v.list.Goes(r):
		out = append(out, stDim.Render(cut(pad+tToSendWithPR.In(l), w)))
	case r.Kind == readmodel.SendRowRequest && r.Agent && r.Why == nil:
		out = append(out, stDim.Render(cut(pad+tToSendAdvised.In(l), w)))
	}
	return out
}

func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(w-cellWidth(s), 0)) + s
}

// whoShort is who wrote r, in a word.
func (v *sendView) whoShort(m *Model, r readmodel.SendRow) string {
	switch {
	case r.Kind == readmodel.SendRowPush:
		return tToSendByCommit.In(m.lang)
	case r.Agent:
		return gl().Agent + " " + tToSendByAgent.In(m.lang)
	case r.By != "" || r.Kind == readmodel.SendRowResolve:
		return tToSendByYou.In(m.lang)
	case r.Kind == readmodel.SendRowRequest && r.At >= 0 && v.list.Publish != nil && v.list.Publish.Reviewers[r.At].Source == readmodel.SourceSettings:
		return tToSendBySettings.In(m.lang)
	}
	return ""
}

// what is what of the pull request r is, on a line.
func (v *sendView) what(m *Model, r readmodel.SendRow) string {
	l := m.lang
	switch r.Kind {
	case readmodel.SendRowPush:
		if pv := v.pushed(); pv != nil && r.At < 0 && r.Key == sendPushKey {
			n := len(pv.commits)
			commits := tToSendCommits.N(l, n, n)
			switch {
			case v.list.Publish == nil:
				return commits + "  " + shortOID(pv.from) + " " + gl().RightArrow + " " + shortOID(pv.to)
			case pv.made:
				return tToSendOldBranch.F(l, commits, oneLine(pv.head))
			}
			return tToSendNewBranch.F(l, commits, oneLine(pv.head))
		}
	case readmodel.SendRowReview:
		return v.reviewWhat(m, r)
	case readmodel.SendRowLink:
		if pv := v.list.Link; pv != nil {
			return tToSendLinkTo.F(l, pv.Number, oneLine(pv.Title))
		}
	case readmodel.SendRowEdit:
		if pv := v.list.Edit; pv != nil {
			var parts []string
			if pv.SetTitle {
				parts = append(parts, tToSendTitleOf.In(l))
			}
			if pv.SetBody {
				parts = append(parts, tToSendBodyOf.F(l, pv.Added, pv.Removed))
			}
			return strings.Join(parts, tSep.In(l))
		}
	case readmodel.SendRowReply:
		if x := v.reply(r); x != nil && x.Resolve {
			return tToSendWithDone.F(l, oneLine(r.Name))
		}
	case readmodel.SendRowResolve:
		return tToSendYours.F(l, oneLine(r.Name))
	case readmodel.SendRowRequest:
		switch _, team, before := v.reviewer(r); {
		case team:
			return tToSendTeam.F(l, oneLine(r.Name))
		case before:
			return tToSendReviewed.F(l, oneLine(r.Name))
		}
		return tToSendAsked.F(l, oneLine(r.Name))
	case readmodel.SendRowArtifact:
		if pv := v.artifact(r); pv != nil && pv.Confirm != nil {
			if b := pv.Confirm.Before; b != nil {
				return tToSendArtOver.F(l, oneLine(r.Name), b.Number)
			}
			return tToSendArtNew.F(l, oneLine(r.Name))
		}
	case readmodel.SendRowStack:
		return v.stackWhat(l, r)
	case readmodel.SendRowOther:
		asks := ""
		if r.Op != nil {
			asks = oneLine(r.Op.Asks)
		}
		return tToSendOldOp.F(l, asks)
	}
	return oneLine(r.Name)
}

// runsWarn names the first of what the push runs that is not the usual.
func (v *sendView) runsWarn(l i18n.Lang) string {
	var first string
	n := 0
	if pv := v.pushed(); pv != nil {
		n = pv.moreRuns
		for _, r := range pv.runs {
			if r.Usual {
				continue
			}
			if first != "" {
				n++
				continue
			}
			if r.Kind == "hook" {
				first = tToSendWarnHook.F(l, oneLine(r.Name))
			} else {
				first = tToSendWarnSetting.F(l, oneLine(r.Name))
			}
		}
	}
	if n > 0 {
		return tToSendWarnRuns.F(l, first, n)
	}
	return first
}

// opWhyLines are what became of an operation held, failed or waiting, and why.
func opWhyLines(l i18n.Lang, o readmodel.SendOp, w int) []string {
	why := oneLine(o.Message)
	if o.Replaced {
		why = tToSendReplaced.In(l)
	}
	if why == "" {
		why = tToSendNoWhy.In(l)
	}
	switch {
	case o.State == string(outbox.Failed):
		return []string{stErr.Render(cut("     "+tToSendFailed.F(l, why), w))}
	case o.Stuck():
		return []string{stWarn.Render(cut("     "+tToSendHeld.F(l, why), w))}
	case o.Verify:
		return []string{stDim.Render(cut("     "+gl().Ellipsis+" "+tToSendStLooking.In(l), w))}
	}
	return []string{stDim.Render(cut("     "+gl().Dot+" "+tToSendWaitsNet.In(l), w))}
}

// opWhat is what o sends, in a line.
func (v *sendView) opWhat(l i18n.Lang, o readmodel.SendOp) string {
	if s := v.whats[o.Kind]; s != "" {
		return s
	}
	if o.Stack != nil {
		return stackLeftWhat(l, o.Stack)
	}
	return oneLine(o.Name)
}

// opLines are the operations of the approval being sent, how each stands at the right, and
// the line of the first that is on its way (0: none).
func (v *sendView) opLines(m *Model, w int) (out []string, now int) {
	l := m.lang
	var t itemLines
	for _, o := range v.list.Sending.Ops {
		if o.State == string(outbox.Discarded) {
			continue
		}
		mark, word, st := gl().Dot, tToSendStWaiting, stDim
		switch {
		case o.State == string(outbox.Done):
			mark, word, st = "✓", tToSendStDone, stAdd
		case o.State == string(outbox.Failed):
			mark, word, st = "✗", tToSendStFailed, stErr
		case o.State == string(outbox.Held):
			mark, word, st = "⏸", tToSendStHeld, stWarn
		case o.Verify:
			mark, word = gl().Ellipsis, tToSendStLooking
		case o.State == string(outbox.Sending):
			mark, word, st = gl().Ellipsis, tToSendStSending, stHeader
		}
		left := " " + fit(mark, 3) + " " + fit(sendKindWord(o.Kind).In(l), v.kindCells(l)+2) + v.opWhat(l, o)
		right := word.In(l)
		lines := []string{fit(cut(left, w-cellWidth(right)-2), w-cellWidth(right)-1) + st.Render(right)}
		if o.Message != "" && o.State != string(outbox.Done) {
			lines = append(lines, stDim.Render(cut("     "+oneLine(o.Message), w)))
		}
		if o.Warning != "" {
			lines = append(lines, stWarn.Render(cut("     ⚠ "+oneLine(o.Warning), w)))
		}
		if now == 0 && o.Waits() {
			now = len(t.lines)
		}
		t.add(lines...)
	}
	off := 0
	return t.view(&off, -1, len(t.lines), w), now
}

// sentLine is what of the last y arrived, once something of it did not ("" else).
func (v *sendView) sentLine(m *Model, w int) string {
	l := m.lang
	if n := v.list.Count(); n.Held+n.Failed == 0 {
		return ""
	}
	var kinds []readmodel.SendKind
	by := map[readmodel.SendKind]int{}
	n := 0
	for _, o := range v.list.Sending.Ops {
		if o.State != string(outbox.Done) {
			continue
		}
		k := o.Kind
		if k == readmodel.SendRowComment {
			k = readmodel.SendRowReply
		}
		if by[k] == 0 {
			kinds = append(kinds, k)
		}
		by[k]++
		n++
	}
	if n == 0 {
		return ""
	}
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		parts = append(parts, tToSendSentKinds.F(l, sendKindWord(k).In(l), by[k]))
	}
	return stDim.Render(cut(" "+tToSendSentAlready.N(l, n, n)+"  "+strings.Join(parts, tSep.In(l)), w))
}

// none are the lines when nothing is to be sent.
func (v *sendView) none(m *Model, w int) []string {
	l := m.lang
	if v.list.Why != nil && (v.before() || v.theirs(m)) {
		return append(append([]string{""}, warnLines(hang(" "+readmodel.MessageText(l, v.list.Why).String(), w))...), "")
	}
	out := []string{"", " " + tToSendNone.In(l), ""}
	const kw = 14
	row := func(k i18n.Text, s string) { out = append(out, cut("  "+fit(k.In(l), kw)+s, w)) }
	if v.list.Why != nil {
		out = append(out, warnLines(hang(" "+readmodel.MessageText(l, v.list.Why).String(), w))...)
	} else if pv := v.list.Respond; pv != nil {
		row(tToSendNoneCommits, tToSendNoneSame.F(l, shortOID(pv.LocalOID)))
	}
	row(tToSendNoneDrafts, tToSendNoneNo.In(l))
	if done, _ := v.list.Sending.Count(); done > 0 {
		row(tToSendNoneLast, tToSendNoneLastAt.F(l, ago(l, m.opt.Now(), v.list.Sending.At), done))
	}
	out = append(out, "", " "+tToSendNoneNext.In(l))
	return append(append(out, wrap(tToSendNoneWait.In(l), "  ", w)...), "")
}

// progress reads how the sending stands; once it ended, the list is read again.
func (v *sendView) progress(m *Model) tea.Cmd {
	p := m.opt.Publish
	if v.polling || p == nil {
		v.pollMore = v.polling
		return nil
	}
	v.polling, v.pollMore = true, false
	var parts []*sendPart // those being sent
	for _, x := range v.parts {
		if x.list.Sending.Active {
			parts = append(parts, x)
		}
	}
	return func() tea.Msg {
		got, err := progressOf(m.ctx, p, parts)
		return late.Of(v, func(m *Model) tea.Cmd {
			v.polling = false
			switch {
			case err != nil:
				m.setErr(err)
				return nil
			case !v.sending():
				return nil // (the list was read since)
			}
			done, all, active, made, queued := 0, 0, false, false, false
			for i, x := range parts {
				if x.list.Sending.Active { // (else it was read since, or ended)
					x.list.Sending = got[i]
				}
				d, n := got[i].Count()
				done, all, active, queued = done+d, all+n, active || got[i].Active, queued || x.queued
				made = made || slices.ContainsFunc(got[i].Ops, func(o readmodel.SendOp) bool { return o.Kind == readmodel.SendRowPublish })
			}
			if active {
				// (One that ended says so as sending until the others have: its rows are read then.)
				for i, x := range parts {
					x.list.Sending.Active = x.list.Sending.Active || len(got[i].Ops) > 0 && len(x.list.Rows) == 0
				}
				m.countToSend(v)
				if v.pollMore {
					return v.progress(m) // (it moved while it was read)
				}
				return nil
			}
			note := ""
			// (A pull request made is told of with its number by the send itself.)
			if all > 0 && done == all && !made {
				note = tToSendAllArrived.N(m.lang, all, all)
				if queued {
					note = tToSendAllQueued.N(m.lang, all, all)
				}
			}
			return v.again(m, note, false)
		})
	}
}

// toSendTick reads how the sending stands while the screen shows it.
func (m *Model) toSendTick() tea.Cmd {
	if v := m.toSendView(); v != nil && v.sending() && !v.busy && v.reads == 0 {
		return v.progress(m)
	}
	return nil
}

// stop is x on the list: an operation held or failed is given up, or, while they are on
// their way, all that the last y has left once the user says so. The texts stay.
func (v *sendView) stop(m *Model) tea.Cmd {
	l, p, id := m.lang, m.opt.Publish, v.change
	var op *readmodel.SendOp
	if v.list.Sending.Active {
		for i := range v.list.Sending.Ops {
			if o := &v.list.Sending.Ops[i]; o.Waits() && (op == nil || op.State != string(outbox.Pending)) {
				op = o
			}
		}
	} else if r := v.row(); r != nil {
		op = r.Op
		if x := v.reply(*r); op == nil && x != nil && v.list.Review != nil && x.Mine && !r.Memo {
			m.setStatus(tSendMovedResolve.In(l)) // (what x was on the screen to review)
			return nil
		}
		if op == nil && v.dropped(*r) {
			m.setStatus(tToSendOpenDrop.In(l))
			return nil
		}
	}
	if op == nil && v.group != nil && !v.sending() {
		m.keyMoved(tToSendMovedOut, "space") // (x excluded an item on the group's screen)
		return nil
	}
	if op == nil || p == nil {
		m.setStatus(tToSendNoStop.In(l))
		return nil
	}
	ref := op.ID
	give := func() tea.Cmd {
		v.stale = true
		return m.track(func() tea.Msg {
			n, err := p.StopSending(m.ctx, me, id, ref)
			return doneMsg{status: tToSendStopped.N(l, n, n), err: err}
		})
	}
	if !op.Waits() {
		if r, picks := v.row(), m.picks().picks[v.change]; r != nil && picks[r.Key].on {
			delete(picks, r.Key) // (given up, it is out: app's gaveUp)
		}
		return give()
	}
	if op.State != string(outbox.Pending) { // (nothing is left that has not begun)
		m.setErr(outbox.ErrSending)
		return nil
	}
	n, counted := 0, map[string]bool{} // (one being sent now goes on, and what an earlier y has left is not of this one)
	for _, o := range v.list.Sending.Ops {
		if !o.Earlier && !counted[o.ID] && (o.State == string(outbox.Pending) || o.State == string(outbox.Waiting) || o.State == string(outbox.Held) || o.State == string(outbox.Failed)) {
			counted[o.ID] = true // (a pull request and its stack are one)
			n++
		}
	}
	m.ask(tToSendStopAsk.N(l, max(n, 1), max(n, 1)), give)
	return nil
}
