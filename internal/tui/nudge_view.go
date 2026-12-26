package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// nudgeWin is gn's window at the foot of the screen it was opened on (Model.renderView): the
// screen and the line are shown, and y puts it (openspec/changes/archive/2026-12-26-agent-nudge design.md 6.2);
// or the screens to choose from (design-agents.md 1.4). What reads the terminal runs off the
// UI's goroutine, one at a time; until it ended, no key but esc does anything.
type nudgeWin struct {
	change string
	theirs bool
	seq    int  // numbers the readings: an older one's end is dropped
	busy   bool // a reading, a choice or a paste runs
	paste  bool // it is a paste

	// To tell:
	ask  app.NudgeAsk
	left bool // there is something to tell of
	view *app.NudgeView
	note string // why it is shown anew
	err  string // why it could not be read

	// To choose:
	picking bool
	back    bool // esc goes back to telling
	wide    bool
	ch      *app.NudgeChoices
	cur     string // the Terminal of the row picked ("": none yet)
	off     int
}

// nudgeWinMsg is the end of what v ran as its seq: got puts it in the window. A paste's end
// is told wherever the user is by then.
type nudgeWinMsg struct {
	v   *nudgeWin
	seq int
	got func(*Model) tea.Cmd
}

// openNudge is gn: nothing is pasted by it.
func (m *Model) openNudge() tea.Cmd {
	v := &nudgeWin{change: m.changeID, theirs: m.ov != nil && isTheirs(m.ov.BoardItem)}
	m.pushView(v)
	return v.read(m)
}

// run runs do off the UI's goroutine; what it gives is taken when it is still the last run.
func (v *nudgeWin) run(m *Model, do func(ctx context.Context) func(*Model) tea.Cmd) tea.Cmd {
	v.seq++
	v.busy = true
	seq, ctx := v.seq, m.ctx
	return func() tea.Msg { return nudgeWinMsg{v: v, seq: seq, got: do(ctx)} }
}

// gotNudgeWin takes the end of a run.
func (m *Model) gotNudgeWin(msg nudgeWinMsg) tea.Cmd {
	v := msg.v
	if msg.seq != v.seq {
		return nil
	}
	v.busy = false
	if !v.paste && !slices.Contains(m.stack, view(v)) {
		return nil // (closed meanwhile)
	}
	v.paste = false
	return msg.got(m)
}

// read reads what there is to tell of and the screen it goes to, and the screens to choose
// from when none is decided.
func (v *nudgeWin) read(m *Model) tea.Cmd {
	n, r, change, theirs, pressed := m.opt.Nudge, m.opt.NudgeRepo, v.change, v.theirs, m.pressed
	v.view, v.err, v.picking = nil, "", false
	return v.run(m, func(ctx context.Context) func(*Model) tea.Cmd {
		ask, left, err := r.Latest(ctx, change)
		if err != nil {
			return func(m *Model) tea.Cmd {
				v.err = termsafe.String(i18n.Message(m.lang, err))
				return nil
			}
		}
		r.fill(ctx, &ask, theirs)
		shown := n.desk.View(ctx, ask)
		var ch *app.NudgeChoices
		if nudgeChoose(shown.Why) {
			c := n.desk.Choices(ctx, ask, false)
			ch = &c
		}
		return func(m *Model) tea.Cmd {
			v.ask, v.left, v.view = ask, left, &shown
			if m.pressed != pressed {
				m.holdY(v) // (a key typed meanwhile was not for what is shown now)
			}
			if ch != nil && ch.Why == app.NudgeReady {
				v.picking, v.back, v.wide = true, false, false
				v.choices(ch)
			}
			return nil
		}
	})
}

// nudgeChoose reports whether why is one where the user is to choose first.
func nudgeChoose(why app.NudgeWhy) bool {
	switch why {
	case app.NudgeMany, app.NudgeUnpicked, app.NudgeGone, app.NudgeNobody, app.NudgeUnread, app.NudgeNotWhole, app.NudgeNoPlace:
		return true
	}
	return false
}

