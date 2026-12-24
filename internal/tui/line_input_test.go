package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/termsafe"
)

// lineSites are the entries of one line, each as it takes what is typed.
var lineSites = []struct {
	name  string
	open  func(t *testing.T) (press func(tea.KeyPressMsg) tea.Cmd, text *string)
	max   int
	clean func(string) string
}{
	{"repositories' filter", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.filtering = true
		return c.filterKey, &c.filter
	}, 100, visibleLine},
	{"candidates' filter", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.pick = &regPickState{filtering: true}
		return c.pickKey, &c.pick.filter
	}, 100, visibleLine},
	{"worktrees' place", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.place = &placeInput{}
		return c.placeKey, &c.place.text
	}, maxPlaceRunes, visibleLine},
	{"worktrees' places of a bare one", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.place = &placeInput{form: placeBare3}
		return c.placeKey, &c.place.text
	}, maxAbsPlaceRunes, visibleLine},
	{"owner", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.ghReg = &ghRegState{}
		return c.ghKey, &c.ghReg.input
	}, maxOwnerInput, visibleLine},
	{"owner's repositories' filter", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.ghReg = &ghRegState{list: true, filtering: true}
		return c.ghKey, &c.ghReg.filter
	}, 100, visibleLine},
	{"dashboard's words", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.dash.typing = true
		return c.dashTypeKey, &c.dash.input
	}, maxDashInput, visibleLine},
	{"dashboard's choices", func(t *testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		c, _, _ := remoteModel(t, nil)
		c.dash.pick = &dashPick{searching: true}
		return c.dashPickKey, &c.dash.pick.search[0]
	}, 40, visibleLine},
	{"list's filter", func(*testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		m := New(context.Background(), Options{})
		l := m.theList()
		l.filtering = true
		return func(k tea.KeyPressMsg) tea.Cmd { return l.filterKey(m, k) }, &l.filter
	}, 100, visibleLine},
	{"diff's search", func(*testing.T) (func(tea.KeyPressMsg) tea.Cmd, *string) {
		m := searchModel()
		m.mo.slash = true
		return m.slashKey, &m.mo.word
	}, searchMax, firstOf},
}

// firstOf is the first line of s without control characters, visibleLine its tabs as spaces
// too (a tab would break the line the entry is drawn on; the search looks for one).
func firstOf(s string) string {
	s, _, _ = strings.Cut(termsafe.String(s), "\n")
	return s
}

func visibleLine(s string) string { return strings.ReplaceAll(firstOf(s), "\t", " ") }

func TestLineInputs(t *testing.T) {
	t.Parallel()
	const evil = "a\x1b[31m\tb\u202e\nc"
	typed := func(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'x', Text: s} }
	for _, s := range lineSites {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			press, text := s.open(t)
			press(typed(evil))
			if want := s.clean(evil); *text != want || strings.ContainsAny(*text, "\x1b\u202e") {
				t.Errorf("typed %q, want %q", *text, want)
			}
			*text = "aあ"
			press(keyMsg("backspace"))
			if *text != "a" {
				t.Errorf("backspace left %q", *text)
			}
			press(keyMsg("backspace"))
			if *text != "" {
				t.Errorf("backspace left %q", *text)
			}

			press, text = s.open(t)
			short := strings.Repeat("字", s.max-1)
			*text = short
			press(typed("xyz"))
			if *text != short+"x" {
				t.Errorf("%d characters after 3 at once on %d, want %d", len([]rune(*text)), s.max-1, s.max)
			}
			full := strings.Repeat("字", s.max)
			*text = full
			press(typed("x"))
			if *text != full {
				t.Errorf("%d characters after one on the limit %d", len([]rune(*text)), s.max)
			}
		})
	}
}

// The entries that take a few characters only lose their last one as well.
func TestLineInputsOfFewCharacters(t *testing.T) {
	t.Parallel()
	m := searchModel()
	m.mo.colon, m.mo.digits = true, "12"
	m.colonKey("backspace")
	if m.mo.digits != "1" || !m.mo.colon {
		t.Errorf("the line after :: %q, typing %v", m.mo.digits, m.mo.colon)
	}
	in := &nameInput{text: "ab", err: "x"}
	in.key("ctrl+h")
	if in.text != "a" || in.err != "" {
		t.Errorf("the reviewer's name: %q, error %q", in.text, in.err)
	}
	v := &refsView{newKey: "ab", err: "x"}
	v.press(m, keyMsg("backspace"))
	if v.newKey != "a" || v.err != "" {
		t.Errorf("the reference's key: %q, error %q", v.newKey, v.err)
	}
	v.newKey, v.err = "", "x"
	v.press(m, keyMsg("backspace"))
	if v.err != "x" {
		t.Error("backspace on an empty field put the error away")
	}
}
