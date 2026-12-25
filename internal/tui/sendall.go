package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The screen to send (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2 章, R6・R6-1b・R6-1c):
// one screen for another person's pull request (the review, PrepareReview) and one's own
// (the replies, PrepareRespond). On the left the list of what is sent, on the right the
// whole text of the row under the cursor, raw at first (m draws it): what an agent hid in a
// text is seen before approving. space・+・- put rows in and out on the screen only; the
// store's drafts change with the approval (y), in its transaction (app's settleDrafts).
// enter goes to the row's line on the diff (R6-2); H comes back here.

// sendAllView is the screen to send (a view, an mdView, a draftView and a busyView).
type sendAllView struct {
	confirmBase                           // (off: the list's scroll)
	rev         *readmodel.ReviewPreview  // another person's pull request
	resp        *readmodel.RespondPreview // one's own
	sel         int                       // the list's row under the cursor (rows)
	toff        int                       // the whole text's scroll
	// text: under a width of 100 the whole text is on show in place of the list (tab).
	text    bool
	drawn   bool // m: the texts drawn as GitHub shows them (raw at first)
	loading bool // read again (after e): y waits for the new values (#43)
	// kindBack: the kind went back to Comment as the agent's proposal changed (carryEvent);
	// said until v. yOnly: only y waits (holdAsIs), not the keys that change what is sent.
	kindBack, yOnly bool
	// cramped: the lines as last drawn do not show the kind of an APPROVE as proposed.
	cramped bool
	leaving bool // v or p was pressed on the agent's APPROVE: they wait no more
	// told is what w did, said once the screen is read again, that failed or not (suggested.go).
	told string
	// One's own pull request's: the unreviewed commits' diff (d) and the reviewer typed (a).
	showDiff bool
	diff     *readmodel.Diff
	diffErr  string
	add      *nameInput
}

// sendKind is what a row of the screen is.
type sendKind int

const (
	sendBody     sendKind = iota // the review's body (レビュー全体のコメント)
	sendConv                     // the conversation's comment of one's own pull request
	sendReply                    // a reply to a GitHub thread
	sendLine                     // a line comment of the review
	sendResolve                  // a thread resolved
	sendReviewer                 // someone asked to review
)

// sendRow is one row of the list: a pointer into the screen's values, so that space
// changes them.
type sendRow struct {
	kind sendKind
	send *readmodel.SendItem    // what item or resp has in common (nil: a reviewer)
	item *readmodel.ReviewItem  // the review's body or a line comment, or
	resp *readmodel.RespondItem // a reply, the conversation's comment or a resolve, or
	who  *readmodel.RespondReviewer
}

func itemRow(k sendKind, x *readmodel.ReviewItem) sendRow {
	return sendRow{kind: k, send: &x.SendItem, item: x}
}

func respRow(k sendKind, x *readmodel.RespondItem) sendRow {
	return sendRow{kind: k, send: &x.SendItem, resp: x}
}

// common is what the row's item has in common with the others (empty for a reviewer).
func (r sendRow) common() readmodel.SendItem {
	if r.send == nil {
		return readmodel.SendItem{}
	}
	return *r.send
}

func (r sendRow) selected() bool {
	if r.send != nil {
		return r.send.Selected
	}
	return r.who.Selected
}

func (r sendRow) set(on bool) {
	if r.send != nil {
		r.send.Selected = on
		return
	}
	r.who.Selected = on
}

// draft reports whether the row is a text to send (e writes it): not a resolve nor a
// reviewer.
func (r sendRow) draft() bool {
	return r.item != nil || (r.resp != nil && (r.kind == sendReply || r.kind == sendConv))
}

// resolvesToo: the reply's thread is resolved once the reply is sent (t).
func (r sendRow) resolvesToo() bool {
	return r.kind == sendReply && r.resp != nil && r.resp.Resolve
}

func (r sendRow) canSend() (bool, string) {
	if r.send != nil {
		return r.send.CanSend, r.send.Why.String()
	}
	return r.who.CanPick() && !r.who.Requested, r.who.Why.String()
}

// place is the row's place ("" for none): the line comment's or the reply's label.
func (r sendRow) place(l i18n.Lang) string {
	switch {
	case r.item != nil && r.kind == sendLine:
		return r.item.Label.String()
	case r.resp != nil && r.kind != sendConv:
		return r.resp.Label.String()
	case r.who != nil:
		s := r.who.Login.String()
		if r.who.State != "" && !r.who.Requested {
			s += " (" + reviewWord(l, r.who.State) + ")"
		}
		if mk := sourceMark(l, r.who.Source); mk != "" {
			s += "  " + mk
		}
		return s
	}
	return ""
}

// kindName is the row's name (design.md 4 章).
func (m *Model) kindName(k sendKind) string {
	switch k {
	case sendBody:
		return tKindBody.In(m.lang)
	case sendConv:
		return tKindConv.In(m.lang)
	case sendReply:
		return tKindReply.In(m.lang)
	case sendLine:
		return tKindLine.In(m.lang)
	case sendResolve:
		return tKindResolve.In(m.lang)
	}
	return tKindReviewer.In(m.lang)
}

// ghName is what the row is on GitHub (R6-1b): "" for a reviewer.
func (m *Model) ghName(k sendKind) string {
	switch k {
	case sendBody:
		return tGHBody.In(m.lang)
	case sendConv:
		return tGHConv.In(m.lang)
	case sendReply:
		return tGHReply.In(m.lang)
	case sendLine:
		return tGHLine.In(m.lang)
	case sendResolve:
		return tGHResolve.In(m.lang)
	}
	return ""
}

// rows are the list's rows: what is sent (the review's body first), then the local memos
// (shown as not sent; space puts one back).
func (s *sendAllView) rows() []sendRow {
	var all []sendRow
	if pv := s.rev; pv != nil {
		if pv.Body != nil {
			all = append(all, itemRow(sendBody, pv.Body))
		}
		for i := range pv.Replies {
			all = append(all, respRow(sendReply, &pv.Replies[i]))
		}
		for i := range pv.Lines {
			all = append(all, itemRow(sendLine, &pv.Lines[i]))
		}
		for i := range pv.Resolves {
			all = append(all, respRow(sendResolve, &pv.Resolves[i]))
		}
	}
	if pv := s.resp; pv != nil {
		for i := range pv.Replies {
			k := sendReply
			if pv.Replies[i].Kind == string(outbox.KindComment) {
				k = sendConv
			}
			all = append(all, respRow(k, &pv.Replies[i]))
		}
		for i := range pv.Resolves {
			all = append(all, respRow(sendResolve, &pv.Resolves[i]))
		}
		for i := range pv.Reviewers {
			all = append(all, sendRow{kind: sendReviewer, who: &pv.Reviewers[i]})
		}
	}
	var in, out []sendRow
	for _, r := range all {
		if r.common().Memo {
			out = append(out, r)
		} else {
			in = append(in, r)
		}
	}
	return append(in, out...)
}