// readChoices reads the screens to choose from anew.
func (v *nudgeWin) readChoices(m *Model) tea.Cmd {
	desk, ask, wide := m.opt.Nudge.desk, v.ask, v.wide
	return v.run(m, func(ctx context.Context) func(*Model) tea.Cmd {
		ch := desk.Choices(ctx, ask, wide)
		return func(*Model) tea.Cmd {
			v.choices(&ch)
			return nil
		}
	})
}

// choices puts ch on show, by where each screen is. The row picked stays on its screen; none
// is picked at first but the one whose agent says it was given the change's last.
func (v *nudgeWin) choices(ch *app.NudgeChoices) {
	near := slices.ContainsFunc(ch.Panes, func(p app.NudgePane) bool { return p.Near != app.NudgeElsewhere })
	slices.SortStableFunc(ch.Panes, func(a, b app.NudgePane) int { return nudgeGroup(a, near) - nudgeGroup(b, near) })
	first := v.ch == nil
	v.ch = ch
	if v.cur != "" && v.at() < 0 {
		v.cur = ""
	}
	if first && v.cur == "" {
		for _, p := range ch.Panes {
			if p.Got {
				v.cur = p.Terminal
			}
		}
	}
}

// nudgeGroup orders the headings: near, by the places round yugao's own, else by folder.
func nudgeGroup(p app.NudgePane, near bool) int {
	switch {
	case near:
		return int(p.Near)
	case p.InTree:
		return 3
	case p.InRepo:
		return 4
	}
	return 5
}

var nudgeHeads = []i18n.Text{tNudgeHeadTab, tNudgeHeadWs, tNudgeHeadFar, tNudgeHeadTree, tNudgeHeadRepo, tNudgeHeadElse}

// at is the row picked (-1: none).
func (v *nudgeWin) at() int {
	if v.ch == nil || v.cur == "" {
		return -1
	}
	return slices.IndexFunc(v.ch.Panes, func(p app.NudgePane) bool { return p.Terminal == v.cur })
}

// can reports whether there is a line to put, and a screen that takes it.
func (v *nudgeWin) can() bool {
	return !v.busy && !v.picking && v.left && v.view != nil && v.view.Why == app.NudgeReady
}

// ready reports whether y puts the line now: only with all of the window in sight, the line
// and what is to be known before y.
func (v *nudgeWin) ready(m *Model) bool { return v.can() && !v.low(m) }

// low reports whether the screen is too low for all of the window (renderView's room; the
// keys take one line).
func (v *nudgeWin) low(m *Model) bool {
	return len(v.tellLines(m, panelInner(max(m.width, 20)))) > m.frameRoom("y")-2
}

// waiting is until when the desk waits by itself to put the line of the change (ok false: it
// does not).
func (v *nudgeWin) waiting(m *Model) (left string, ok bool) {
	why, until, ok := m.opt.Nudge.desk.Waiting(v.ask.Change, v.ask.Kind)
	if !ok || v.view == nil {
		return "", false
	}
	if until.IsZero() {
		return "", why != ""
	}
	return watchFor(m.lang, until.Sub(m.opt.Now())), true
}

func (*nudgeWin) title(m *Model) string { return tNudgeTitle.In(m.lang) }

func (v *nudgeWin) keys(m *Model) string {
	if v.picking {
		ks := []i18n.Text{tNudgeKeyMove}
		if v.at() >= 0 {
			ks = []i18n.Text{tNudgeKeyPick}
		}
		if !v.wide {
			ks = append(ks, tNudgeKeyWide)
		}
		return m.hintJoinLast(append(ks, tNudgeKeyReread, tNudgeKeyCancel))
	}
	if v.busy || v.view == nil {
		return hintJoin(m.lang, tNudgeKeyReread, tNudgeKeyClose)
	}
	_, waits := v.waiting(m)
	var ks []i18n.Text
	ready := v.ready(m)
	if ready {
		switch {
		case v.view.Enter:
			ks = append(ks, tNudgeKeyEnter)
		case waits:
			ks = append(ks, tNudgeKeyNow)
		default:
			ks = append(ks, tNudgeKeyYes)
		}
	}
	if waits {
		ks = append(ks, tNudgeKeyStop)
	}
	ks = append(ks, tNudgeKeyOther)
	if v.view.Pane.Picked && !waits { // (no room for it beside n: it is in ?)
		ks = append(ks, tNudgeKeyForget)
	}
	if !ready {
		ks = append(ks, tNudgeKeyReread)
	}
	ks = append(ks, tNudgeKeyClose)
	if ks[0] == tNudgeKeyEnter && !m.hintsFit(ks) {
		ks[0] = tNudgeKeySend
	}
	return m.hintJoinLast(ks)
}

