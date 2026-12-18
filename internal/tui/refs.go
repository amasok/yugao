package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The change's references outside (prj, asagao; #216, openspec/changes/change-refs
// design.md 6 章): the overview shows them on a line under the branches, and R opens a
// band of two fields at the bottom to change them. Enter saves the fields the user changed
// (as the user's), Esc closes; Ctrl is used for none of them (ctrl+s is herdr's prefix).
// Only the characters of the two forms are typed or pasted.

var (
	tRefsLine       = i18n.New("%s %s (%s)", "%s %s (%s)")
	tRefsByUser     = i18n.New("あなた", "you")
	tRefsByAgent    = i18n.New("エージェント", "agent")
	tRefsCleared    = i18n.New("%s なし (あなたが空にした)", "%s none (you cleared it)")
	tRefsTitle      = i18n.New("参照 (Tab で移る・Enter で保存・Esc でやめる。空にすると外す)", "references (Tab moves, Enter saves, Esc cancels; empty takes it away)")
	tRefsHead       = i18n.New("参照 (prj・asagao)", "references (prj, asagao)")
	tRefsKeys       = i18n.New("tab/↑↓ 欄を移る  enter 保存  esc やめる  ctrl+u 欄を空にする", "tab/↑↓ next field  enter save  esc cancel  ctrl+u empty the field")
	tRefsBadPrj     = i18n.New("prj の形が違います (英小文字・数字・. _ -、64 字まで)", "prj is not of its form (lowercase letters, digits, . _ -, up to 64)")
	tRefsBadAsagao  = i18n.New("asagao の形が違います (数字 20 桁まで、または desk: と英小文字・数字 32 字まで)", "asagao is not of its form (up to 20 digits, or desk: and up to 32 lowercase letters and digits)")
	tRefsSaved      = i18n.New("参照を保存しました", "saved the references")
	tRefsSaving     = i18n.New("保存しています…", "saving…")
	tRefsNoWrite    = i18n.New("この画面からは参照を書けません", "the references cannot be written from here")
	tRefsNotReadYet = i18n.New("変更を読み込んでいます", "the change is being read")
)

// refsField is a field of the band.
type refsField int

const (
	refsPrj refsField = iota
	refsAsagao
	refsFields
)

// refsMaxField is the most bytes a field holds: past both forms (a longer one is refused
// on saving), so that a paste cannot grow it without end.
const refsMaxField = 2 * review.MaxPrjLen

// refsView is the band of the open change's references (a grabView: every key is its own
// while it is on show, so that q and y are typed, and ? and R are not).
type refsView struct {
	change string
	vals   [refsFields]string
	orig   [refsFields]string
	field  refsField
	bad    [refsFields]bool // the field was not of its form on saving
	busy   bool
}

// refsDoneMsg is the end of a save.
type refsDoneMsg struct {
	v   *refsView
	err error
}

// refsChar reports whether c may be typed in a field: a character of the two forms.
func refsChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-' || c == ':'
}

// refsLine is the overview's line of the references ("" none: neither has a value and
// neither was cleared by the user). The values are checked again as the store's reading
// does: only a value of its form is shown.
func refsLine(l i18n.Lang, s readmodel.ChangeSummary) string {
	r := review.RefsOf(s.Prj, s.PrjBy, s.Asagao, s.AsagaoBy)
	var parts []string
	add := func(key review.RefKey, v string, by actor.Kind) {
		switch {
		case v != "":
			who := tRefsByAgent.In(l)
			if by == actor.KindUser {
				who = tRefsByUser.In(l)
			}
			parts = append(parts, tRefsLine.F(l, string(key), v, who))
		case by == actor.KindUser:
			parts = append(parts, tRefsCleared.F(l, string(key)))
		}
	}
	add(review.RefPrj, r.Prj, r.PrjBy)
	add(review.RefAsagao, r.Asagao, r.AsagaoBy)
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ・ ")
}

// openRefs opens the band of the open change's references.
func (m *Model) openRefs() tea.Cmd {
	if m.opt.Review == nil {
		m.setStatus(tRefsNoWrite.In(m.lang))
		return nil
	}
	if m.ov == nil {
		m.setStatus(tRefsNotReadYet.In(m.lang))
		return nil
	}
	r := review.RefsOf(m.ov.Prj, m.ov.PrjBy, m.ov.Asagao, m.ov.AsagaoBy)
	v := &refsView{change: m.ov.ID}
	v.vals = [refsFields]string{r.Prj, r.Asagao}
	v.orig = v.vals
	m.pushView(v)
	return nil
}

func (*refsView) title(m *Model) string { return tRefsHead.In(m.lang) }

func (*refsView) keys(m *Model) string { return tRefsKeys.In(m.lang) }

func (v *refsView) help(m *Model) []string { return []string{" " + v.keys(m)} }

func (v *refsView) key(*Model, string) tea.Cmd { return nil }

