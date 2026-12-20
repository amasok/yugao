package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The change's references outside (any keys; #216, openspec/changes/archive/2026-12-18-change-refs design.md
// 6 章): the overview shows them on one line under the branches, and R opens the band
// that changes them (refsView).

var (
	tRefsLine    = i18n.New("参照 %s", "refs %s")
	tRefsByUser  = i18n.New("%s=%s (あなた)", "%s=%s (you)")
	tRefsCleared = i18n.New("%s なし (あなたが空にした)", "%s none (you cleared it)")

	tRefsTitle   = i18n.New("参照 (↑↓・Tab で移る・Enter で保存・Esc でやめる)", "references (↑↓, Tab move, Enter save, Esc cancel)")
	tRefsKeys    = i18n.New("↑↓・Tab 移る  Enter 保存  ctrl+d 消す / 戻す  ctrl+u 欄を空に  Esc やめる", "↑↓, Tab move  Enter save  ctrl+d delete / undo  ctrl+u empty the field  Esc cancel")
	tRefsEmpty   = i18n.New("(空)", "(empty)")
	tRefsNewKey  = i18n.New("キー: ", "key: ")
	tRefsNewVal  = i18n.New("値: ", "value: ")
	tRefsUser    = i18n.New("あなた", "you")
	tRefsAgent   = i18n.New("エージェント", "agent")
	tRefsUserClr = i18n.New("あなたが空にした", "you cleared it")
	tRefsSet     = i18n.New("付ける", "put")
	tRefsUnset   = i18n.New("外す", "take away")
	tRefsForget  = i18n.New("消す", "delete")
	tRefsNewRow  = i18n.New("新しい行", "new row")
	tRefsPlus    = i18n.New("＋", "+")
	tRefsNote1   = i18n.New("値を空にして保存すると外します (エージェントは付けられなくなります)。", "Saving a value emptied takes it away (agents can no longer put it).")
	tRefsNote2   = i18n.New("ctrl+d で行を消します (エージェントも付けられるようになります)。", "ctrl+d deletes the row (agents can put it again).")
	tRefsNoKey   = i18n.New("キーを入れてください", "put in a key")
	tRefsDupKey  = i18n.New("同じキーがあります", "the key is there already")
	tRefsBadPst  = i18n.New("貼り付けた中に使えない字があります", "what was pasted has a character that cannot be used")
	tRefsLong    = i18n.New("長すぎます (キーは 32 字、値は 200 字まで)", "too long (a key takes 32 characters, a value 200)")
	tRefsSaving  = i18n.New("保存しています…", "saving…")
	tRefsSaved   = i18n.New("参照を保存しました", "saved the references")
	tRefsNoEdit  = i18n.New("変えた行はありません", "no row was changed")
	tRefsNoWrite = i18n.New("この画面からは参照を変えられません", "the references cannot be changed from here")
)

// refsOfSummary are the references of s as rows, checked again as the store's reading
// does (review.RefsOf): only a key of its form with a value of its form, or one the user
// cleared, is kept.
func refsOfSummary(s readmodel.ChangeSummary) review.Refs {
	rows := make([]review.Ref, 0, len(s.RefsBy))
	for k, by := range s.RefsBy {
		rows = append(rows, review.Ref{Key: k, Value: s.Refs[k], By: actor.Kind(by)})
	}
	return review.RefsOf(rows)
}

// refsLine is the overview's line of the references, cut to w cells ("" when there are
// none): in the order of the keys, key=value, the user's marked, and the keys the user
// cleared. An agent's are not marked (most are an agent's).
func refsLine(l i18n.Lang, s readmodel.ChangeSummary, w int) string {
	r := refsOfSummary(s)
	if len(r) == 0 {
		return ""
	}
	parts := make([]string, 0, len(r))
	for _, x := range r {
		switch {
		case x.Value == "":
			parts = append(parts, tRefsCleared.F(l, x.Key))
		case x.By == actor.KindUser:
			parts = append(parts, tRefsByUser.F(l, x.Key, x.Value))
		default:
			parts = append(parts, x.Key+"="+x.Value)
		}
	}
	return cut(" "+tRefsLine.F(l, strings.Join(parts, tSep.In(l))), w)
}

// refsRow is a reference of the change as read, and what the band made of it.
type refsRow struct {
	was    review.Ref
	value  string // the value in the field
	forget bool   // ctrl+d: the row is deleted on saving
}

// refsView is the band of the references (design.md 6.2), opened on the overview with R:
// a value's field for each row, then the new row's key and value (not when there are
// MaxRefs rows). It takes every key while it is on show (grabView).
type refsView struct {
	change         string
	rows           []refsRow
	newKey, newVal string
	field          int    // rows' values, then the new key, then the new value
	err            string // the error under the band
	busy           bool   // the write is on its way
}

// refsDoneMsg is the end of the band's write.
type refsDoneMsg struct {
	v   *refsView
	err error
}