func (v *nudgeWin) help(m *Model) []string {
	if v.picking {
		return []string{tNudgePickHelp.In(m.lang)}
	}
	y := tNudgeHelpPut
	if m.opt.Nudge.desk.Submits() && (v.view == nil || !v.view.Unsure) {
		y = tNudgeHelpSend // (a screen that may wait for an answer is only pasted into)
	}
	return texts(m.lang, y, tNudgeHelp)
}

func (v *nudgeWin) key(m *Model, s string) tea.Cmd {
	if s == "esc" || s == "q" {
		if v.picking && v.back {
			v.seq++
			v.busy, v.picking = false, false
			return nil
		}
		m.drop(v)
		return nil
	}
	if v.busy {
		return nil
	}
	if v.picking {
		return v.pickKey(m, s)
	}
	switch s {
	case "ctrl+r":
		v.note = ""
		return v.read(m)
	case "t":
		if v.view == nil {
			return nil
		}
		v.picking, v.back, v.wide, v.ch, v.cur, v.off = true, true, false, nil, "", 0
		return v.readChoices(m)
	case "n":
		if v.view != nil && m.opt.Nudge.desk.Cancel(v.ask.Change, v.ask.Kind) {
			m.drop(v)
			m.setStatus(tNudgeStopped.In(m.lang) + tSep.In(m.lang) + m.opt.Nudge.doPut().In(m.lang))
		}
	case "x":
		if v.view == nil || !v.view.Pane.Picked {
			return nil
		}
		desk, id := m.opt.Nudge.desk, v.ask.Change
		return v.run(m, func(context.Context) func(*Model) tea.Cmd {
			err := desk.Forget(id)
			if err == nil {
				desk.Cancel(id, app.NudgeHandOff) // (what waited for that screen)
				desk.Cancel(id, app.NudgeRequest)
			}
			return func(m *Model) tea.Cmd {
				if err != nil {
					m.setErr(err)
					return nil
				}
				v.note = ""
				return v.read(m)
			}
		})
	case "y":
		if !v.ready(m) || m.confirmHeld(s, "y") {
			return nil
		}
		return v.put(m)
	}
	return nil
}

// put puts the line as it is shown (y): once, never by itself again. The desk decides all
// anew before; when it is not as it was shown, nothing is put and what it is now is shown.
func (v *nudgeWin) put(m *Model) tea.Cmd {
	n, see, shown := m.opt.Nudge, m.opt.NudgeRepo.See, *v.view
	v.note, v.paste = "", true
	return m.track(v.run(m, func(ctx context.Context) func(*Model) tea.Cmd {
		news, now := n.desk.Paste(ctx, shown, see)
		return func(m *Model) tea.Cmd {
			switch news.Why {
			case app.NudgePasted, app.NudgeSent, app.NudgeMaybe:
				n.mu.Lock()
				n.keep(news)
				n.mu.Unlock()
				m.drop(v)
				said := n.line(m.lang, news, true, false)
				said.heads = nil // (the user knows what was handed over)
				if m.changeID != string(news.Ask.Change) {
					said = n.line(m.lang, news, false, false)
				}
				m.setStatus(m.nudge.put(said, news.Ask))
				return nil
			}
			body, _, _ := n.words(m.lang, news)
			if !slices.Contains(m.stack, view(v)) {
				m.setStatus(body) // (closed meanwhile)
				return nil
			}
			v.view, v.note = &now, body
			m.holdY(v)
			return nil
		}
	}))
}

