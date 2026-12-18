package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/settings"
)

// refsFailing is the fake's writes with the first n SetRefs calls refused with err.
type refsFailing struct {
	Threads
	err   error
	fails int
	calls int
}

func (f *refsFailing) SetRefs(ctx context.Context, by actor.Actor, ref string, in review.RefsInput) (review.Change, error) {
	f.calls++
	if f.fails > 0 {
		f.fails--
		return review.Change{}, f.err
	}
	return f.Threads.SetRefs(ctx, by, ref, in)
}

// A refused save (the references changed under the user) keeps the band, with what the
// user typed, and the next Enter saves.
func TestRefsAttackSaveErrorKeepsBandAndRetries(t *testing.T) {
	t.Parallel()
	m, q, c := refsModel(t, nil)
	f := &refsFailing{Threads: m.opt.Review, err: review.ErrRefsChanged, fails: 1}
	m.opt.Review = f
	keyCmd(m, "R")
	refsType(m, "p1")
	refsRun(m, keyCmd(m, "enter"))
	v, ok := m.top().(*refsView)
	if !ok {
		t.Fatalf("the band closed on an error: %T", m.top())
	}
	if !m.isErr || v.busy {
		t.Errorf("isErr %v, busy %v, status %q", m.isErr, v.busy, m.status)
	}
	if v.vals[refsPrj] != "p1" {
		t.Errorf("typed value lost: %q", v.vals[refsPrj])
	}
	if q.refsCalls != 0 {
		t.Errorf("refused call wrote: %d", q.refsCalls)
	}
	refsRun(m, keyCmd(m, "enter"))
	if f.calls != 2 || q.refsCalls != 1 || c.chg.Refs.Prj != "p1" {
		t.Errorf("calls %d, written %d, refs %+v", f.calls, q.refsCalls, c.chg.Refs)
	}
	if _, ok := m.top().(*refsView); ok {
		t.Error("the band stayed after a good save")
	}
}

// Any other error (a plain one) is the same: the band stays.
func TestRefsAttackOtherErrorsKeepBand(t *testing.T) {
	t.Parallel()
	for _, err := range []error{review.ErrRefsChanged, context.DeadlineExceeded, actor.ErrUserOnly} {
		m, _, _ := refsModel(t, nil)
		m.opt.Review = &refsFailing{Threads: m.opt.Review, err: err, fails: 1}
		keyCmd(m, "R")
		refsType(m, "a")
		refsRun(m, keyCmd(m, "enter"))
		if _, ok := m.top().(*refsView); !ok {
			t.Errorf("%v closed the band: %T", err, m.top())
		}
	}
}

// Enter pressed twice before the first save ends writes once.
func TestRefsAttackBusyDoublePress(t *testing.T) {
	t.Parallel()
	m, q, _ := refsModel(t, nil)
	f := &refsFailing{Threads: m.opt.Review}
	m.opt.Review = f
	keyCmd(m, "R")
	refsType(m, "p1")
	first := keyCmd(m, "enter")
	second := keyCmd(m, "enter")
	if second != nil {
		t.Error("the second Enter while busy returned a command")
	}
	keyCmd(m, "ctrl+u") // typing while busy changes nothing that is sent
	refsRun(m, first)
	if f.calls != 1 || q.refsCalls != 1 {
		t.Errorf("calls %d, written %d", f.calls, q.refsCalls)
	}
}

// A save that ends after the band was closed (Esc while busy) does not panic or reopen it.
func TestRefsAttackDoneAfterEsc(t *testing.T) {
	t.Parallel()
	m, _, _ := refsModel(t, nil)
	keyCmd(m, "R")
	refsType(m, "p1")
	cmd := keyCmd(m, "enter")
	keyCmd(m, "esc")
	refsRun(m, cmd)
	if _, ok := m.top().(*refsView); ok {
		t.Error("the band is on show after Esc and the save's end")
	}
}

