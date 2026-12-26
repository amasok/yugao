package tui

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's section 4, 承認待ち (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 4 章,
// R8-2): a row for each request to the agents (its state, the proposals it brought back
// waiting for the user, maybe stuck when taken and still for 30 minutes), then a row for each
// change with something to send, whatever it is (#419, openspec/changes/archive/2026-12-26-send-all
// design-entry.md 3 章): how much there is and how much of it was not seen, from the stores
// alone. enter and S open the list of it. Nothing here was sent to GitHub. On a
// request's row the preview is its change's agent tab, where a, e and x accept, edit and
// throw away the proposals; c cancels the request; enter opens the change on that tab.

// dashSectionCount is how many sections the dashboard has (1-4, h/l go round them).
const dashSectionCount = 4

var (
	tDashSec4     = i18n.New("承認待ち", "approvals")
	tDashByAsked  = i18n.New("頼んだことが上", "requests first")
	tDashReqNoRow = i18n.New("この頼みごとの変更が見つかりません (読み直してください)", "the request's change is not found (read again)")
	// The items of the dashboard's keys' line (openspec key-hints design-screens.md 2.1).
	tDashKeyAsk       = i18n.New("@ 頼む", "@ ask")
	tDashKeyPreview   = i18n.New("p プレビュー", "p preview")
	tDashKeyHide      = i18n.New("p 隠す", "p hide")
	tDashKeyRepos     = i18n.New("R リポジトリ", "R repositories")
	tDashKeyGitHub    = i18n.New("g GitHub", "g GitHub")
	tDashKeyTabs      = i18n.New("gt/gT タブ", "gt/gT tab")
	tDashKeyProposals = i18n.New("]p/[p 提案", "]p/[p proposal")
	tDashKeyPlace     = i18n.New("enter その場所へ", "enter its place")
	tDashKeySend      = i18n.New("S 送るもの", "S to send")
	tDashKeyOpenSend  = i18n.New("enter 送るものを開く", "enter what to send")
	tDashKeyCancelReq = i18n.New("c 取り消す", "c cancel")
	tDashKeyRequests  = i18n.New("}/{ 頼んだこと", "}/{ request")
	tKeySet           = i18n.New("enter 決める", "enter set")
	tDashHelpSend     = i18n.New("             S 行の PR の「送るもの」を開く (どのセクションでも。取り込んでいない PR は先に enter)",
		"             S open what the row's PR has to send (in every section; a PR not imported: enter first)")
	tDashHelpSec4 = i18n.New("             4 承認待ち: agent に頼んだことの段と、その下の結果の行。下に承認を待つ PR が 1 つ 1 行 (送るものの数と、見ていない数。ほかの人の PR は、案か下書きのあるもの)",
		"             4 approvals: the requests to the agents and their results below them; below, a row for each PR waiting for approval (how much it has to send, and how much is not read; other people's PRs: those with a proposal or a draft)")
	tDashHelpSec4Keys = i18n.New("               a 受け入れる  e 直す  x 捨てる  enter 結果は PR のその場所へ、PR の行は送るものへ  }/{ 次・前の頼んだこと  c 頼みごとを取り消す",
		"               a accept  e edit  x throw away  enter a result: its place in the PR, a PR's row: what to send  }/{ next/previous request  c cancel the request")
	tDashReqWaiting = i18n.New("受け入れ待ち %d", "%d waiting")
	tDashReqThreads = i18n.New("スレッド %d", "threads %d")
	tDashReqNote    = i18n.New("一言「%s」", "note: %s")
	tDashReqResult  = i18n.New("agent の申告「%s」(確かめていません)", "the agent says: %s (not checked)")
	tDashReqAsked   = i18n.New("頼んだ %s ・ %s", "asked %s: %s")
	tDashReqNoGH    = i18n.New("まだ GitHub には何も送っていません", "nothing is sent to GitHub yet")
	tDashSendFailed = i18n.New("失敗した", "failed")
	tDashSendHeld   = i18n.New("保留", "held")
	tDashSendYours  = i18n.New("あなたの番", "your turn")
	// What a change's row has to send.
	tDashSends        = i18n.New("送るもの %d", "%d to send")
	tDashSendsNone    = i18n.New("送るものはありません", "nothing to send")
	tDashSendsUnseen  = i18n.New("見ていない %d", "%d not read")
	tDashSendsSeen    = i18n.New("全部見た", "all read")
	tDashSendsHeld    = i18n.New("⏸ 保留 %d", "⏸ %d held")
	tDashSendsFailed  = i18n.New("✗ 失敗 %d", "✗ %d failed")
	tDashSendsActive  = i18n.New("送っています %d/%d", "sending %d/%d")
	tDashSendsNoPR    = i18n.New("PR はまだ", "no PR yet")
	tDashSendsWhose   = i18n.New("@%s の PR", "@%s's PR")
	tDashSendsWith    = i18n.New("まとめて %d つの PR", "%d PRs together")
	tDashSendsWithIn  = i18n.New("(まとめて %d)", "(%d together)")
	tDashSendsMerge   = i18n.New("merge できる PR: %s", "ready to merge: %s")
	tDashSendsMergeM  = i18n.New("(enter → M)", "(enter, then M)")
	tDashSendsKind    = i18n.New("見ていない", "not read")
	tDashSendsKindN   = i18n.New("見ていない %d", "%d not read")
	tDashSendsOne     = i18n.New("enter で、この全部を 1 つの画面で送る", "enter: all of it, sent from one screen")
	tDashSendsMergeIt = i18n.New("merge できます。enter で開いて M", "ready to merge: enter, then M")
	tDashSendNotIn    = i18n.New("enter で開くと、送るものが使えます", "enter opens it; then it has what to send")
	tDashNotRequest   = i18n.New("取り消せるのは頼みごとの行だけです", "only a request's row can be canceled")
	tDashCanceled     = i18n.New("頼みごとを取り消しました", "canceled the request")
	tDashCanceling    = i18n.New("取り消しています…", "canceling…")
	// tDashCanceledAlready is c again on a request canceled here.
	tDashCanceledAlready = i18n.New("この頼みごとは取り消し済みです", "this request is canceled already")
	tDashNoCancel        = i18n.New("このリポジトリは開けないので、取り消せません", "this repository cannot be opened: the request cannot be canceled")
	tDashAskNotIn        = i18n.New("取り込んでから頼めます (enter で取り込む)", "import it first to ask (enter imports it)")
	tDashAskNotHere      = i18n.New("この行では頼めません (自分の PR か、レビューを頼まれた PR の行で)", "nothing to ask on this row (on your PR or on a PR to review)")
	errDashNoCancel      = i18n.Errorf(tDashNoCancel)
)

