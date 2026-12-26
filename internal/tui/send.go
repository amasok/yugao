package tui

// The screen of everything a change sends (#419, openspec/changes/archive/2026-12-26-send-all design.md 2・3 章,
// design-entry.md 1 章): S opens it from any tab and screen of the change, one's own with a
// pull request or before it, and another person's (what those two have of their own:
// send_scenes.go).
// A row is one thing to send; y approves what is picked, all at once, with nothing asked
// after it, and the same screen then shows how the sending goes (send_progress.go). A row's
// contents are on the right, or over the screen (send_item.go), where a text is read before
// it goes.

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

type (
	// sendListMsg is the list read to open the screen, the cursor to go on the row sel.
	sendListMsg struct {
		prepAsk
		sel string
		late.Reply[changeTicket, sendListRead]
	}
	sendListRead struct {
		readmodel.SendTogether
		ovs map[string]*readmodel.Overview // of several changes, by id
		err error
	}
	// sendViewMsg is what was read or written behind the screen, to be done on it while it
	// is there: on the stack, or left for the diff.
	sendViewMsg = late.Reply[*sendView, func(*Model) tea.Cmd]
	// sendAllMsg is what came of y. What was approved is sent whatever is on show.
	sendAllMsg struct {
		v     *sendView
		parts []*sendPart // those something of was approved of
		err   error
		left  error // approved, but a stack left was not sent again
	}
)

// keptKey is the cursor's place on the line of what is not sent.
const keptKey = "\x00kept"

// SendPicks are the rows the user put in or took out, by change and row, for as long as the
// TUI runs: each only for the contents it was chosen on.
type SendPicks struct {
	picks map[string]map[string]sendPick
	added map[string][]readmodel.RespondReviewer // the reviewers typed (a)
	// choices are those of the whole approval, by change, till it is approved.
	choices map[string]sendChoices
}

// sendPick is one: on, or out when it was the user who took it out.
type sendPick struct {
	on, out bool
	token   string // sendToken
	suggest string // sendSuggested
}

// sendSuggested tells the suggestion to withdraw r from another ("": none).
func sendSuggested(r readmodel.SendRow) string {
	if s := r.Suggested; s != nil {
		return strings.Join([]string{s.ID, itoa(s.Version), s.Reason.String()}, "\x00")
	}
	return ""
}

// of reports whether p is still of r: one put in, only as it was, for one an agent has
// suggested withdrawing since is to be put in again.
func (p sendPick) of(r readmodel.SendRow) bool {
	return p.token == sendToken(r) && (!p.on || r.Suggested == nil || p.suggest == sendSuggested(r))
}

// sendToken is the contents of r a choice is of.
func sendToken(r readmodel.SendRow) string {
	return strings.Join([]string{r.Digest, r.RunsDigest, itoa(r.Threads), r.Name.String()}, "\x00")
}

func (m *Model) picks() *SendPicks {
	if m.opt.SendPicks == nil {
		m.opt.SendPicks = &SendPicks{}
	}
	return m.opt.SendPicks
}

func (p *SendPicks) set(change string, r readmodel.SendRow, on, out bool) {
	if p.picks == nil {
		p.picks = map[string]map[string]sendPick{}
	}
	if p.picks[change] == nil {
		p.picks[change] = map[string]sendPick{}
	}
	p.picks[change][r.Key] = sendPick{on: on, out: out, token: sendToken(r), suggest: sendSuggested(r)}
}

// keep holds the choices c of change on to the next time its list is opened.
func (p *SendPicks) keep(change string, c sendChoices) {
	if p.choices == nil {
		p.choices = map[string]sendChoices{}
	}
	p.choices[change] = c
}

// kept are the choices held for l, opened anew: the kind of a review only for the commit it
// was picked on.
func (p *SendPicks) kept(change string, l readmodel.SendList) sendChoices {
	c := p.choices[change]
	if l.Review == nil || l.Review.HeadOID != c.eventOf {
		c.event, c.eventOf = "", ""
	}
	return c
}

// sendView is the screen (a view, a busyView, a grabView, an mdView and a draftView).
type sendView struct {
	confirmBase
	// The pull request the cursor is on, of those on the screen: the one it was opened on
	// (root) and what an agent asked for together with it (group, nil: nothing; gid: its id,
	// kept while what was approved of it is sent). send_together.go.
	*sendPart
	parts  []*sendPart
	root   string
	group  *readmodel.GroupScreen
	gid    string
	sel    string // the key of the row under the cursor, or keptKey
	at     int    // its place among all the rows, for when it is gone
	memos  bool   // the local memos are shown
	add    *nameInput
	item   *sendItemView // the contents over the screen (nil: closed)
	readAt time.Time

	// The contents: their scroll, drawn (m) and whole (d; of a push, what is not reviewed).
	toff         int
	drawn, whole bool
	// ends is when the end of a text, or of what a push runs, was first on show (endKey);
	// end whether it was at the last drawing.
	ends    map[string]time.Time
	end     bool
	page    int // the lines of contents on show then
	marking bool

	asked, got int // the readings again asked for, and the last one taken
	// polling: how the sending stands is being read, and pollMore: once more after that.
	polling, pollMore bool
	// others is othersStamp as the lists were read on.
	others string
	// from is the place S was pressed on, gone back to when the screen was left for the diff
	// (jumped) and its stack is not there any more.
	from    navPlace
	hasFrom bool
	jumped  bool
	over    view // the artifacts' screen S was pressed on, which is no place (nil: another)
	// home: S was pressed on a row of the dashboard: leaving goes back there (innerKey).
	home bool
}

func (*sendView) asksAgent() {}

// sendStamp is what of the change makes its list be read again.
type sendStamp struct {
	rows, unseen, held, failed int
	head, github, text         string
	suggested                  int
	draft                      bool
	stack                      string // the agent's proposal of the stack
}

func sendStampOf(ov *readmodel.Overview) sendStamp {
	s := sendStamp{rows: ov.ToSend.Rows, unseen: ov.ToSend.Unseen, held: ov.ToSend.Held, failed: ov.ToSend.Failed, head: ov.HeadOID,
		text: ov.TextBase, suggested: ov.Suggested}
	if ov.PR != nil {
		s.github, s.draft = ov.PR.GitHubHeadOID, ov.PR.IsDraft
	}
	if p := ov.StackAsk; p != nil {
		s.stack = p.Choice + " " + p.At.Format(time.RFC3339Nano)
	}
	return s
}

// toSendView is the screen on the stack, or the one left for the diff (nil: none).
func (m *Model) toSendView() *sendView {
	if v := viewOf[*sendView](m); v != nil {
		return v
	}
	return m.toSendKept
}

