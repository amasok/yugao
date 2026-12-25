package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The results of the requests in the dashboard's section 4 (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 4 章, R8-2): under each request's row (its 段), a row for each result
// tied to it: the agent's drafts (reply drafts, line proposals) waiting for the user or
// accepted, and those thrown away (from the conversation). They are read from the
// change's store (its Query, the repository's screen opened as the preview's is) whenever
// the stores' reading of the requests changes. a, e and x on a result are the agent tab's
// (the preview's screen's, read for the row even with the preview hidden), enter opens
// its thread, }/{ go to the next and the previous request, S opens the confirmation to
// send as the review screen's S does.

var (
	tDashResIntro = i18n.New("agent に頼んだことの結果。まだ GitHub には何も送っていません。",
		"what the agents were asked brought back: nothing is sent to GitHub yet.")
	tDashResWaiting   = i18n.New("受け入れ待ち", "waiting")
	tDashResAccepted  = i18n.New("受け入れた", "accepted")
	tDashResEdited    = i18n.New("直して受け入れた", "edited and accepted")
	tDashResDiscarded = i18n.New("捨てた", "thrown away")
	tDashResReply     = i18n.New("返信案", "reply")
	tDashResBody      = i18n.New("レビュー全体のコメント", "the review's comment")
	tDashResLine      = i18n.New("行の提案", "line proposal")
	tDashResUnread    = i18n.New("結果を読めません: %s", "the results cannot be read: %s")
	tDashResNotOpen   = i18n.New("結果はこのリポジトリを開いて見ます", "open the repository to see the results")
	tDashResGone      = i18n.New("捨てた提案です (文は会話に残っています)", "a proposal thrown away (its text stays in the conversation)")
	tDashResReading   = i18n.New("この結果を読んでいます。少し待ってからもう一度押してください", "reading this result: press it again in a moment")
	tDashResNoThread  = i18n.New("この結果のスレッドが見つかりません", "this result's thread is not found")
	tDashNoRequest    = i18n.New("ほかに頼んだことはありません", "no other request")
	tDashNoSend       = i18n.New("この行には送る前の確認がありません", "this row has no confirmation to send")
	tDashSendSection  = i18n.New("送り出し", "sending")
	tDashResMore      = i18n.NewN("ほか %d は出していません", "%d more not shown", "%d more not shown")
	tDashResNoStore   = i18n.New("このリポジトリの store を開けません", "this repository's store cannot be opened")
	errDashResNoRead  = i18n.Errorf(tDashResNoStore)

	tDashResFix         = i18n.New("修正のコミット", "the fix's commit")
	tDashResFixWord     = i18n.New("agent の申告「%s」", "the agent's word: %s")
	tDashResFixAccepted = i18n.New("受け入れた (送る前の確認で push)", "accepted (pushed from the confirmation to send)")
	tDashResFixPushed   = i18n.New("push した", "pushed")
	tFixAcceptedOK      = i18n.New("修正を受け入れました (S の送る前の確認で push します)", "the fix is accepted: S's confirmation pushes it")
	tFixAcceptedDirty   = i18n.New("修正を受け入れました。worktree に書きかけがあります (コミットしたものだけを使います)",
		"the fix is accepted: its worktree has changes not committed (only what is committed is used)")
	tFixDiscardedOK = i18n.New("修正の worktree とブランチを捨てました", "the fix's worktree and branch are thrown away")
)

// dashResultsMax is how many results of one request are shown.
const dashResultsMax = 50

// dashRes is what was read of the results of one change's requests.
type dashRes struct {
	mark, busy string // the requests' reading the results are of, and the one being read
	items      map[string][]readmodel.DashResultItem
	more       map[string]int // by request, the results past dashResultsMax not shown
	err        string
	notOpen    bool // the repository's store is not to be opened (peekable)
}

type (
	// dashResMsg is the end of the reading mark of a change's results (k: resKey).
	dashResMsg struct {
		k, mark string
		late.Reply[crossTicket, dashResRead]
	}
	dashResRead struct {
		items map[string][]readmodel.DashResultItem
		more  map[string]int
		err   error
	}
)

// resKey is the key of change id of repository key among dashRes.
func resKey(key, id string) string { return key + "\x00" + id }

// rowRequest is the request row r is of ("" none).
func rowRequest(r readmodel.DashRow) string {
	if (r.Kind == readmodel.DashRequest || r.Kind == readmodel.DashResult) && r.Request != nil {
		return r.Request.ID
	}
	return ""
}