// blocked is why row r cannot be put in now ("" when it can): it cannot be sent, or the
// way of sending leaves no room for it (the pending review's).
func (s *sendAllView) blocked(l i18n.Lang, r sendRow) string {
	if ok, why := r.canSend(); !ok {
		if r.who != nil && r.who.Requested {
			return tSendRequested.In(l)
		}
		return why
	}
	switch {
	case s.rev != nil && r.kind == sendLine && s.rev.LinesBlocked():
		return i18n.Message(l, app.ErrLinesBlocked)
	case s.rev != nil && r.kind == sendBody && s.rev.BodyBlocked():
		return s.rev.BodyWhy()
	case s.resp != nil && r.resp != nil && s.resp.BlockedBody(*r.resp):
		return s.resp.BodyWhy()
	}
	return ""
}

// changeID is the screen's change.
func (s *sendAllView) changeID() string {
	if s.rev != nil {
		return s.rev.ChangeID
	}
	return s.resp.ChangeID
}

func (s *sendAllView) reapprove() bool {
	if s.rev != nil {
		return s.rev.Reapprove
	}
	return s.resp.Reapprove
}

func (s *sendAllView) pending() bool {
	if s.rev != nil {
		return s.rev.IsPending()
	}
	return s.resp.IsPending()
}

// showsMD: the texts drawn, and not the unreviewed diff in their place.
func (ss *sendAllView) showsMD(*Model) bool { return ss.drawn && !ss.showDiff }

// drafted reads the screen again with the draft saved from its input (e).
func (ss *sendAllView) drafted(m *Model) tea.Cmd { return ss.again(m, "") }

// again reads the screen again (prepare).
func (ss *sendAllView) again(m *Model, note string) tea.Cmd {
	if ss.rev != nil {
		return m.prepareReview(ss.rev.Reapprove, note)
	}
	return m.prepareRespond(ss.resp.Reapprove, note)
}

func (ss *sendAllView) title(m *Model) string {
	pr := ""
	if pv := ss.rev; pv != nil {
		pr = pv.Repo.String() + " " + theirsLabel(pv.Number, pv.Author, pv.Title)
	} else {
		pr = ss.resp.Repo.String() + " PR #" + itoa(ss.resp.Number)
		if m.ov != nil && m.ov.ID == ss.resp.ChangeID && m.ov.PR != nil && m.ov.PR.Title != "" {
			pr += " " + oneLine(m.ov.PR.Title)
		}
	}
	if ss.reapprove() {
		return tSendTitleAgain.F(m.lang, pr)
	}
	return tSendTitleReview.F(m.lang, pr)
}

func (ss *sendAllView) keys(m *Model) string {
	l := m.lang
	if ss.add != nil {
		return tAddNameKeys.In(l)
	}
	if ss.showDiff {
		return tSendKeysDiff.In(l)
	}
	// design-screens.md 2.6: + all, - none, a reviewer, enter its line, m, ctrl+d/u, t
	// resolve too, d unreviewed and tab (narrow) are in ?.
	items := []i18n.Text{tSendKeysY}
	if ss.pending() {
		items[0] = tSendKeysYStack
	}
	if ss.suggested() {
		items = append(items, tSendKeysPick, tSugKeyAll) // (p is in ?)
	} else {
		items = append(items, tSendKeysPick, tSendKeysWay)
	}
	switch {
	case ss.rev != nil && !ss.pending():
		items = append(items, tSendKeysKind)
	case ss.resp != nil:
		items = append(items, tKeyEditIt)
	}
	return hintJoin(l, append(items, tKeyCancel)...)
}

func (*sendAllView) help(m *Model) []string { return helpOf(m, tSendAllHelp) }

// header are the lines above the list and the text: the lead, the way of sending, the kind,
// the push. The reason of an APPROVE sent as proposed takes at most reason lines.
func (ss *sendAllView) header(m *Model, w, reason int) []string {
	l := m.lang
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	out := []string{" " + tSendLead.In(l)}
	if pv := ss.resp; pv != nil {
		if s := m.autoSendNote(pv.ChangeID); s != "" {
			out = append(out, stWarn.Render(cut(" "+s, w)))
		}
	}
	pendingLine := func(p *readmodel.RespondPending, tail i18n.Text) string {
		switch {
		case p == nil:
			return tSendPendingNone.In(l)
		case p.CommitOID != "":
			return tSendPendingAtOf.F(l, p.Comments, shortOID(p.CommitOID), tail.In(l))
		}
		return tSendPendingAt.F(l, p.Comments, tail.In(l))
	}
	if pv := ss.rev; pv != nil {
		mark := func(s string, proposed bool) string {
			if proposed {
				return s + "   " + tProposalMark.In(l)
			}
			return s
		}
		if pv.IsPending() {
			out = append(out, label(tSendWay.In(l), mark(tSendWayPending.In(l), sendModeProposed(*pv))))
			out = append(out, label("", pendingLine(pv.PendingReview, tSendPendingAdd)), label(tPubKind.In(l), tSendKindOnSubmit.In(l)))
		} else {
			out = append(out, label(tSendWay.In(l), mark(tSendWayNow.In(l), sendModeProposed(*pv))))
			kind := mark("◉ "+eventText(l, pv.Event), eventProposed(*pv))
			if pv.AsProposed() {
				out = append(out, label(tPubKind.In(l), stWarn.Render(kind)+tSendKindToggle.In(l)),
					label("", stWarn.Render(cut(tProposalAsIs.In(l), max(w-12, 1)))))
				for _, s := range asIsReason(l, pv.Proposal, max(w-12, 1), reason) {
					out = append(out, label("", s))
				}
				return out
			}
			out = append(out, label(tPubKind.In(l), kind+tSendKindToggle.In(l)))
			if ss.kindBack {
				out = append(out, label("", stWarn.Render(cut("⚠ "+tProposalKindBack.In(l), max(w-12, 1)))))
			}
		}
		warn, plain := proposalUnder(*pv, m.lang)
		for _, s := range warn {
			out = append(out, label("", stWarn.Render(cut(s, max(w-12, 1)))))
		}
		for _, s := range plain {
			out = append(out, label("", cut(s, max(w-12, 1))))
		}
		return out
	}
	pv := ss.resp
	out = append(out, label("GitHub", tSendAs.F(l, pv.Viewer)))
	if pv.IsPending() {
		pr := pendingLine(pv.PendingReview, tSendPendingAddSubmit)
		out = append(out, label(tSendWay.In(l), tSendWayPending.In(l)), label("", pr))
	} else {
		out = append(out, label(tSendWay.In(l), tSendWayNow.In(l)))
	}
	if pv.Push {
		out = append(out, label("push", tSendPush.N(l, len(pv.Commits), pv.Head, shortOID(pv.GitHubOID), shortOID(pv.LocalOID), len(pv.Commits))))
		for _, c := range pv.Commits {
			if c.Unreviewed {
				out = append(out, stWarn.Render(cut("   ⚠ "+shortOID(c.OID)+"  "+oneLine(c.Subject)+tPubUnrevCommit.In(l), w)))
				continue
			}
			out = append(out, cut("     "+shortOID(c.OID)+"  "+oneLine(c.Subject), w))
		}
		out = append(out, pushRunLines(l, pv.PushRuns, pv.MorePushRuns, w)...)
		out = append(out, m.fixLines(pv.Fix, w)...)
	} else {
		out = append(out, label("push", tSendNoPush.F(l, shortOID(pv.LocalOID))))
	}
	return out
}