// sendKey is S and M on every tab and screen of the change (design-entry.md 1 章): sel is
// the row the cursor goes on ("": the first not read). false: the key is another.
func (m *Model) sendKey(s, sel string) (tea.Cmd, bool) {
	ov := m.ov
	if !(s == "S" || s == "M") || ov == nil {
		return nil, false
	}
	theirs := isTheirs(ov.BoardItem)
	switch {
	case !theirs && (m.opt.Publish == nil || ov.State != "open" && ov.State != "published"):
		return nil, false
	case s == "M":
		return m.mergeKey(), true
	case theirs:
		return m.sendTheirs(sel), true
	case ov.State == "open":
		return m.openBefore(sel), true
	}
	return m.openToSend(sel, ""), true
}

// mergeKey is M on a change: the merge's own screen, or why there is none.
func (m *Model) mergeKey() tea.Cmd {
	switch {
	case m.ov == nil:
	case isTheirs(m.ov.BoardItem):
		m.setStatus(tOvNotOnTheirs.In(m.lang))
	case m.ov.State == "published":
		return m.openMerge()
	default:
		m.setStatus(tMergeNotYet.In(m.lang))
	}
	return nil
}

// openBefore is S and P (sel: the row of the pull request) on a change without a pull
// request: a head that has one is linked to it, or said to have one, first (auto_link.go).
func (m *Model) openBefore(sel string) tea.Cmd {
	if v := m.toSendView(); v != nil && v.has(m.ov.ID) {
		return m.askToSend(sel, "")
	}
	if m.linkProposed() {
		// The list has the link when it was asked for together with others, and says to
		// approve it with B when not.
		return m.openToSend(sel, "")
	}
	return m.autoFirst(func(m *Model) tea.Cmd {
		note := ""
		if m.ov.State == "published" {
			note = tToSendPRMade.In(m.lang) // (linked meanwhile)
		}
		return m.openToSend(sel, note)
	})
}

// openMerge is M on one's own pull request.
func (m *Model) openMerge() tea.Cmd {
	if m.unfinishedOutbox() && !m.stuck() {
		m.setStatus(tSendingWait.In(m.lang))
		return nil
	}
	return m.prepareMerge()
}

// sendTheirs is S on another person's pull request: the review to send
// (openspec/changes/archive/2026-12-06-review-others design-review.md 2 章).
func (m *Model) sendTheirs(sel string) tea.Cmd {
	switch {
	case m.opt.Publish == nil:
		return nil
	case m.ov.State != "open":
		m.setStatus(tNotOpen.In(m.lang))
		return nil
	}
	return m.openToSend(sel, "")
}

// openToSend opens the list on the row sel. On the agent's turn it asks to take the turn
// back first; n opens it all the same when it has what does not wait for the turn, or what
// an approval left to be given up. One on its way opens at once, to be followed.
func (m *Model) openToSend(sel, note string) tea.Cmd {
	ov, open := m.ov, m.toSendView()
	left := ov.State == "open" && m.stuck()
	if ov.Turn == "agent" && (left || !m.unfinishedOutbox()) && (open == nil || !open.has(ov.ID)) {
		if m.prClosed() {
			m.setErr(app.ErrPRNotOpen)
			return nil
		}
		timed, untimed, refuse := tTakeBackSend, tTakeBackSendNoTime, app.ErrAgentTurnRespond
		if ov.State == "open" && !isTheirs(ov.BoardItem) {
			timed, untimed, refuse = tTakeBackPublish, tTakeBackPublishNoTime, app.ErrAgentTurnPublish
		}
		home := m.askFrom != nil && m.askFrom.home
		send := func(m *Model) tea.Cmd {
			at := m.askedHere()
			at.home = home
			return m.askedFrom(at, func(m *Model) tea.Cmd { return m.askToSend(sel, note) })
		}
		cmd := m.askTakeBack(timed, untimed, refuse, send)
		if m.confirm != nil && (left || m.anyTurn()) {
			m.confirm.no = func() tea.Cmd { return send(m) }
		}
		return cmd
	}
	return m.askToSend(sel, note)
}

// anyTurn reports whether the change has something to send whoever's turn it is: a rewrite
// of the title and the body, or an artifact.
func (m *Model) anyTurn() bool {
	pr := m.ov.PR
	return m.ov.PREdit != nil || pr != nil && pr.Artifacts != nil && pr.Artifacts.Drafts > 0
}

// askToSend reads the list and opens it on the row sel ("": the first not read), or goes
// back to the one there. note is said once it is open.
func (m *Model) askToSend(sel, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	if v := m.toSendView(); v != nil && v.has(m.ov.ID) {
		return m.backToSend(v, sel, note)
	}
	id := m.ov.ID
	m.setStatus(tToSendReading.In(m.lang))
	ask := prepAsk{id: id, note: note, at: askedFor[*sendView](m)}
	return func() tea.Msg {
		return sendListMsg{prepAsk: ask, sel: sel, Reply: late.Of(ask.ticket(), m.readToSend(id, ""))}
	}
}

// apply opens the screen with the list read for it.
func (msg sendListMsg) apply(m *Model) tea.Cmd {
	m.outsideRead(msg.at)
	got, ok := msg.Take(m.changeSlot())
	switch {
	case !ok:
		m.notOpened(msg.at)
		return nil
	case errors.Is(got.err, app.ErrSeveralLayers):
		// Published with the layers under it, on the screen of the layers.
		return m.askedFrom(msg.at, func(m *Model) tea.Cmd { return m.prepareSeveral(m.stuck(), msg.note) })
	case got.err != nil:
		m.setErr(got.err)
		return m.reload()
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		v := newSendView(msg.id)
		v.home = at.home
		v.from, v.hasFrom = m.here()
		if a := viewOf[*artifactsView](m); a != nil {
			v.over = a
		}
		if old := m.toSendView(); old != nil {
			m.drop(old)
		}
		m.toSendKept = nil
		m.pushView(v)
		v.put(m, got)
		v.goTo(m, msg.sel, msg.note)
		m.opened(at, v)
		return m.reload()
	})
}

// goTo puts the cursor on the row sel when the list has it, else on the first not read; a
// row asked for and not there is said, unless note is. The row is of the change open.
func (v *sendView) goTo(m *Model, sel, note string) {
	m.status = ""
	if p := v.part(m.changeID); p != nil {
		v.sendPart = p
	}
	has := func(k string) bool {
		return slices.ContainsFunc(v.list.Rows, func(r readmodel.SendRow) bool { return r.Key == k })
	}
	if id, ok := strings.CutPrefix(sel, sendThreadKey); ok && !has(sel) && has(sendResolveKey+id) {
		sel = sendResolveKey + id
	}
	v.toff = 0
	if has(sel) {
		v.sel = sel
		if r := v.row(); r != nil && r.Memo {
			v.memos = true
		}
	} else {
		v.sel = ""
		rows := v.rows()
		mine := func(x sendAt) bool { return x.p == v.sendPart }
		first := max(slices.IndexFunc(rows, mine), 0)
		if i := v.nextUnread(first - 1); i >= 0 && (sel == "" || mine(rows[i])) {
			first = i
		}
		if len(rows) > 0 {
			v.putOn(rows, first)
		}
	}
	v.settle(m)
	if note != "" {
		m.setStatus(note)
	}
}

