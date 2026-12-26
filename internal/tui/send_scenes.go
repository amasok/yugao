package tui

// What the list of what to send has of its own before the pull request is made and on
// another person's (openspec/changes/archive/2026-12-26-send-all design.md 2.2・2.7・3.3・3.4): the push and the
// pull request go together, with the requests only; the review is one, its line comments with
// it. D, l, v and w are here.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

const (
	sendPushKey    = "push"
	sendPublishKey = "publish"
	sendReviewKey  = "review"
)

// sendChoices are what the user chose of the whole approval, kept till it is approved, as
// the rows picked are (SendPicks).
type sendChoices struct {
	way     string // how the replies go, once p was pressed ("": as the settings say)
	event   string // the review's kind, once v was pressed ("": as the list has it)
	eventOf string // the commit reviewed then
	draft   *bool  // D: the pull request is made a draft (nil: as the list has it)
	taskOff *bool  // l: the task's link is left out (nil: as the list has it)
}

// choose puts the choices on the list just read.
func (c sendChoices) choose(l *readmodel.SendList) {
	if l.Respond != nil && c.way != "" {
		l.Respond.SendMode = c.way
	}
	if pv := l.Review; pv != nil {
		if c.way != "" {
			pv.SendMode = c.way
		}
		if c.event != "" {
			pv.Event, pv.FromProposal, pv.EventPicked = c.event, false, true
		}
	}
	if pv := l.Publish; pv != nil {
		if c.draft != nil {
			pv.Draft, l.Draft = *c.draft, *c.draft
		}
		if c.taskOff != nil {
			pv.TaskOff = *c.taskOff
		}
	}
	l.AskVerdict()
}

// wish is whether r goes when the user chose nothing of it (design.md 3.3).
func (v *sendView) wish(r readmodel.SendRow) bool {
	pv := v.list.Publish
	can := r.Why == nil && !r.Memo && r.AllSeen() && !r.GivenUp
	switch {
	case r.Unasked, r.Kind == readmodel.SendRowLink:
		return false
	case pv != nil && (r.Kind == readmodel.SendRowPush || r.Kind == readmodel.SendRowPublish),
		r.Kind == readmodel.SendRowReview, r.Kind == readmodel.SendRowLine:
		return can && !v.warned(r)
	case pv != nil && r.Kind == readmodel.SendRowRequest && r.At >= 0 && r.Op == nil && pv.Reviewers[r.At].Source == readmodel.SourceAgent:
		return can && !pv.Draft
	}
	return v.first[r.Key]
}

// withPair puts in the other of the push and the pull request, which go together, with one
// the user put in; not one with a warning, or not read.
func (v *sendView) withPair(m *Model, of readmodel.SendRow) {
	if v.list.Publish == nil || of.Kind != readmodel.SendRowPush && of.Kind != readmodel.SendRowPublish {
		return
	}
	for _, r := range v.list.Rows {
		if (r.Kind == readmodel.SendRowPush || r.Kind == readmodel.SendRowPublish) && r.Key != of.Key && !v.warned(r) && v.cannot(m, r) == "" {
			m.picks().set(v.change, r, true, false)
		}
	}
}

// outWhy is why r, which the user put in, is out all the same.
func (v *sendView) outWhy(m *Model, r readmodel.SendRow) string {
	l := m.lang
	if why := v.mateWhy(m, r); why != "" {
		return why
	}
	switch {
	case v.list.Publish != nil:
		return tToSendNeedsPair.In(l)
	case r.NeedsReview:
		return tToSendNeedsReview.In(l)
	case r.Kind == readmodel.SendRowReview:
		return tToSendReviewEmpty.In(l)
	}
	return tToSendNeedsPush.In(l)
}

// before reports whether the list is of a change without a pull request.
func (v *sendView) before() bool {
	return v.list.Publish != nil || v.list.Number == 0 && v.list.Repo != ""
}

// theirs reports whether the list is of another person's pull request.
func (v *sendView) theirs(m *Model) bool {
	ov := v.overview(m)
	return v.list.Review != nil || ov != nil && isTheirs(ov.BoardItem)
}

// pushShown is the push of the list, whichever screen it is of.
type pushShown struct {
	pushOf
	head         termsafe.Text
	commits      []readmodel.PublishCommit
	runs         []readmodel.PushRun
	moreRuns     int
	unreviewed   int
	unreviewedOf string
	fix          *readmodel.RespondFix
	made         bool // the branch is on GitHub already
}