// resultRequestID is the ID of the row of the request result row id is of.
func resultRequestID(id string) (string, bool) {
	p := strings.SplitN(id, "\x00", 4)
	if len(p) != 4 || p[0] != string(readmodel.DashResult) {
		return "", false
	}
	return fmt.Sprintf("%s\x00%s\x00%s", readmodel.DashRequest, p[1], p[2]), true
}

// dashResSync reads again the results of the changes whose requests the stores' reading
// changed, while section 4 is shown.
// A write that moves none of the requests (a draft sent, deleted or rewritten) is seen by
// the store's stamp, read every 2 seconds (tick) as the preview's (peekSync), or by the
// data version the screen of the repository started in reads.
func (c *CrossModel) dashResSync(tick bool) tea.Cmd {
	d := c.dash
	if d == nil || c.page != pageDash || c.inner != nil || d.sec != readmodel.DashApprovals {
		return nil
	}
	marks := map[string]string{}
	where := map[string][2]string{}
	for _, r := range c.dashAll()[readmodel.DashApprovals] {
		q := r.Request
		if r.Kind != readmodel.DashRequest || q == nil || r.ChangeID == "" {
			continue
		}
		k := resKey(r.Key, r.ChangeID)
		if _, ok := where[k]; !ok {
			marks[k] = c.dashResStamp(r.Key, tick)
		}
		marks[k] += fmt.Sprint(q.ID, q.State, q.Waiting, q.UpdatedAt.UnixNano(), ";")
		where[k] = [2]string{r.Key, r.ChangeID}
	}
	var cmds []tea.Cmd
	for k, mark := range marks {
		s := d.res[k]
		if s == nil {
			s = &dashRes{}
			d.res[k] = s
		}
		if s.mark == mark || s.busy == mark {
			continue
		}
		key, id := where[k][0], where[k][1]
		if !c.peekable(key) {
			s.mark, s.items, s.err, s.notOpen = mark, nil, "", true
			continue
		}
		s.notOpen = false
		s.busy = mark
		cmds = append(cmds, c.dashResLoad(key, id, mark))
	}
	return tea.Batch(cmds...)
}

// dashResStamp is what tells a write to repository key's store: the data version its
// screen read (the repository started in), else its store's stamp, read again on tick.
func (c *CrossModel) dashResStamp(key string, tick bool) string {
	if c.isHere(key) {
		if c.here != nil {
			return fmt.Sprint("dv", c.here.dv, ";")
		}
		return ""
	}
	if c.opt.Stamp == nil {
		return ""
	}
	if s, ok := c.dash.resStamp[key]; ok && !tick {
		return s
	}
	s := c.opt.Stamp(key) + ";"
	c.dash.resStamp[key] = s
	return s
}

// dashResLoad reads the results of change id of repository key (its store opened only for
// it, as the preview's), stopped as the other readings are when a repository is gone into.
func (c *CrossModel) dashResLoad(key, id, mark string) tea.Cmd {
	var q Reads
	if c.isHere(key) && c.opt.Here.Options.Query != nil {
		q = c.opt.Here.Options.Query
	}
	peek, ctx, at := c.opt.Peek, c.bg, c.ticket()
	read := func() (r dashResRead) {
		if q == nil {
			if peek == nil {
				return dashResRead{err: errDashResNoRead}
			}
			opt, closeFn, err := peek(ctx, key)
			if err != nil {
				return dashResRead{err: err}
			}
			if closeFn != nil {
				defer closeFn()
			}
			if q = opt.Query; q == nil {
				return dashResRead{err: errDashResNoRead}
			}
		}
		r.items, r.more, r.err = dashReadResults(ctx, q, id)
		return r
	}
	return func() tea.Msg { return dashResMsg{k: resKey(key, id), mark: mark, Reply: late.Of(at, read())} }
}