// dashCanceledMsg is the end of c on a request's row.
type dashCanceledMsg struct {
	id  string
	err error
}

// dashKeys is the dashboard's line of keys (openspec key-hints design-screens.md 2.1), by
// the section, the row and the preview.
func (c *CrossModel) dashKeys() string {
	d := c.dash
	if d == nil {
		return ""
	}
	if d.typing {
		return hintJoin(c.lang, tKeySet, tKeyCancel)
	}
	rows := c.dashRows()
	var back []i18n.Text
	if c.onWaits() {
		back = []i18n.Text{tWaitsKeyBack} // (opened with !, cross_waits.go)
	}
	if len(rows) == 0 {
		if !d.filters[d.sec].empty() {
			back = append(back, tKeyUnfilter) // the filter left none
		}
		return hintJoin(c.lang, append(back, tDashKeyRepos, tDashKeyGitHub)...)
	}
	r := rows[d.cursor(rows)]
	if d.sec == readmodel.DashApprovals {
		return hintJoin(c.lang, append(c.dashKeys4(r), back...)...)
	}
	filter := tKeyFilter
	if !d.filters[d.sec].empty() {
		filter = tKeyUnfilter
	}
	if r.Kind == readmodel.DashLeft {
		return hintJoin(c.lang, c.leftKeys(r, filter)...)
	}
	if r.Kind == readmodel.DashStackRef {
		// A faint row of a stack has no tabs: enter opens the layer it stands for.
		return hintJoin(c.lang, tKeyOpenLarge, filter, tDashKeyRepos)
	}
	ask := func(items []i18n.Text) []i18n.Text {
		// (b after enter: the base to align, the layers to stack again; restack.go)
		switch {
		case dashBaseMoved(c.lang, r) != "":
			items = append(items, tKeyAlign)
		case r.Stack != nil && r.Stack.Restack != nil && r.ChangeID != "":
			items = append(items, tKeyRestack)
		}
		if _, _, ok := c.dashAskRow(r); ok {
			return append(items, tDashKeyAsk)
		}
		return items
	}
	if max(c.width, 20) < 60 {
		// no preview this narrow: p changes nothing shown
		return hintJoin(c.lang, append(ask([]i18n.Text{tKeyOpenLarge}), filter, tDashKeyRepos)...)
	}
	if !c.dashPreviewOn() {
		return hintJoin(c.lang, append(ask([]i18n.Text{tKeyOpenLarge}), tDashKeyPreview, filter, tDashKeyRepos)...)
	}
	if c.peekWaiting(r) {
		return hintJoin(c.lang, tKeyAccept, tKeyEditIt, tKeyDropProposal, tDashKeyProposals, tKeyOpenLarge)
	}
	return hintJoin(c.lang, append(ask([]i18n.Text{tKeyOpenLarge}), tDashKeyTabs, tDashKeyHide, filter)...)
}