// kind is the terminal program's name.
func (n *Nudge) kind() string {
	k, _ := n.desk.Terminal()
	return k
}

func (v *nudgeWin) pickKey(m *Model, s string) tea.Cmd {
	if v.ch == nil {
		return nil
	}
	panes, i := v.ch.Panes, v.at()
	switch s {
	case "ctrl+r":
		return v.readChoices(m)
	case "a":
		if !v.wide {
			v.wide = true
			return v.readChoices(m)
		}
	case "j", "down":
		if len(panes) > 0 {
			v.cur = panes[min(i+1, len(panes)-1)].Terminal
		}
	case "k", "up":
		if len(panes) > 0 {
			v.cur = panes[max(i-1, 0)].Terminal
		}
	case "enter":
		if i < 0 {
			return nil
		}
		desk, ask, p := m.opt.Nudge.desk, v.ask, panes[i]
		return v.run(m, func(ctx context.Context) func(*Model) tea.Cmd {
			before, err := desk.ChoosePane(ctx, ask, p)
			return func(m *Model) tea.Cmd {
				switch {
				case errors.Is(err, app.ErrNudgeNoPick):
					v.note = tNudgeNoPick.In(m.lang)
					return v.readChoices(m)
				case err != nil:
					body, _, _ := m.opt.Nudge.words(m.lang, app.NudgeNews{Why: app.NudgeWhyOf(err), Pane: p, Done: true,
						Err: termsafe.TextOf(termsafe.Clip(i18n.Message(m.lang, err), 200))})
					v.note = body
					return nil
				}
				v.note = ""
				if before.ID != "" {
					v.note = tNudgeBefore.F(m.lang, paneID(before.ID))
				}
				v.ch, v.cur, v.off = nil, "", 0
				return v.read(m)
			}
		})
	}
	return nil
}

// lines are the window in its frame, as tall as what is in it, at most room.
func (v *nudgeWin) lines(m *Model, w, room int) []string {
	title := tNudgeTitle.In(m.lang)
	if v.picking {
		title = tNudgePickTitle.F(m.lang, nudgeName(v.ask))
	}
	inner := panelInner(w)
	most := max(room-2, 1)
	var body []string
	if v.picking {
		body = v.pickLines(m, inner, most)
	} else {
		body = v.tellLines(m, inner)
		if v.can() && len(body) > most {
			low := tNudgeLow
			if v.view.Enter {
				low = tNudgeLowSend
			}
			body = append(nudgeWarn(low.In(m.lang), " ", inner), body...)
		}
	}
	if len(body) > most {
		body = body[:most]
	}
	if room < 3 {
		return body
	}
	return panel(title, body, w, len(body)+2, true)
}

// nudgeWarn are the lines of s, a warning, in w cells, each after indent.
func nudgeWarn(s, indent string, w int) []string {
	out := wrap(s, indent, w)
	for i := range out {
		out[i] = stWarn.Render(out[i])
	}
	return out
}

// nudgeMarked is nudgeWarn with the warning's mark before its first line, the rest under it.
func nudgeMarked(s string, w int) []string {
	out := wrap(s, "   ", w)
	for i := range out {
		if i == 0 {
			out[i] = " ⚠ " + strings.TrimPrefix(out[i], "   ")
		}
		out[i] = stWarn.Render(cut(out[i], w))
	}
	return out
}