// [keys] input_save and the others on enter/esc/tab or letters change nothing in the
// band; ctrl+c still quits.
func TestRefsAttackInputKeysIgnored(t *testing.T) {
	t.Parallel()
	m, q, c := refsModel(t, nil)
	m.inKeys = newInputKeys(map[string][]string{
		settings.InputSave: {"enter", "esc", "tab", "a"}, settings.InputEditor: {"enter", "b"}, settings.InputPreview: {"esc", "c"},
	})
	keyCmd(m, "R")
	refsType(m, "abc")
	v, ok := m.top().(*refsView)
	if !ok || v.vals[refsPrj] != "abc" {
		t.Fatalf("top %T, ok %v", m.top(), ok)
	}
	keyCmd(m, "tab")
	if v.field != refsAsagao {
		t.Errorf("tab did not move the field: %d", v.field)
	}
	refsType(m, "1")
	if q.refsCalls != 0 {
		t.Fatal("a typed letter saved")
	}
	refsRun(m, keyCmd(m, "enter"))
	if q.refsCalls != 1 || c.chg.Refs.Prj != "abc" || c.chg.Refs.Asagao != "1" {
		t.Errorf("calls %d, refs %+v", q.refsCalls, c.chg.Refs)
	}
	keyCmd(m, "R")
	keyCmd(m, "esc")
	if _, ok := m.top().(*refsView); ok {
		t.Error("esc did not close")
	}
	keyCmd(m, "R")
	cmd := keyCmd(m, "ctrl+c")
	if cmd == nil {
		t.Fatal("ctrl+c did nothing in the band")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c gave %T", cmd())
	}
}

// Pastes: control characters, direction changers and tag characters never get in; a long
// paste is held to the field's bytes; full-width letters are not typed.
func TestRefsAttackPaste(t *testing.T) {
	t.Parallel()
	m, _, _ := refsModel(t, nil)
	keyCmd(m, "R")
	v := m.top().(*refsView)
	for _, s := range []string{
		"a\x00b\x07c\x1b]0;evil\x07d\r\ne\tf",
		"x\u202ey\u2066z\u200bw\U000e0041v",
		"ｐｒｊ１２３",
		strings.Repeat("a", 100000),
		strings.Repeat("あ", 5000),
	} {
		m.update(tea.PasteMsg{Content: s})
		for _, c := range v.vals[refsPrj] {
			if !refsChar(c) {
				t.Fatalf("paste %.20q let %q in: %q", s, c, v.vals[refsPrj])
			}
		}
		if len(v.vals[refsPrj]) > refsMaxField {
			t.Fatalf("field grew to %d bytes", len(v.vals[refsPrj]))
		}
	}
	if len(v.vals[refsPrj]) != refsMaxField {
		t.Errorf("long paste length %d, want %d", len(v.vals[refsPrj]), refsMaxField)
	}
	// Over the form: refused on saving, nothing written.
	keyCmd(m, "enter")
	if _, ok := m.top().(*refsView); !ok {
		t.Error("an over-long value closed the band")
	}
	if !strings.Contains(screenOf(m), "prj の形が違います") {
		t.Errorf("no reason:\n%s", screenOf(m))
	}
	// Typing one full-width letter adds nothing.
	v.vals[refsPrj] = ""
	m.update(tea.KeyPressMsg{Code: 'ｐ', Text: "ｐ"})
	if v.vals[refsPrj] != "" {
		t.Errorf("a full-width letter was typed: %q", v.vals[refsPrj])
	}
	// A paste on the overview (no band) is not an input.
	m2, _, _ := refsModel(t, nil)
	m2.update(tea.PasteMsg{Content: "prj-x"})
	if _, ok := m2.top().(*refsView); ok {
		t.Error("a paste opened the band")
	}
}

// A paste of two lines keeps the characters of the forms and joins them (no newline in).
func TestRefsAttackPasteMultiline(t *testing.T) {
	t.Parallel()
	m, _, _ := refsModel(t, nil)
	keyCmd(m, "R")
	v := m.top().(*refsView)
	m.update(tea.PasteMsg{Content: "abc\ndef"})
	if v.vals[refsPrj] != "abcdef" {
		t.Errorf("prj = %q", v.vals[refsPrj])
	}
}

// The user can put a value over a person's own, and over what the user cleared; emptying
// gives "you cleared it".
func TestRefsAttackUserValues(t *testing.T) {
	t.Parallel()
	m, q, c := refsModel(t, func(c *fakeChange) {
		c.ov.Prj, c.ov.PrjBy = "mine", "user"
		c.ov.AsagaoBy = "user" // cleared by the user
	})
	keyCmd(m, "R")
	keyCmd(m, "ctrl+u")
	refsType(m, "mine2")
	keyCmd(m, "tab")
	refsType(m, "desk:3f9a0c1d2e4b5a69")
	refsRun(m, keyCmd(m, "enter"))
	r := c.chg.Refs
	if r.Prj != "mine2" || r.PrjBy != actor.KindUser || r.Asagao != "desk:3f9a0c1d2e4b5a69" || r.AsagaoBy != actor.KindUser {
		t.Errorf("refs = %+v", r)
	}
	// Empty the prj.
	refsReread(m, q)
	keyCmd(m, "R")
	keyCmd(m, "ctrl+u")
	refsRun(m, keyCmd(m, "enter"))
	if r := c.chg.Refs; r.Prj != "" || r.PrjBy != actor.KindUser {
		t.Errorf("after emptying: %+v", r)
	}
	refsReread(m, q)
	m.width = 240
	if s := screenOf(m); !strings.Contains(s, "prj なし (あなたが空にした)") {
		t.Errorf("overview:\n%s", s)
	}
}