// pushed is the push the list has (nil: none).
func (v *sendView) pushed() *pushShown {
	if pv := v.list.Respond; pv != nil && pv.Push {
		return &pushShown{pushOf: pushOf{pv.GitHubOID, pv.LocalOID}, head: pv.Head, commits: pv.Commits, runs: pv.PushRuns,
			moreRuns: pv.MorePushRuns, unreviewed: pv.Unreviewed, unreviewedOf: pv.UnreviewedOf, fix: pv.Fix, made: true}
	}
	if pv := v.list.Publish; pv != nil {
		return &pushShown{pushOf: pushOf{v.list.PushFrom, pv.HeadOID}, head: pv.Head, commits: pv.Commits, runs: pv.PushRuns,
			moreRuns: pv.MorePushRuns, unreviewed: pv.Unreviewed, unreviewedOf: pv.UnreviewedOf, made: pv.RemoteHas}
	}
	return nil
}

// reply is the reply of r (nil: it has none).
func (v *sendView) reply(r readmodel.SendRow) *readmodel.RespondItem {
	switch {
	case !rowReply(r) || r.At < 0:
	case v.list.Respond != nil:
		return &v.list.Respond.Replies[r.At]
	case v.list.Review != nil:
		return &v.list.Review.Replies[r.At]
	}
	return nil
}

// draft is the text drafted on r's thread that r sends: a reply's, a line comment's, the
// review's body (nil: it has none).
func (v *sendView) draft(r readmodel.SendRow) *readmodel.SendItem {
	pv := v.list.Review
	if x := v.reply(r); x != nil {
		return &x.SendItem
	}
	switch {
	case pv == nil:
	case r.Kind == readmodel.SendRowLine && r.At >= 0:
		return &pv.Lines[r.At].SendItem
	case r.Kind == readmodel.SendRowReview && pv.Body != nil && r.Thread == pv.Body.ThreadID:
		return &pv.Body.SendItem
	}
	return nil
}

// hasText reports whether r's text can be edited, and dropped whether it can be thrown away.
func (v *sendView) hasText(r readmodel.SendRow) bool {
	switch r.Kind {
	case readmodel.SendRowEdit, readmodel.SendRowArtifact, readmodel.SendRowPublish:
		return true
	}
	return rowReply(r) || v.draft(r) != nil
}

func (v *sendView) dropped(r readmodel.SendRow) bool {
	return v.hasText(r) && r.Kind != readmodel.SendRowPublish
}

// reviewer is who r asks: whether it is a team, and whether they reviewed before.
func (v *sendView) reviewer(r readmodel.SendRow) (name string, team, before bool) {
	switch {
	case r.At < 0 || r.Kind != readmodel.SendRowRequest:
	case v.list.Respond != nil:
		x := v.list.Respond.Reviewers[r.At]
		return x.Login.String(), x.Team, x.State != ""
	case v.list.Publish != nil:
		x := v.list.Publish.Reviewers[r.At]
		return x.Name.String(), x.Team, false
	}
	return r.Name.String(), false, false
}

// kindShort is the review's kind in a word: one on its way to the pending review has none,
// for it is chosen on GitHub.
func (v *sendView) kindShort(l i18n.Lang) string {
	pv := v.list.Review
	switch {
	case pv.IsPending():
		return tToSendKindLater.In(l)
	case pv.Event == readmodel.ReviewApprove:
		return tToSendApprove.In(l)
	case pv.Event == readmodel.ReviewRequestChanges:
		return tToSendAskChange.In(l)
	}
	return tToSendCommentOnly.In(l)
}

// approves reports whether r is the review that approves the pull request at once.
func (v *sendView) approves(r readmodel.SendRow) bool {
	pv := v.list.Review
	return pv != nil && r.Kind == readmodel.SendRowReview && !r.Memo && !pv.IsPending() && pv.Event == readmodel.ReviewApprove
}

// reviewWhat is the row of the review in a line: its kind, and how long its body is.
func (v *sendView) reviewWhat(m *Model, r readmodel.SendRow) string {
	l := m.lang
	if v.list.Review == nil {
		return ""
	}
	var parts []string
	if !r.Memo {
		parts = append(parts, v.kindShort(l))
	}
	if x := v.draft(r); x != nil {
		n := len(strings.Split(strings.TrimRight(x.Body.String(), "\n"), "\n"))
		parts = append(parts, tToSendBodyLines.N(l, n, n))
	}
	return strings.Join(parts, tSep.In(l))
}