// dashReadResults are the results of change id's requests, by request, and how many of
// each are past dashResultsMax.
func dashReadResults(ctx context.Context, q Reads, id string) (map[string][]readmodel.DashResultItem, map[string]int, error) {
	ov, err := q.Overview(ctx, me, id)
	if err != nil {
		return nil, nil, err
	}
	ds, err := q.Drafts(ctx, me, id)
	if err != nil {
		return nil, nil, err
	}
	ms, err := q.Messages(ctx, me, id, "")
	if err != nil {
		return nil, nil, err
	}
	first := map[string]readmodel.Comment{}
	about := map[string]bool{} // the threads on the title and body
	for _, th := range ov.Threads {
		about[th.ID] = th.About != nil
		if len(th.Comments) > 0 {
			first[th.ID] = th.Comments[0]
		}
	}
	out, more := map[string][]readmodel.DashResultItem{}, map[string]int{}
	add := func(req string, it readmodel.DashResultItem) {
		if len(out[req]) < dashResultsMax {
			out[req] = append(out[req], it)
			return
		}
		more[req]++
	}
	for _, d := range ds.Drafts {
		if d.Request == "" {
			continue
		}
		st := d.Proposal
		if st == "" {
			// The user's now: edited and so accepted.
			st = "edited"
		}
		// A thread's plan has an id of its own: the thread may have a reply proposal too
		// (design-agent.md 4 章).
		rid := d.Thread
		if isPlan(d) {
			rid = "p" + d.Thread
		}
		it := readmodel.DashResultItem{ID: rid, Thread: d.Thread, Kind: d.Kind, Path: d.Path, Line: d.Line, Body: d.Body, State: st, Rewrite: d.Rewrite != nil}
		if f, ok := first[d.Thread]; ok && (d.Kind == "thread_reply" || isPlan(d)) {
			it.Author, it.Said = f.Author, f.Body
		}
		add(d.Request, it)
	}
	for _, m := range ms.Messages {
		if m.Kind != "discarded" || m.Request == "" {
			continue
		}
		it := readmodel.DashResultItem{ID: "m" + m.ID, Thread: m.Thread, Path: m.Path, Line: m.Line, Body: m.Body,
			State: "discarded"}
		if m.ProposalKind == kindPlan {
			it.Kind, it.Rewrite = kindPlan, about[m.Thread] // (a plan thrown away: told as one)
		}
		add(m.Request, it)
	}
	// A fix's commit yugao checked, while its worktree is there (thrown away, it goes). One
	// asked before the pull request has no worktree and no result to accept: its commits are
	// on the change's branch (local-canvas design-ask.md 4.4).
	rs, err := q.Requests(ctx, me, id)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rs.Requests {
		if r.Kind != string(review.RequestFix) || r.ResultOID == "" || r.Worktree == "" {
			continue
		}
		st := "waiting"
		switch {
		case r.Pushed:
			st = "pushed"
		case r.Accepted:
			st = "accepted"
		}
		add(r.ID, readmodel.DashResultItem{ID: "f" + r.ID, Kind: "fix", Path: r.Worktree, Body: r.ResultNote, State: st,
			OID: r.ResultOID})
	}
	return out, more, nil
}

// gotDashRes keeps the results read, when they are of the reading wanted.
func (c *CrossModel) gotDashRes(msg dashResMsg) {
	if c.dash == nil {
		return
	}
	s := c.dash.res[msg.k]
	if s == nil || s.busy != msg.mark {
		return
	}
	s.busy = ""
	read, ok := msg.Take(c.genSlot())
	if !ok {
		// Read before a repository was gone into (and stopped): read again when wanted.
		return
	}
	s.mark, s.items, s.more, s.err = msg.mark, read.items, read.more, ""
	if read.err != nil {
		s.items, s.more, s.err = nil, nil, termsafe.ErrorText(read.err).String()
	}
}

// dashWithResults are rows with each request's results put under its row.
func (c *CrossModel) dashWithResults(rows []readmodel.DashRow) []readmodel.DashRow {
	out := make([]readmodel.DashRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, r)
		if r.Kind == readmodel.DashGroup {
			// A group's items under its band (dash_groups.go).
			out = append(out, r.GroupItems...)
			continue
		}
		if r.Kind != readmodel.DashRequest || r.Request == nil {
			continue
		}
		s := c.dash.res[resKey(r.Key, r.ChangeID)]
		if s == nil {
			continue
		}
		items := s.items[r.Request.ID]
		for i := range items {
			out = append(out, readmodel.DashRow{Section: readmodel.DashApprovals, Kind: readmodel.DashResult, Key: r.Key,
				Repo: r.Repo, Number: r.Number, Title: r.Title, Updated: r.Updated, ChangeID: r.ChangeID,
				Request: r.Request, Result: &items[i]})
		}
	}
	return out
}

