package tui

// The pull requests an agent asked for together on the list of what to send
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 5 章): each under its heading, in the order
// asked, with the agent's reason on the right. y sends what is picked of all of them at once,
// and the rest waits; what is asked for as a pair goes together or not at all.

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// sendPart is one pull request (or change before it) of the screen: its list, what the user
// chose of it, and what became of its last approval.
type sendPart struct {
	change string
	list   readmodel.SendList
	first  map[string]bool // the rows picked at first, by key
	// ov is the change as it was read with the list: of the one open, the Model's own is used.
	ov *readmodel.Overview
	// choices are what was chosen of the whole approval (send_scenes.go).
	choices sendChoices
	push    pushRead
	made    pushMade
	// queued: the last y put replies on the pending review. whats is what it pushed and
	// rewrote, which their operations do not say.
	queued bool
	whats  map[readmodel.SendKind]string
	// stamp is the change as the list was read on; adopt: it is that of the next overview.
	stamp sendStamp
	adopt bool
	gen   int
}

// newSendView is the screen of change with nothing read yet.
func newSendView(change string) *sendView {
	p := &sendPart{change: change}
	return &sendView{sendPart: p, parts: []*sendPart{p}, root: change}
}

// as is v with the cursor's pull request p, to read, to draw or to settle p by: what is
// written to v itself through it is lost.
func (v *sendView) as(p *sendPart) *sendView {
	c := *v
	c.sendPart = p
	return &c
}

// part is the pull request of change id (nil: it is not on the screen).
func (v *sendView) part(id string) *sendPart {
	for _, p := range v.parts {
		if p.change == id {
			return p
		}
	}
	return nil
}

func (v *sendView) has(id string) bool { return id != "" && v.part(id) != nil }

// overview is the pull request's change as last read (nil: not read).
func (p *sendPart) overview(m *Model) *readmodel.Overview {
	if m.ov != nil && m.ov.ID == p.change {
		return m.ov
	}
	return p.ov
}

// thread is the thread id of the pull request (nil: none).
func (p *sendPart) thread(m *Model, id string) *readmodel.Thread {
	return threadOf(p.overview(m), id)
}

// sendAt is a row and the pull request it is of.
type sendAt struct {
	p *sendPart
	r *readmodel.SendRow
}

// rows are the rows on the list, of every pull request.
func (v *sendView) rows() []sendAt {
	var out []sendAt
	for _, p := range v.parts {
		for _, r := range v.as(p).shown() {
			out = append(out, sendAt{p, r})
		}
	}
	return out
}

// putOn puts the cursor on the row i of rows.
func (v *sendView) putOn(rows []sendAt, i int) {
	v.sendPart, v.sel, v.at, v.toff = rows[i].p, rows[i].r.Key, i, 0
}

// sending reports whether an approval of one of the pull requests is on its way.
func (v *sendView) sending() bool {
	return slices.ContainsFunc(v.parts, func(p *sendPart) bool { return p.list.Sending.Active })
}

// count is what the lists have to send, together.
func (v *sendView) count() readmodel.SendCount {
	var out readmodel.SendCount
	for _, p := range v.parts {
		n := p.list.Count()
		out.Rows += n.Rows
		out.Unseen += n.Unseen
		out.Held += n.Held
		out.Failed += n.Failed
		out.Active = out.Active || n.Active
		out.Done += n.Done
		out.All += n.All
	}
	return out
}

// together are the lists as readmodel judges what goes with what.
func (v *sendView) together() readmodel.SendTogether {
	t := readmodel.SendTogether{Group: v.group}
	for _, p := range v.parts {
		t.Lists = append(t.Lists, p.list)
	}
	return t
}

// readToSend reads the lists of change id and of what was asked for together with it (group:
// "" for the newest), and the overviews of those changes, which their rows are explained by.
func (m *Model) readToSend(id, group string) sendListRead {
	t, err := m.opt.Publish.SendTogether(m.ctx, me, id, group)
	got := sendListRead{SendTogether: t, err: err}
	if err != nil || t.Group == nil || m.opt.Query == nil {
		return got
	}
	got.ovs = map[string]*readmodel.Overview{}
	for _, l := range t.Lists {
		if ov, err := m.opt.Query.Overview(m.ctx, me, l.ChangeID); err == nil {
			got.ovs[l.ChangeID] = &ov
		}
	}
	return got
}