// fixLines are the accepted fix's (@f) lines under the push (design-send.md 2.3, R6-1c):
// its worktree and branch, the files it changes, the changes not committed, and the agent's
// word (not checked). The marks (⚠) are the first warnings; d shows its diff.
func (m *Model) fixLines(f *readmodel.RespondFix, w int) []string {
	if f == nil {
		return nil
	}
	l := m.lang
	out := []string{cut("   "+tSendFixFrom.F(l, oneLine(f.Worktree), f.Branch, shortOID(f.HeadOID), shortOID(f.OID)), w)}
	n := 0
	for _, x := range f.Files {
		if n == sendFixFilesShown {
			out = append(out, stDim.Render(cut("     "+tSendFixMoreFiles.N(l, len(f.Files)-n, len(f.Files)-n), w)))
			break
		}
		n++
		s := "     " + fit(termsafe.Visible(x.Status), 2) + " " + oneLine(x.Path) + "  +" + itoa(x.Added) + " −" + itoa(x.Deleted)
		if x.Binary {
			s = "     " + fit(termsafe.Visible(x.Status), 2) + " " + oneLine(x.Path) + "  " + tSendFixBinary.In(l)
		}
		out = append(out, cut(s, w))
	}
	if f.Dirty {
		out = append(out, stWarn.Render(cut("   ⚠ "+i18n.Message(l, review.ErrFixDirty), w)))
	}
	if f.Unchecked != "" {
		out = append(out, stWarn.Render(cut("   ⚠ "+oneLine(f.Unchecked), w)))
	}
	if f.Note != "" {
		out = append(out, cut("   "+tSendFixWord.F(l, oneLine(f.Note)), w))
	}
	return append(out, stDim.Render(cut("   "+tSendFixDiff.In(l), w)))
}

// sendFixFilesShown is how many of a fix's files the header lists.
const sendFixFilesShown = 8

var (
	tSendFixFrom = i18n.New("@f の修正: %s (%s) ・ %s → %s ・ 手元のブランチは動かしません",
		"the fix (@f): %s (%s), %s → %s; the local branch is not moved")
	tSendFixMoreFiles = i18n.NewN("ほか %d ファイル", "%d more file", "%d more files")
	tSendFixBinary    = i18n.New("2 進", "binary")
	tSendFixWord      = i18n.New("agent の申告 (yugao は確かめていません)「%s」", "the agent's word (not checked by yugao): %s")
	tSendFixDiff      = i18n.New("d で修正の差分の全文", "d shows the fix's whole diff")
)

// who is the row's writer as the list says it.
func (m *Model) sendWho(r sendRow) string {
	switch {
	case r.who != nil || r.kind == sendResolve:
		return tSendYou.In(m.lang)
	case r.common().AuthorKind == "agent" && r.common().Proposal:
		return tSendAgent.In(m.lang)
	case r.common().AuthorKind == "agent":
		return tSendAgentYou.In(m.lang)
	}
	return tSendYou.In(m.lang)
}