// lines are the band's: the two fields and, under the one not of its form, why.
func (v *refsView) lines(m *Model, w, room int) []string {
	l := m.lang
	names := [refsFields]string{"prj   ", "asagao"}
	var out []string
	for f := range refsFields {
		line := " " + names[f] + " › " + v.vals[f]
		if f == v.field {
			// The terminal's cursor stands after the value (caret.go).
			out = append(out, stSectionOn.Render(cut(line, w-1))+caretBar())
		} else {
			out = append(out, cut(line, w))
		}
	}
	switch {
	case v.bad[refsPrj]:
		out = append(out, stErr.Render(cut(" "+tRefsBadPrj.In(l), w)))
	case v.bad[refsAsagao]:
		out = append(out, stErr.Render(cut(" "+tRefsBadAsagao.In(l), w)))
	default:
		out = append(out, "")
	}
	return out
}

// render draws the screen the band was opened on with the band at its bottom.
func (v *refsView) render(m *Model) string {
	w := max(m.width, 20)
	keys := v.keys(m)
	room := m.frameRoom(keys)
	band := panel(tRefsTitle.In(m.lang), v.lines(m, panelInner(w), 3), w, 5, true)
	uroom := max(room-len(band), 1)
	title := v.title(m)
	var under []string
	if i := slices.Index(m.stack, view(v)); i > 0 {
		u := m.stack[i-1]
		title = u.title(m)
		switch u.(type) {
		case *tabsView, *diffView, *commentsTab, *threadView, *responseView:
			under = u.lines(m, w, uroom)
		default:
			under = inPanel("", w, uroom, false, func(w, room int) []string { return u.lines(m, w, room) })
		}
	}
	if len(under) > uroom {
		under = under[:uroom]
	}
	for len(under) < uroom {
		under = append(under, "")
	}
	return m.frame(title, append(under, band...), keys)
}

// grab takes every key while the band is on show.
func (v *refsView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	return v.press(m, k), true
}

// press handles a key of the band. Enter and Esc are fixed: the inputs' keys ([keys]) are
// not looked at.
func (v *refsView) press(m *Model, k tea.KeyPressMsg) tea.Cmd {
	m.status, m.isErr = "", false
	switch k.String() {
	case "esc":
		m.drop(v)
		return nil
	case "enter":
		return v.submit(m)
	case "tab", "down":
		v.field = (v.field + 1) % refsFields
		return nil
	case "shift+tab", "up":
		v.field = (v.field + refsFields - 1) % refsFields
		return nil
	case "backspace":
		if s := v.vals[v.field]; s != "" {
			v.vals[v.field] = s[:len(s)-1] // (only ASCII is typed)
		}
		v.bad[v.field] = false
		return nil
	case "ctrl+u":
		v.vals[v.field] = ""
		v.bad[v.field] = false
		return nil
	}
	if k.Text != "" && !strings.ContainsFunc(k.Text, func(c rune) bool { return !refsChar(c) }) {
		v.add(k.Text)
	}
	return nil
}

// add puts the characters of s that may be typed at the end of the field.
func (v *refsView) add(s string) {
	var b strings.Builder
	for _, c := range s {
		if refsChar(c) {
			b.WriteRune(c)
		}
	}
	if b.Len() == 0 {
		return
	}
	n := v.vals[v.field] + b.String()
	if len(n) > refsMaxField {
		n = n[:refsMaxField]
	}
	v.vals[v.field] = n
	v.bad[v.field] = false
}

// paste puts what was pasted (termsafe'd by the caller) in the field: only the
// characters that may be typed.
func (v *refsView) paste(s string) { v.add(s) }

// submit saves the fields the user changed. Nothing changed closes the band without a
// write (opening and closing it does not make the values the user's).
func (v *refsView) submit(m *Model) tea.Cmd {
	if v.busy {
		return nil
	}
	var in review.RefsInput
	if v.vals[refsPrj] != v.orig[refsPrj] {
		s := v.vals[refsPrj]
		in.Prj = &s
	}
	if v.vals[refsAsagao] != v.orig[refsAsagao] {
		s := v.vals[refsAsagao]
		in.Asagao = &s
	}
	v.bad[refsPrj] = in.Prj != nil && *in.Prj != "" && !review.ValidPrj(*in.Prj)
	v.bad[refsAsagao] = in.Asagao != nil && *in.Asagao != "" && !review.ValidAsagao(*in.Asagao)
	switch {
	case v.bad[refsPrj]:
		v.field = refsPrj
		return nil
	case v.bad[refsAsagao]:
		v.field = refsAsagao
		return nil
	case in.Prj == nil && in.Asagao == nil:
		m.drop(v)
		return nil
	case m.opt.Review == nil:
		m.setStatus(tRefsNoWrite.In(m.lang))
		return nil
	}
	v.busy = true
	m.setStatus(tRefsSaving.In(m.lang))
	rv, ctx, id := m.opt.Review, m.ctx, v.change
	return m.track(func() tea.Msg {
		_, err := rv.SetRefs(ctx, me, id, in)
		return refsDoneMsg{v: v, err: err}
	})
}

// gotRefs ends a save: the band closes when it was written, and stays to be changed when
// it was refused.
func (m *Model) gotRefs(msg refsDoneMsg) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tRefsSaved.In(m.lang))
	return m.reload()
}