// dashNextRequest puts the cursor on the next (or, back, the previous) request's row.
func (c *CrossModel) dashNextRequest(rows []readmodel.DashRow, cur int, fwd bool) {
	step := 1
	if !fwd {
		step = -1
	}
	for i := cur + step; i >= 0 && i < len(rows); i += step {
		if rows[i].Kind == readmodel.DashRequest {
			c.dash.live = false
			c.dash.sel[c.dash.sec] = rows[i].ID()
			return
		}
	}
	c.setStatus(tDashNoRequest.In(c.lang))
}

// dashResultKey is a (accept), e (edit and accept) or x (throw away) on result r: the
// agent tab's, on the preview's screen of its change, with its proposal picked.
func (c *CrossModel) dashResultKey(r readmodel.DashRow, s string) tea.Cmd {
	it := r.Result
	if it.Kind == "fix" {
		return c.dashFixKey(r, s)
	}
	switch it.State {
	case "discarded":
		c.setStatus(tDashResGone.In(c.lang))
		return nil
	case "accepted", "edited":
		c.setStatus(tConvAlready.In(c.lang))
		return nil
	}
	pm := c.peekShown(r)
	if pm == nil || !pm.convHere() {
		c.setStatus(tDashResReading.In(c.lang))
		return nil
	}
	t, ok := pm.stack[len(pm.stack)-1].(*tabsView)
	if !ok {
		return nil
	}
	pm.reqFilter, t.agent.sel = r.Request.ID, it.Thread
	// The row's kind is the one acted on: a thread's reply proposal or its plan (never the
	// reply's Discard for a plan, design-agent.md 4 章).
	// Found here and not kept as the thread's pick (propPick): the preview has no tab to
	// take a pick back with, and would stay on this kind once it is decided.
	var p readmodel.DraftItem
	ok = false
	if es, at := t.agent.current(pm); at >= 0 {
		for _, x := range es[at].props {
			if isPlan(x) == (it.Kind == kindPlan) {
				p, ok = x, true
				break
			}
		}
	}
	if !ok || p.Thread != it.Thread || p.Body != it.Body {
		// Not read so on the preview's screen yet (or gone since), or rewritten since the
		// row was read: what the row shows is what is acted on, never another text.
		c.setStatus(tDashResReading.In(c.lang))
		return nil
	}
	if p.Proposal != "waiting" {
		// Accepted since the row was read: said here, as the row would be. (x on an accepted
		// plan asks first, on the screens of its change only.)
		c.setStatus(tConvAlready.In(c.lang))
		return nil
	}
	// (a rewrite of the title and body never from here: the row has its note alone)
	if _, whole := c.peek.whole[propKey(p)]; s == "a" && (p.Rewrite != nil || !whole && !c.dashResultWhole(it)) {
		return c.dashOpenProposal(r, p)
	}
	return c.peekWrapStatus(pm.actOnProposal(s, p))
}

// dashResultWhole reports whether result it's row shows all that the agent wrote: a text of
// one line, not cut.
func (c *CrossModel) dashResultWhole(it *readmodel.DashResultItem) bool {
	body := oneLine(it.Body)
	if body == "" || body != strings.TrimSpace(it.Body.String()) {
		return false
	}
	lines := c.dashResultLines(it, panelInner(max(c.width, 20)-c.dashPreviewW()))
	l, ok := strings.CutSuffix(strings.TrimRight(lines[len(lines)-1], " "), tDashResWaiting.In(c.lang))
	return ok && strings.HasSuffix(strings.TrimRight(l, " "), " "+body)
}

// dashFixKey is a (accept: a mark, pushed from the confirmation to send), x (throw the
// worktree away) or e (ask @f again, with a note) on fix result r (design-agent.md 4 章).
func (c *CrossModel) dashFixKey(r readmodel.DashRow, s string) tea.Cmd {
	if s == "e" {
		under, ok := c.dashRowOf(r)
		if !ok {
			c.setStatus(tDashReqNoRow.In(c.lang))
			return nil
		}
		c.enterThen = func(m *Model) tea.Cmd { return m.openAskFix() }
		sel := c.dash.sel[c.dash.sec]
		cmd := c.dashEnterOn(under, tabOverview)
		c.dash.sel[c.dash.sec] = sel
		if cmd == nil {
			c.enterThen = nil
		}
		return cmd
	}
	pm := c.peekShown(r)
	if pm == nil {
		c.setStatus(tDashResReading.In(c.lang))
		return nil
	}
	return c.peekWrapStatus(pm.actOnFix(s, r.Request.ID, r.Result.State == "accepted" || r.Result.State == "pushed"))
}