// The overview's keys still do what they did, on the user's own change and on another
// person's PR; none of them opens the band and R still does.
func TestRefsAttackOverviewKeysUnchanged(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"j", "k", "G", "home", "ctrl+d", "m", "r", "x", "o", "E", "P", "B", "M", "F", "S", "X", "n", "c", "y", "Y", "1", "?"} {
		for _, theirs := range []bool{false, true} {
			m, q, _ := refsModel(t, func(c *fakeChange) {
				if theirs {
					c.ov.Role, c.ov.PRNumber = string(review.RoleTheirs), 34
				}
			})
			keyCmd(m, key)
			if _, ok := m.top().(*refsView); ok {
				t.Errorf("%q (theirs %v) opened the band", key, theirs)
			}
			if q.refsCalls != 0 {
				t.Errorf("%q wrote refs", key)
			}
		}
	}
	m, _, _ := refsModel(t, func(c *fakeChange) { c.ov.Role, c.ov.PRNumber = string(review.RoleTheirs), 34 })
	keyCmd(m, "E")
	if !strings.Contains(m.status, "自分の変更だけ") {
		t.Errorf("E on theirs: %q", m.status)
	}
	for _, k := range []string{"P", "M"} { // (B is ghOverviewKey's: nothing when Sync is nil)
		m.status = ""
		keyCmd(m, k)
		if !strings.Contains(m.status, "ほかの人の PR では使えません") {
			t.Errorf("%s on theirs: %q", k, m.status)
		}
	}
	keyCmd(m, "R")
	if _, ok := m.top().(*refsView); !ok {
		t.Errorf("R on theirs opened %T", m.top())
	}
}

// d and t still switch the tab, and R in the diff's tab is the range, not the band.
func TestRefsAttackTabsAndDiffR(t *testing.T) {
	t.Parallel()
	m, q, _ := refsModel(t, nil)
	tabs := m.newTabs(tabOverview)
	m.stack[len(m.stack)-1] = tabs
	tabs.switchTo(m, tabDiff)
	if tabs.cur != tabDiff {
		t.Fatalf("d: tab %d, top %T, status %q", tabs.cur, m.top(), m.status)
	}
	keyCmd(m, "R")
	if _, ok := m.top().(*refsView); ok {
		t.Fatal("R on the diff tab opened the references")
	}
	if q.refsCalls != 0 {
		t.Error("write")
	}
	keyCmd(m, "esc") // (the diff tab's own keys are left to it)
	m2, _, _ := refsModel(t, func(c *fakeChange) { c.ov.Prj, c.ov.PrjBy = "web", "agent" })
	tabs2 := m2.newTabs(tabOverview)
	m2.stack[len(m2.stack)-1] = tabs2
	keyCmd(m2, "R")
	v, ok := m2.top().(*refsView)
	if !ok {
		t.Fatalf("R in the tabbed overview opened %T (status %q, stack %d)", m2.top(), m2.status, len(m2.stack))
	}
	if v.vals[refsPrj] != "web" {
		t.Errorf("prj = %q", v.vals[refsPrj])
	}
	s := screenOf(m2)
	if !strings.Contains(s, "参照 (Tab で移る") || !strings.Contains(s, "prj    › web") {
		t.Errorf("band not under the tabs:\n%s", s)
	}
	lines := strings.Split(s, "\n")
	bandAt, tabAt := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "参照 (Tab で移る") {
			bandAt = i
		}
		if tabAt < 0 && strings.Contains(l, "概要") {
			tabAt = i
		}
	}
	if bandAt < 0 || tabAt < 0 || bandAt <= tabAt {
		t.Errorf("band at %d, tabs at %d:\n%s", bandAt, tabAt, s)
	}
	keyCmd(m2, "esc")
	if tt, ok := m2.top().(*tabsView); !ok || tt != tabs2 {
		t.Errorf("after Esc: %T", m2.top())
	}
}

// Narrow and short screens draw the band without panicking.
func TestRefsAttackTinyScreens(t *testing.T) {
	t.Parallel()
	for _, wh := range [][2]int{{1, 1}, {10, 4}, {20, 6}, {30, 8}} {
		m, _, _ := refsModel(t, func(c *fakeChange) { c.ov.Prj, c.ov.PrjBy = strings.Repeat("a", 64), "agent" })
		keyCmd(m, "R")
		m.width, m.height = wh[0], wh[1]
		_ = m.render()
	}
}
