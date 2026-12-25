package tui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's section 4, 承認待ち (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 4 章,
// R8-2): a row for each request to the agents (its state, the proposals it brought back
// waiting for the user, maybe stuck when taken and still for 30 minutes) and the rows of
// the approvals being sent, held or failed. Nothing here was sent to GitHub. On a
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
	tDashKeySend      = i18n.New("S 送る前の確認", "S confirm to send")
	tDashKeyCancelReq = i18n.New("c 取り消す", "c cancel")
	tDashKeyRequests  = i18n.New("}/{ 頼んだこと", "}/{ request")
	tDashKeyGroup     = i18n.New("enter 組を開く", "enter open the group")
	tDashKeyItem      = i18n.New("S 件の確認", "S confirm the item")
	tKeySet           = i18n.New("enter 決める", "enter set")
	tDashHelpSec4     = i18n.New("             4 承認待ち: agent に頼んだことの段と、その下の結果の行 (a 受け入れる・e 直す・x 捨てる・enter PR のその場所へ)。下に承認待ち (ほかの人の PR は、案か下書きのあるもの)",
		"             4 approvals: the requests to the agents and their results below them (a accept, e edit, x throw away, enter its place in the PR); below, the approvals waiting (other people's PRs: those with a proposal or a draft)")
	tDashHelpSec4Keys = i18n.New("               a 受け入れる  e 直す  x 捨てる  enter PR のその場所へ  }/{ 次・前の頼んだこと  S 送る前の確認  c 頼みごとを取り消す",
		"               a accept  e edit  x throw away  enter its place in the PR  }/{ next/previous request  S confirm to send  c cancel the request")
	tDashHelpSec4Group = i18n.New("               組の帯と件 (◆ 組: agent がまとめて承認を頼んだもの。enter 組の画面、件の S 送る前の確認。a・e・x は効かない)",
		"               the groups' bands and items (◆ group: what an agent asked to approve together; enter the group's screen, S on an item its confirmation; a, e and x do nothing there)")
	tDashReqWaiting = i18n.New("受け入れ待ち %d", "%d waiting")
	tDashReqThreads = i18n.New("スレッド %d", "threads %d")
	tDashReqNote    = i18n.New("一言「%s」", "note: %s")
	tDashReqResult  = i18n.New("agent の申告「%s」(確かめていません)", "the agent says: %s (not checked)")
	tDashReqAsked   = i18n.New("頼んだ %s ・ %s", "asked %s: %s")
	tDashReqNoGH    = i18n.New("まだ GitHub には何も送っていません", "nothing is sent to GitHub yet")
	tDashSendPrefix = i18n.New("承認", "approval")
	tDashSendFailed = i18n.New("失敗した", "failed")
	tDashSendHeld   = i18n.New("保留", "held")
	tDashSendYours  = i18n.New("あなたの番", "your turn")
	tDashArtFailed  = i18n.New("✗ artifact 失敗", "✗ artifact failed")
	tDashArtHeld    = i18n.New("⏸ artifact 保留", "⏸ artifact held")
	tDashArtWaiting = i18n.New("… artifact 送信待ち", "… artifact waiting")
	tDashArtDrafts  = i18n.New("artifact の案 %d", "artifact proposals %d")
	tDashNotRequest = i18n.New("取り消せるのは頼みごとの行だけです", "only a request's row can be canceled")
	tDashCanceled   = i18n.New("頼みごとを取り消しました", "canceled the request")
	tDashCanceling  = i18n.New("取り消しています…", "canceling…")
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
	if len(rows) == 0 {
		if !d.filters[d.sec].empty() {
			return hintJoin(c.lang, tKeyUnfilter, tDashKeyRepos, tDashKeyGitHub) // the filter left none
		}
		return hintJoin(c.lang, tDashKeyRepos, tDashKeyGitHub)
	}
	r := rows[d.cursor(rows)]
	if d.sec == readmodel.DashApprovals {
		return hintJoin(c.lang, c.dashKeys4(r)...)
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

// dashKeys4 are the items of section 4's line on row r: a request, its result, a group's
// band or item, an approval waiting. S is there only where it opens the confirmation.
func (c *CrossModel) dashKeys4(r readmodel.DashRow) []i18n.Text {
	var items []i18n.Text
	send := c.dashCanSend(r)
	switch {
	case r.Kind == readmodel.DashGroup || r.Kind == readmodel.DashGroupItem:
		items = append(items, tDashKeyGroup)
		if send {
			items = append(items, tDashKeyItem)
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

// artifactsWord is how the artifacts to put on a change's pull request stand, the worst
// first ("" when there is none).
func artifactsWord(l i18n.Lang, a readmodel.CrossArtifacts) string {
	switch {
	case a.Failed > 0:
		return tDashArtFailed.In(l)
	case a.Held > 0:
		return tDashArtHeld.In(l)
	case a.Waiting > 0:
		return tDashArtWaiting.In(l)
	case a.Drafts > 0:
		return tDashArtDrafts.F(l, a.Drafts)
	}
	return ""
}

// artifactsOnly reports whether row r of section 4 is there for its artifacts alone: enter
// opens their list then.
func artifactsOnly(r readmodel.DashRow) bool {
	return r.Kind == readmodel.DashApproval && r.Change != nil && !readmodel.NeedsYou(r.Change.Mark) && r.Change.Artifacts.NeedYou()
}

// dashApprovalCols are the title and the threads' column of a row of section 4.
func (c *CrossModel) dashApprovalCols(r readmodel.DashRow, now time.Time) (title, talk string) {
	l := c.lang
	if q := r.Request; q != nil {
		talk = crossStateWord(l, *q)
		if rel := reqReleasedWord(l, q.State, q.ResultNote.String()); rel != "" {
			talk += tSep.In(l) + rel
		}
		if q.Stale(now) {
			talk = "⚠ " + talk
		}
		return gl().Agent + " " + crossKindWord(l, *q) + " " + oneLine(r.Title), talk
	}
	mark := ""
	switch {
	case r.Change != nil:
		mark = r.Change.Mark
	case r.Review != nil:
		mark = r.Review.Mark
	}
	switch mark {
	case readmodel.MarkFailed:
		talk = "✗ " + tDashSendFailed.In(l)
	case readmodel.MarkHeld:
		talk = "⏸ " + tDashSendHeld.In(l)
	case readmodel.MarkUser:
		talk = gl().New + " " + tDashSendYours.In(l)
	}
	if r.Change != nil {
		if s := artifactsWord(l, r.Change.Artifacts); s != "" {
			if talk != "" {
				talk += tSep.In(l)
			}
			talk += s
		}
	}
	return tDashSendPrefix.In(l) + " " + oneLine(r.Title), talk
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
	case r.Kind == readmodel.DashPlanned || r.Kind == readmodel.DashGroup || r.Closed ||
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
	c.enterAsk = true
	cmd := c.dashEnterOn(r, tabOverview)
	c.dash.sel[c.dash.sec] = sel
	if cmd == nil {
		// Nothing opened (refused, or a confirmation asked): the next change opened does
		// not get the screen.
		c.enterAsk = false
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