// dashKeys4 are the items of section 4's line on row r: a request, its result, a change
// waiting for approval. S is there only where it opens what to send, and enter does not.
func (c *CrossModel) dashKeys4(r readmodel.DashRow) []i18n.Text {
	var items []i18n.Text
	send := c.dashCanSend(r)
	switch {
	case approvalRow(r):
		if send {
			items = append(items, tDashKeyOpenSend)
		}
		return items
	case r.Kind == readmodel.DashResult:
		switch it := r.Result; {
		case it == nil:
		case it.Kind == "fix" && (it.State == "accepted" || it.State == "pushed"):
			// a: accepted already (actOnFix)
			items = append(items, tKeyEditIt, tKeyDiscard)
		case it.Kind == "fix" || (it.State != "discarded" && it.State != "accepted" && it.State != "edited"):
			items = append(items, tKeyAccept, tKeyEditIt, tKeyDiscard)
		}
	case r.Kind == readmodel.DashRequest:
		if q := r.Request; q != nil && q.Open() && !c.dash.canceled[q.ID] {
			items = append(items, tDashKeyCancelReq)
		}
		items = append(items, tDashKeyRequests)
	}
	items = append(items, tDashKeyPlace)
	if send {
		items = append(items, tDashKeySend)
	}
	return items
}

// peekWaiting reports whether the preview shows row r's agent tab with its proposal picked
// waiting: a, e and x act on it (peekKey).
func (c *CrossModel) peekWaiting(r readmodel.DashRow) bool {
	pr, ok := c.peekRow()
	if !ok || pr.ID() != r.ID() || c.dashTabFor(r) != tabAgent {
		return false
	}
	pm := c.peekShown(r)
	if pm == nil || !pm.convHere() {
		return false
	}
	t, ok := pm.stack[len(pm.stack)-1].(*tabsView)
	if !ok {
		return false
	}
	p, _, ok := t.agent.picked(pm)
	return ok && p.Proposal == "waiting"
}

// dashTabFor is the preview's tab of row r: a request's row shows its change's agent tab.
func (c *CrossModel) dashTabFor(r readmodel.DashRow) tabKind {
	if r.Kind == readmodel.DashRequest || r.Kind == readmodel.DashResult {
		return tabAgent
	}
	return c.dash.tab
}

// dashRowOf is the row of section 1 or 2 of request row r's change (what enter opens).
func (c *CrossModel) dashRowOf(r readmodel.DashRow) (readmodel.DashRow, bool) {
	all := c.dashAll()
	for _, s := range []readmodel.DashSection{readmodel.DashMine, readmodel.DashReview, readmodel.DashLocal} {
		for _, o := range all[s] {
			if o.Key == r.Key && o.ChangeID == r.ChangeID && o.ChangeID != "" {
				return o, true
			}
		}
	}
	return readmodel.DashRow{}, false
}

// approvalRow reports whether r is a change's row of section 4: what enter opens on it is
// what the change has to send.
func approvalRow(r readmodel.DashRow) bool {
	return r.Section == readmodel.DashApprovals && (r.Kind == readmodel.DashApproval || r.Kind == readmodel.DashTheirs)
}