// openRefs opens the band of the open change's references: any change, whatever its
// state or whose pull request it is.
func (m *Model) openRefs() tea.Cmd {
	if m.opt.Review == nil {
		m.setStatus(tRefsNoWrite.In(m.lang))
		return nil
	}
	if m.ov == nil {
		return nil
	}
	v := &refsView{change: m.ov.ID}
	for _, x := range refsOfSummary(m.ov.ChangeSummary) {
		v.rows = append(v.rows, refsRow{was: x, value: x.Value})
	}
	m.pushView(v)
	return nil
}

// fields is how many fields the band has.
func (v *refsView) fields() int {
	if len(v.rows) >= review.MaxRefs {
		return len(v.rows)
	}
	return len(v.rows) + 2
}

// onNewKey and onNewVal report whether the new row's key or value is the field.
func (v *refsView) onNewKey() bool { return v.field == len(v.rows) && len(v.rows) < review.MaxRefs }
func (v *refsView) onNewVal() bool { return v.field == len(v.rows)+1 }

// text is the field's text.
func (v *refsView) text() *string {
	switch {
	case v.field < len(v.rows):
		return &v.rows[v.field].value
	case v.onNewKey():
		return &v.newKey
	}
	return &v.newVal
}

// takes reports whether s can be in the field: a key's characters in a key, printable
// ASCII without a space in a value, and no more than the form's length.
func (v *refsView) takes(s string) bool {
	key := v.onNewKey()
	limit := review.MaxRefValueLen
	if key {
		limit = review.MaxRefKeyLen
	}
	if len(*v.text())+len(s) > limit {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !refChar(s[i], key) {
			return false
		}
	}
	return true
}

// put adds s to the field: a row being deleted is not any longer once its value is changed.
func (v *refsView) put(s string) {
	t := v.text()
	*t += s
	if v.field < len(v.rows) {
		v.rows[v.field].forget = false
	}
}

// paste puts what was pasted in the field: only the spaces and the line breaks around it
// are dropped. A character the field cannot take refuses all of it, the field as it was
// (dropping it would save a value of the form other than the one pasted).
func (v *refsView) paste(l i18n.Lang, s string) {
	if v.busy {
		return
	}
	s = strings.Trim(s, " \t\r\n")
	if s == "" {
		return
	}
	key := v.onNewKey()
	for i := 0; i < len(s); i++ {
		if !refChar(s[i], key) {
			v.err = tRefsBadPst.In(l)
			return
		}
	}
	if !v.takes(s) {
		v.err = tRefsLong.In(l)
		return
	}
	v.err = ""
	v.put(s)
}

// refChar reports whether c can be typed in a key's field (key) or a value's.
func refChar(c byte, key bool) bool {
	if key {
		return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
	}
	return c >= '!' && c <= '~'
}

func (*refsView) title(m *Model) string { return tRefsTitle.In(m.lang) }

func (*refsView) keys(m *Model) string { return tRefsKeys.In(m.lang) }

func (v *refsView) help(m *Model) []string { return []string{" " + v.keys(m)} }

// key is not used: grab takes every key.
func (v *refsView) key(*Model, string) tea.Cmd { return nil }

// grabbing: the band takes every key while it is on show.
func (v *refsView) grabbing() bool { return true }

// grab takes every key while the band is on show: ?, q and R are typed in it.
func (v *refsView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	return v.press(m, k), true
}

// press handles a key of the band.
func (v *refsView) press(m *Model, k tea.KeyPressMsg) tea.Cmd {
	if v.busy {
		return nil
	}
	s := k.String()
	m.status, m.isErr = "", false
	n := v.fields()
	switch s {
	case "esc":
		m.drop(v)
		return nil
	case "enter":
		return v.save(m)
	case "tab", "down":
		v.field = (v.field + 1) % n
		return nil
	case "shift+tab", "up":
		v.field = (v.field + n - 1) % n
		return nil
	case "backspace":
		if t := v.text(); *t != "" {
			*t = (*t)[:len(*t)-1]
			v.edited()
		}
		return nil
	case "ctrl+u":
		*v.text() = ""
		v.edited()
		return nil
	case "ctrl+d":
		if v.field < len(v.rows) {
			v.rows[v.field].forget = !v.rows[v.field].forget
		}
		return nil
	}
	switch {
	case k.Text == "":
	case v.takes(k.Text):
		v.err = ""
		v.put(k.Text)
	case refChar(k.Text[0], v.onNewKey()) && len(k.Text) == 1:
		// A character of the field past the form's length: said, not dropped silently.
		v.err = tRefsLong.In(m.lang)
	}
	return nil
}

// edited is a row's value changed by a key: it is not deleted any longer.
func (v *refsView) edited() {
	v.err = ""
	if v.field < len(v.rows) {
		v.rows[v.field].forget = false
	}
}