// listLines are the list's lines, and the lines of the cursor's row [cur, end). With tall,
// a comment to send takes 2 lines (#206): its box, kind and place, then dim who wrote it,
// its size and its warning mark.
func (ss *sendAllView) listLines(m *Model, w int, tall bool) ([]string, int, int) {
	rows := ss.rows()
	ss.sel = max(min(ss.sel, len(rows)-1), 0)
	var out []string
	cur, end := 0, 1
	in, picked := 0, 0
	for _, r := range rows {
		if !r.common().Memo && r.who == nil {
			in++
			if r.selected() {
				picked++
			}
		}
	}
	out = append(out, rule(tSendSection.F(m.lang, picked, in), w))
	stripe := false // every second row is on the other ground (rowlist.go)
	line := func(i int, r sendRow) {
		box := check(r.selected())
		if ss.blocked(m.lang, r) != "" {
			box = "[-]"
		}
		place := r.place(m.lang)
		if place == "" && r.who == nil {
			place = tSendNoLine.In(m.lang)
		}
		size := "-"
		if b := r.common().Body; b != "" {
			size = tSendLines.F(m.lang, strings.Count(b.String(), "\n")+1)
		}
		if r.who != nil {
			size = ""
		}
		mark := ""
		if len(r.common().Hidden) > 0 {
			mark = "⚠"
		}
		left := " " + box + " " + m.kindName(r.kind) + "  " + place
		// t's choice is kept when a long place is cut.
		also := ""
		if r.resolvesToo() {
			also = tSep.In(m.lang) + tGhResolveToo.In(m.lang)
		}
		item := itemLines{next: stripe}
		stripe = !stripe
		if tall {
			head := cut(cut(left, max(w-cellWidth(also), 1))+also, w)
			if i != ss.sel && (ss.blocked(m.lang, r) != "" || r.common().Proposal && !r.selected()) {
				head = stDim.Render(head)
			}
			who := m.sendWho(r)
			if mark != "" {
				who = mark + " " + who
			}
			second := metaLine("       ", w, who, size)
			if r.suggestion() != nil {
				word := cut("       ⚠ "+tSugWord.In(m.lang), w)
				second = stWarn.Render(word) + metaLine(" "+gl().Dot+" ", max(w-cellWidth(word), 0), who, size)
			}
			item.add(head, second)
		} else {
			who := m.sendWho(r)
			if r.suggestion() != nil {
				who = "⚠ " + tSugWord.In(m.lang) // (in the writer's place)
			}
			right := mark + " " + who + " " + size
			if also != "" {
				left = cut(left, max(w-cellWidth(right)-cellWidth(also)-1, 1)) + also
			}
			s := spread(left, right, w)
			if i != ss.sel && (ss.blocked(m.lang, r) != "" || r.common().Proposal && !r.selected()) {
				s = stDim.Render(s)
			} else if word := "⚠ " + tSugWord.In(m.lang); r.suggestion() != nil {
				if at := strings.LastIndex(s, word); at >= 0 { // (cut away: no color)
					s = s[:at] + stWarn.Render(word) + s[at+len(word):]
				}
			}
			item.add(s)
		}
		if i == ss.sel {
			cur, end = len(out), len(out)+len(item.lines)
			off := 0
			out = append(out, item.view(&off, 0, len(item.lines), w)...)
			return
		}
		out = append(out, item.draw(0, len(item.lines), w, 0, 0)...)
	}
	memo := 0
	for i, r := range rows {
		if r.common().Memo {
			memo++
			continue
		}
		if r.who == nil {
			line(i, r)
		}
	}
	if in == 0 {
		out = append(out, stDim.Render("   "+tSendNone.In(m.lang)))
	}
	if pv := ss.resp; pv != nil {
		// Who is asked to review (design.md 9.2), as the screen asked them before.
		n := pickedCount(pv.Reviewers, func(r readmodel.RespondReviewer) bool { return r.Selected })
		out = append(out, rule(tSendReviewers.F(m.lang, n), w))
		for i, r := range rows {
			if r.who == nil {
				continue
			}
			x := r.who
			why := x.Why.String()
			if x.Requested {
				why = tSendRequestedRow.In(m.lang)
			} else if x.State != "" && x.Left > 0 {
				why = tSendLeftOut.N(m.lang, x.Left, x.Left)
			}
			name := x.Login.String()
			if x.State != "" && !x.Requested {
				name += " (" + reviewWord(m.lang, x.State) + ")"
			}
			if i == ss.sel {
				cur, end = len(out), len(out)+1
			}
			out = append(out, reviewerLine(m.lang, name, x.Source, x.Team, x.Selected, x.CanPick() && !x.Requested, why, i == ss.sel, w))
		}
		if len(pv.Reviewers) == 0 {
			out = append(out, stDim.Render("   "+tSendNoReviewers.In(m.lang)))
		}
		if ss.add != nil {
			// The a line is kept in sight (the keys typed go to it).
			cur = len(out)
			out = append(out, ss.add.lines(m.lang, w)...)
			end = len(out)
		}
	}
	out = append(out, rule(tSendOutSection.In(m.lang), w))
	lineMemos := 0
	if ss.resp != nil {
		lineMemos = ss.resp.LineMemos
	}
	if memo > 0 {
		out = append(out, stDim.Render(cut("  "+tSendOutCounts.F(m.lang, memo), w)))
		for i, r := range rows {
			if r.common().Memo {
				line(i, r)
			}
		}
	}
	if lineMemos > 0 {
		out = append(out, stDim.Render(cut("  "+tSendLineMemos.F(m.lang, lineMemos), w)))
	}
	if memo == 0 && lineMemos == 0 {
		out = append(out, stDim.Render(tPubNone.In(m.lang)))
	}
	return out, cur, end
}

// noteLines are the screen's warnings under the list and the text, across the screen.
func (ss *sendAllView) noteLines(m *Model, w int) []string {
	var out []string
	for _, n := range ss.notes(m) {
		out = append(out, wrap(stWarn.Render("⚠ "+n), " ", w)...)
	}
	return out
}

// notes are the screen's warnings.
func (ss *sendAllView) notes(m *Model) []string {
	l := m.lang
	if pv := ss.rev; pv != nil {
		notes := textStrings(pv.Warnings)
		if n := proposalNote(*pv, l); n != "" {
			notes = append(notes, n)
		}
		nr, nx := pv.PickedThreads()
		if pv.IsPending() && nx > 0 {
			notes = append(notes, tSendNoteResolveNow.In(l))
		}
		if !pv.HasReview() && nr+nx > 0 && !pv.IsPending() && pv.Event == readmodel.ReviewComment {
			notes = append(notes, tSendNoteNoReview.In(l))
		}
		switch {
		case pv.SubmitBlocked():
			notes = append(notes, i18n.Message(l, app.ErrPendingExists))
		case pv.LinesBlocked():
			notes = append(notes, i18n.Message(l, app.ErrLinesBlocked))
		}
		if pv.IsPending() {
			notes = append(notes, tSendNoteUnseen.In(l))
		} else if pv.Event == readmodel.ReviewApprove || pv.Event == readmodel.ReviewRequestChanges {
			notes = append(notes, tSendNoteFinal.F(l, eventText(l, pv.Event)))
		}
		if n, _ := pv.Picked(); n > outbox.MaxReviewLines {
			notes = append(notes, tSendNoteNow.F(l, i18n.Message(l, outbox.ErrTooManyLines), n))
		}
		return notes
	}
	pv := ss.resp
	notes := textStrings(pv.Warnings)
	if pv.SubmitBlocked() {
		notes = append(notes, i18n.Message(l, app.ErrPendingExists))
	}
	if pv.IsPending() {
		notes = append(notes, tSendNoteRespPending.In(l))
	}
	if why := pv.BodyWhy(); why != "" && hasConversation(*pv) {
		notes = append(notes, why)
	}
	notes = append(notes, readmodel.RespondNotes(pv.Unreviewed)...)
	if n := pv.Ops(); n > outbox.MaxRespondOps {
		notes = append(notes, tSendNoteNow.F(l, i18n.Message(l, outbox.ErrTooManyOps), n))
	}
	return notes
}