// dashSends is what row r of section 4 has to send, in words, what needs the user first
// marked: when it was not counted, how its approval stands.
func (c *CrossModel) dashSends(r readmodel.DashRow) string {
	l, n := c.lang, r.ToSend
	if n == nil {
		mark := ""
		switch {
		case r.Change != nil:
			mark = r.Change.Mark
		case r.Review != nil:
			mark = r.Review.Mark
		}
		switch mark {
		case readmodel.MarkFailed:
			return stWarn.Render("✗ " + tDashSendFailed.In(l))
		case readmodel.MarkHeld:
			return stWarn.Render("⏸ " + tDashSendHeld.In(l))
		case readmodel.MarkUser:
			return gl().New + " " + tDashSendYours.In(l)
		}
		return ""
	}
	if n.Active {
		return tDashSendsActive.F(l, n.Done, n.All)
	}
	var parts []string
	switch {
	case n.Rows == 0:
		parts = append(parts, tDashSendsNone.In(l))
	case n.Unseen > 0:
		parts = append(parts, tDashSends.F(l, n.Rows), stThread.Render(tDashSendsUnseen.F(l, n.Unseen)))
	default:
		parts = append(parts, tDashSends.F(l, n.Rows), tDashSendsSeen.In(l))
	}
	if n.Held > 0 {
		parts = append(parts, stWarn.Render(tDashSendsHeld.F(l, n.Held)))
	}
	if n.Failed > 0 {
		parts = append(parts, stWarn.Render(tDashSendsFailed.F(l, n.Failed)))
	}
	return strings.Join(parts, tSep.In(l))
}

// dashApprovalLines is row r of a change waiting for approval, w cells wide: whose it is
// and its title, and, with tall, what it has to send under it (else that at the right). One
// there is only to merge is said on one line.
func (c *CrossModel) dashApprovalLines(r readmodel.DashRow, w int, now time.Time, tall bool) []string {
	l := c.lang
	where := c.repoLabel(r.Key, r.Repo)
	if r.Number > 0 {
		where += " #" + itoa(r.Number)
	}
	if r.ToSend.OnlyMerge() {
		right := tDashSendsMergeM.In(l)
		if r.Together > 1 {
			right = stProposal.Render(tDashSendsWithIn.F(l, r.Together)) + " " + right
		}
		return []string{spreadStyled(" "+tDashSendsMerge.F(l, where+"  "+oneLine(r.Title)), right, w)}
	}
	head := " " + where + "  " + oneLine(r.Title)
	if c.dash.laneCol {
		// Its lane, while section 4 is not narrowed to one (design-ui.md 1.3).
		lane := tDashLaneNone.In(l)
		if r.Lane != "" {
			lane = cut(string(r.Lane), laneColW)
		}
		head = spreadCut(head, lane, w)
	}
	sends, with := c.dashSends(r), ""
	if r.Together > 1 {
		with = stProposal.Render(tDashSendsWith.F(l, r.Together))
	}
	if !tall {
		if r.Together > 1 {
			with = stProposal.Render(tDashSendsWithIn.F(l, r.Together))
			if sends == "" || cellWidth(sends)+cellWidth(with)+15 > w {
				sends = with // (of the two, that others go with it is said nowhere else)
			} else {
				sends = with + " " + sends
			}
		}
		return []string{spreadStyled(head, sends, w)}
	}
	if m := r.Review; m != nil && r.ToSend == nil && m.Mark == readmodel.MarkUser {
		sends = "" // (the marks say as much, and need the room)
	}
	indent := "    "
	if with != "" { // (first: it stays when the rest goes for want of room)
		indent += with + tSep.In(l)
	}
	whose := ""
	if r.Kind == readmodel.DashTheirs && r.Author != "" {
		whose = tDashSendsWhose.F(l, oneLine(r.Author))
	}
	if r.Review != nil {
		return []string{cut(head, w), c.reviewMarksLine(r.Review, sends, whose, indent, w, now)}
	}
	if whose == "" && r.Number <= 0 {
		whose = tDashSendsNoPR.In(l)
	}
	if whose != "" && sends != "" {
		sends += tSep.In(l)
	}
	return []string{cut(head, w), fitStyled(indent+sends+whose, w)}
}

