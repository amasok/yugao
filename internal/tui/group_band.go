package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The band of an agent's group of approvals on a confirmation screen (#213,
// openspec/changes/archive/2026-12-19-approval-groups design-ui.md 1.3・1.4): when the screen's item is in a
// group (Groups.ScreenGroup, read once the screen is on show), a line on top names the
// group, the item and the items of its label, with the agent's reason in a frame (3 lines
// at most). O opens the group's screen. An item that waits in the group is not approved
// alone: y is refused and the line says where to approve it; an item changed or excluded
// is approved alone as before.

var (
	tGroupBandOf    = i18n.New("◆ 組 %s の [%d]", "◆ group %s, item [%d]")
	tGroupBandWith  = i18n.New("%s (%s ・ 一緒に: %s)", "%s (%s; with %s)")
	tGroupBandLabel = i18n.New("%s (%s)", "%s (%s)")
	tGroupBandOpen  = i18n.New("O 組の画面", "O the group's screen")
	tGroupBandWaitY = i18n.New("この件は組の中です。O で組の画面から承認するか、組の画面で x で外してから承認します",
		"this item is in the group: approve it on the group's screen (O), or exclude it there with x and approve it here")
	tGroupReasonHead = i18n.New("承認してほしい理由 (%s が書いた文。yugao は中身を確かめていません)",
		"why it asks for approval (written by %s; yugao has not checked it)")
	tGroupReasonMore = i18n.NewN("(理由はあと %d 行。O で組の画面)", "(%d more line of the reason: O for the group's screen)",
		"(%d more lines of the reason: O for the group's screen)")
	tGroupReasonMoreHere = i18n.NewN("(理由はあと %d 行。t で全文)", "(%d more line of the reason: t shows it all)",
		"(%d more lines of the reason: t shows it all)")
)

// confirmReasonLines is how many lines of the reason a confirmation screen shows.
const confirmReasonLines = 3

// confirmScreen is a confirmation screen of one approval: the change and the kind of the
// screen (readmodel.Screen*), and its values with the user's choices (what the group's
// approval takes when the item was opened from the group's screen).
type confirmScreen interface {
	view
	screenOf() (change, kind string)
	screenPreview() any
}

func (v *pubView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenPublish }
func (v *pubView) screenPreview() any {
	if v.rereading() {
		return pickAgain{keep: v.choices()} // (not what is there now)
	}
	return v.chosenPreview()
}

// chosenPreview is the screen's values with the user's choices.
func (v *pubView) chosenPreview() readmodel.PublishPreview {
	pv := v.pv
	pv.Draft, pv.TaskOff = v.draft, v.taskOff
	return pv
}
func (v *editView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenEdit }
func (v *editView) screenPreview() any {
	switch {
	case v.rereading():
		return pickAgain{}
	case v.blocked != nil:
		return nil
	}
	return v.pv
}
func (v *linkView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenLink }
func (v *linkView) screenPreview() any {
	if len(v.reasons) > 0 {
		return nil
	}
	return v.pv
}
func (v *mergeView) screenOf() (string, string) { return v.pv.ChangeID, readmodel.ScreenMerge }
func (v *mergeView) screenPreview() any         { return v.pv }
func (v *sendAllView) screenOf() (string, string) {
	switch {
	case v.rev != nil:
		return v.rev.ChangeID, readmodel.ScreenReview
	case v.resp != nil:
		return v.resp.ChangeID, readmodel.ScreenRespond
	}
	return "", ""
}
func (v *sendAllView) screenPreview() any {
	switch {
	case v.rev != nil:
		return cloneReview(*v.rev)
	case v.resp != nil:
		return cloneRespond(*v.resp)
	}
	return nil
}

// cloneReview is pv with its own items (the screen's space changes its own).
func cloneReview(pv readmodel.ReviewPreview) readmodel.ReviewPreview {
	if pv.Body != nil {
		b := *pv.Body
		pv.Body = &b
	}
	pv.Lines = slices.Clone(pv.Lines)
	pv.Replies = slices.Clone(pv.Replies)
	pv.Resolves = slices.Clone(pv.Resolves)
	return pv
}

// cloneRespond is pv with its own items.
func cloneRespond(pv readmodel.RespondPreview) readmodel.RespondPreview {
	pv.Replies = slices.Clone(pv.Replies)
	pv.Resolves = slices.Clone(pv.Resolves)
	pv.Reviewers = slices.Clone(pv.Reviewers)
	return pv
}

var (
	_ confirmScreen = (*pubView)(nil)
	_ confirmScreen = (*editView)(nil)
	_ confirmScreen = (*linkView)(nil)
	_ confirmScreen = (*mergeView)(nil)
	_ confirmScreen = (*sendAllView)(nil)
)

// confirmBand is the group of the confirmation screen v (nil: none, or not read yet).
type confirmBand struct {
	v       view
	g       *readmodel.ApprovalScreenGroup
	loading bool
	stale   bool // the store changed: read again, the band shown meanwhile
}

// groupMsg is a group's read or write come back: fn applies it on the model.
type groupMsg struct{ fn func(*Model) tea.Cmd }