// into makes the pull request of the cursor the change open, for a key that works on that
// one (its threads, its merge, its texts). Leaving the screen goes back to where S was.
// false: that change was not read, which is said, and the key does nothing (the change open
// is another one).
func (v *sendView) into(m *Model) (tea.Cmd, bool) {
	switch {
	case m.changeID == v.change:
		return nil, true
	case v.ov == nil:
		m.status, m.isErr = tToSendPartUnread.F(m.lang, v.partName()), true
		return nil, false
	}
	if p := v.part(m.changeID); p != nil && m.ov != nil {
		p.ov = m.ov
	}
	v.jumped = true
	ov := v.ov
	cmd := m.enter(v.change)
	m.ov = ov
	return cmd, true
}

// mates are the items asked for as one with the row r of the cursor's pull request.
func (v *sendView) mates(r readmodel.SendRow) []readmodel.GroupItemView {
	if v.group == nil {
		return nil
	}
	return v.together().Mates(v.list, r)
}

// ofItem reports whether the row r of p is of the item it.
func (p *sendPart) ofItem(r readmodel.SendRow, it readmodel.GroupItemView) bool {
	return p.change == it.ChangeID && p.list.Kind(r) == it.Kind
}

// unreadMate reports whether x, asked for as one with another row, is still to be looked at:
// of a link no record is kept, so that it is looked at here each time.
func (v *sendView) unreadMate(m *Model, x readmodel.SendRow) bool {
	return !x.AllSeen() || x.Kind == readmodel.SendRowLink && !v.done(m, &x)
}

// byHand reports whether x is put in only by the user's own key on it: one with a warning,
// one given up, an offer, whom to ask for a review.
func (v *sendView) byHand(x readmodel.SendRow) bool {
	return x.GivenUp || x.Offer || x.Kind == readmodel.SendRowRequest || v.warned(x)
}

// mateWhy is why r cannot go, or not by the key on it alone, whatever is picked of its own
// pull request: what was asked for as one with it has nothing in, and nothing that comes
// with r ("": nothing is in the way).
func (v *sendView) mateWhy(m *Model, r readmodel.SendRow) string {
	l, t := m.lang, v.together()
	for _, it := range v.mates(r) {
		name := v.mateName(l, it)
		p := v.part(it.ChangeID)
		switch {
		case t.Goes(it):
			continue
		case it.Kind == readmodel.ScreenMerge:
			return tToSendMateMerge.F(l, name)
		case p == nil:
			return tToSendMateGone.F(l, name)
		}
		can, unread, hand := false, false, false
		pv := v.as(p)
		for _, x := range p.list.Rows {
			switch {
			case !p.ofItem(x, it) || x.Memo || x.Why != nil:
			case pv.unreadMate(m, x):
				unread = true
			case pv.cannot(m, x) != "":
			case pv.byHand(x):
				hand = true
			default:
				can = true
			}
		}
		switch {
		case can:
		case unread:
			return tToSendMateUnseen.F(l, name)
		case hand:
			return tToSendMateByHand.F(l, name)
		default:
			return tToSendMateGone.F(l, name)
		}
	}
	return ""
}

// withMates puts in what was asked for as one with r, which the user put in: what was read
// of it, where nothing of it is in. Whom to ask for a review stays the user's own choice.
func (v *sendView) withMates(m *Model, r readmodel.SendRow) {
	t := v.together()
	for _, it := range v.mates(r) {
		p := v.part(it.ChangeID)
		if p == nil || t.Goes(it) {
			continue
		}
		pv := v.as(p)
		for _, x := range p.list.Rows {
			if p.ofItem(x, it) && !x.Memo && !pv.unreadMate(m, x) && !pv.byHand(x) && pv.cannot(m, x) == "" {
				m.picks().set(p.change, x, true, false)
			}
		}
	}
}

// partName is a pull request in a word: its number, or its branch before there is one.
func (p *sendPart) partName() string {
	if p.list.Number > 0 {
		return "#" + itoa(p.list.Number)
	}
	return oneLine(p.list.Head)
}