// spreadStyled is spreadCut with r in its colours; with no room for both, l alone.
func spreadStyled(l, r string, w int) string {
	rw := cellWidth(r)
	if r == "" || w-rw-2 < 12 {
		return cut(l, w)
	}
	return fit(l, w-rw-1) + " " + r
}

// dashSendsPreview is the preview of what row r has to send, by kind, w cells wide.
func (c *CrossModel) dashSendsPreview(r readmodel.DashRow, w int) []string {
	l, n := c.lang, r.ToSend
	line := func(s string) string { return " " + fitStyled(s, w-1) }
	if n == nil {
		return []string{line(c.dashSends(r))}
	}
	head := c.dashSends(r)
	if n.OnlyMerge() {
		head = tDashSendsMergeIt.In(l)
	}
	out := []string{line(head)}
	if r.Together > 1 {
		out = append(out, line(stProposal.Render(tDashSendsWith.F(l, r.Together))))
	}
	if n.OnlyMerge() {
		return out
	}
	out = append(out, "")
	kw := 0
	for _, k := range n.Kinds {
		kw = max(kw, cellWidth(sendKindWord(k.Kind).In(l)))
	}
	for _, k := range n.Kinds {
		s := fit(sendKindWord(k.Kind).In(l), kw) + "  " + itoa(k.N)
		if k.Kind == readmodel.SendRowPush {
			s = sendKindWord(k.Kind).In(l) // (1 would read as its commits, which git counts)
		}
		switch {
		case k.Unseen > 0 && k.N > 1:
			s += "  " + stThread.Render(tDashSendsKindN.F(l, k.Unseen))
		case k.Unseen > 0:
			s += "  " + stThread.Render(tDashSendsKind.In(l))
		}
		out = append(out, line(s))
	}
	if len(n.Kinds) > 0 {
		out = append(out, "")
	}
	return append(out, stDim.Render(line(tDashSendsOne.In(l))))
}

// dashRequestLines are the lines of request row r's preview above its tabs: when it was
// asked and its state, the note, the agent's word (shown as its own, not checked) and the
// mark of maybe stuck.
func (c *CrossModel) dashRequestLines(r readmodel.DashRow, w int, now time.Time) []string {
	q := r.Request
	if q == nil {
		return nil
	}
	l := c.lang
	line := func(s string) string { return " " + cut(s, w-1) }
	head := tDashReqAsked.F(l, ago(l, now, q.CreatedAt), crossKindWord(l, *q)) + tSep.In(l) + reqStateWord(l, q.State)
	if q.Threads > 0 {
		head += tSep.In(l) + tDashReqThreads.F(l, q.Threads)
	}
	if q.Waiting > 0 {
		head += tSep.In(l) + tDashReqWaiting.F(l, q.Waiting)
	}
	out := []string{line(head)}
	if q.Note != "" {
		out = append(out, stDim.Render(line(tDashReqNote.F(l, oneLine(q.Note)))))
	}
	if rel := reqReleasedWord(l, q.State, q.ResultNote.String()); rel != "" {
		out = append(out, line(rel))
	} else if q.ResultNote != "" {
		out = append(out, line(tDashReqResult.F(l, oneLine(q.ResultNote))))
	}
	if q.Stale(now) {
		out = append(out, stWarn.Render(line("⚠ "+tReqStale.In(l))))
	}
	return append(out, stDim.Render(line(tDashReqNoGH.In(l))))
}

// dashAskBox is the preview's field of asking the agent (design-dashboard.md 4 章) of row
// r of section 1 or 2, made of its counts, or of section 3 (a change before its pull
// request: a review, a fix, in one line).
func (c *CrossModel) dashAskBox(r readmodel.DashRow, w int) []string {
	l := c.lang
	out := []string{" " + stHeader.Render(cut(tAskBoxTitle.In(l), w-1))}
	switch {
	case r.Kind == readmodel.DashOther || r.Kind == readmodel.DashTheirs:
		out = append(out, " "+cut(tAskBoxReview.In(l), w-1))
	case r.Section == readmodel.DashMine:
		out = append(out, " "+cut(tAskBoxReply.F(l, r.States.Unreplied, r.States.New), w-1))
	case r.Section == readmodel.DashLocal && r.Kind == readmodel.DashChange && r.Number <= 0:
		for _, s := range askBoxLocal(l, tAskBoxLocalFix.In(l), w-1) {
			out = append(out, " "+s)
		}
		return append(out, "")
	default:
		return nil
	}
	return append(out, " "+cut(tAskBoxAsk.In(l), w-1), "")
}