// The beginnings of the rows' keys (app's send_list.go).
const (
	sendThreadKey   = "thread:"
	sendResolveKey  = "resolve:"
	sendArtifactKey = "artifact:"
	sendRequestKey  = "request:"
	sendEditKey     = "edit"
)

// backToSend shows the screen v again: over it nothing any more, or once more on the stack
// when it was left for the diff. It is read again for what was written meanwhile.
func (m *Model) backToSend(v *sendView, sel, note string) tea.Cmd {
	var cmd tea.Cmd
	if i := slices.Index(m.stack, view(v)); i >= 0 {
		m.stack = m.stack[:i+1]
		v.item = nil
		cmd = v.again(m, "", false)
	} else {
		cmd = m.restore(navPlace{kind: navSend, change: m.changeID})
	}
	if sel != "" {
		if v.item != nil {
			m.drop(v.item)
			v.item = nil
		}
		v.goTo(m, sel, note)
	} else if note != "" {
		m.setStatus(note)
	}
	return cmd
}

// restored puts the screen left for the diff on the stack again (nav.go).
func (v *sendView) restored(m *Model) tea.Cmd {
	m.toSendKept = nil
	m.pushView(v)
	if v.item != nil {
		m.pushView(v.item)
	}
	return v.again(m, "", false)
}

// again reads the list again; note is said once it is in (bad: as an error).
func (v *sendView) again(m *Model, note string, bad bool) tea.Cmd {
	if m.opt.Publish == nil {
		return nil
	}
	v.reads++
	v.asked++
	n, gid := v.asked, v.gid
	return func() tea.Msg {
		got := m.readToSend(v.root, gid)
		return late.Of(v, func(m *Model) tea.Cmd { return v.took(m, n, got, note, bad) })
	}
}

// took puts the reading n in place, unless a later one is there. One that failed leaves the
// screen as it was, and y waits for one that does not.
func (v *sendView) took(m *Model, n int, got sendListRead, note string, bad bool) tea.Cmd {
	v.reads = max(v.reads-1, 0)
	if n < v.got {
		return nil
	}
	v.got = n
	active := slices.ContainsFunc(got.Lists, func(l readmodel.SendList) bool { return l.Sending.Active })
	if s := m.status; s == tToSendReading.In(m.lang) || got.err == nil && !active &&
		(s == tToSendBusy.In(m.lang) || s == tApprovedSending.In(m.lang)) {
		m.status = "" // (it is over)
	}
	if got.err != nil {
		v.unread = true
		m.setErr(got.err)
		return nil
	}
	v.unread = false
	same := v.shows(got.SendTogether)
	v.put(m, got)
	if !same {
		m.holdY(v)
		if v.item != nil {
			m.holdY(v.item)
		}
	}
	if note != "" {
		m.status, m.isErr = note, bad
	}
	if r := v.row(); v.item != nil && r != nil && r.Kind == readmodel.SendRowPush && v.push.of != v.pushOf() {
		return tea.Batch(m.reload(), v.enterRow(m)) // (its contents are of another push now)
	}
	return m.reload()
}

// shows reports whether what the screen has is t, but for what the user chose on it.
func (v *sendView) shows(t readmodel.SendTogether) bool {
	if len(t.Lists) != len(v.parts) || (t.Group == nil) != (v.group == nil) ||
		t.Group != nil && (t.Group.ID != v.group.ID || t.Group.Rationale != v.group.Rationale) {
		return false
	}
	for i, p := range v.parts {
		if p.change != t.Lists[i].ChangeID || !v.as(p).showsList(t.Lists[i]) {
			return false
		}
	}
	return true
}

// showsList is shows of the cursor's pull request alone.
func (v *sendView) showsList(l readmodel.SendList) bool {
	plain := func(l readmodel.SendList) ([]readmodel.SendRow, []string) {
		rows, texts := slices.Clone(l.Rows), []string{}
		for i := range rows {
			r := &rows[i]
			r.Picked, r.TakenOut, r.Seen, r.RunsSeen = false, false, false, false
			r.Verdict, r.VerdictSeen, r.NeedsReview = "", false, false
			if r.Kind == readmodel.SendRowPublish {
				r.By, r.Agent = "", false // (seen, it says nobody)
			}
		}
		if l.Respond != nil {
			texts = append(texts, l.Respond.LocalOID, l.Respond.GitHubOID, l.Respond.PushRunsOf)
			for _, r := range l.Respond.Replies {
				texts = append(texts, r.Body.String())
			}
		}
		if pv := l.Publish; pv != nil {
			texts = append(texts, pv.Title.String(), pv.Body.String(), pv.TaskLink, pv.HeadOID, pv.BaseOID, pv.PushRunsOf, l.PushFrom)
		}
		if pv := l.Review; pv != nil {
			texts = append(texts, l.Verdict, pv.HeadOID)
			if v.choices.event == "" {
				texts = append(texts, pv.Event) // (else the user's stays)
			}
			if pv.Body != nil {
				texts = append(texts, pv.Body.Body.String())
			}
			for _, x := range pv.Lines {
				texts = append(texts, x.Label.String(), x.Body.String())
			}
			for _, x := range pv.Replies {
				texts = append(texts, x.Body.String())
			}
		}
		return rows, texts
	}
	link := func(l readmodel.SendList) (pv readmodel.LinkPreview) {
		if l.Link != nil {
			pv = *l.Link
		}
		return pv
	}
	if link(v.list) != link(l) {
		return false
	}
	a, at := plain(v.list)
	b, bt := plain(l)
	return (v.list.Draft == l.Draft || l.Publish != nil) && reflect.DeepEqual(a, b) && slices.Equal(at, bt)
}

// put makes what was read the lists, with what the user chose on their rows before.
func (v *sendView) put(m *Model, got sendListRead) {
	old := v.parts
	v.parts, v.group = nil, got.Group
	if got.Group != nil {
		v.gid = got.Group.ID
	}
	for _, l := range got.Lists {
		i := slices.IndexFunc(old, func(p *sendPart) bool { return p.change == l.ChangeID })
		p := &sendPart{change: l.ChangeID}
		if i >= 0 {
			p = old[i]
		}
		if p.list.ChangeID == "" {
			p.choices = m.picks().kept(p.change, l)
		}
		p.ov = got.ovs[p.change]
		v.parts = append(v.parts, p)
		v.as(p).putList(m, l)
	}
	if !slices.Contains(v.parts, v.sendPart) {
		v.sendPart = v.parts[0]
		v.toff = 0
	}
	v.readAt = m.opt.Now()
	v.settle(m)
	if v.item != nil && v.row() == nil {
		m.drop(v.item)
		v.item = nil
	}
	v.others = v.othersStamp(m)
	m.countToSend(v)
}