// textLines are the whole text of the row under the cursor in h lines of w cells: its
// head, then the text from toff with a scroll bar on its right.
func (ss *sendAllView) textLines(m *Model, w, h int) []string {
	rows := ss.rows()
	if len(rows) == 0 {
		return nil
	}
	r := rows[min(ss.sel, len(rows)-1)]
	head := []string{spread(" "+m.kindName(r.kind)+" "+r.place(m.lang), tSendNth.F(m.lang, ss.sel+1, len(rows))+" ", w)}
	switch {
	case r.common().Memo:
		head = append(head, stDim.Render(cut(" "+tSendMemo.In(m.lang), w)))
	case r.common().AuthorKind == "agent" && r.common().Proposal:
		head = append(head, stWarn.Render(cut(" "+tSendWhoProposal.In(m.lang), w)))
	case r.common().AuthorKind == "agent":
		head = append(head, cut(" "+tSendWhoTaken.In(m.lang), w))
	case r.draft():
		head = append(head, cut(" "+tSendWhoYou.In(m.lang), w))
	}
	sugAt := len(head) // where why withdrawing it is suggested goes
	if why := ss.blocked(m.lang, r); why != "" {
		head = append(head, stDim.Render(cut(" [-] "+why, w)))
	}
	if r.resolvesToo() {
		head = append(head, wrap(stDim.Render(tGHReplyDone.In(m.lang)), " ", w)...)
	} else if g := m.ghName(r.kind); g != "" {
		head = append(head, stDim.Render(cut(" "+g, w)))
	}
	if ss.rev != nil && r.kind == sendLine {
		head = append(head, stDim.Render(cut(" "+tSendPlace.F(m.lang, shortOID(ss.rev.HeadOID)), w)))
	}
	if hid := r.common().Hidden; len(hid) > 0 {
		head = append(head, wrap(stWarn.Render(hiddenPartsWarn(m.lang, textStrings(hid))), " ", w)...)
	}
	if r.kind == sendResolve {
		return append(head, cut(" "+tSendResolveText.In(m.lang), w))
	}
	if r.who != nil {
		return append(head, cut(" "+tSendReviewerText.In(m.lang), w))
	}
	shown := tSendRaw.In(m.lang)
	if ss.drawn {
		shown = tSendDrawn.In(m.lang)
	}
	body := mdLinesWhole(m, r.common().Body, " ", max(w-2, 10), !ss.drawn)
	// (3 lines of the text stay: the reason gives way first)
	head = slices.Insert(head, sugAt, m.suggestionLines(r, w, h-len(head)-2-min(len(body), 3))...)
	room := max(h-len(head)-2, 1)
	ss.toff = max(min(ss.toff, len(body)-room), 0)
	end := min(ss.toff+room, len(body))
	head = append(head, rule(tSendText.In(m.lang)+" "+gl().Rule+" "+shown+" "+gl().Rule+" "+tSendTextRange.F(m.lang, min(ss.toff+1, len(body)), end, len(body)), w))
	// The bar: where the lines on show are among all of them.
	thumbFrom, thumbTo := 0, room
	if len(body) > room {
		thumbFrom = ss.toff * room / len(body)
		thumbTo = max(end*room/len(body), thumbFrom+1)
	}
	for i := 0; i < room; i++ {
		l := ""
		if ss.toff+i < end {
			l = body[ss.toff+i]
		}
		bar := " "
		if len(body) > room {
			bar = stDim.Render(gl().Sep)
			if i >= thumbFrom && i < thumbTo {
				bar = gl().Block
			}
		}
		head = append(head, fitStyled(l, w-1)+bar)
	}
	if more := len(body) - end; more > 0 {
		head = append(head, stDim.Render(cut(" "+tSendMore.F(m.lang, more), w)))
	}
	return head
}

// fitStyled is s (which may carry styles) cut or padded to w cells.
func fitStyled(s string, w int) string {
	if cellWidth(s) > w {
		return truncCells(s, w, gl().Ellipsis)
	}
	return s + strings.Repeat(" ", w-cellWidth(s))
}

func (ss *sendAllView) lines(m *Model, w, room int) []string {
	head := ss.header(m, w, maxAsIsReasonLines)
	if ss.showDiff && ss.resp != nil {
		from := ss.resp.UnreviewedOf
		if ss.resp.Fix != nil {
			from = ss.resp.Fix.HeadOID // the fix's diff, over the head it was asked on
		}
		return scrolled(append(head, unreviewedLines(m.lang, from, ss.diff, ss.diffErr, w)...), &ss.off, room)
	}
	notes := ss.noteLines(m, w)
	least := 3 // lines of the list
	most := room / 3
	ss.cramped = false
	if ss.asProposed() {
		// On a low screen the reason gives way before the notes under the list.
		for _, n := range []int{1, 0} {
			if len(head)+len(notes)+least > room {
				head = ss.header(m, w, n)
			}
		}
		most = max(most, room-len(head)-least)
	}
	if len(notes) > most {
		notes = append(notes[:max(most-1, 0)], stWarn.Render(" ⚠ "+gl().Ellipsis))
	}
	if ss.asProposed() {
		// Then the lead and the way of sending: the kind and that it is the agent's stay.
		for range 2 {
			if len(head)+len(notes)+least > room {
				head = head[1:]
			}
		}
		if len(head)+len(notes)+least > room {
			least = 1
		}
		kind := "◉ " + eventText(m.lang, ss.rev.Event) + "   " + tProposalMark.In(m.lang)
		ss.cramped = len(head)+len(notes)+least > room || w < 12+cellWidth(kind)
	}
	h := max(room-len(head)-len(notes), least)
	if w < navWide {
		var body []string
		if ss.text {
			body = ss.textLines(m, w, h)
		} else {
			list, cur, end := ss.listLines(m, w, tallRows(h))
			ss.off = scrollSpan(ss.off, cur, end, h, len(list))
			body = list[ss.off:min(ss.off+h, len(list))]
		}
		for len(body) < h {
			body = append(body, "")
		}
		return append(append(head, body...), notes...)
	}
	lw := w * 11 / 20
	rw := w - lw - 3
	list, cur, end := ss.listLines(m, lw, tallRows(h))
	ss.off = scrollSpan(ss.off, cur, end, h, len(list))
	left := list[ss.off:min(ss.off+h, len(list))]
	right := ss.textLines(m, rw, h)
	out := head
	for i := 0; i < h; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, fitStyled(l, lw)+stDim.Render(" "+gl().Sep+" ")+r)
	}
	return append(out, notes...)
}

// grabbing: a name is being typed on the a line.
func (ss *sendAllView) grabbing() bool { return ss.add != nil && !ss.busy }

// grab takes the keys while a name is typed on the a line.
func (ss *sendAllView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !ss.grabbing() {
		return nil, false
	}
	return ss.key(m, k.String()), true
}