// reviewUnder are the lines under the row of the review: that its kind is the agent's own
// proposal and why, never hidden (review-tui spec), or what an agent recommends instead.
func (v *sendView) reviewUnder(m *Model, r readmodel.SendRow, w int) []string {
	l, pv := m.lang, v.list.Review
	if pv == nil || r.Memo {
		return nil
	}
	const pad = "     "
	var out []string
	if pv.AsTheAgentSays() {
		st := stDim
		if v.approves(r) {
			st = stWarn
		}
		out = append(out, st.Render(cut(pad+tToSendKindAgents.In(l), w)))
		for _, s := range asIsReason(l, pv.Proposal, max(w-len(pad), 1), maxAsIsReasonLines) {
			out = append(out, pad+s)
		}
	}
	warn, _ := proposalUnder(*pv, l)
	for _, s := range warn {
		out = append(out, stWarn.Render(cut(pad+s, w)))
	}
	if r.Offer {
		out = append(out, stDim.Render(cut(pad+tToSendReviewEmpty.In(l), w)))
	}
	return out
}

// reviewBody is what there is to read of the review: its kind, what an agent proposes and
// why, whole, then the body.
func (v *sendView) reviewBody(m *Model, r readmodel.SendRow, w int) rowText {
	l, pv := m.lang, v.list.Review
	b := rowText{counts: !v.drawn}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	if !r.Memo {
		if pv.IsPending() {
			add(hang(" "+tToSendKindOf.In(l)+"  "+tSendKindOnSubmit.In(l), w)...)
			add(wrap(tToSendInPending.In(l), " ", w)...)
		} else {
			s := " " + tToSendKindOf.In(l)
			for _, e := range []struct {
				event string
				word  i18n.Text
			}{{readmodel.ReviewComment, tToSendCommentOnly}, {readmodel.ReviewApprove, tToSendApprove}, {readmodel.ReviewRequestChanges, tToSendAskChange}} {
				word := e.word.In(l)
				if e.event == pv.Event {
					word = gl().New + " " + word
				}
				s += "  " + word
			}
			if how := tToSendKindHow.In(l); cellWidth(s)+2+cellWidth(how) <= w {
				add(s + "  " + how)
			} else {
				add(append(hang(s, w), cut("     "+how, w))...)
			}
		}
		switch p := pv.Proposal; {
		case pv.AsTheAgentSays():
			add(warnLines(hang(" "+tToSendKindAgents.In(l), w))...)
			for _, s := range asIsReason(l, p, max(w-1, 1), 1<<20) {
				add(" " + s)
			}
		case p.Used() && p.Event != "":
			if warn, plain := proposalUnder(*pv, l); len(warn) > 0 {
				add(warnLines(hang(" "+warn[0], w))...)
				for _, s := range plain {
					add(hang(" "+s, w)...)
				}
				break
			}
			says := tToSendAgentOther
			if p.Event == pv.Event && !pv.IsPending() {
				says = tToSendAgentSame
			}
			add(hang(" "+says.F(l, eventShort(l, p.Event)), w)...)
			for _, s := range asIsReason(l, p, max(w-1, 1), 1<<20) {
				add(" " + s)
			}
		}
	}
	add(v.draftBody(m, r, w)...)
	if !r.Memo && !pv.IsPending() {
		add(wrap(tToSendReviewFinal.In(l), " ", w)...)
	}
	return b
}

func eventShort(l i18n.Lang, event string) string {
	switch event {
	case readmodel.ReviewApprove:
		return tToSendApprove.In(l)
	case readmodel.ReviewRequestChanges:
		return tToSendAskChange.In(l)
	}
	return tToSendCommentOnly.In(l)
}

// draftBody is the text r sends, under its rule, after what of it GitHub does not show.
func (v *sendView) draftBody(m *Model, r readmodel.SendRow, w int) []string {
	l, x := m.lang, v.draft(r)
	word := tToSendTextRule
	if v.drawn {
		word = tToSendDrawnRule
	}
	if x == nil {
		return []string{rule(word.In(l), w), stDim.Render(cut(tPubNoBody.In(l), w))}
	}
	var out []string
	if len(x.Hidden) > 0 {
		out = warnLines(hang(" "+hiddenPartsWarn(l, textStrings(x.Hidden)), w))
	}
	return append(append(out, rule(word.In(l), w)), mdLinesWhole(m, x.Body, " ", w, !v.drawn)...)
}