// putList is put of the cursor's pull request alone.
func (v *sendView) putList(m *Model, l readmodel.SendList) {
	if l.Respond != nil {
		pv := cloneRespond(*l.Respond)
		l.Respond = &pv
	}
	if l.Publish != nil {
		pv := *l.Publish
		pv.Reviewers = slices.Clone(pv.Reviewers)
		l.Publish = &pv
	}
	if l.Review != nil {
		pv := *l.Review
		l.Review = &pv
	}
	l.Rows = slices.Clone(l.Rows)
	for _, r := range m.picks().added[v.change] {
		addReviewer(&l, r)
	}
	v.list = l
	v.first = map[string]bool{}
	for _, r := range l.Rows {
		v.first[r.Key] = r.Picked
		if r.NeedsPush {
			// (the list has it out while the push is: the push decides, settle)
			v.first[r.Key] = r.Why == nil && r.AllSeen() && !r.Memo
		}
	}
	if v.push.of != v.pushOf() {
		v.push = pushRead{}
	}
	v.adopt, v.gen = true, m.ovGen
}

// settle picks the rows as the user chose, or as they are at first, those asked for as one
// together, and keeps the cursor on a row.
func (v *sendView) settle(m *Model) {
	for _, p := range v.parts {
		v.as(p).settleList(m)
	}
	v.together().JoinLabels()
	if v.sel == keptKey {
		return
	}
	rows := v.rows()
	i := slices.IndexFunc(rows, func(x sendAt) bool { return x.p == v.sendPart && x.r.Key == v.sel })
	if i < 0 && len(rows) > 0 {
		v.putOn(rows, min(v.at, len(rows)-1))
		return
	}
	v.at = max(i, 0)
}

// settleList is settle of the cursor's pull request alone; a reply that links to commits
// GitHub does not have goes only with the push, the pull request is made only with it, a
// review goes as one, and a link by itself.
func (v *sendView) settleList(m *Model) {
	l := &v.list
	v.choices.choose(l)
	m.picks().keep(v.change, v.choices)
	picks := m.picks().picks[v.change]
	chosen := func(r readmodel.SendRow) (sendPick, bool) {
		p, ok := picks[r.Key]
		return p, ok && p.of(r)
	}
	for i := range l.Rows {
		r := &l.Rows[i]
		r.Picked, r.TakenOut = v.wish(*r), false
		if p, ok := chosen(*r); ok {
			r.Picked, r.TakenOut = p.on, p.out
		}
		r.Picked = r.Picked && v.cannot(m, *r) == ""
	}
	l.CapLines(func(r readmodel.SendRow) bool { _, ok := chosen(r); return ok })
	l.JoinPublish()
	l.JoinReview()
	push := v.pushPicked()
	for i := range l.Rows {
		if r := &l.Rows[i]; r.NeedsPush && !push {
			r.Picked = false
		}
	}
	if slices.ContainsFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowLink && r.Picked }) {
		for i := range l.Rows {
			l.Rows[i].Picked = l.Rows[i].Kind == readmodel.SendRowLink
		}
	}
}

// cannot is why r cannot be picked whatever was read of it ("": it can once read).
func (v *sendView) cannot(m *Model, r readmodel.SendRow) string {
	switch {
	case r.Why != nil:
		return readmodel.MessageText(m.lang, r.Why).String()
	case !r.AllSeen():
		return tToSendUnseen.In(m.lang)
	}
	if pv := v.list.Respond; pv != nil && rowReply(r) && r.At >= 0 && pv.BlockedBody(pv.Replies[r.At]) {
		return pv.BodyWhy()
	}
	if pv := v.list.Review; pv != nil {
		switch {
		case r.Kind == readmodel.SendRowReview && r.Item != "":
			return pv.BodyWhy()
		case r.Kind == readmodel.SendRowLine && pv.LinesBlocked():
			return i18n.Message(m.lang, app.ErrLinesBlocked)
		}
	}
	return ""
}

func rowReply(r readmodel.SendRow) bool {
	return r.Kind == readmodel.SendRowReply || r.Kind == readmodel.SendRowComment
}

// shown are the rows on the list: the local memos only once opened, or picked.
func (v *sendView) shown() []*readmodel.SendRow {
	var out []*readmodel.SendRow
	for i := range v.list.Rows {
		if r := &v.list.Rows[i]; !r.Memo || r.Picked || v.memos {
			out = append(out, r)
		}
	}
	return out
}

// row is the row under the cursor (nil: the line of what is not sent, or none).
func (v *sendView) row() *readmodel.SendRow {
	for i := range v.list.Rows {
		if v.list.Rows[i].Key == v.sel {
			return &v.list.Rows[i]
		}
	}
	return nil
}

// nextUnread is the place among rows of the next one after i, round, that is still to be
// read (-1: none).
func (v *sendView) nextUnread(i int) int {
	rows := v.rows()
	for n := range rows {
		j := (i + 1 + n) % len(rows)
		if r := rows[j].r; !r.AllSeen() && r.Why == nil && !r.Memo {
			return j
		}
	}
	return -1
}

// picked is how many rows y sends, of every pull request.
func (v *sendView) picked() int {
	n := 0
	for _, p := range v.parts {
		for _, r := range p.list.Rows {
			if p.list.Goes(r) {
				n++
			}
		}
	}
	return n
}

// stacks reports whether what goes in a review is put on the pending review, with something
// of it there.
func (v *sendView) stacks() bool {
	pending := v.list.Respond != nil && v.list.Respond.IsPending() || v.list.Review != nil && v.list.Review.IsPending()
	return pending && slices.ContainsFunc(v.list.Rows, v.inReview)
}

// inReview reports whether r goes to GitHub in a review.
func (v *sendView) inReview(r readmodel.SendRow) bool {
	return r.Kind == readmodel.SendRowReply || r.Kind == readmodel.SendRowLine || r.Kind == readmodel.SendRowReview
}

// stacked is how many of the rows picked go to the pending review.
func (v *sendView) stacked() int {
	n := 0
	for _, p := range v.parts {
		stacks := v.as(p).stacks()
		for _, r := range p.list.Rows {
			if stacks && r.Picked && v.inReview(r) {
				n++
			}
		}
	}
	return n
}

// keeps is what is not sent of every pull request.
func (v *sendView) keeps() (k readmodel.SendKept) {
	for _, p := range v.parts {
		x := p.list.Kept
		k.Memos, k.Talks, k.Lines, k.Arts = k.Memos+x.Memos, k.Talks+x.Talks, k.Lines+x.Lines, k.Arts+x.Arts
	}
	return k
}