// dashAskRow is the row whose change @ on row r opens (a request's: its change's row),
// or why @ is refused there (ok false). dashAsk and the keys' line (dashKeys) both ask it.
func (c *CrossModel) dashAskRow(r readmodel.DashRow) (under readmodel.DashRow, why i18n.Text, ok bool) {
	switch {
	case r.Kind == readmodel.DashRequest || r.Kind == readmodel.DashResult:
		o, found := c.dashRowOf(r)
		if !found {
			return r, tDashReqNoRow, false
		}
		return o, why, true
	// A change before its pull request (yours, or one waiting to be published) takes a
	// request too (local-canvas design-ask.md); a planned branch has no change.
	case r.Kind == readmodel.DashPlanned || r.Closed ||
		(r.Number <= 0 && !r.Imported()) ||
		(r.Section != readmodel.DashReview && r.Section != readmodel.DashMine && r.Section != readmodel.DashLocal &&
			r.Section != readmodel.DashApprovals):
		return r, tDashAskNotHere, false
	case !r.Imported():
		return r, tDashAskNotIn, false
	}
	return r, why, true
}

// dashAsk is @ on row r: its change opened with the screen of asking the agent on top.
func (c *CrossModel) dashAsk(r readmodel.DashRow) tea.Cmd {
	r, why, ok := c.dashAskRow(r)
	if !ok {
		c.setStatus(why.In(c.lang))
		return nil
	}
	sel := c.dash.sel[c.dash.sec]
	// Set before entering: the repository opened in is entered at once (enterHere →
	// openAt takes it); another is opened by a command, and openAt takes it then.
	c.want.ask = true
	cmd := c.dashEnterOn(r, tabOverview)
	c.dash.sel[c.dash.sec] = sel
	if cmd == nil {
		// Nothing opened (refused, or a confirmation asked): the next change opened does
		// not get the screen.
		c.want.ask = false
	}
	return cmd
}

// dashCancel is c on row r: the request canceled as the user's (its agent may not finish
// it then), through the store of its repository.
func (c *CrossModel) dashCancel(r readmodel.DashRow) tea.Cmd {
	q := r.Request
	if q == nil {
		c.setStatus(tDashNotRequest.In(c.lang))
		return nil
	}
	if !q.Open() {
		c.setStatus(i18n.Message(c.lang, review.ErrRequestNotOpen))
		return nil
	}
	if c.dash.canceled[q.ID] {
		// Canceled here already, not read so yet: c again does nothing.
		c.setStatus(tDashCanceledAlready.In(c.lang))
		return nil
	}
	var rv Threads
	if c.isHere(r.Key) {
		rv = c.opt.Here.Options.Review
	}
	peek, ctx, id, key := c.opt.Peek, c.ctx, q.ID, r.Key
	if rv == nil && (peek == nil || !c.peekable(key)) {
		c.setStatus(tDashNoCancel.In(c.lang))
		return nil
	}
	c.setStatus(tDashCanceling.In(c.lang))
	return c.track(func() tea.Msg {
		if rv == nil {
			opt, closeFn, err := peek(ctx, key)
			if err != nil {
				return dashCanceledMsg{err: err}
			}
			if closeFn != nil {
				defer closeFn()
			}
			if rv = opt.Review; rv == nil {
				return dashCanceledMsg{err: errDashNoCancel}
			}
		}
		_, err := rv.Cancel(ctx, me, id)
		return dashCanceledMsg{id: id, err: err}
	})
}

// dashCanceled tells how c went, and reads the stores again. A request ended before c
// reached it (canceled by an earlier c, or finished) is said so, not as an error.
func (c *CrossModel) dashCanceled(msg dashCanceledMsg) tea.Cmd {
	switch {
	case errors.Is(msg.err, review.ErrRequestNotOpen):
		c.dash.canceled[msg.id] = true
		c.setStatus(i18n.Message(c.lang, msg.err))
		return c.loadReg()
	case msg.err != nil:
		c.setErr(msg.err)
		return nil
	}
	c.dash.canceled[msg.id] = true
	c.setStatus(tDashCanceled.In(c.lang))
	return c.loadReg()
}