// lineBody is a line comment: why an agent suggests withdrawing it, the lines it is on (full)
// and its text.
func (v *sendView) lineBody(m *Model, r readmodel.SendRow, w int, full bool) rowText {
	l := m.lang
	b := rowText{counts: !v.drawn}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	if s := r.Suggested; s != nil {
		add(warnLines(hang(" ⚠ "+tToSendSuggests.F(l, s.Reason.String()), w))...)
		add(stDim.Render(cut(" "+tToSendSuggestedBy.F(l, oneLine(s.SuggestedBy), ago(l, m.opt.Now(), s.At)), w)))
	}
	if r.NeedsReview {
		add(wrap(tToSendNeedsReview.In(l), " ", w)...)
	}
	if v.list.Review.IsPending() {
		add(wrap(tToSendInPending.In(l), " ", w)...)
	}
	if full {
		add(v.threadContext(m, r, w)...)
	}
	add(v.draftBody(m, r, w)...)
	return b
}

// publishBody is the pull request made: what changed since it was approved before, where it
// goes, as a draft or not, the task's link, then its title and body.
func (v *sendView) publishBody(m *Model, _ readmodel.SendRow, w int) rowText {
	l, pv := m.lang, v.list.Publish
	b := rowText{counts: !v.drawn}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	draft := tToSendNotDraft
	if pv.Draft {
		draft = tToSendAsDraft
	}
	add(hang(" "+oneLine(pv.Base)+" "+gl().LeftArrow+" "+oneLine(pv.Head)+tSep.In(l)+draft.In(l), w)...)
	switch {
	case pv.TaskLink != "" && pv.TaskOff:
		add(hang(" "+tToSendTaskOut.In(l), w)...)
	case pv.TaskLink != "":
		add(hang(" "+tToSendTaskIn.F(l, oneLine(termsafe.TextOf(pv.TaskLink))), w)...)
	case pv.TaskNote != "":
		add(stDim.Render(cut(" Asana  "+pv.TaskNote, w)))
	}
	if pv.Reapprove && len(pv.Changed) > 0 {
		add(rule(tPubChangedRule.In(l), w))
		for _, c := range pv.Changed {
			add(hang(" "+c.String(), w)...)
		}
	}
	word := tToSendTextRule
	if v.drawn {
		word = tToSendDrawnRule
	}
	add(rule(word.In(l), w))
	add(hangStyled(stHeader.Render, " "+oneLine(pv.Title), w)...)
	add("")
	body := pv.Body
	if pv.TaskLink != "" && !pv.TaskOff {
		body = pv.BodyWithTask
	}
	if strings.TrimSpace(body.String()) == "" {
		add(stDim.Render(cut(tPubNoBody.In(l), w)))
	} else {
		add(mdLinesWhole(m, body, " ", w, !v.drawn)...)
	}
	add(wrap(tToSendNotified.In(l), " ", w)...)
	return b
}

// sceneNotes are the warnings of the whole of the scene, under the rows.
func (v *sendView) sceneNotes(l i18n.Lang) []string {
	switch {
	case v.list.Respond != nil:
		return textStrings(v.list.Respond.Warnings)
	case v.list.Publish != nil:
		return textStrings(v.list.Publish.Warnings)
	case v.list.Review == nil:
		return nil
	}
	pv := v.list.Review
	out := textStrings(pv.Warnings)
	if s := proposalNote(*pv, l); s != "" {
		out = append(out, s)
	}
	switch {
	case pv.SubmitBlocked():
		out = append(out, i18n.Message(l, app.ErrPendingExists))
	case pv.LinesBlocked():
		out = append(out, i18n.Message(l, app.ErrLinesBlocked))
	}
	if pv.IsPending() && slices.ContainsFunc(v.list.Rows, func(r readmodel.SendRow) bool {
		x := v.reply(r)
		return r.Picked && (r.Kind == readmodel.SendRowResolve || x != nil && x.Resolve)
	}) {
		out = append(out, tSendNoteResolveNow.In(l))
	}
	return out
}

// toggleDraft is D: the reviewers an agent advised, and the user did not touch, follow it.
func (v *sendView) toggleDraft(m *Model) {
	pv := v.list.Publish
	if pv == nil {
		m.setStatus(tToSendNoDraft.In(m.lang))
		return
	}
	on := !pv.Draft
	v.choices.draft = &on
	v.settle(m)
	m.countToSend(v)
	if on {
		m.setStatus(tToSendDraftOn.In(m.lang))
		return
	}
	m.setStatus(tToSendDraftOff.In(m.lang))
}