// kept is the line of what is not sent ("": nothing is kept).
func (v *sendView) kept(m *Model) string {
	k, l := v.keeps(), m.lang
	var parts []string
	memos := tToSendMemos
	if v.memos {
		memos = tToSendMemosShut
	}
	talks := tToSendTalks
	switch {
	case len(v.parts) > 1:
	case v.theirs(m):
		talks = tToSendTalksTheirs
	case v.before():
		talks = tToSendTalksLocal
	}
	for _, x := range []struct {
		n int
		t i18n.Text
	}{{k.Memos, memos}, {k.Talks, talks}, {k.Lines, tToSendLines}, {k.Arts, tToSendArtsLater}} {
		if x.n > 0 {
			parts = append(parts, x.t.F(l, x.n))
		}
	}
	return strings.Join(parts, tSep.In(l))
}

func (v *sendView) showsMD(*Model) bool { return v.drawn }

// drafted follows a reply saved from its input (e).
func (v *sendView) drafted(m *Model) tea.Cmd { return v.again(m, "", false) }

func (v *sendView) grabbing() bool { return v.add != nil && !v.busy }

// grab takes the keys while a reviewer's name is typed.
func (v *sendView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !v.grabbing() {
		return nil, false
	}
	return v.nameKey(m, k.String()), true
}

func (v *sendView) nameKey(m *Model, s string) tea.Cmd {
	return m.nameKey(&v.add, s, v.change, true, func(n review.ReviewerName) (bool, string) {
		for i := range v.list.Rows {
			r := &v.list.Rows[i]
			if r.Kind != readmodel.SendRowRequest || r.At < 0 {
				continue
			}
			if name, team, _ := v.reviewer(*r); team != n.Team || !strings.EqualFold(name, n.Name) {
				continue
			}
			if why := v.cannot(m, *r); why != "" {
				return true, why
			}
			v.sel = r.Key
			v.pick(m, r, true)
			return true, ""
		}
		return false, ""
	})
}

// addReviewer puts the reviewer x in l as a row, unless it is there.
func addReviewer(l *readmodel.SendList, x readmodel.RespondReviewer) (key string) {
	if l.Respond == nil && l.Publish == nil {
		return ""
	}
	key = sendRequestKey + strings.ToLower(x.Login.String())
	if slices.ContainsFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Key == key }) {
		return key
	}
	row := readmodel.SendRow{Kind: readmodel.SendRowRequest, Key: key, Name: x.Login}
	if pv := l.Publish; pv != nil {
		pv.Reviewers = append(pv.Reviewers, readmodel.PublishReviewer{ID: x.ID, Name: x.Login, Team: x.Team, Source: x.Source})
		row.At = len(pv.Reviewers) - 1
	} else {
		l.Respond.Reviewers = append(l.Respond.Reviewers, x)
		row.At = len(l.Respond.Reviewers) - 1
	}
	at := len(l.Rows)
	for i, r := range l.Rows {
		if r.Kind == readmodel.SendRowStack || r.Kind == readmodel.SendRowArtifact || r.Kind == readmodel.SendRowOther {
			at = i
			break
		}
	}
	l.Rows = slices.Insert(l.Rows, at, row)
	return key
}

// addedReviewer puts the reviewer whose name was looked up on GitHub in the list, picked
// when it may be.
func (v *sendView) addedReviewer(m *Model, x readmodel.PublishReviewer) (why string) {
	if !x.CanPick() {
		return x.Why.String()
	}
	v.add = nil
	r := readmodel.RespondReviewer{ID: x.ID, Login: x.Name, Team: x.Team, Source: x.Source}
	p := m.picks()
	if p.added == nil {
		p.added = map[string][]readmodel.RespondReviewer{}
	}
	p.added[v.change] = append(p.added[v.change], r)
	v.sel = addReviewer(&v.list, r)
	if row := v.row(); row != nil {
		v.pick(m, row, true)
	}
	return ""
}

// pick puts r in or out as the user's own choice.
func (v *sendView) pick(m *Model, r *readmodel.SendRow, on bool) {
	m.picks().set(v.change, *r, on, !on)
	if on {
		v.withPair(m, *r)
		if i := slices.IndexFunc(v.list.Rows, func(x readmodel.SendRow) bool { return x.Kind == readmodel.SendRowLink }); i >= 0 && r.Kind != readmodel.SendRowLink {
			m.picks().set(v.change, v.list.Rows[i], false, false) // (it goes by itself)
		}
	}
	v.settle(m)
	if on && !r.Picked && v.group != nil {
		v.withMates(m, *r)
		v.settle(m)
	}
	m.countToSend(v)
}

// close leaves the screen for the place it was opened on.
func (v *sendView) close(m *Model) tea.Cmd {
	m.toSendKept = nil
	if v.jumped && v.hasFrom {
		cmd := m.restore(v.from) // (its stack went with the diff)
		if v.over != nil {
			m.pushView(v.over)
			return tea.Batch(cmd, m.loadArtifacts())
		}
		return cmd
	}
	m.drop(v)
	return nil
}