func (ss *sendAllView) key(m *Model, s string) tea.Cmd {
	if ss.busy {
		return nil
	}
	l := m.lang
	if ss.add != nil {
		return m.nameKey(&ss.add, s, ss.resp.ChangeID, true, func(n review.ReviewerName) (bool, string) {
			for i := range ss.resp.Reviewers {
				r := &ss.resp.Reviewers[i]
				if r.Team != n.Team || !strings.EqualFold(r.Login.String(), n.Name) {
					continue
				}
				switch {
				case r.Requested:
					return true, tSendRequestedName.F(l, r.Login.String())
				case !r.CanPick():
					return true, tPubNameCannot.F(l, r.Why.String())
				}
				r.Selected = true
				return true, ""
			}
			return false, ""
		})
	}
	held := []string{"y", "space", " ", "t", "-", "+", "a", "v", "p", "w"}
	// v and p leave the agent's APPROVE: swallowed, the next y would send it to one who
	// thinks to have left it. Once one was taken so are those after it (v twice is Comment).
	picks := s == "v" || s == "p"
	ss.leaving = ss.leaving || picks && ss.asProposed()
	switch {
	case ss.asProposed() && ss.yOnly, picks && ss.leaving:
		held = []string{"y"}
	case ss.yOnly:
		held = nil
	}
	if m.confirmHeld(s, held...) {
		return nil // opened from outside a moment ago (remote_keys.go), or holdAsIs
	}
	rows := ss.rows()
	room := m.room(ss.keys(m))
	switch s {
	case "esc", "q":
		if ss.showDiff {
			ss.showDiff, ss.off = false, 0
			return nil
		}
		m.drop(ss)
		m.sendKept = nil
		m.setStatus(tCancelled.In(l))
	case "j", "down":
		if ss.showDiff {
			ss.off++
			return nil
		}
		if ss.sel < len(rows)-1 {
			ss.sel, ss.toff = ss.sel+1, 0
		}
	case "k", "up":
		if ss.showDiff {
			ss.off = max(ss.off-1, 0)
			return nil
		}
		if ss.sel > 0 {
			ss.sel, ss.toff = ss.sel-1, 0
		}
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		step := pageStep(room, s)
		if ss.showDiff {
			ss.off = max(ss.off+step, 0)
			return nil
		}
		ss.toff = max(ss.toff+step, 0)
	case "tab":
		ss.text = !ss.text
	case "m":
		ss.drawn = !ss.drawn
	case "p":
		// The way of sending, for this approval only (design-pending.md 1 章).
		if ss.rev != nil {
			if ss.rev.IsPending() {
				ss.rev.SendMode = readmodel.SendSubmit
				m.setStatus(tSendNowKind.In(l))
				ss.holdAsIs(m)
				return nil
			}
			ss.rev.SendMode = readmodel.SendPending
			ss.rev.UnpickBlocked()
		} else {
			if ss.resp.IsPending() {
				ss.resp.SendMode = readmodel.SendSubmit
				m.setStatus(tSendNow.In(l))
				return nil
			}
			ss.resp.SendMode = readmodel.SendPending
			ss.resp.UnpickBlocked()
		}
		m.setStatus(tSendStack.In(l))
	case "v":
		// Only the user picks the kind of the review (design-review.md 2 章).
		if ss.rev == nil {
			return nil
		}
		if ss.rev.IsPending() {
			m.setStatus(tSendKindPending.In(l))
			return nil
		}
		ss.rev.Event, ss.rev.FromProposal, ss.kindBack = readmodel.NextEvent(ss.rev.Event), false, false
		m.setStatus(tSendKindIs.F(l, eventText(l, ss.rev.Event)))
	case "x":
		if ss.rev != nil {
			m.setStatus(tSendMovedResolve.In(l)) // (what t is, before)
		}
	case "t":
		if len(rows) == 0 || ss.rev == nil {
			return nil
		}
		r := rows[ss.sel]
		switch {
		case r.kind != sendReply || !r.resp.CanSend:
			m.setStatus(tSendResolveWhere.In(l))
		case !r.resp.Mine:
			m.setStatus(i18n.Message(l, review.ErrNotStarter))
		case !r.resp.CanResolve:
			m.setStatus(tSendCannotResolve.In(l))
		default:
			r.resp.Resolve = !r.resp.Resolve
		}
	case "space", " ":
		if len(rows) == 0 {
			return nil
		}
		r := rows[ss.sel]
		if why := ss.blocked(l, r); why != "" && !r.selected() {
			m.setStatus(why)
			return nil
		}
		r.set(!r.selected())
	case "+":
		// Everything that may go in, the memos too, but an agent's proposal (one at a time
		// with space, decision 5; design-send.md 2.1).
		for _, r := range rows {
			if r.who == nil && !r.common().Proposal && ss.blocked(l, r) == "" {
				r.set(true)
			}
		}
		m.setStatus(tSendAllIn.In(m.lang))
	case "-":
		for _, r := range rows {
			if r.who == nil {
				r.set(false)
			}
		}
		m.setStatus(tSendAllOut.In(m.lang))
	case "a":
		if ss.resp != nil && !ss.showDiff {
			ss.add = &nameInput{}
		}
	case "d":
		if ss.resp == nil {
			return nil
		}
		if ss.resp.Fix != nil {
			// The accepted fix's diff (what the push sends over the head it was asked on).
			ss.showDiff, ss.off = !ss.showDiff, 0
			if ss.showDiff && ss.diff == nil {
				of, p := ss.diffOf(), m.opt.Publish
				return func() tea.Msg {
					d, err := p.FixDiff(m.ctx, of.change)
					return respDiffMsg{change: of.change, Reply: late.Of(of, diffRead{d: d, err: err})}
				}
			}
			return nil
		}
		if ss.resp.Unreviewed == 0 && !ss.showDiff {
			m.setStatus(tPubNoUnreviewed.In(l))
			return nil
		}
		ss.showDiff, ss.off = !ss.showDiff, 0
		if ss.showDiff && ss.diff == nil {
			of, p := ss.diffOf(), m.opt.Publish
			return func() tea.Msg {
				d, err := p.UnreviewedDiff(m.ctx, of.change, of.base)
				return respDiffMsg{change: of.change, Reply: late.Of(of, diffRead{d: d, err: err})}
			}
		}
	case "e":
		if len(rows) == 0 || !rows[ss.sel].draft() {
			m.setStatus(tSendEditWhere.In(l))
			return nil
		}
		r := rows[ss.sel]
		return m.openInput(inputState{kind: inGHReply, thread: r.common().ThreadID, title: m.kindName(r.kind) + " (" + r.place(l) + ")",
			initial: r.common().Body.String(), header: tSendDraftHeader.In(l)})
	case "enter":
		if len(rows) == 0 {
			return nil
		}
		return ss.jump(m, rows[ss.sel])
	case "w":
		return ss.withdraw(m)
	case "y":
		if !slices.Contains(held, "y") {
			// The wait was y's alone, for the agent's APPROVE the user left since (yOnly):
			// no key waits for it any more, nor does the frame's y.
			delete(m.waits, ss)
		}
		return m.confirmYes(ss)
	}
	return nil
}