// confirmGroupCmd reads the group of the confirmation screen on show once (after every
// message: the screens open in many ways), and tells the group's screen a confirmation
// screen of one of its items opened from it (its choices kept, group.go).
func (m *Model) confirmGroupCmd() tea.Cmd {
	if len(m.stack) == 0 {
		return nil
	}
	top := m.top()
	cs, ok := top.(confirmScreen)
	if !ok || m.opt.Groups == nil {
		// Away from the confirmation screen (on the group's screen, say), the band goes
		// stale: back on it, it is read again, as an item excluded meanwhile is approved
		// alone.
		m.cband.stale = true
		return nil
	}
	change, kind := cs.screenOf()
	if g := viewOf[*groupView](m); g != nil {
		g.opening(cs, change, kind)
	}
	if change == "" || (m.cband.v == top && !m.cband.stale) {
		return nil
	}
	if m.cband.v == top {
		m.cband.stale = false // read again; the band shown stays meanwhile
	} else {
		m.cband = confirmBand{v: top, loading: true}
	}
	gs, ctx := m.opt.Groups, m.ctx
	return func() tea.Msg {
		g, err := gs.ScreenGroup(ctx, change, kind)
		return groupMsg{fn: func(m *Model) tea.Cmd {
			if m.cband.v != top {
				return nil
			}
			m.cband.loading = false
			if err == nil {
				m.cband.g = g
			}
			return nil
		}}
	}
}

// bandGroup is the group of confirmation screen v as read (nil: none).
func (m *Model) bandGroup(v view) (*readmodel.ApprovalScreenGroup, string, string) {
	cs, ok := v.(confirmScreen)
	if !ok || m.cband.v != v || m.cband.g == nil {
		return nil, "", ""
	}
	change, kind := cs.screenOf()
	return m.cband.g, change, kind
}

// confirmGroupKey takes O (the group's screen) and refuses y on an item waiting in its
// group (design-approve.md 4 章).
func (m *Model) confirmGroupKey(s string) (tea.Cmd, bool) {
	g, _, _ := m.bandGroup(m.top())
	if g == nil {
		return nil, false
	}
	switch s {
	case "O":
		return m.openGroup(g.ID), true
	case "y":
		if g.State == string(review.GroupWaiting) {
			m.setStatus(tGroupBandWaitY.In(m.lang))
			return nil, true
		}
	}
	return nil, false
}

// confirmBandLines are the band's lines on top of confirmation screen v, w cells wide
// (none when it is in no group).
func (m *Model) confirmBandLines(v view, w int) []string {
	g, change, kind := m.bandGroup(v)
	if g == nil {
		return nil
	}
	l := m.lang
	n := 0
	var with []string
	for _, it := range g.Items {
		if it.ChangeID == change && it.Kind == kind {
			n = it.N
		}
	}
	for _, it := range g.Items {
		if g.Label != "" && it.Group == g.Label && it.N != n {
			with = append(with, "["+itoa(it.N)+"] "+groupKindWord(l, it.Kind))
		}
	}
	gid := shortGroupID(g.ID)
	if g.Lane != "" {
		// The group's lane by its id (approval-lane design-ui.md 1.5).
		gid += " (" + g.Lane + ")"
	}
	head := tGroupBandOf.F(l, gid, n)
	switch {
	case g.Label != "" && len(with) > 0:
		head = tGroupBandWith.F(l, head, g.Label, strings.Join(with, ", "))
	case g.Label != "":
		head = tGroupBandLabel.F(l, head, g.Label)
	}
	out := []string{stHeader.Render(spreadCut(" "+head, tGroupBandOpen.In(l)+" ", w))}
	if g.State == string(review.GroupWaiting) {
		out = append(out, stWarn.Render(cut(" "+tGroupBandWaitY.In(l), w)))
	}
	return append(out, reasonBox(l, g.CreatedBy, g.Rationale, w, confirmReasonLines)...)
}

// reasonBox is the agent's reason in a frame w cells wide (design-ui.md 1.3): its heading
// says whose it is and that yugao did not check it, and every line, a line folded too,
// begins with the frame's side, so that the reason's own text cannot draw a frame of its
// own beside it. At most most lines of the reason are shown (below 1: all), then how many
// more. None when there is no reason. The reason is the store's visible form (termsafe).
func reasonBox(l i18n.Lang, by, reason termsafe.Text, w, most int) []string {
	return reasonBoxMore(l, by, reason, w, most, tGroupReasonMore)
}

// reasonBoxMore is reasonBox saying how many more lines with more.
func reasonBoxMore(l i18n.Lang, by, reason termsafe.Text, w, most int, more i18n.Text) []string {
	if strings.TrimSpace(string(reason)) == "" {
		return nil
	}
	e := gl().Square
	w = max(w, 8)
	head := " " + e.TopLeft + " " + tGroupReasonHead.F(l, oneLine(by)) + " "
	head = cut(head, w-1)
	head += strings.Repeat(e.Top, max(w-cellWidth(head)-1, 0))
	var body []string
	for _, line := range strings.Split(string(reason), "\n") {
		for _, part := range strings.Split(wrapCells(oneLine(line), max(w-4, 4)), "\n") {
			body = append(body, " "+e.Left+" "+part)
		}
	}
	out := []string{stDim.Render(head)}
	if most > 0 && len(body) > most {
		n := len(body) - most
		body = append(body[:most:most], " "+e.Left+" "+more.N(l, n, n))
	}
	for _, b := range body {
		out = append(out, cut(b, w))
	}
	return append(out, stDim.Render(" "+e.BottomLeft+strings.Repeat(e.Bottom, max(w-3, 0))))
}

// shortGroupID is a group's id as its band shows it: its first 8 characters.
func shortGroupID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