func (v *nudgeWin) tellLines(m *Model, w int) []string {
	l, sep := m.lang, tSep.In(m.lang)
	var out []string
	if m.ov != nil && m.ov.ID == v.change {
		head := " " + oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base)
		if m.ov.PRNumber > 0 {
			head += sep + "PR #" + itoa(m.ov.PRNumber)
		}
		out = append(out, cut(head, w))
	}
	if s := m.watchShown(); s != "" {
		out = append(out, " "+stDim.Render(cut(s, w-1)))
	}
	switch {
	case v.err != "":
		return append(out, nudgeWarn(v.err, " ", w)...)
	case v.busy && v.paste:
		return append(out, " "+tNudgePutting.In(l))
	case v.view == nil:
		return append(out, " "+tNudgeReading.In(l))
	}
	x := v.view
	lw := max(cellWidth(tNudgeTo.In(l)), cellWidth(tNudgeLine.In(l))) + 3
	pad := strings.Repeat(" ", lw)
	if v.note != "" {
		out = append(out, nudgeWarn(v.note, " ", w)...)
	}
	if x.Pane.ID != "" {
		out = append(out, " "+fit(tNudgeTo.In(l), lw-1)+v.paneLine(m, x.Pane, w-lw))
		why := ""
		switch {
		case x.Pane.Picked:
			why = tNudgeWhyPicked.In(l)
		case x.Pane.Near == app.NudgeSameTab:
			why = tNudgeWhyTab.In(l)
		case x.Pane.Near == app.NudgeSameWorkspace:
			why = tNudgeWhyWs.In(l)
		}
		if why != "" {
			out = append(out, pad+stDim.Render(cut(why, w-lw)))
		}
	}
	if x.Why != app.NudgeReady {
		if body, _, _ := m.opt.Nudge.words(l, app.NudgeNews{Ask: x.Ask, Why: x.Why, Pane: x.Pane, Err: x.Err, Done: true}); body != v.note {
			out = append(out, nudgeWarn(body, " ", w)...)
		}
		return out
	}
	if !v.left {
		return append(out, wrap(tNudgeNothing.In(l), " ", w)...)
	}
	if x.Before {
		out = append(out, nudgeWarn(tNudgeUnanswered.In(l), " ", w)...)
	}
	for i, s := range wrap(strings.TrimSpace(x.Text), "", w-lw) {
		lead := pad
		if i == 0 {
			lead = " " + fit(tNudgeLine.In(l), lw-1)
		}
		out = append(out, lead+s)
	}
	if x.Unsure {
		out = append(out, nudgeMarked(tNudgeUnsure1.In(l), w)...)
		out = append(out, nudgeWarn(tNudgeUnsure2.In(l), "   ", w)...)
	}
	if left, ok := v.waiting(m); ok && left != "" {
		wait, stop := tNudgeWaitLeft, tNudgeWaitStop
		if m.opt.Nudge.desk.Submits() {
			wait, stop = tNudgeTellLeft, tNudgeTellStop
		}
		out = append(out, wrap(wait.F(l, left), " ", w)...)
		out = append(out, wrap(stop.In(l), " ", w)...)
	}
	for _, s := range wrap(tNudgeNoText.In(l), " ", w) {
		out = append(out, stDim.Render(s))
	}
	return out
}

// paneLine is p in w cells: the agent, how it is, and its folder with its id at the end.
func (v *nudgeWin) paneLine(m *Model, p app.NudgePane, w int) string {
	l, sep := m.lang, tSep.In(m.lang)
	head := cut(oneLine(p.Agent), 24)
	if p.Agent == "" {
		head = tNudgeNoAgent.In(l)
	} else {
		head += sep + nudgeState(l, p.Status)
	}
	tail := " (" + paneID(p.ID) + ")"
	room := max(w-cellWidth(head)-cellWidth(sep)-cellWidth(tail), 8)
	return cut(head+sep+m.opt.Nudge.folder(p, room)+tail, w)
}

func nudgeState(l i18n.Lang, s app.PaneStatus) string {
	switch s {
	case app.PaneIdle, app.PaneDone:
		return tNudgeIdle.In(l)
	case app.PaneWorking:
		return tNudgeBusy.In(l)
	case app.PaneBlocked:
		return tNudgeAnswering.In(l)
	}
	return tNudgeNoState.In(l)
}