// mateName is an item of the group in words: the pull request and what is sent of it.
func (v *sendView) mateName(l i18n.Lang, it readmodel.GroupItemView) string {
	pr := shortChange(it.ChangeID)
	if p := v.part(it.ChangeID); p != nil {
		pr = p.partName()
	}
	word := tToSendReply
	switch it.Kind {
	case readmodel.ScreenPublish:
		word = tToSendPublish
	case readmodel.ScreenReview:
		word = tToSendReview
	case readmodel.ScreenEdit:
		word = tToSendEdit
	case readmodel.ScreenLink:
		word = tToSendLink
	case readmodel.ScreenMerge:
		word = tToSendMerge
	}
	return tToSendMateOf.F(l, pr, word.In(l))
}

// mateLines are the lines under the last row of an item that was asked for as one with
// others (those who are asked for a review after it do not count, when there is another):
// what it goes with, and why it cannot now.
func (v *sendView) mateLines(m *Model, i int, w int) []string {
	rows := v.shown()
	r := *rows[i]
	its := v.mates(r)
	if len(its) == 0 {
		return nil
	}
	last := -1
	for j, x := range rows {
		if v.list.Kind(*x) == v.list.Kind(r) && (last < 0 || x.Kind != readmodel.SendRowRequest || rows[last].Kind == readmodel.SendRowRequest) {
			last = j
		}
	}
	if last != i {
		return nil
	}
	names := make([]string, len(its))
	for i, it := range its {
		names[i] = v.mateName(m.lang, it)
	}
	pad := strings.Repeat(" ", 5)
	lines := func(st func(...string) string, s string) []string {
		var out []string
		for _, x := range wrap(s, "", max(w-len(pad), 10)) {
			out = append(out, st(cut(pad+x, w)))
		}
		return out
	}
	out := lines(stDim.Render, tToSendMateWith.F(m.lang, strings.Join(names, tSep.In(m.lang))))
	if why := v.mateWhy(m, r); why != "" {
		out = append(out, lines(stWarn.Render, why)...)
	}
	return out
}

// partLines are the pull requests on the list, one after the other, each under its heading;
// cur is the item the cursor is on.
func (v *sendView) partLines(m *Model, w int) (t itemLines, cur int) {
	cur = -1
	if why := v.reasonHead(m, w); len(why) > 0 {
		t.addHead(why...)
	}
	for i, p := range v.parts {
		pv := v.as(p)
		if i > 0 {
			t.addHead("")
		}
		name := oneLine(p.list.Title)
		if name == "" {
			if ov := p.overview(m); ov != nil {
				name = oneLine(ov.Title)
			}
		}
		if pv.before() && !pv.theirs(m) {
			name += " " + tToSendNoPRYet.In(m.lang)
		}
		t.addHead(rule(cut(pv.prName(m)+" "+name, max(w-6, 1)), w))
		if p.list.Sending.Active {
			lines, _ := pv.opLines(m, w)
			for _, s := range lines {
				t.addHead(s)
			}
			continue
		}
		if s := pv.sentLine(m, w); s != "" {
			t.addHead(s)
		}
		rows := pv.shown()
		if p.list.Offline != nil && !v.allAway() {
			t.addHead(stWarn.Render(cut(" "+tToSendAway.In(m.lang), w)))
		}
		if why := p.list.Why; why != nil && p.list.Offline == nil {
			t.addHead(warnLines(hang(" "+readmodel.MessageText(m.lang, why).String(), w))...)
		} else if len(rows) == 0 {
			t.addHead(stDim.Render(cut(" "+tToSendNone.In(m.lang), w)))
		}
		for j, r := range rows {
			if p == v.sendPart && r.Key == v.sel {
				cur = len(t.starts)
			}
			t.add(append(pv.rowLines(m, *r, w), pv.mateLines(m, j, w)...)...)
		}
	}
	return t, cur
}

// partsMerge is the line of whether each of the pull requests can be merged ("": none is
// known).
func (v *sendView) partsMerge(m *Model) string {
	l := m.lang
	var out []string
	for _, p := range v.parts {
		ov := p.overview(m)
		if ov == nil || ov.Merge == nil {
			continue
		}
		s := tToSendMergeNo
		if ov.Merge.Ready {
			s = tToSendMergeCan
		}
		out = append(out, p.partName()+" "+s.In(l))
	}
	return strings.Join(out, tSep.In(l))
}