func (v *sendView) key(m *Model, s string) tea.Cmd {
	if v.busy {
		return nil
	}
	l := m.lang
	switch s {
	case "esc", "q":
		return v.close(m)
	case "j", "down":
		v.move(1)
		return nil
	case "k", "up":
		v.move(-1)
		return nil
	case "home":
		v.move(-len(v.rows()) - 1)
		return nil
	case "G", "end":
		v.move(len(v.rows()) + 1)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		v.toff = max(v.toff+pageStep(max(v.page, 2), s), 0)
		return nil
	case "ctrl+r":
		m.setStatus(tToSendReading.In(l))
		return v.again(m, "", false)
	case "tab":
		m.keyMoved(tToSendMovedTab, "enter")
		return nil
	}
	if m.confirmHeld(s, "y", "space", " ", "x", "X", "+", "-", "p", "t", "a", "e", "D", "l", "v", "w") {
		return nil // (late_screen.go)
	}
	switch s {
	case "x":
		return v.stop(m)
	case "X":
		return v.discardGroup(m)
	case "u":
		if v.group != nil {
			m.keyMoved(tToSendMovedBack, "space")
		}
		return nil
	case "M":
		into, ok := v.into(m)
		if !ok {
			return nil
		}
		return tea.Batch(into, m.mergeKey())
	case "o":
		cmd, _ := m.publishOverviewKey("o") // (a pull request made says this key)
		return cmd
	}
	const works = " y space n enter e + - t p a d c m D l v w "
	switch {
	case v.sending():
		if strings.Contains(works, " "+s+" ") {
			m.setStatus(tToSendBusy.In(l))
		}
		return nil
	case v.list.Offline != nil:
		if strings.Contains(works, " "+s+" ") {
			m.setStatus(tToSendAwayKeys.In(l))
		}
		return nil
	}
	r := v.row()
	switch s {
	case "y":
		return v.approve(m)
	case "n":
		i := v.nextUnread(v.at)
		if i < 0 {
			m.setStatus(tToSendNoUnseen.In(l))
			return nil
		}
		v.putOn(v.rows(), i)
	case "enter":
		if v.sel == keptKey {
			v.memos = !v.memos && v.keeps().Memos > 0
			v.settle(m)
			return nil
		}
		if r != nil {
			return v.openItem(m)
		}
	case "space", " ":
		if r != nil {
			return v.toggle(m, r)
		}
	case "+":
		for _, p := range v.parts {
			pv := v.as(p)
			for _, x := range p.list.Rows {
				if !x.Memo && !x.Offer && !v.warned(x) && !besidePR(x) && x.Kind != readmodel.SendRowLink && pv.cannot(m, x) == "" {
					m.picks().set(p.change, x, true, false)
				}
			}
		}
		v.settle(m)
		m.countToSend(v)
		m.setStatus(tToSendAllIn.In(l))
		if v.list.Publish != nil {
			m.keyMoved(tPubMovedAdd, "a") // (it opened the input of a reviewer's name before)
		}
	case "-":
		for _, p := range v.parts {
			for _, x := range p.list.Rows {
				if x.Picked {
					m.picks().set(p.change, x, false, true)
				}
			}
		}
		v.settle(m)
		m.setStatus(tToSendAllOut.In(l))
	case "p":
		return v.nextWay(m)
	case "a":
		switch {
		case v.list.Respond != nil || v.list.Publish != nil:
			v.add = &nameInput{}
		case v.list.Why != nil:
			m.setErr(v.list.Why)
		default:
			m.setStatus(tToSendNoAdd.In(l))
		}
	case "D":
		v.toggleDraft(m)
	case "l":
		v.toggleTask(m)
	case "v":
		v.nextKind(m)
	case "w":
		return v.withdraw(m)
	case "r":
		if v.before() {
			m.setStatus(tToSendMovedAsk.In(l))
		}
	case "t":
		if v.before() {
			m.setStatus(tToSendMovedTask.In(l)) // (it was t on the screen to publish)
			return nil
		}
		return v.resolveToo(m, r)
	case "d", "m":
		if s == "d" && v.group != nil && r != nil && !v.hasDiff(*r) {
			m.setStatus(tToSendMovedDrop.In(l)) // (it discarded the group on the group's screen)
			return nil
		}
		v.look(m, r, s)
	case "c":
		return v.threads(m, r)
	case "e":
		return v.edit(m, r)
	}
	return nil
}

// move moves the cursor d rows, the line of what is not sent after the last.
func (v *sendView) move(d int) {
	rows := v.rows()
	n := len(rows)
	at := v.at
	if v.sel == keptKey {
		at = n
	}
	last := n - 1
	if k := v.keeps(); k.Memos+k.Talks+k.Lines+k.Arts > 0 && !v.sending() {
		last = n
	}
	at = max(min(at+d, last), 0)
	v.toff = 0
	switch {
	case at < n:
		v.putOn(rows, at)
	case last == n:
		v.sel, v.at = keptKey, at
	}
}

// warned reports whether r has a warning to be read before it goes (design.md 3.4).
func (v *sendView) warned(r readmodel.SendRow) bool {
	return r.RunsDigest != "" || r.Threads > 0 || r.Suggested != nil
}

// toggle is space on r: it takes it out, puts it in, or, not read yet, opens its contents
// unless they are all on the right.
func (v *sendView) toggle(m *Model, r *readmodel.SendRow) tea.Cmd {
	switch {
	case r.Why != nil:
		m.setErr(r.Why)
		return nil
	case !r.AllSeen():
		if r.Kind == readmodel.SendRowPush || !v.done(m, r) {
			return v.openItem(m)
		}
		return v.read(m, r, nil)
	case r.Picked:
		v.pick(m, r, false)
		m.setStatus(tToSendOut.In(m.lang))
		return nil
	}
	if why := v.cannot(m, *r); why != "" {
		m.setStatus(why)
		return nil
	}
	if r.Kind == readmodel.SendRowLink && !v.done(m, r) {
		// (No record is kept of it: it is looked at each time, on the right or opened.)
		m.setStatus(tToSendReadLink.In(m.lang))
		return v.openItem(m)
	}
	v.pick(m, r, true)
	if !r.Picked {
		m.setStatus(v.outWhy(m, *r))
		return nil
	}
	m.setStatus(tToSendIn.In(m.lang))
	return nil
}

// nextWay is p: how the replies go, for this approval only.
func (v *sendView) nextWay(m *Model) tea.Cmd {
	pending := false
	switch {
	case v.list.Respond != nil:
		pending = v.list.Respond.IsPending()
	case v.list.Review != nil:
		pending = v.list.Review.IsPending()
	default:
		return nil
	}
	if pending {
		v.choices.way = readmodel.SendSubmit
		m.setStatus(tSendNow.In(m.lang))
	} else {
		v.choices.way = readmodel.SendPending
		m.setStatus(tSendStack.In(m.lang))
	}
	v.settle(m)
	m.countToSend(v)
	return nil
}

// resolveToo is t: the reply's thread is resolved once it is sent, or not.
func (v *sendView) resolveToo(m *Model, r *readmodel.SendRow) tea.Cmd {
	if r == nil || r.Kind != readmodel.SendRowReply || r.At < 0 || m.opt.Review == nil {
		m.setStatus(tToSendNoResolve.In(m.lang))
		return nil
	}
	x := v.reply(*r)
	switch {
	case !x.Mine:
		m.setStatus(i18n.Message(m.lang, review.ErrNotStarter))
		return nil
	case !x.CanResolve:
		m.setStatus(tSendCannotResolve.In(m.lang))
		return nil
	}
	rv, id, on := m.opt.Review, r.Thread, !x.Resolve
	v.stale = true
	return m.track(func() tea.Msg {
		_, err := rv.SetResolveOnSend(m.ctx, me, id, on)
		return doneMsg{err: err}
	})
}

// look is d and m: the contents shown another way.
func (v *sendView) look(m *Model, r *readmodel.SendRow, s string) {
	switch {
	case r == nil:
	case s == "m":
		v.drawn, v.toff = !v.drawn, 0
		m.setStatus(rawWord(m, !v.drawn))
	case !v.hasDiff(*r):
		m.setStatus(tToSendNoWhole.In(m.lang))
	default:
		v.whole, v.toff = !v.whole, 0
	}
}

// threads is c on the title and the body: their threads, after which the list is read again.
func (v *sendView) threads(m *Model, r *readmodel.SendRow) tea.Cmd {
	if r == nil || r.Kind != readmodel.SendRowEdit && r.Kind != readmodel.SendRowPublish {
		m.setStatus(tToSendNoThreads.In(m.lang))
		return nil
	}
	cmd, ok := v.into(m)
	if !ok {
		return nil
	}
	v.stale = true
	m.openBody("")
	return cmd
}