func (ss *sendAllView) asProposed() bool { return ss.rev != nil && ss.rev.AsProposed() }

// holdAsIs makes y wait remoteWaitY (holdY) from when an APPROVE as the agent proposed it
// is on show (openspec/changes/archive/2026-12-23-approve-proposal design.md 4・7 章): opened, read again, or
// sent at once after p. The other keys wait only when the screen is held for more.
func (ss *sendAllView) holdAsIs(m *Model) {
	if !ss.asProposed() {
		return
	}
	till, held := m.waits[ss]
	ss.yOnly = ss.yOnly || !held || !till.IsZero() && !m.opt.Now().Before(till)
	m.holdY(ss)
}

// sendFlow is how the approval of the screen to send goes, of the review and of the replies
// alike (confirm_flow.go). Only its y and the end of its approval go through there
// (openspec/changes/archive/2026-12-25-approval-flow design-tui.md 4 章): it is read its own way (prepareReview,
// prepareRespond, gotSendPrep), also while it is left for the diff (sendKept), where the
// frame looks for no screen. So the fields of the reading are empty.
func sendFlow() *confirmFlow {
	return &confirmFlow{
		view:   reflect.TypeFor[*sendAllView](),
		refuse: func(m *Model, v confirmScreen) bool { return v.(*sendAllView).refuses(m) },
		ask: func(m *Model, v confirmScreen, yes func() tea.Cmd) tea.Cmd {
			ss := v.(*sendAllView)
			if ss.rev == nil {
				return yes()
			}
			_, n := ss.rev.SuggestionsSeen()
			if n == 0 {
				return yes()
			}
			// Once the user said yes to sending the drafts whose withdrawing is suggested,
			// what the screen shows by then is checked again.
			ss.askSuggested(m, n, func() tea.Cmd {
				if ss.refuses(m) {
					return nil
				}
				return yes()
			})
			return nil
		},
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			ss, p := v.(*sendAllView), m.opt.Publish
			if ss.rev != nil {
				pv := *ss.rev
				return func(ctx context.Context) (readmodel.SyncResult, error) {
					_, err := p.ApproveReview(ctx, me, pv)
					return readmodel.SyncResult{}, err
				}
			}
			pv := *ss.resp
			return func(ctx context.Context) (readmodel.SyncResult, error) {
				_, err := p.ApproveRespond(ctx, me, pv)
				return readmodel.SyncResult{}, err
			}
		},
		ended: sendEnded,
	}
}

// refuses reports whether y does not approve what the screen shows, having said why (the
// checks are those of the screens it replaces). loading is its own reading again, which
// confirmBase does not know of: w sets it with no read on its way.
func (ss *sendAllView) refuses(m *Model) bool {
	if ss.loading {
		m.setStatus(tReadingAgain.In(m.lang))
		return true
	}
	if pv := ss.rev; pv != nil {
		lines, _ := pv.Picked()
		replies, resolves := pv.PickedThreads()
		switch {
		case pv.SubmitBlocked():
			m.setErr(app.ErrPendingExists)
			return true
		case lines > outbox.MaxReviewLines:
			m.setErr(outbox.ErrTooManyLines)
			return true
		case !pv.HasReview() && (replies+resolves == 0 || (!pv.IsPending() && pv.Event != readmodel.ReviewComment)):
			m.setErr(outbox.ErrReviewEmpty)
			return true
		}
		if ss.asProposed() {
			drawn := ss.cramped // as the user saw it; then as it is now
			if m.renderView(ss); drawn || ss.cramped {
				m.setStatus(tProposalNoRoom.In(m.lang))
				return true
			}
		}
		return false
	}
	pv := ss.resp
	switch {
	case pv.SubmitBlocked():
		m.setErr(app.ErrPendingExists)
	case pv.Ops() > outbox.MaxRespondOps:
		m.setErr(outbox.ErrTooManyOps)
	case !pv.Push && pv.Ops() == 0:
		m.setErr(outbox.ErrNothingToSend)
	default:
		return false
	}
	return true
}