// partsTitle is the heading of the screen of several pull requests.
func (v *sendView) partsTitle(m *Model, w int) string {
	l := m.lang
	head := tToSendTitle.In(l) + " " + gl().Rule + " " + tToSendPRs.F(l, len(v.parts))
	as := ""
	for _, p := range v.parts {
		if as == "" && p.list.Viewer != "" {
			as = tToSendAs.F(l, oneLine(p.list.Viewer))
		}
	}
	if as != "" && cellWidth(head)+cellWidth(as)+3 <= w {
		return spreadCut(head, as, w)
	}
	return cut(head, w)
}

// picksIn is how many of the pull requests something goes to.
func (v *sendView) picksIn() int {
	n := 0
	for _, p := range v.parts {
		if slices.ContainsFunc(p.list.Rows, p.list.Goes) {
			n++
		}
	}
	return n
}

// reasonLines are the agent's reason for asking for them together, whole, in a frame (none:
// it gave none, or nothing is asked for together).
func (v *sendView) reasonLines(m *Model, w int) []string {
	if v.group == nil {
		return nil
	}
	box := reasonBox(m.lang, v.group.CreatedBy, v.group.Rationale, w, 0)
	if len(box) == 0 {
		return nil
	}
	return append([]string{stHeader.Render(cut(" "+tToSendReason.In(m.lang), w))}, append(box, "")...)
}

// reasonHead is the reason above the list where there is no right side: its first lines, the
// rest of it in the contents of a row (reasonLines).
func (v *sendView) reasonHead(m *Model, w int) []string {
	if v.group == nil || max(m.width, 20) >= navWide {
		return nil
	}
	return reasonBox(m.lang, v.group.CreatedBy, v.group.Rationale, w, listReasonLines)
}

const listReasonLines = 3

// reasonBox are the lines of the agent by's reason, in a frame w cells wide whose head says
// whose it is and that yugao did not check it (above the frame when too long for it): every
// line, a line folded too, begins with the frame's side, so that the reason's own text cannot
// draw a frame of its own beside it.
// At most most lines of the reason are shown (below 1: all), then how many more. None when
// there is no reason. The reason is the store's visible form (termsafe).
func reasonBox(l i18n.Lang, by, reason termsafe.Text, w, most int) []string {
	if strings.TrimSpace(string(reason)) == "" {
		return nil
	}
	e := gl().Square
	w = max(w, 8)
	says, out := gl().Agent+" "+tReasonHead.F(l, oneLine(by)), []string(nil)
	head := " " + e.TopLeft
	if one := head + " " + says + " "; cellWidth(one) < w {
		head = one
	} else { // (whole above the frame: that it is not checked is never cut)
		for _, part := range strings.Split(wrapCells(says, w-2), "\n") {
			out = append(out, stDim.Render(" "+part))
		}
	}
	head += strings.Repeat(e.Top, max(w-cellWidth(head)-1, 0))
	var body []string
	for _, line := range strings.Split(string(reason), "\n") {
		for _, part := range strings.Split(wrapCells(oneLine(line), max(w-4, 4)), "\n") {
			body = append(body, " "+e.Left+" "+part)
		}
	}
	out = append(out, stDim.Render(head))
	if most > 0 && len(body) > most {
		n := len(body) - most
		body = append(body[:most:most], " "+e.Left+" "+tReasonMore.N(l, n, n))
	}
	for _, b := range body {
		out = append(out, cut(b, w))
	}
	return append(out, stDim.Render(" "+e.BottomLeft+strings.Repeat(e.Bottom, max(w-3, 0))))
}

// shortChange is the beginning of a change's id, of one that is not on the screen.
func shortChange(id string) string { return id[:min(len(id), 12)] }

// allAway reports whether GitHub was read for none of the pull requests (one it was not read
// for says so under its own heading).
func (v *sendView) allAway() bool {
	return !slices.ContainsFunc(v.parts, func(p *sendPart) bool { return p.list.Offline == nil })
}