// toggleTask is l: the Asana task's link at the body's end, or not.
func (v *sendView) toggleTask(m *Model) {
	pv := v.list.Publish
	switch {
	case pv == nil || pv.TaskLink == "":
		m.setStatus(tToSendNoTask.In(m.lang))
		return
	case pv.TaskOff:
		m.setStatus(tToSendTaskBack.In(m.lang))
	default:
		m.setStatus(tToSendTaskLeft.In(m.lang))
	}
	off := !pv.TaskOff
	v.choices.taskOff = &off
	v.settle(m)
}

// nextKind is v: only the user picks the kind of the review otherwise than it was proposed.
func (v *sendView) nextKind(m *Model) {
	pv := v.list.Review
	switch {
	case pv == nil:
		m.setStatus(tToSendNoKind.In(m.lang))
		return
	case pv.IsPending():
		m.setStatus(tSendKindPending.In(m.lang))
		return
	}
	v.choices.event, v.choices.eventOf = readmodel.NextEvent(pv.Event), pv.HeadOID
	v.settle(m)
	m.countToSend(v)
	m.setStatus(tSendKindIs.F(m.lang, eventText(m.lang, v.choices.event)))
}

// withdraw is w: the drafts an agent suggests withdrawing are, all of those the list shows,
// and what else was chosen stays as it was.
func (v *sendView) withdraw(m *Model) tea.Cmd {
	l, rv := m.lang, m.opt.Review
	if v.rereading() || v.marking {
		m.setStatus(tReadingAgain.In(l))
		return nil
	}
	var seen []review.SuggestionSeen
	if pv := v.list.Review; pv != nil {
		seen, _ = pv.SuggestionsSeen()
	}
	if len(seen) == 0 || rv == nil {
		m.setStatus(tSugNone.In(l))
		return nil
	}
	v.stale = true
	ctx, id, told := m.ctx, v.change, tSugSendDone.N(l, len(seen), len(seen))
	return m.track(func() tea.Msg {
		err := rv.TakeSuggestions(ctx, me, id, seen)
		if err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{status: told}
	})
}