func (v *nudgeWin) pickLines(m *Model, w, room int) []string {
	l := m.lang
	var top []string
	kind, inside := m.opt.Nudge.desk.Terminal()
	if !inside {
		out := tNudgePickOut
		if m.opt.Nudge.desk.Submits() {
			out = tNudgePickOutBy
		}
		for _, s := range wrap(out.F(l, kind), " ", w) {
			top = append(top, stDim.Render(s))
		}
	}
	if v.view != nil && v.view.Why == app.NudgeGone && v.view.Pane.Picked {
		top = append(top, nudgeMarked(tNudgePickGone.F(l, nudgeWho(v.view.Pane)), w)...)
	}
	if v.note != "" {
		top = append(top, nudgeWarn(v.note, " ", w)...)
	}
	if v.ch == nil {
		return append(top, " "+tNudgeReading.In(l))
	}
	if v.ch.Why != app.NudgeReady {
		body, _, _ := m.opt.Nudge.words(l, app.NudgeNews{Why: v.ch.Why, Err: v.ch.Err, Done: true})
		return append(top, nudgeWarn(body, " ", w)...)
	}
	near := slices.ContainsFunc(v.ch.Panes, func(p app.NudgePane) bool { return p.Near != app.NudgeElsewhere })
	var t itemLines
	at, last := -1, -1
	for i, p := range v.ch.Panes {
		if g := nudgeGroup(p, near); g != last {
			last = g
			head := nudgeHeads[g].In(l)
			if v.ch.Near {
				head += " " + itoa(len(v.ch.Panes))
			}
			t.addHead(" " + stHeader.Render(head))
		}
		if v.cur == p.Terminal {
			at = len(t.starts)
		}
		t.add(v.pickRow(m, p, i == v.at(), w)...)
	}
	if len(v.ch.Panes) == 0 {
		t.addHead(" " + tNudgeNoPanes.In(l))
	}
	var foot []string
	if v.ch.More > 0 {
		more := tNudgeMoreNoA
		if v.ch.Near {
			more = tNudgeMore
		}
		foot = append(foot, " "+stDim.Render(cut(more.F(l, v.ch.More), w-1)))
	}
	if !v.ch.Whole {
		foot = append(foot, nudgeWarn(tNudgePartList.In(l), " ", w)...)
	}
	list := max(min(len(t.lines), room-len(top)-len(foot)), 1)
	return append(append(top, t.viewMarked(&v.off, at, list, w, at >= 0)...), foot...)
}

// pickRow is a screen to choose: the agent, how it is, its name, its id and what is known of
// it; under it the program's title and the folder.
func (v *nudgeWin) pickRow(m *Model, p app.NudgePane, on bool, w int) []string {
	l, sep := m.lang, tSep.In(m.lang)
	agent := cut(oneLine(p.Agent), 12)
	if agent == "" {
		agent = tNudgeNoAgentS.In(l)
	}
	mark := ""
	switch n := len(p.PickedFor); {
	case p.Got:
		mark = "  " + tNudgeGot.In(l)
	case n == 1:
		mark = "  " + tNudgePickedFor.F(l, m.nudgeChange(p.PickedFor[0]))
	case n > 1:
		mark = "  " + tNudgePickedMore.F(l, m.nudgeChange(p.PickedFor[0]), n-1)
	}
	head := " " + fit(agent, 9) + fit(nudgeState(l, p.Status), 10)
	tail := "  " + paneID(p.ID) + mark
	name := oneLine(p.Name)
	room := w - cellWidth(head) - cellWidth(tail)
	line := cut(head+tail, w)
	if room >= 4 {
		line = head + fit(name, min(room, 24)) + tail
	}
	under := oneLine(p.Title)
	folder := m.opt.Nudge.folder(p, max(w/2, 12))
	if under != "" {
		under = cut(under, max(w-6-cellWidth(folder)-cellWidth(sep), 8)) + sep
	}
	out := []string{line, stDim.Render(cut("    "+under+folder, w))}
	if on && p.Got {
		out = append(out, wrap(tNudgeGotNote.In(l), "    ", w)...)
	}
	return out
}

// nudgeChange is the change id by its branch when the list has it.
func (m *Model) nudgeChange(id review.ChangeID) string {
	for _, it := range m.board {
		if it.ID == string(id) {
			return cut(oneLine(it.Head), 30)
		}
	}
	return cut(termsafe.Visible(string(id)), 12)
}