// actOnFix is a (accept) or x (throw away) on fix request id's result (accepted: the user
// accepted it already).
func (m *Model) actOnFix(s, id string, accepted bool) tea.Cmd {
	rv := m.opt.Review
	if rv == nil {
		return nil
	}
	switch s {
	case "a":
		if accepted {
			m.setStatus(tConvAlready.In(m.lang))
			return nil
		}
		var dirty bool
		return m.write(tFixAcceptedOK.In(m.lang), func(ctx context.Context) error {
			var err error
			dirty, err = rv.AcceptFix(ctx, me, id)
			return err
		}, func(m *Model) {
			if dirty {
				m.setStatus(tFixAcceptedDirty.In(m.lang))
			}
		})
	case "x":
		return m.write(tFixDiscardedOK.In(m.lang), func(ctx context.Context) error {
			return rv.DiscardFix(ctx, me, id)
		}, nil)
	}
	return nil
}

// openAskFix opens the screen to ask the agents with a fix (@f) picked.
func (m *Model) openAskFix() tea.Cmd {
	cmd := m.openAsk(review.RequestFix)
	v, ok := m.top().(*askView)
	if !ok {
		return cmd
	}
	return tea.Batch(cmd, v.readIgnored(m))
}

// dashEnterResult is enter on result r: its change opened with its thread on top (the
// PR's place of it).
func (c *CrossModel) dashEnterResult(r readmodel.DashRow) tea.Cmd {
	under, ok := c.dashRowOf(r)
	if !ok {
		c.setStatus(tDashReqNoRow.In(c.lang))
		return nil
	}
	thread, lang := r.Result.Thread, c.lang
	if thread != "" {
		c.enterThen = func(m *Model) tea.Cmd {
			if m.findThread(thread) == nil {
				m.setStatus(tDashResNoThread.In(lang))
				return nil
			}
			return m.openThread(thread)
		}
	}
	cmd := c.dashEnterOn(under, tabComments)
	c.dash.sel[c.dash.sec] = r.ID()
	if cmd == nil {
		c.enterThen = nil
	}
	return cmd
}

// dashSend is S on row r of section 4: its change opened with the confirmation to send
// on top, as the review screen's S opens it (and refuses it: a sending not ended; on the
// agent's turn it asks first, askTakeBack).
func (c *CrossModel) dashSend(r readmodel.DashRow) tea.Cmd { return c.dashSendFrom(r, "") }

// dashSendFrom is dashSend; band ("" none) says on top of the confirmation screen that it
// was opened from outside, whose keys wait a second (tui-open design-tui.md 5 章の 6).
func (c *CrossModel) dashSendFrom(r readmodel.DashRow, band string) tea.Cmd {
	under, why, err := c.dashSendRow(r, band)
	switch {
	case err != nil:
		c.setErr(err)
		return nil
	case why != (i18n.Text{}):
		c.setStatus(why.In(c.lang))
		return nil
	}
	c.enterBand = band
	c.enterThen = func(m *Model) tea.Cmd {
		if m.artifactsDue() {
			// What waits is an artifact: its list, not a confirmation (the approval is of one
			// proposal, chosen there), so nothing of it waits for a band.
			m.outside = nil
			return m.openArtifacts()
		}
		m.remoteConfirm = band
		cmd := m.oview.key(m, "S")
		if cmd == nil {
			m.remoteConfirm = "" // no screen is on its way
		}
		return cmd
	}
	sel := c.dash.sel[c.dash.sec]
	cmd := c.dashEnterOn(under, tabOverview)
	c.dash.sel[c.dash.sec] = sel
	if cmd == nil {
		c.enterThen = nil
	}
	return cmd
}

