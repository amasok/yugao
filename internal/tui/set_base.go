package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Changing the base of one's own change before its pull request (openspec/changes/archive/
// 2026-12-25-stacked-prs design-local.md 2 章, design-tui.md 11 章): what b opens (baseKey) when
// nothing else is to be done of the base. The bases and how the layers would stand are
// shown, and y changes it: nothing is sent to GitHub, and git is not written.

var (
	tSetBaseTitle = i18n.New("base を変える %s %s   PR の前", "Change the base %s %s   before its PR")
	tSetBaseRead  = i18n.New("base の候補を読んでいます…", "reading the bases to choose from…")
	tSetBaseNone  = i18n.New("ほかに選べる base がありません (head の履歴の途中に、ほかのブランチの先頭がありません)",
		"there is no other base to choose (no other branch's head is in this branch's history)")
	tSetBaseWhat = i18n.New("差分の始まりと、スレッドの位置を、新しい base で読み直します", "Where the diff begins and the threads' places are read again on the new base")
	tSetBaseKeys = i18n.New("y この base に変える  j/k base を選ぶ  esc やめる", "y change to this base  j/k pick the base  esc cancel")
	tSetBaseHelp = i18n.New(" base を変える  j/k base を選ぶ  y 選んだ base に変える (GitHub には送らない)  esc やめる",
		" Change the base  j/k pick the base  y change to it (nothing is sent to GitHub)  esc cancel")
	tSetBaseSame    = i18n.New("base は今のままです (%s)", "the base stays as it is (%s)")
	tSetBaseSetting = i18n.New("base を %s に変えています…", "changing the base to %s…")
	tSetBaseDone    = i18n.New("base を %s にしました (差分とスレッドの位置を読み直しました)", "the base is now %s (the diff and the threads' places are read again)")
)

// setBaseView is the screen (a view, view.go): read once when it opens (baseChoicesMsg).
type setBaseView struct {
	change string
	head   termsafe.Text
	pick   *basePick // nil while it is read
	err    error
	off    int
	busy   bool // the change of the base is on its way
}

type (
	// baseChoicesMsg is what BaseChoices read for the screen v.
	baseChoicesMsg struct {
		v   *setBaseView
		b   readmodel.BaseChoices
		err error
	}
	// baseSetMsg is the end of y on the screen v.
	baseSetMsg struct {
		v    *setBaseView
		base termsafe.Text
		err  error
	}
)

// canSetBase reports whether the open change is one whose base b changes: one's own, open
// and before its pull request.
func canSetBase(ov *readmodel.Overview) bool {
	return ov != nil && ov.Role == string(review.RoleMine) && ov.State == string(review.StateOpen) && ov.PRNumber == 0
}

// openSetBase opens the screen on the open change and reads the bases.
func (m *Model) openSetBase() tea.Cmd {
	if m.opt.Query == nil || m.opt.Review == nil {
		return nil
	}
	v := &setBaseView{change: m.ov.ID, head: m.ov.Head}
	m.pushView(v)
	q, ctx, id := m.opt.Query, m.ctx, v.change
	return func() tea.Msg {
		b, err := q.BaseChoices(ctx, me, id, true)
		return baseChoicesMsg{v: v, b: b, err: err}
	}
}

// gotBaseChoices puts what was read on its screen, on show or not, with the base now
// picked.
func (m *Model) gotBaseChoices(msg baseChoicesMsg) {
	if msg.err != nil {
		msg.v.err = msg.err
		return
	}
	cur := 0
	for i, c := range msg.b.List {
		if c.Current {
			cur = i
		}
	}
	msg.v.pick = newBasePick(msg.b, cur)
}

func (v *setBaseView) title(m *Model) string {
	return tSetBaseTitle.F(m.lang, gl().Rule, oneLine(v.head))
}

func (*setBaseView) keys(m *Model) string { return tSetBaseKeys.In(m.lang) }

func (*setBaseView) help(m *Model) []string { return helpOf(m, tSetBaseHelp) }

func (v *setBaseView) lines(m *Model, w, room int) []string {
	l := m.lang
	switch {
	case v.err != nil:
		return wrap(i18n.Message(l, v.err), " ", w)
	case v.pick == nil:
		return []string{" " + tSetBaseRead.In(l)}
	case len(v.pick.b.List) < 2:
		return wrap(tSetBaseNone.In(l), " ", w)
	}
	out := v.pick.rows(l, w)
	out = append(out, v.pick.figure(l, w, tBaseThis.In(l))...)
	for _, t := range []i18n.Text{tSetBaseWhat, tBaseTitles} {
		for _, s := range wrap(t.In(l), " ", w) {
			out = append(out, stDim.Render(s))
		}
	}
	// (The bases are the first rows: j and k keep the one picked on show.)
	v.off = max(min(v.off, v.pick.cur), v.pick.cur+2-room)
	return scrolled(out, &v.off, room)
}

func (v *setBaseView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "esc", "q", "n":
		m.pop()
		return nil
	}
	if v.pick == nil || v.busy || len(v.pick.b.List) < 2 {
		return nil
	}
	switch s {
	case "j", "down":
		v.pick.move(1)
	case "k", "up":
		v.pick.move(-1)
	case "y":
		return v.set(m)
	}
	return nil
}

// set is y: the base picked becomes the change's (app.Review.SetBase checks it again).
func (v *setBaseView) set(m *Model) tea.Cmd {
	at := v.pick.at()
	if at.Current {
		m.pop()
		m.setStatus(tSetBaseSame.F(m.lang, oneLine(at.Branch)))
		return nil
	}
	v.busy = true
	m.setStatus(tSetBaseSetting.F(m.lang, oneLine(at.Branch)))
	rv, ctx := m.opt.Review, m.ctx
	return m.track(func() tea.Msg {
		_, err := rv.SetBase(ctx, me, v.change, at.Branch.String())
		return baseSetMsg{v: v, base: at.Branch, err: err}
	})
}

// gotBaseSet ends it: the screen closes when the base was changed.
func (m *Model) gotBaseSet(msg baseSetMsg) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tSetBaseDone.F(m.lang, oneLine(msg.base)))
	return m.reload()
}