// sendEnded closes the screen to send (v; nil: gone meanwhile) of the change once its
// approval is in, or reads it again when what it showed changed. Another change's screen,
// on show or kept, is left as it is.
func sendEnded(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
	ss, _ := v.(*sendAllView)
	if ss != nil && msg.id == m.changeID && shownAgain(msg.err) {
		return ss.again(m, againNote(m.lang, msg.err))
	}
	if ss != nil {
		m.drop(ss)
	}
	if k := m.sendKept; k != nil && k.changeID() == msg.id {
		m.sendKept = nil
	}
	if msg.err != nil {
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(tApprovedSending.In(m.lang))
	return tea.Batch(m.reload(), m.send())
}

// carry keeps on the screen read again (nv) the choices made on old: the rows put in or out
// with space, + and -, and the cursor, the scroll and the way it shows.
func (nv *sendAllView) carry(l i18n.Lang, old *sendAllView) {
	if old == nil {
		return
	}
	nv.drawn, nv.text, nv.sel, nv.off, nv.toff = old.drawn, old.text, old.sel, old.off, old.toff
	if nv.resp != nil {
		nv.add = old.add // a name being typed goes on: its letters are not keys here
	}
	key := func(r sendRow) string {
		switch {
		case r.item != nil:
			return "i:" + r.item.ThreadID
		case r.resp != nil:
			return "r:" + r.resp.Kind + ":" + r.resp.ThreadID
		}
		return "w:" + r.who.ID + ":" + r.who.Login.String()
	}
	was := map[string]sendRow{}
	for _, r := range old.rows() {
		was[key(r)] = r
	}
	for _, r := range nv.rows() {
		o, ok := was[key(r)]
		switch {
		case !ok:
		case r.common().Proposal && r.sends() != o.sends():
			r.set(false) // an agent's text the user has not seen: not what was put in
		case !o.selected() || nv.blocked(l, r) == "":
			r.set(o.selected())
		}
	}
}

// sentText is what a row's draft sends, where and by whom.
type sentText struct {
	label       termsafe.Text
	path, side  string
	start, line int
	by, body    termsafe.Text
}

func (r sendRow) sends() sentText {
	x := r.common()
	s := sentText{label: x.Label, by: x.WrittenBy, body: x.Body}
	if r.item != nil {
		s.path, s.side, s.start, s.line = r.item.Path, r.item.Side, r.item.StartLine, r.item.Line
	}
	return s
}

// jump goes to row r's line on the diff (R6-2): the screen is kept (Model.sendKept) and the
// history has it, so that H comes back to it as it was.
func (ss *sendAllView) jump(m *Model, r sendRow) tea.Cmd {
	if ss.loading {
		// The screen read again would come back on the diff: wait for it (its choices
		// are carried over to it).
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	path, line := "", 0
	switch {
	case r.item != nil && r.kind == sendLine:
		path, line = r.item.Path, r.item.Line
	case r.resp != nil && r.kind == sendReply:
		if th := m.findThread(r.resp.ThreadID); th != nil && th.Anchor != nil {
			path = threadPath(*th).String()
			line = th.Anchor.Line
			if th.Anchor.Current != nil {
				line = th.Anchor.Current.Line
			}
		}
	}
	if path == "" {
		m.setStatus(tSendNoDiff.In(m.lang))
		return nil
	}
	rows := ss.rows()
	sending := map[string]bool{}
	for _, x := range rows {
		if id := x.common().ThreadID; x.selected() && id != "" {
			sending[id] = true
		}
	}
	m.sendKept = ss
	m.syncNav() // the screen as it is now is the place H comes back to
	cmd := m.restore(navPlace{kind: navDiff, change: ss.changeID(), file: termsafe.PathText(path), line: max(line, 1)})
	m.dview.fromSend = &sendJump{threads: sending, thread: r.common().ThreadID, nth: ss.sel + 1, of: len(rows)}
	return cmd
}

// sendJump is where the diff was opened from the screen to send (R6-2): the threads sent,
// the one the row was on, and the row's place in the list.
type sendJump struct {
	threads map[string]bool
	thread  string
	nth, of int
}

// sendShown is the screen to send on the stack, or the one left for the diff (R6-2) of
// change id: the one a read again replaces.
func (m *Model) sendShown(id string) *sendAllView {
	if v := confirmOn[*sendAllView](m, id); v != nil {
		return v
	}
	if k := m.sendKept; k != nil && k.changeID() == id {
		return k
	}
	return nil
}

// sendSlot takes the reading of the screen to send asked for with a: to replace the one
// there, not once more than that asked for.
func (m *Model) sendSlot(a prepAsk) late.Slot[changeTicket] {
	ss := m.sendShown(a.id)
	return m.prepSlot(a, a.replaces(ss != nil), ss != nil && (!a.reread || ss.reads > 0))
}

// sendNotTaken follows a reading that sendSlot did not take: nothing opens.
func (m *Model) sendNotTaken(a prepAsk) tea.Cmd {
	ss := m.sendShown(a.id)
	switch {
	case !a.replaces(ss != nil):
		m.notOpened(a.at)
		return nil
	case ss != nil && confirmOn[*sendAllView](m, a.id) == nil:
		return nil // (an older one's than the screen left for the diff)
	}
	return m.reload() // closed meanwhile: it does not open again
}

// gotSendPrep puts the screen read in place of the one there, or opens it (late_screen.go).
func (m *Model) gotSendPrep(a prepAsk, nv *sendAllView, err error) tea.Cmd {
	old, note := m.sendShown(a.id), a.note
	if !a.replaces(old != nil) {
		return m.openSend(a, nv, err)
	}
	if confirmOn[*sendAllView](m, a.id) == nil {
		kept := old
		// A read that comes in while the screen is left for the diff (R6-2): it stays left,
		// as read now, with the choices made on it; H brings it back.
		if err != nil {
			// Told, as nothing of it shows on the diff (#347). What it holds is of before:
			// H reads it again, and y waits for that.
			kept.reads = max(kept.reads-1, 0)
			kept.loading = kept.reads > 0
			said := tSendUnread.F(m.lang, readmodel.MessageText(m.lang, err).String())
			if kept.told != "" {
				said, kept.told = tPubNoteJoin.F(m.lang, kept.told, said), ""
			}
			m.status, m.isErr = said, true
			return nil
		}
		nv.reads = max(kept.reads-1, 0)
		nv.loading = nv.reads > 0
		nv.carry(m.lang, kept)
		m.sendKept = nv
		m.swapSend(kept, nv, nv.shows(kept))
		return nil
	}
	if err != nil {
		old.reads = max(old.reads-1, 0)
		old.loading = old.reads > 0
		if old.told != "" {
			// The screen closes, yet the drafts are withdrawn: both are said.
			err = errors.New(old.told + " " + gl().Dot + " " + i18n.Message(m.lang, err))
		}
		m.dropFailed(old, err)
		return m.reload()
	}
	nv.reads = max(old.reads-1, 0) // another read again still on its way (#43)
	nv.loading = nv.reads > 0
	nv.carry(m.lang, old)
	m.swapSend(old, nv, note == "" && nv.shows(old))
	m.sendKept = nil
	m.noteStatus(note)
	if old.told != "" && note == "" {
		m.setStatus(old.told)
	}
	if nv.reads > 0 {
		nv.told = old.told // (said again after the last read, which may fail)
	}
	return m.reload()
}

// swapSend is swap for the screen to send.
func (m *Model) swapSend(old, nv *sendAllView, same bool) {
	nv.yOnly, nv.leaving = same && old.yOnly, same && old.leaving
	m.swap(old, nv, same)
	nv.holdAsIs(m)
}

// openSend opens the screen to send nv, just read, asked for with a.
func (m *Model) openSend(a prepAsk, nv *sendAllView, err error) tea.Cmd {
	if err != nil {
		m.setErr(err)
		return m.reload()
	}
	return m.openLate(a.at, func(at *asked) tea.Cmd {
		nv.carry(m.lang, m.sendShown(a.id))
		reopen(m, confirmOn[*sendAllView](m, a.id), nv)
		m.opened(at, nv)
		nv.holdAsIs(m)
		m.sendKept = nil
		m.noteStatus(a.note)
		return m.reload()
	})
}

// shows reports whether nv sends what old did.
func (nv *sendAllView) shows(old *sendAllView) bool {
	return reflect.DeepEqual(nv.rev, old.rev) && reflect.DeepEqual(nv.resp, old.resp)
}