// edit is e: the text of r in its input. Saved, it is the user's and counts as read.
func (v *sendView) edit(m *Model, r *readmodel.SendRow) tea.Cmd {
	if r == nil {
		return nil
	}
	if v.rereading() {
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	if !v.hasText(*r) {
		m.setStatus(tToSendNoEdit.In(m.lang))
		return nil
	}
	into, ok := v.into(m)
	if !ok {
		return nil
	}
	return tea.Batch(into, v.editRow(m, r))
}

// editRow is edit of a row with a text, on the change open.
func (v *sendView) editRow(m *Model, r *readmodel.SendRow) tea.Cmd {
	var moved *app.EditBlockedError
	var artMoved *app.ArtifactBlockedError
	switch {
	case r.Kind == readmodel.SendRowPublish && v.list.Publish != nil:
		pv := v.list.Publish
		return m.openInput(inputState{kind: inDescription, title: tPubEditTitle.In(m.lang),
			initial: pv.Title.String() + "\n\n" + pv.Body.String(), change: pv.ChangeID, base: pv.Base.String(), head: pv.Head.String()})
	case v.draft(*r) != nil:
		x := v.draft(*r)
		body := x.Body.String()
		if th := v.thread(m, r.Thread); th != nil {
			// The draft as written: the screen has the links to its fixes after it.
			if d := th.Draft(); d != nil && d.ID == x.ReplyID {
				body = d.Body.String()
			}
		}
		return m.openInput(inputState{kind: inGHReply, thread: r.Thread, title: sendKindWord(r.Kind).In(m.lang) + " " + oneLine(r.Name),
			initial: body, header: tSendDraftHeader.In(m.lang)})
	case r.Kind == readmodel.SendRowEdit && errors.As(r.Why, &moved) && moved.Moved:
		return m.rewriteOnGitHub()
	case r.Kind == readmodel.SendRowEdit && v.list.Edit != nil:
		pv := v.list.Edit
		return m.openPREdit(pv.ChangeID, pv.AfterTitle.String()+"\n\n"+review.CanonBody(pv.AfterBody.String()),
			editBase{title: pv.BeforeTitle.String(), body: review.CanonBody(pv.BeforeBody.String()), setTitle: pv.SetTitle, setBody: pv.SetBody})
	case r.Kind == readmodel.SendRowArtifact && errors.As(r.Why, &artMoved) && artMoved.Moved:
		return m.rewriteArtifactDraft(r.Name.String())
	case r.Kind == readmodel.SendRowArtifact:
		return m.editArtifactDraft(r.Name.String())
	}
	m.setStatus(tToSendNoEdit.In(m.lang))
	return nil
}

// approve is y: everything picked, at once. Nothing is asked after it; what is not as the
// screen shows it approves nothing, and the list is read again.
func (v *sendView) approve(m *Model) tea.Cmd {
	l := m.lang
	switch {
	case v.confirmBase.unread:
		m.setStatus(tToSendUnread.In(l))
		return nil
	case v.rereading() || v.marking:
		m.setStatus(tReadingAgain.In(l))
		return nil
	case m.opt.Now().Before(v.readAt.Add(remoteWaitY)):
		m.setStatus(tConfirmWait.In(l)) // (design.md 1 章: just opened, or read again)
		return nil
	case v.picked() == 0:
		m.setStatus(tToSendNothing.In(l))
		return nil
	}
	var sel app.SendSelection
	var parts []*sendPart
	var stacks []stackAgain
	for _, p := range v.parts {
		if sel.GroupID == "" {
			sel.GroupID, sel.GroupRev = p.list.Group, p.list.GroupRev
		}
		screens, left := p.list.Screens(), p.list.StackLeft()
		if len(screens)+len(left) == 0 {
			continue
		}
		parts = append(parts, p)
		for _, op := range left {
			stacks = append(stacks, stackAgain{change: p.change, op: op})
		}
		if len(screens) == 0 {
			continue
		}
		sel.Screens = append(sel.Screens, screens...)
		if pv := p.list.TakenOut(); pv != nil {
			sel.TakenOut = append(sel.TakenOut, *pv)
		}
	}
	for _, s := range sel.Screens {
		var err error
		switch p := s.(type) {
		case readmodel.RespondPreview:
			switch {
			case p.SubmitBlocked():
				err = app.ErrPendingExists
			case p.Ops() > outbox.MaxRespondOps:
				err = outbox.ErrTooManyOps
			}
		case readmodel.ReviewPreview:
			lines, _ := p.Picked()
			switch {
			case p.SubmitBlocked():
				err = app.ErrPendingExists
			case lines > outbox.MaxReviewLines:
				err = outbox.ErrTooManyLines
			}
		}
		if err != nil {
			m.setErr(err)
			return nil
		}
	}
	p := m.opt.Publish
	v.busy = true
	m.setStatus(tToSendApproving.In(l))
	return m.track(func() tea.Msg {
		err, left := approveAll(m.ctx, p, sel, stacks)
		return sendAllMsg{v: v, parts: parts, err: err, left: left}
	})
}

// apply follows y. The user may be elsewhere by now: what was approved is sent all the
// same.
func (msg sendAllMsg) apply(m *Model) tea.Cmd {
	v, l := msg.v, m.lang
	v.busy = false
	here := m.toSendView() == v
	var linked *app.LinkedSyncError // (approved: only the reading after a link failed)
	if msg.err != nil && !errors.As(msg.err, &linked) {
		var ns *app.NotSeenError
		note := i18n.Message(l, msg.err)
		switch {
		case errors.As(msg.err, &ns):
			note = tToSendChanged.N(l, len(ns.Items), len(ns.Items))
		case errors.Is(msg.err, app.ErrChanged):
			note = tToSendChangedAny.In(l)
		}
		m.status, m.isErr = note, true
		if !here {
			return m.reload()
		}
		return v.again(m, note, true)
	}
	// What was sent is chosen anew the next time, and so is the user's draft that became a
	// memo (out by itself, until it is taken again); what else was taken out stays out.
	for _, p := range msg.parts {
		picks := m.picks().picks[p.change]
		p.choices.event, p.choices.eventOf = "", "" // (of the review approved only)
		m.picks().keep(p.change, sendChoices{draft: p.choices.draft, taskOff: p.choices.taskOff})
		for _, r := range p.list.Rows {
			if r.Picked || r.TakenOut && (rowReply(r) || r.Kind == readmodel.SendRowLine || r.Kind == readmodel.SendRowReview) && !r.Agent {
				delete(picks, r.Key)
			}
			if added := m.picks().added; added != nil && r.Picked && r.Kind == readmodel.SendRowRequest {
				added[p.change] = slices.DeleteFunc(added[p.change], func(x readmodel.RespondReviewer) bool {
					return sendRequestKey+strings.ToLower(x.Login.String()) == r.Key
				})
			}
		}
	}
	m.setStatus(tApprovedSending.In(l))
	if linked != nil {
		m.setErr(msg.err)
	}
	if msg.left != nil {
		m.status, m.isErr = tToSendStackFailed.F(l, i18n.Message(l, msg.left)), true
	}
	cmds := []tea.Cmd{m.reload(), m.send()}
	if here {
		for _, p := range msg.parts {
			pv := v.as(p)
			p.queued, p.whats = pv.stacks() && slices.ContainsFunc(p.list.Rows, func(r readmodel.SendRow) bool { return r.Picked && v.inReview(r) }),
				map[readmodel.SendKind]string{}
			for _, r := range p.list.Rows {
				switch r.Kind {
				case readmodel.SendRowPush, readmodel.SendRowEdit, readmodel.SendRowPublish, readmodel.SendRowReview, readmodel.SendRowStack:
					if r.Memo {
						break
					}
					p.whats[r.Kind] = pv.what(m, r)
				}
			}
		}
		for _, p := range msg.parts {
			p.list.Sending.Active = true // (nothing else is approved till its end is read)
			p.list.Rows, p.list.Sending.Ops = nil, nil
		}
		if v.item != nil {
			m.drop(v.item)
			v.item = nil
		}
		cmds = append(cmds, v.progress(m))
	}
	return tea.Batch(cmds...)
}

// toSendDue reads the list again when the change under it moved, or once back from what may
// have changed it (stale).
func (m *Model) toSendDue() tea.Cmd {
	v := m.toSendView()
	if v == nil || m.ov == nil || !v.has(m.ov.ID) {
		return nil
	}
	now, p, others := sendStampOf(m.ov), v.part(m.ov.ID), v.othersStamp(m)
	if p.adopt && m.ovGen != p.gen {
		p.adopt, p.stamp = false, now
		m.countToSend(v)
	}
	if t := m.top(); t != view(v) && (v.item == nil || t != view(v.item)) {
		return nil
	}
	if m.inflight > 0 || v.busy || v.marking || m.input != nil || m.confirm != nil {
		return nil
	}
	if !v.stale && ((p.adopt || now == p.stamp) && others == v.others || v.reads > 0 || v.sending()) {
		return nil
	}
	v.stale, p.stamp, v.others = false, now, others // (one that fails is not asked for again at once)
	note, bad := "", false
	if m.isErr {
		note, bad = m.status, true
	}
	return v.again(m, note, bad)
}

// markPushSeen records the push as seen once the diff's tab shows all of it, from GitHub's
// head to the one here (design.md 3.1): once a push, and nothing is said when it cannot be.
// Not while a line of any of its files is hidden (w, hidesLines): once they are shown again.
func (m *Model) markPushSeen() tea.Cmd {
	t, ok := m.top().(*tabsView)
	ov, sn := m.ov, m.opt.Seen
	if !ok || t.cur != tabDiff || sn == nil || m.unlooked || m.peeking || m.statOnly || ov == nil || isTheirs(ov.BoardItem) || m.covered() {
		return nil
	}
	d, from := m.shown(), ov.BaseOID // (before the pull request: all since the base)
	switch {
	case ov.State == "published" && ov.PR != nil:
		from = ov.PR.GitHubHeadOID
		if from == "" || from == ov.HeadOID {
			return nil
		}
	case ov.State != "open":
		return nil
	}
	if d == nil || from == "" || d.BaseOID != from || d.HeadOID != ov.HeadOID || m.hidesLines() {
		return nil
	}
	seen := review.SeenDigest(review.SeenPushItem(ov.Repo.String(), ov.Head.String(), from, ov.HeadOID))
	if m.pushSeen == seen {
		return nil
	}
	m.pushSeen = seen
	id := ov.ID
	return m.track(func() tea.Msg {
		_ = sn.MarkSendSeen(m.ctx, me, id, review.SendPush, seen)
		return doneMsg{}
	})
}

// countToSend keeps what the list counts for the tabs (toSendCount).
func (m *Model) countToSend(v *sendView) {
	m.sendCount.change = ""
	if m.ov == nil {
		return
	}
	if p := v.part(m.ov.ID); p != nil && p.list.Offline == nil {
		m.sendCount = sendCounted{change: p.change, of: m.ov.ToSend, n: p.list.Count()}
	}
}

// sendCounted is what a list opened counted (n), for as long as the store's count is the one
// it had then (of).
type sendCounted struct {
	change string
	of, n  readmodel.SendCount
}

// toSendCount is how much there is to send, for the tabs' number (design-entry.md 2 章).
func (m *Model) toSendCount() readmodel.SendCount {
	if m.ov == nil {
		return readmodel.SendCount{}
	}
	if c := m.sendCount; c.change == m.ov.ID && c.of == m.ov.ToSend {
		return c.n
	}
	return m.ov.ToSend
}

// toSendLabels are the number at the right of the tabs, the longest first (none: nothing is
// to be sent), and whether it is to be marked.
func (m *Model) toSendLabels() (labels []string, warn bool) {
	n, l := m.toSendCount(), m.lang
	stuck := n.Held + n.Failed
	switch {
	case n.Active:
		return []string{tCountSending.F(l, n.Done, n.All), tCountSendingTiny.F(l, n.Done, n.All)}, false
	case n.Rows+stuck == 0:
		return nil, false
	}
	rows := max(n.Rows, stuck)
	long, short := tCountLong.F(l, rows), tCountShort.F(l, rows)
	switch {
	case stuck > 0:
		return []string{tCountHeld.F(l, long, stuck), tCountHeld.F(l, short, stuck), short}, true
	case n.Unseen > 0:
		return []string{tCountUnseen.F(l, long, n.Unseen), tCountUnseen.F(l, short, n.Unseen), short}, true
	}
	return []string{long, short}, false
}

// toSendRight is the longest number that fits in room cells ("": none does, or nothing is to
// be sent), yellow when something waits for the user.
func (m *Model) toSendRight(room int) string {
	labels, warn := m.toSendLabels()
	for _, s := range labels {
		if cellWidth(s) > room {
			continue
		}
		if warn {
			return stWarn.Render(s)
		}
		return s
	}
	return ""
}

// withToSend is the heading of a screen of the change without the tabs, the number at its
// right.
func (m *Model) withToSend(v view, title string) string {
	switch v.(type) {
	case *threadView, *responseView, *bodyView, *artifactsView, *artifactView:
	default:
		return title
	}
	w := max(m.width, 20)
	if c := m.opt.Crumb; c != "" {
		w -= cellWidth(c) + 1
	}
	n := m.toSendRight(w / 2)
	if n == "" {
		return title
	}
	return spread(cut(title, w-cellWidth(n)-3), n, w-1)
}

var (
	_ busyView  = (*sendView)(nil)
	_ grabView  = (*sendView)(nil)
	_ mdView    = (*sendView)(nil)
	_ draftView = (*sendView)(nil)
)