// partsSays is how much y sends of the pull requests together, and what it does not.
func (v *sendView) partsSays(m *Model, w int) string {
	l := m.lang
	n, picked := v.count(), v.picked()
	if n.Active {
		return tToSendRunning.F(l, n.Done, n.All)
	}
	if v.allAway() {
		return tToSendAway.In(l)
	}
	says := tToSendPickedShort.F(l, picked)
	if w >= navWide {
		says = tToSendPRsPicked.F(l, picked)
	}
	out := []string{says}
	if left := n.Held + n.Failed; left > 0 {
		out = append([]string{tToSendLeft.N(l, left, left)}, out...)
	}
	if s := v.stacked(); s > 0 {
		out = append(out, tToSendStackedAny.N(l, s, s))
	}
	if n.Unseen > 0 {
		out = append(out, tToSendNotSeen.N(l, n.Unseen, n.Unseen))
	} else if n.Rows > 0 {
		out = append(out, tToSendAllSeen.In(l))
	}
	return strings.Join(out, tSep.In(l))
}

// discardGroup is X: what was asked for together is thrown away once the user says so, the
// agent's proposals of it with it.
func (v *sendView) discardGroup(m *Model) tea.Cmd {
	l, gs, g := m.lang, m.opt.Groups, v.group
	switch {
	case g == nil || gs == nil:
		m.setStatus(tToSendNoGroup.In(l))
		return nil
	case v.sending():
		m.setStatus(tToSendBusy.In(l))
		return nil
	case v.rereading() || v.marking:
		m.setStatus(tReadingAgain.In(l))
		return nil
	}
	id, rev := g.ID, g.Rev
	m.ask(v.discardText(l), func() tea.Cmd {
		v.busy = true
		ctx := m.ctx
		return m.track(func() tea.Msg {
			err := gs.Discard(ctx, me, id, rev)
			return late.Of(v, func(m *Model) tea.Cmd {
				v.busy = false
				if err != nil {
					return v.again(m, i18n.Message(m.lang, err), true)
				}
				v.gid = "" // (another one the change waits in comes next)
				return v.again(m, tToSendDiscarded.In(m.lang), false)
			})
		})
	})
	return nil
}

// discardText is X's question: whose proposals are thrown away (of a rewrite, a link, a
// review's kind), and what waits by itself again.
func (v *sendView) discardText(l i18n.Lang) string {
	var props, back []string
	for _, it := range v.group.Items {
		switch review.GroupItemState(it.State) {
		case review.GroupSending, review.GroupSent, review.GroupHeld, review.GroupFailed, review.GroupGone:
			continue
		}
		n := v.mateName(l, it)
		if it.State == string(review.GroupWaiting) &&
			(it.Kind == readmodel.ScreenEdit || it.Kind == readmodel.ScreenLink || it.Kind == readmodel.ScreenReview) {
			props = append(props, n)
			continue
		}
		back = append(back, n)
	}
	p, b := strings.Join(props, tSep.In(l)), strings.Join(back, tSep.In(l))
	switch {
	case p != "" && b != "":
		return tGroupDiscardAsk.F(l, p, b)
	case p != "":
		return tGroupDiscardProps.F(l, p)
	case b != "":
		return tGroupDiscardBack.F(l, b)
	}
	return tGroupDiscardOnly.In(l)
}

// othersStamp is what of the changes not open makes the lists be read again.
func (v *sendView) othersStamp(m *Model) string {
	if v.group == nil {
		return ""
	}
	var b strings.Builder
	for _, it := range m.board {
		if it.ID != m.changeID && v.has(it.ID) {
			b.WriteString(it.ID + strconv.FormatInt(it.UpdatedAt.UnixNano(), 36) + it.HeadOID + it.State + "\n")
		}
	}
	return b.String()
}

// linkBody is the pull request to link the change to: what the screen of the link shows.
func (v *sendView) linkBody(m *Model, _ readmodel.SendRow, w int) rowText {
	lv := &linkView{pv: *v.list.Link}
	return rowText{lines: lv.all(m, w), counts: true}
}