// input is what the band saves: only the rows changed, and the new row when it has a key.
func (v *refsView) input() (review.RefsInput, i18n.Text, bool) {
	var in review.RefsInput
	for _, r := range v.rows {
		switch {
		case r.forget:
			in = append(in, review.RefEdit{Key: r.was.Key, Op: review.RefForget})
		case r.value == r.was.Value:
		case r.value == "":
			in = append(in, review.RefEdit{Key: r.was.Key, Op: review.RefUnset})
		default:
			in = append(in, review.RefEdit{Key: r.was.Key, Op: review.RefSet, Value: r.value})
		}
	}
	switch {
	case v.newKey == "" && v.newVal != "":
		return nil, tRefsNoKey, false
	case v.newKey == "":
	default:
		for _, r := range v.rows {
			if r.was.Key == v.newKey {
				return nil, tRefsDupKey, false
			}
		}
		if v.newVal == "" {
			// A key alone: the user's cleared row, which an agent may not put.
			in = append(in, review.RefEdit{Key: v.newKey, Op: review.RefUnset})
		} else {
			in = append(in, review.RefEdit{Key: v.newKey, Op: review.RefSet, Value: v.newVal})
		}
	}
	return in, i18n.Text{}, true
}

// save writes the rows changed as the user's. Nothing changed writes nothing.
func (v *refsView) save(m *Model) tea.Cmd {
	in, why, ok := v.input()
	if !ok {
		v.err = why.In(m.lang)
		return nil
	}
	if len(in) == 0 {
		m.drop(v)
		m.setStatus(tRefsNoEdit.In(m.lang))
		return nil
	}
	if m.opt.Review == nil {
		return nil
	}
	v.busy, v.err = true, ""
	m.setStatus(tRefsSaving.In(m.lang))
	rv, ctx, id := m.opt.Review, m.ctx, v.change
	return m.track(func() tea.Msg {
		_, err := rv.SetRefs(ctx, me, id, in)
		return refsDoneMsg{v: v, err: err}
	})
}

// gotRefs ends the band's write: it closes once written, and stays with the error under it
// when refused.
func (m *Model) gotRefs(msg refsDoneMsg) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.status, m.isErr = "", false
		msg.v.err = termsafe.String(i18n.Message(m.lang, msg.err))
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tRefsSaved.In(m.lang))
	return m.reload()
}

// lines are the band, drawn at the bottom of the screen under it (Model.renderView) in room
// lines at most.
func (v *refsView) lines(m *Model, w, room int) []string {
	l := m.lang
	kw := 6
	for _, r := range v.rows {
		kw = max(kw, len(r.was.Key))
	}
	out := []string{rule(tRefsTitle.In(l), w)}
	mark := func(r refsRow) string {
		switch {
		case r.forget:
			return tRefsForget.In(l)
		case r.value != r.was.Value && r.value == "":
			return tRefsUnset.In(l)
		case r.value != r.was.Value:
			return tRefsSet.In(l)
		case r.was.Value == "":
			return tRefsUserClr.In(l)
		case r.was.By == actor.KindUser:
			return tRefsUser.In(l)
		}
		return tRefsAgent.In(l)
	}
	// The value's field takes what is left right of the key and left of the mark.
	// (3 + key + " › " + value + 2 + a mark of 16 cells at most)
	vw := max(w-kw-8-16, 10)
	// field is a field's text width cells wide: the one typed in with the caret and the
	// end of its value in sight.
	field := func(s string, on bool, width int) string {
		if on {
			if len(s)+1 > width {
				s = gl().Ellipsis + s[len(s)-width+2:]
			}
			return stSectionOn.Render(s+gl().ThinBar) + strings.Repeat(" ", max(width-cellWidth(s)-1, 0))
		}
		if s == "" {
			return stDim.Render(fit(tRefsEmpty.In(l), width))
		}
		return fit(s, width)
	}
	var rows []string
	for i, r := range v.rows {
		rows = append(rows, cut("   "+fit(r.was.Key, kw)+" › "+field(r.value, v.field == i, vw)+"  "+mark(r), w))
	}
	if len(v.rows) < review.MaxRefs {
		half := max(vw/2-8, 6)
		line := "   " + fit(tRefsPlus.In(l), kw) + " › " + tRefsNewKey.In(l) + field(v.newKey, v.onNewKey(), half) + "  " +
			tRefsNewVal.In(l) + field(v.newVal, v.onNewVal(), half) + "  " + tRefsNewRow.In(l)
		rows = append(rows, cut(line, w))
	}
	var tail []string
	if v.err != "" {
		tail = append(tail, stErr.Render(cut(" "+v.err, w)))
	}
	notes := []string{stDim.Render(cut(" "+tRefsNote1.In(l), w)), stDim.Render(cut(" "+tRefsNote2.In(l), w))}
	// On a short screen the notes go first, then the rows far from the field typed in: the
	// field and the error stay in sight.
	if len(out)+len(rows)+len(notes)+len(tail) <= room {
		tail = append(notes, tail...)
	}
	if n := max(room-len(out)-len(tail), 1); len(rows) > n {
		at := min(v.field, len(rows)-1)
		from := min(max(at-n/2, 0), len(rows)-n)
		rows = rows[from : from+n]
	}
	return append(append(out, rows...), tail...)
}