// dashSendRow is the row whose change S on row r opens with the confirmation to send, or
// why it is refused: a status (why) or an error. dashSendFrom and the keys' line
// (dashKeys) both ask it. band is dashSendFrom's: only a screen asked for from outside is
// refused here on the agent's turn (the row is from before; the change read again says the
// last word, askTakeBack).
func (c *CrossModel) dashSendRow(r readmodel.DashRow, band string) (under readmodel.DashRow, why i18n.Text, err error) {
	under = r
	if it := r.GroupItem; r.Kind == readmodel.DashGroupItem && it != nil && it.Kind == readmodel.ScreenReview && r.Theirs != nil {
		// A review of a group: its change's own row, not the one of GitHub's search, which has
		// no confirmation (openspec/changes/archive/2026-12-23-approval-marks design.md 2.3).
		under.Kind = readmodel.DashTheirs
	} else if r.Kind == readmodel.DashRequest || r.Kind == readmodel.DashResult || r.Kind == readmodel.DashGroupItem {
		var ok bool
		if under, ok = c.dashRowOf(r); !ok {
			return r, tDashReqNoRow, nil
		}
	}
	switch {
	case under.Kind != readmodel.DashChange && under.Kind != readmodel.DashApproval && under.Kind != readmodel.DashTheirs,
		!under.Imported():
		return under, tDashNoSend, nil
	case under.Turn == "agent" && band != "":
		return under, why, app.ErrAgentTurnRespond
	}
	return under, why, nil
}

// dashCanSend reports whether S on row r opens the confirmation to send (dashSendRow).
func (c *CrossModel) dashCanSend(r readmodel.DashRow) bool {
	_, why, err := c.dashSendRow(r, "")
	return err == nil && why == (i18n.Text{})
}

// dashApprovalBody is section 4's table, w cells wide: the line saying what it is, notes,
// then room lines of notes and rows (a result of a reply 2 lines, and with tall a review),
// the cursor's kept in sight.
func (c *CrossModel) dashApprovalBody(rows []readmodel.DashRow, cur, w, room int, tall bool, notes []string, now time.Time) []string {
	out := append([]string{stDim.Render(cut(" "+tDashResIntro.In(c.lang), w))}, notes...)
	var items itemLines
	c.dash.laneCol = laneColumn(c.dash.filters[readmodel.DashApprovals].lane, rows)
	for _, r := range rows {
		lines := c.dashApprovalRow(r, w, now)
		if tall && r.Review != nil {
			indent := "    "
			if r.Kind == readmodel.DashGroupItem {
				indent += " "
			}
			lines = append(lines, c.reviewMarksLine(r.Review, indent, w, now))
		}
		items.add(lines...)
	}
	return append(out, items.view(&c.dash.off, cur, max(room-len(notes), 1), w)...)
}

// dashApprovalRow is row r of section 4 as its lines: a request's 段, a result, or an
// approval of approval list.
func (c *CrossModel) dashApprovalRow(r readmodel.DashRow, w int, now time.Time) []string {
	l := c.lang
	band := func(s string) string {
		t := cut(" "+gl().Rule+gl().Rule+" "+s+" ", w)
		return t + strings.Repeat(gl().Rule, max(w-cellWidth(t), 0))
	}
	where := c.repoLabel(r.Key, r.Repo)
	if r.Number > 0 {
		where += " #" + itoa(r.Number)
	} else if r.Kind == readmodel.DashRequest && r.Title != "" {
		// A request of a change before its PR names the change by its title (#243).
		where += " " + oneLine(r.Title)
	}
	switch r.Kind {
	case readmodel.DashRequest:
		q := r.Request
		if q == nil {
			return []string{" ?"}
		}
		parts := []string{gl().Agent + " " + crossKindWord(l, *q) + " " + where}
		if r.Lane != "" {
			// The change's lane (approval-lane design-ui.md 1.3): shown, never narrowed by.
			parts = append(parts, string(r.Lane))
		}
		if a := ago(c.lang, now, q.CreatedAt); a != "" {
			parts = append(parts, a)
		}
		if q.Note != "" {
			parts = append(parts, tDashReqNote.F(l, oneLine(q.Note)))
		}
		st := crossStateWord(l, *q)
		if q.Stale(now) {
			st = "⚠ " + st
		}
		parts = append(parts, st)
		if rel := reqReleasedWord(l, q.State, q.ResultNote.String()); rel != "" {
			parts = append(parts, rel)
		}
		if q.Threads > 0 {
			parts = append(parts, tDashReqThreads.F(l, q.Threads))
		}
		if q.Waiting > 0 {
			parts = append(parts, tDashReqWaiting.F(l, q.Waiting))
		}
		switch s := c.dash.res[resKey(r.Key, r.ChangeID)]; {
		case s == nil:
		case s.more[q.ID] > 0:
			parts = append(parts, tDashResMore.N(l, s.more[q.ID], s.more[q.ID]))
		case s.notOpen:
			parts = append(parts, tDashResNotOpen.In(l))
		case s.err != "":
			parts = append(parts, tDashResUnread.F(l, s.err))
		}
		line := band(strings.Join(parts, tSep.In(l)))
		if q.Stale(now) {
			return []string{stWarn.Render(line)}
		}
		return []string{stHeader.Render(line)}
	case readmodel.DashResult:
		return c.dashResultLines(r.Result, w)
	case readmodel.DashGroup:
		return c.dashGroupLines(r, w, now)
	case readmodel.DashGroupItem:
		return c.dashGroupItemLines(r, w)
	}
	_, talk := c.dashApprovalCols(r, now)
	s := tDashSendSection.In(l) + " " + where + " " + oneLine(r.Title)
	if c.dash.laneCol {
		// Its lane, while section 4 is not narrowed to one (design-ui.md 1.3).
		lane := tDashLaneNone.In(l)
		if r.Lane != "" {
			lane = cut(string(r.Lane), laneColW)
		}
		s += tSep.In(l) + lane
	}
	if talk != "" {
		s += tSep.In(l) + talk
	}
	return []string{band(s)}
}