// The words of the two scenes.
var (
	tToSendPublish = i18n.New("PR を出す", "open the PR")
	tToSendReview  = i18n.New("レビュー", "review")
	tToSendLine    = i18n.New("行コメント", "line comment")

	tToSendNoPRYet     = i18n.New("(PR はまだ)", "(no pull request yet)")
	tToSendNonePicked  = i18n.New("まだ何も選んでいません", "nothing is chosen yet")
	tToSendReadPublish = i18n.New("PR の題と本文を読んで space で入れると、push と一緒に送れます", "read the title and body and put them in with space: they go with the push")
	tToSendTogether    = i18n.New("push と PR は一緒に送ります", "the push and the pull request go together")
	tToSendNeedsPair   = i18n.New("push と PR は一緒に送ります。もう一方も読んで space で入れてください", "the push and the pull request go together: read the other one and put it in with space too")
	tToSendWithPR      = i18n.New("PR と一緒に送ります", "goes with the pull request")
	tToSendNotified    = i18n.New("PR を出すと、相手に知らせが届きます。", "Those who follow the repository are notified of the pull request.")
	tToSendNewBranch   = i18n.New("%[1]s → 新しいブランチ %[2]s", "%[1]s → new branch %[2]s")
	tToSendOldBranch   = i18n.New("%[1]s → ブランチ %[2]s", "%[1]s → branch %[2]s")
	tToSendTitleDraft  = i18n.New("%s ・ draft", "%s · draft")
	tToSendNotDraft    = i18n.New("draft にしない (D)", "not a draft (D)")
	tToSendAsDraft     = i18n.New("draft で出す (D)", "as a draft (D)")
	tToSendDraftOn     = i18n.New("draft で出します (触っていない agent の勧めは外しました)", "made as a draft (the agent's reviewers you did not touch are out)")
	tToSendDraftOff    = i18n.New("draft にしません", "not made as a draft")
	tToSendNoDraft     = i18n.New("draft を選べるのは、PR を出す前です", "a draft is chosen before the pull request is open")
	tToSendTaskIn      = i18n.New("Asana  %s (l で外す)", "Asana  %s (l leaves it out)")
	tToSendTaskOut     = i18n.New("Asana  リンクを付けません (l で戻す)", "Asana  no link (l puts it back)")
	tToSendTaskLeft    = i18n.New("Asana のリンクを外しました", "the Asana link is left out")
	tToSendTaskBack    = i18n.New("Asana のリンクを付けます", "the Asana link is put back")
	tToSendNoTask      = i18n.New("付ける Asana のリンクはありません", "there is no Asana link to put")
	tToSendMovedTask   = i18n.New("Asana のリンクは l です", "l puts the Asana link in or out")
	tToSendMovedAsk    = i18n.New("レビューの依頼は一覧の行になりました。j/k で選び、space で入れます", "the requests to review are rows now: j/k go to them, space puts one in")

	tToSendApprove     = i18n.New("承認", "approve")
	tToSendAskChange   = i18n.New("変更を求める", "request changes")
	tToSendCommentOnly = i18n.New("コメント", "comment")
	tToSendKindLater   = i18n.New("種類は GitHub で選ぶ", "kind chosen on GitHub")
	tToSendKindOf      = i18n.New("種類", "kind")
	tToSendKindHow     = i18n.New("v で変える", "v changes it")
	tToSendKindAgents  = i18n.New("種類も agent の案です", "the kind is the agent's proposal too")
	tToSendAgentSame   = i18n.New("agent の案も「%s」です", "the agent proposes \"%s\" too")
	tToSendAgentOther  = i18n.New("agent の案は「%s」です", "the agent proposes \"%s\"")
	tToSendBodyLines   = i18n.NewN("本文 %d 行", "body of %d line", "body of %d lines")
	tToSendReviewEmpty = i18n.New("本文か行コメントを 1 つ入れると送れます (v で承認も選べます)", "it goes with a body or a line comment (v also picks an approval)")
	tToSendNeedsReview = i18n.New("レビューの行と一緒に送ります", "goes with the row of the review")
	tToSendReviewFinal = i18n.New("行コメント・本文・種類は、1 つのレビューとして届きます。送ったレビューは取り消せません。", "The line comments, the body and the kind arrive as one review. A review sent cannot be taken back.")
	tToSendNoKind      = i18n.New("種類を選べるのは、ほかの人の PR のレビューです", "a kind is chosen for the review of another person's pull request")
	tToSendStackedAny  = i18n.NewN("%d 件は GitHub の下書きに積みます (相手にはまだ見えません) ・ p で「すぐ送る」に",
		"%d goes to your pending review on GitHub (nobody sees it yet) · p sends at once", "%d go to your pending review on GitHub (nobody sees them yet) · p sends at once")
	tToSendSuggests    = i18n.New("agent が取り下げを勧めています: %s", "an agent suggests withdrawing it: %s")
	tToSendSuggestedBy = i18n.New("%[1]s が提案 (%[2]s) ・ w でまとめて取り下げ", "suggested by %[1]s (%[2]s) · w withdraws all of them")

	tToSendMergeLater  = i18n.New("PR を出したあと", "once the pull request is open")
	tToSendMergeOthers = i18n.New("この PR はあなたのものではありません", "this pull request is not yours")
	tToSendTalksLocal  = i18n.New("ローカルのスレッド %d 件・agent との会話 (手元だけ)", "%d local threads and the talks with the agent (kept here)")
	tToSendTalksTheirs = i18n.New("質問だけのスレッド %d 件・agent との会話 (手元だけ)", "%d question threads and the talks with the agent (kept here)")
	tToSendArtsLater   = i18n.New("artifact の案 %d 件 (PR を出したあとに付けられます)", "%d artifact proposals (they can be put once the pull request is open)")

	tMergeNotYet = i18n.New("merge できるのは、PR を出したあとです", "it can be merged once the pull request is open")

	tToSendDoesDraft    = i18n.New("PR を draft で出す / 出さない", "open the pull request as a draft, or not")
	tToSendDoesTask     = i18n.New("Asana のリンクを付ける / 外す", "the Asana link in or out")
	tToSendDoesKind     = i18n.New("レビューの種類 (コメント → 承認 → 変更を求める)", "the review's kind (comment → approve → request changes)")
	tToSendDoesWithdraw = i18n.New("取り下げの提案をまとめて受ける", "withdraw all the drafts suggested for it")
	tToSendKeyDraft     = i18n.New("D draft", "D draft")
	tToSendKeyKind      = i18n.New("v レビューの種類", "v kind of review")
	tToSendKeyKindTiny  = i18n.New("v 種類", "v kind")
)
