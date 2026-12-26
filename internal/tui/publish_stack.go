package tui

import (
	"errors"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to publish several layers of a stack by one approval (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 6 章): the order beside what the layer chosen sends, which is the screen to
// publish it alone (publish.go), with its keys. y approves once each of them was looked at.

var (
	tPubStackOrder    = i18n.New("出す順 ─ j/k で中身を見る", "in this order ─ j/k to look at one")
	tPubStackGoes     = i18n.New("今から出す", "goes now")
	tPubStackSeen     = i18n.New("✓ 見た", "✓ seen")
	tPubStackUnseen   = i18n.New("まだ見ていない", "not seen yet")
	tPubStackThere    = i18n.New("PR #%d (もうある)", "PR #%d (there already)")
	tPubStackHow      = i18n.New("つなぎ方 ─ s で切り替え", "how they are joined ─ s toggles")
	tPubStackMake     = i18n.NewN("%s GitHub の stack にする (%d 枚)", "%s make them a GitHub stack (%d)", "%s make them a GitHub stack (%d)")
	tPubStackMakeWith = i18n.New("%s GitHub の stack にする (#%d と合わせて %d 枚)", "%s make them a GitHub stack (%[3]d with #%[2]d)")
	tPubStackMakeOn   = i18n.New("%s GitHub の stack に足す (#%d の上。全部で %d 枚)", "%s add them to the GitHub stack (on #%d, %d in all)")
	tPubStackNone     = i18n.New("%s GitHub の stack にする", "%s make them a GitHub stack")
	tPubStackOff      = i18n.New("外すと、base でつなぐだけになります", "without it they are only joined by their bases")
	tPubStackLayer    = i18n.New("%s %s", "%s %s")
	tPubStackSendMake = i18n.New("%s を stack にする", "make %s a stack")
	tPubStackSendAdd  = i18n.New("%s を #%d の stack に足す", "add %s to the stack of #%d")
	tPubStackStops    = i18n.New("途中で失敗したら、そこで止めます", "if one fails, it stops there")
	tPubStackKeeps    = i18n.New("先に出した PR は残り、続きから出し直せます", "the pull requests made stay, and the rest can be sent from there")
	tPubStackTitle    = i18n.New("%s ・ 下から %d 枚", "%s · %d from the bottom")
	tPubStackWhy      = i18n.New("   下の %s にまだ PR がないので、先に出します", "   %s below has no PR yet, and goes first")
	tPubStackWhyMany  = i18n.New("   下の %d 段にまだ PR がないので、先に出します", "   %d layers below have no PR yet, and go first")
	tPubStackNotYet   = i18n.New("%s をまだ見ていません。y を押すと、先に %s の中身を出します", "%s is not seen yet: y shows %s first")
	tPubStackJoin     = i18n.New("・", ", ")
	tPubStackLook     = i18n.New("%s をまだ見ていませんでした。中身を確かめて、もう一度 y を押してください", "%s was not seen yet: look at it, and press y again")
	tPubStackCannot   = i18n.New("GitHub の stack にはできません: %s", "cannot be a GitHub stack: %s")
	tPubStackBody     = i18n.New("題と本文の画面は、その段を開いて c で出します", "open that layer itself for its title and body's screen (c)")
	tPubStackKeys     = i18n.New("y 承認して %d 枚出す  j/k 段  e 題と本文を直す  s stack にする/しない  esc やめる", "y approve and publish %d  j/k layer  e edit  s stack or not  esc cancel")
	tPubStackKeysSm   = i18n.New("y 承認して %d 枚出す  j/k 段  e 直す  s stack  esc やめる", "y approve and publish %d  j/k layer  e edit  s stack  esc cancel")
	tPubStackEnd      = i18n.New("いちばん上の段です", "this is the top layer")
	tPubStackStart    = i18n.New("いちばん下の段です", "this is the bottom layer")
	tPubStackNotHere  = i18n.New("s は、2 枚以上の PR を出すときに GitHub の stack にするかを選ぶキーです", "s chooses the GitHub stack when several pull requests are published")

	tPubLayersMade    = i18n.New("PR %s を作りました", "made PRs %s")
	tPubLayersStacked = i18n.New("PR %s を作り、GitHub の stack にしました", "made PRs %s and put them in a GitHub stack")
	tPubLayersStopped = i18n.New("PR %s は出しました。%s", "PR %s is out. %s")

	tOpPublishStack = i18n.New("PR をまとめて出す", "publish the layers")
	// Of a layer whose own pull request is made: P is the topmost's.
	tOutboxStuckLayers = i18n.New("   r もう一度 (失敗したとき)  x 捨てる (出した PR はそのままです)", "   r retry (when it failed)  x discard (the pull requests made stay)")
)

// pubStack is what the screen of several layers has over that of one.
type pubStack struct {
	pv     readmodel.PublishStack // as read (its Layers are layers')
	layers []*pubView             // from the bottom: each its own screen and choices
	seen   []bool                 // looked at as it is
	sel    int
	on     bool // they are put in a stack of GitHub's (s)
	picked bool // on is the user's own choice, kept over any later proposal
	// jump: the layer's lines are to be brought into view where all is one column.
	jump bool
}

// layerMark is the sign of layer i (0 the bottom).
func layerMark(i int) string { return string(rune('①' + i)) }

// newPubView is the screen of pv as read, nothing chosen on it.
func newPubView(pv readmodel.PublishPreview) *pubView {
	ps := &pubView{pv: pv, draft: pv.Draft, taskOff: pv.TaskOff}
	if pv.Stack == nil {
		return ps
	}
	s := *pv.Stack.Clone()
	st := &pubStack{pv: s, seen: make([]bool, len(s.Layers)), on: s.Stack && s.CanStack}
	for i, x := range s.Layers {
		l := &pubView{pv: x, draft: x.Draft, taskOff: x.TaskOff, layer: true}
		switch {
		case i > 0:
			l.baseNote = layerMark(i - 1)
		case len(s.Under) > 0:
			l.baseNote = own("#" + itoa(s.Under[0].Number))
		}
		st.layers = append(st.layers, l)
	}
	ps.st = st // (the lowest is chosen, and seen once it is drawn: stackLines)
	return ps
}

// look chooses layer i and brings its lines into view: seen once they are drawn.
func (st *pubStack) look(i int) {
	st.sel, st.jump = i, true
}

// seenLines is how many of a layer's lines are on the screen when it counts as seen: its
// name, who makes it, where it is pushed (2), its base, its head, its kind and its title. A
// screen with less room than that has them in turn.
const seenLines = 8

// unseen is the lowest layer not looked at (-1: none).
func (st *pubStack) unseen() int { return slices.Index(st.seen, false) }

// cur is the screen the keys and what is read behind go to: the layer's looked at.
func (ps *pubView) cur() *pubView {
	if ps.st != nil {
		return ps.st.layers[ps.st.sel]
	}
	return ps
}

// parts are the screens of what is approved: the layers', or its own.
func (ps *pubView) parts() []*pubView {
	if ps.st != nil {
		return ps.st.layers
	}
	return []*pubView{ps}
}

// pubPart is the screen to publish of change id on the stack, one of several layers' too (nil: none).
func (m *Model) pubPart(id string) *pubView {
	for _, v := range slices.Backward(m.stack) {
		ps, ok := v.(*pubView)
		if !ok {
			continue
		}
		for _, x := range ps.parts() {
			if x.pv.ChangeID == id {
				return x
			}
		}
	}
	return nil
}

// chosenStack is the stack's values with the user's choices (nil: one pull request).
func (ps *pubView) chosenStack() *readmodel.PublishStack {
	if ps.st == nil {
		return nil
	}
	s := ps.st.pv
	s.Stack, s.Layers = ps.st.on, nil
	for _, x := range ps.st.layers {
		s.Layers = append(s.Layers, x.chosenPreview())
	}
	return s.Clone()
}

// follow carries over what was looked at on was, the screen ps is read again for: the layer
// chosen, and those seen whose content is the same.
func (st *pubStack) follow(was *pubStack) {
	at := was.layers[was.sel].pv.ChangeID
	for i, x := range st.layers {
		j := slices.IndexFunc(was.layers, func(y *pubView) bool { return y.pv.ChangeID == x.pv.ChangeID })
		if j < 0 {
			st.seen[i] = false
			continue
		}
		y := was.layers[j]
		st.seen[i] = was.seen[j] && x.sameAs(y)
		x.goOn(y)
	}
	for i, x := range st.layers {
		if x.pv.ChangeID == at {
			st.sel = i
		}
	}
	st.jump = true // (on show again: seen once it is drawn)
}

// sameAs reports whether ps shows what was did, the user's choices with it.
func (ps *pubView) sameAs(was *pubView) bool {
	if (ps.st == nil) != (was.st == nil) {
		return false
	}
	if ps.st == nil {
		return ps.draft == was.draft && ps.taskOff == was.taskOff && reflect.DeepEqual(ps.pv, was.pv)
	}
	return ps.st.sel == was.st.sel && ps.st.on == was.st.on && len(ps.st.layers) == len(was.st.layers) &&
		reflect.DeepEqual(ps.pv, was.pv) &&
		!slices.ContainsFunc(ps.st.layers, func(x *pubView) bool {
			i := slices.Index(ps.st.layers, x)
			return !x.sameAs(was.st.layers[i])
		})
}

// refusePub is y while a layer was not looked at: it is shown instead.
func refusePub(m *Model, v confirmScreen) bool {
	ps := v.(*pubView)
	if ps.st == nil {
		return false
	}
	i := ps.st.unseen()
	if i < 0 {
		return false
	}
	ps.st.look(i)
	m.setStatus(tPubStackLook.F(m.lang, layerMark(i)))
	return true
}

// stackKey is a key of the screen of several layers: its own, or the layer's looked at.
func (ps *pubView) stackKey(m *Model, s string) tea.Cmd {
	st, cur := ps.st, ps.cur()
	if cur.add != nil || cur.revOn && !cur.showDiff {
		return cur.ownKey(m, s)
	}
	if m.confirmHeld(s, "y", "s", "D", "t", "r", "a", "space", " ") {
		return nil
	}
	move := func(d int, end i18n.Text) {
		if i := st.sel + d; i >= 0 && i < len(st.layers) {
			st.look(i)
			m.status = ""
			return
		}
		m.setStatus(end.In(m.lang))
	}
	switch s {
	case "esc", "q":
		m.drop(ps)
		m.setStatus(tCancelled.In(m.lang))
	case "j", "down":
		move(-1, tPubStackStart)
	case "k", "up":
		move(1, tPubStackEnd)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		off, page := &ps.off, max(ps.pin, 1)
		if ps.wide {
			off = &cur.off
		}
		switch s {
		case "ctrl+d":
			*off += max(page/2, 1)
		case "ctrl+u":
			*off = max(*off-max(page/2, 1), 0)
		case "ctrl+f":
			*off += page
		case "ctrl+b":
			*off = max(*off-page, 0)
		}
	case "s":
		if !st.pv.CanStack {
			m.setStatus(tPubStackCannot.F(m.lang, oneLine(st.pv.Why)))
			return nil
		}
		st.on, st.picked = !st.on, true
	case "e":
		if ps.rereading() {
			m.setStatus(tBodyReading.In(m.lang))
			return nil
		}
		return cur.openDescription(m)
	case "c":
		switch {
		case ps.rereading():
			m.setStatus(tBodyReading.In(m.lang))
		case cur.pv.ChangeID != m.changeID:
			m.setStatus(tPubStackBody.In(m.lang))
		default:
			ps.stale = true
			m.openBody("")
		}
	case "y":
		return m.confirmYes(ps)
	default:
		st.jump = s == "d" // (another content in the layer's place)
		return cur.ownKey(m, s)
	}
	return nil
}

func (ps *pubView) stackKeys(m *Model) string {
	cur := ps.cur()
	if cur.add != nil || cur.revOn || cur.showDiff {
		return cur.keys(m)
	}
	n := len(ps.st.layers)
	if s := tPubStackKeys.F(m.lang, n); cellWidth(s) <= m.width-pubKeysSpare {
		return s
	}
	return tPubStackKeysSm.F(m.lang, n)
}

// pubKeysSpare is the room the keys' line keeps for what is put after the keys.
const pubKeysSpare = 12

func (ps *pubView) stackTitle(m *Model) string {
	l, n := m.lang, len(ps.st.layers)
	head := tPubTitle.In(l)
	if slices.ContainsFunc(ps.st.layers, func(x *pubView) bool { return x.pv.Reapprove }) {
		head = tPubTitleAgain.In(l)
	}
	why := tPubStackWhy.F(l, oneLine(ps.st.layers[0].pv.Head))
	if n > 2 {
		why = tPubStackWhyMany.F(l, n-1)
	}
	head = tPubStackTitle.F(l, head+oneLine(ps.pv.Repo), n)
	if cellWidth(m.laneTitle(ps, head+why))+2 <= m.width {
		return head + stDim.Render(why)
	}
	return head
}

// stackLines are the screen's lines in room lines: the order, the way they are joined and
// what is sent beside the layer looked at; in one column, scrolled together, without the
// width or the height for it. What is not looked at yet is said at the foot.
func (ps *pubView) stackLines(m *Model, w, room int) []string {
	st := ps.st
	out, shown := ps.drawStack(m, w, room)
	if shown && !st.seen[st.sel] {
		st.seen[st.sel] = true
		out, _ = ps.drawStack(m, w, room) // its mark, and the foot, as they are now
	}
	return out
}

// drawStack are stackLines, and whether the layer looked at is on show in them.
func (ps *pubView) drawStack(m *Model, w, room int) (lines []string, shown bool) {
	l, st, cur := m.lang, ps.st, ps.cur()
	var foot []string
	if i := st.unseen(); i >= 0 {
		mark := layerMark(i)
		foot = wrap(stWarn.Render(tPubStackNotYet.F(l, mark, mark)), " ", w)
		if len(foot) >= room {
			foot = nil
		}
	}
	room -= len(foot)
	var out []string
	lw := w * 45 / 100
	rw := w - lw - 3
	left := ps.stackLeft(l, lw)
	ps.wide = w >= navWide && len(left) <= room
	if ps.wide {
		head := []string{ps.layerHead(l, rw)}
		right := cur.layerLines(m, rw, room-len(head))
		ps.pin = room - len(head) // (a page)
		out = sideBySide(left, append(head, right...), lw, rw, room)
		shown = true
	} else {
		left = ps.stackLeft(l, w)
		at := len(left) + 1
		all := append(append(left, ps.layerHead(l, w)), cur.all(m, w)...)
		switch {
		case cur.add != nil && !cur.showDiff:
			ps.off = showLines(ps.off, at+cur.addLine, 2, room)
		case cur.revOn && !cur.showDiff:
			ps.off = showLines(ps.off, at+cur.revLine, 1, room)
		case st.jump:
			ps.off = at - 1
		}
		ps.pin = room
		out = scrolled(all, &ps.off, room)
		shown = ps.off < at && ps.off+room >= min(at-1+min(seenLines, room), len(all))
	}
	st.jump = false
	if len(foot) == 0 {
		return out, shown
	}
	out = slices.Clone(out[:min(room, len(out))])
	for len(out) < room {
		out = append(out, "")
	}
	return append(out, foot...), shown
}

// layerLines are the layer's own lines in room lines, scrolled by themselves.
func (ps *pubView) layerLines(m *Model, w, room int) []string {
	all := ps.all(m, w)
	if !ps.showDiff {
		switch {
		case ps.add != nil:
			ps.off = showLines(ps.off, ps.addLine, 2, room)
		case ps.revOn:
			ps.off = showLines(ps.off, ps.revLine, 1, room)
		}
	}
	return scrolled(all, &ps.off, room)
}

// layerHead names the layer looked at, over its lines.
func (ps *pubView) layerHead(l i18n.Lang, w int) string {
	st := ps.st
	pos := itoa(st.sel+1) + "/" + itoa(len(st.layers)) + " "
	name := " " + tPubStackLayer.F(l, layerMark(st.sel), oneLine(ps.cur().pv.Head))
	return stHeader.Render(spread(cut(name, max(w-cellWidth(pos)-1, 1)), pos, w))
}

func (ps *pubView) stackLeft(l i18n.Lang, w int) []string {
	st := ps.st
	out := []string{cut(rule(tPubStackOrder.In(l), w), w)}
	// The branches in one column, cut where the marks behind would be.
	goes := tPubStackGoes.In(l)
	seenW := max(cellWidth(tPubStackSeen.In(l)), cellWidth(tPubStackUnseen.In(l)))
	nameW := 0
	for _, x := range st.layers {
		nameW = max(nameW, cellWidth(oneLine(x.pv.Head)))
	}
	for _, x := range st.pv.Under {
		nameW = max(nameW, cellWidth(oneLine(x.Head)))
	}
	nameW = max(min(nameW, w-cellWidth(goes)-seenW-10), 8)
	for i, x := range slices.Backward(st.layers) {
		cur, seen := "  ", stWarn.Render(tPubStackUnseen.In(l))
		if i == st.sel {
			cur = stTreeFocus.Render(gl().Bar) + " "
		}
		if st.seen[i] {
			seen = stAdd.Render(tPubStackSeen.In(l))
		}
		out = append(out, cut(" "+cur+layerMark(i)+" "+fit(oneLine(x.pv.Head), nameW)+"  "+goes+"  "+seen, w))
	}
	for _, x := range st.pv.Under {
		out = append(out, cut("     "+fit(oneLine(x.Head), nameW)+"  "+stDim.Render(tPubStackThere.F(l, x.Number)), w))
	}
	out = append(out, cut("     "+stDim.Render(oneLine(st.pv.Trunk)), w))

	out = append(out, cut(rule(tPubStackHow.In(l), w), w))
	box, with := check(st.on), st.pv.With
	switch n := st.pv.Size; {
	case !st.pv.CanStack:
		out = append(out, stDim.Render(cut(" "+tPubStackNone.F(l, box), w)))
		out = append(out, wrap(stWarn.Render(oneLine(st.pv.Why)), "     ", w)...)
	case st.pv.AddTo > 0 && len(with) > 0:
		out = append(out, wrap(tPubStackMakeOn.F(l, box, with[0].Number, n), " ", w)...)
	case len(with) == 1:
		out = append(out, wrap(tPubStackMakeWith.F(l, box, with[0].Number, n), " ", w)...)
	default:
		out = append(out, wrap(tPubStackMake.N(l, n, box, n), " ", w)...)
	}
	if st.pv.CanStack {
		out = append(out, wrap(stDim.Render(tPubStackOff.In(l)), "     ", w)...)
		if asked := stackAsked(l, st.pv.Advice); asked != "" {
			out = append(out, wrap(stDim.Render(asked), "     ", w)...)
		}
	}

	out = append(out, rule(tPubSends.In(l), w))
	for i, x := range st.layers {
		for j, s := range joinWrapped(x.sends(l), tSep.In(l), max(w-5, 1)) {
			head := "     "
			if j == 0 {
				head = "   " + layerMark(i) + " "
			}
			out = append(out, head+s)
		}
	}
	if st.on {
		var all []string
		for i, x := range with {
			if i > 0 || st.pv.AddTo == 0 {
				all = append(all, "#"+itoa(x.Number))
			}
		}
		for i := range st.layers {
			all = append(all, layerMark(i))
		}
		s := tPubStackSendMake.F(l, strings.Join(all, tPubStackJoin.In(l)))
		if st.pv.AddTo > 0 && len(with) > 0 {
			s = tPubStackSendAdd.F(l, strings.Join(all, tPubStackJoin.In(l)), with[0].Number)
		}
		out = append(out, wrap(s, "   ", w)...)
	}

	out = append(out, rule(tPubNotesRule.In(l), w))
	var local, unresolved, unreviewed int
	for _, x := range st.layers {
		local, unresolved, unreviewed = local+x.pv.Local, unresolved+x.pv.Unresolved, unreviewed+x.pv.Unreviewed
	}
	for _, s := range readmodel.PublishNotes(0, local, unresolved, unreviewed) {
		out = append(out, wrap(stWarn.Render(s), "   ", w)...)
	}
	for _, t := range []i18n.Text{tPubStackStops, tPubStackKeeps} {
		out = append(out, wrap(stDim.Render(t.In(l)), "   ", w)...)
	}
	return out
}

// sayPublished says what a send of several layers made: all of them, or those before the
// one it stopped at.
func (m *Model) sayPublished(res readmodel.SendResult) {
	var ns []string
	for _, x := range res.Published {
		ns = append(ns, "#"+itoa(x.Number))
	}
	made := strings.Join(ns, tSep.In(m.lang))
	switch {
	case res.Stopped != "":
		m.setErr(errors.New(tPubLayersStopped.F(m.lang, made, termsafe.String(res.Stopped))))
	case res.InStack > 0:
		m.setStatus(tPubLayersStacked.F(m.lang, made))
	default:
		m.setStatus(tPubLayersMade.F(m.lang, made))
	}
}