// laneColW is how much of a lane an approval's row of section 4 shows.
const laneColW = 16

// laneColumn reports whether the approvals' rows of section 4 (rows, as shown) show their
// lanes (design-ui.md 1.3): when one of its approvals or groups has a lane, and the
// section is not narrowed to one lane (lane, its lane:).
func laneColumn(lane string, rows []readmodel.DashRow) bool {
	if lane != "" && lane != dashNoLane {
		return false
	}
	for _, r := range rows {
		if r.Lane != "" && laneCounted(r) {
			return true
		}
	}
	return false
}

// dashResultLines are result it's lines: where it goes (and the comment it answers), then
// what the agent wrote and its state flush right.
func (c *CrossModel) dashResultLines(it *readmodel.DashResultItem, w int) []string {
	l := c.lang
	if it == nil {
		return []string{" ?"}
	}
	if it.Kind == "fix" {
		st := tDashResWaiting.In(l)
		switch it.State {
		case "accepted":
			st = tDashResFixAccepted.In(l)
		case "pushed":
			st = tDashResFixPushed.In(l)
		}
		head := "   " + gl().Agent + " " + tDashResFix.In(l) + " " + shortOID(it.OID) + tSep.In(l) + oneLine(it.Path)
		lines := []string{spreadCut(head, st, w)}
		if it.Body != "" {
			lines = append(lines, cut("     "+tDashResFixWord.F(l, oneLine(it.Body)), w))
		}
		return lines
	}
	place := ""
	switch {
	case it.Kind == "review_body":
		place = tAskConv.In(l)
	case it.Path != "" && it.Line > 0:
		place = oneLine(it.Path) + ":" + itoa(it.Line)
	case it.Path != "":
		place = oneLine(it.Path)
	}
	what := tDashResLine.In(l)
	switch it.Kind {
	case "thread_reply":
		what = tDashResReply.In(l)
	case "review_body":
		what = tDashResBody.In(l)
	case kindPlan:
		if what = tAgentPlanProp.In(l); it.Rewrite {
			what = tRewriteProp.In(l)
		}
	}
	var st string
	switch it.State {
	case "waiting":
		st = tDashResWaiting.In(l)
	case "accepted":
		st = tDashResAccepted.In(l)
	case "edited":
		st = tDashResEdited.In(l)
	default:
		st = tDashResDiscarded.In(l)
	}
	mark := "✎"
	if it.State == "discarded" {
		mark = "✗"
	}
	if it.Said != "" {
		head := "   " + place
		if it.Author != "" {
			head += " " + oneLine(it.Author)
		}
		head += tQuoted.F(l, oneLine(it.Said))
		body := "     " + gl().SepFocus + " " + mark + " " + what + " " + oneLine(it.Body)
		return []string{cut(head, w), spreadCut(body, st, w)}
	}
	s := "   " + mark + " " + what
	if place != "" {
		s += " " + place
	}
	return []string{spreadCut(s+" "+oneLine(it.Body), st, w)}
}

// spreadCut is l cut to leave room for r, and r flush right, on w cells.
func spreadCut(l, r string, w int) string {
	rw := cellWidth(r)
	return spread(cut(l, max(w-rw-2, 1)), r, w)
}