// progressOf reads how the sending of each of parts stands.
func progressOf(ctx context.Context, p Publisher, parts []*sendPart) ([]readmodel.SendProgress, error) {
	out := make([]readmodel.SendProgress, len(parts))
	for i, x := range parts {
		var err error
		if out[i], err = p.SendProgress(ctx, me, x.change); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var (
	tToSendPRs    = i18n.New("%d つの PR (agent がまとめて頼んだもの)", "%d pull requests (an agent asked for them together)")
	tToSendReason = i18n.New("まとめて頼まれた理由", "Why they were asked for together")
	tReasonHead   = i18n.New("%s の文。yugao は確かめていません", "written by %s; yugao did not check it")
	tReasonMore   = i18n.NewN("(あと %d 行。enter の中身に全文)", "(%d more line: enter has it all)", "(%d more lines: enter has them all)")
	tToSendLink   = i18n.New("つなぐ", "connect")
	tToSendMerge  = i18n.New("merge", "merge")
	tToSendLinkTo = i18n.New("PR #%[1]d %[2]s", "PR #%[1]d %[2]s")

	tToSendMateOf     = i18n.New("%[1]s の%[2]s", "the %[2]s of %[1]s")
	tToSendMateWith   = i18n.New("%sと一緒に送ります (片方だけは送れません)", "goes with %s (not one without the other)")
	tToSendMateUnseen = i18n.New("一緒に送る %sをまだ見ていません。読んで space で入れると、両方入ります", "%s, which goes with it, is not read yet: read it and put it in with space, and both are in")
	tToSendMateByHand = i18n.New("一緒に送る %sは、注意があるか、あなたが選ぶものです。その行で space を押すと、両方入ります", "%s, which goes with it, has a warning or is yours to choose: space on its row puts in both")
	tToSendPartUnread = i18n.New("%s の変更を読めませんでした。ctrl+r で読み直してください", "the change of %s could not be read; ctrl+r reads it again")
	tToSendMateGone   = i18n.New("一緒に送る %sに、いま送れるものがありません。X でまとめての依頼を捨てると、別々に送れます", "%s, which goes with it, has nothing that can go now: X discards the request to do them together, and each goes by itself")
	tToSendMateMerge  = i18n.New("%s と一緒に頼まれています。merge は M で 1 つずつです。X でまとめての依頼を捨てると、これだけを送れます", "it was asked for with %s, and a merge is made by itself (M): X discards the request to do them together, and this goes by itself")
	tToSendLinkAlone  = i18n.New("PR をつなぐのは単独です。つないだあとに、ほかの行を送れます", "connecting a pull request goes by itself: once connected, the other rows can be sent")
	tToSendReadLink   = i18n.New("つなぐ PR を見てから、もう一度 space で入れてください", "look at the pull request to connect, then put it in with space")

	tToSendPRsPicked = i18n.New("選んだ %d 件を y でまとめて送ります", "y sends the %d chosen together")
	tToSendKeyYesPRs = i18n.New("y %[3]d つの PR に %[1]d 件を承認して送る", "y approve and send %[1]d to %[3]d pull requests")
	tToSendKeyYesPR2 = i18n.New("y %[3]d つの PR に %[1]d 件", "y send %[1]d to %[3]d PRs")

	// (x, u and d of the group's screen before this one: moved_keys.go.)
	tToSendMovedOut  = i18n.New("外すのは space です (もう一度 space で戻ります)", "space takes it out, and puts it back")
	tToSendMovedBack = i18n.New("戻すのは space です", "space puts it back")
	tToSendMovedDrop = i18n.New("まとめての依頼を捨てるのは X です", "X discards the request to do them together")

	tToSendDoesGroup = i18n.New("まとめての依頼を捨てる", "discard the request to do them together")
	tToSendNoGroup   = i18n.New("まとめて頼まれたものはありません", "nothing was asked for together")
	tToSendDiscarded = i18n.New("まとめての依頼を捨てました", "the request to do them together is discarded")

	tGroupDiscardAsk = i18n.New("まとめての依頼を捨てます: %s の案を捨てます。%s は 1 つずつの承認待ちに戻ります。y で捨てる",
		"discard the request to do them together: the proposals of %s are thrown away; %s wait to be approved alone again. y discards it")
	tGroupDiscardProps = i18n.New("まとめての依頼を捨てます: %s の案を捨てます。y で捨てる",
		"discard the request to do them together: the proposals of %s are thrown away. y discards it")
	tGroupDiscardBack = i18n.New("まとめての依頼を捨てます: %s は 1 つずつの承認待ちに戻ります。y で捨てる",
		"discard the request to do them together: %s wait to be approved alone again. y discards it")
	tGroupDiscardOnly = i18n.New("まとめての依頼を捨てます。y で捨てる", "discard the request to do them together. y discards it")
)
