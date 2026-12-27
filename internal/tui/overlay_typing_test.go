package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// What is typed, pasted or chosen, and what comes meanwhile, one rule for every place (#341).

// lateOver opens what the test is about over the list, as what was read brings it up.
var lateOver = map[string]tea.Msg{
	"N": candidatesMsg{Reply: late.Of(lateSpot{}, []review.OpenPR{{Number: 1, Title: "a"}, {Number: 2, Title: "b"}, {Number: 3, Title: "c"}})},
	"O": othersReadMsg{Reply: late.Of(lateSpot{}, readmodel.Others{PRs: []readmodel.OtherPR{{Number: 1}, {Number: 2}, {Number: 3}}})},
}

// A question that comes while a pull request is chosen (N, O) waits: j and enter are the
// choice's. It is not lost, and takes no y in its first second.
func TestLateAskWaitsForChoice(t *testing.T) {
	t.Parallel()
	for name, open := range lateOver {
		clock := &remoteClock{now: reposNow}
		m := New(context.Background(), Options{Poll: -1, Now: clock.Now})
		m.Update(open)
		cursor := func() int {
			switch {
			case m.gh.pick != nil:
				return m.gh.pick.cursor
			case m.others != nil:
				return m.others.cursor
			}
			return -1
		}
		if cursor() != 0 {
			t.Fatalf("%s: no choice", name)
		}
		m.Update(lateMsgs(m)["settings"])
		press(m, "j", "j")
		if m.confirm != nil || cursor() != 2 {
			t.Fatalf("%s: asked over the choice (%v), cursor %d", name, m.confirm != nil, cursor())
		}
		press(m, "esc")
		if m.confirm == nil || !m.confirm.late || m.late != nil {
			t.Fatalf("%s: not asked once the choice closed", name)
		}
		press(m, "y")
		if m.confirm == nil || m.confirmNote == "" {
			t.Errorf("%s: took a y at once", name)
		}
	}
}

// A question of the screen gone into waits for the view's own (a place given), and its keys
// are the view's question's.
func TestLateAskWaitsForTheViewsQuestion(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	c.inner, c.into.cancel = New(context.Background(), Options{Poll: -1, Now: k.Now}), func() {}
	c.given.ask = &remoteAskState{text: "?", since: k.Now()}
	k.add(time.Second)
	giveInner(c, lateMsgs(c.inner)["settings"])
	if c.inner.confirm != nil {
		t.Fatal("asked under the view's question")
	}
	c.Update(keyMsg("n"))
	if c.given.ask != nil || c.inner.confirm != nil {
		t.Fatal("n did not only answer the view's question")
	}
	giveInner(c, tickMsg{})
	if c.inner.confirm == nil {
		t.Fatal("not asked once the view's question was answered")
	}
	c.Update(keyMsg("y"))
	if c.inner.confirm == nil {
		t.Error("took a y at once")
	}
}

// While a line is typed after :, ? only ends it: the keys' line does not offer it.
func TestColonOffersNoHelp(t *testing.T) {
	t.Parallel()
	m := searchModel()
	if !strings.Contains(screenOf(m), "? すべて") {
		t.Fatal("the diff does not offer ?")
	}
	press(m, ":", "1")
	if s := screenOf(m); strings.Contains(s, "? すべて") {
		t.Errorf("offers ?:\n%s", s)
	}
}

// A place given while the keys' list of a repository's screen is open is kept, and asked
// about once it closes, as with something typed.
func TestRemoteKeptUnderHelpInside(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	c.inner, c.into.cancel = New(context.Background(), Options{Poll: -1, Now: k.Now}), func() {}
	press2(c, "?")
	k.add(3 * time.Second)
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteHeld || got.why != remoteWhyUnfinished {
		t.Fatalf("given under the keys' list: %+v", got)
	}
	if c.inner == nil || !c.inner.help || len(log.got()) != 0 || c.given.ask != nil {
		t.Fatal("the keys' list did not stay")
	}
	c.Update(keyMsg("j")) // (scrolls)
	if !c.inner.help || c.given.ask != nil {
		t.Errorf("scrolled: help %v, asked %v", c.inner.help, c.given.ask != nil)
	}
	c.Update(keyMsg("q"))
	if c.inner.help || c.given.ask == nil {
		t.Errorf("closed: help %v, asked %v", c.inner.help, c.given.ask != nil)
	}
}

// pasteSites are lineSites' entries as the program gives them a paste: send, and the text.
func pasteSites(t *testing.T) map[string]struct {
	send func(tea.Msg)
	text *string
	on   func() bool // still typed in
	max  int
} {
	type site = struct {
		send func(tea.Msg)
		text *string
		on   func() bool
		max  int
	}
	view := func(set func(*CrossModel) (*string, func() bool), limit int) site {
		c, _, _ := remoteModel(t, nil)
		text, on := set(c)
		return site{func(msg tea.Msg) { c.Update(msg) }, text, on, limit}
	}
	m := New(context.Background(), Options{Poll: -1})
	l := m.theList()
	l.filtering = true
	d := searchModel()
	d.mo.slash = true
	return map[string]site{
		"repositories' filter": view(func(c *CrossModel) (*string, func() bool) {
			c.page, c.filtering = pageRepos, true
			return &c.filter, func() bool { return c.filtering }
		}, 100),
		"candidates' filter": view(func(c *CrossModel) (*string, func() bool) {
			c.pick = &regPickState{filtering: true}
			return &c.pick.filter, func() bool { return c.pick != nil && c.pick.filtering }
		}, 100),
		"place": view(func(c *CrossModel) (*string, func() bool) {
			c.place = &placeInput{}
			return &c.place.text, func() bool { return c.place != nil }
		}, maxPlaceRunes),
		"places of a bare one": view(func(c *CrossModel) (*string, func() bool) {
			c.place = &placeInput{form: placeBare3}
			return &c.place.text, func() bool { return c.place != nil }
		}, maxAbsPlaceRunes),
		"owner": view(func(c *CrossModel) (*string, func() bool) {
			c.ghReg = &ghRegState{}
			return &c.ghReg.input, func() bool { return c.ghReg != nil && !c.ghReg.away }
		}, maxOwnerInput),
		"owner's filter": view(func(c *CrossModel) (*string, func() bool) {
			c.ghReg = &ghRegState{list: true, filtering: true}
			return &c.ghReg.filter, func() bool { return c.ghReg != nil && c.ghReg.filtering }
		}, 100),
		"dashboard's words": view(func(c *CrossModel) (*string, func() bool) {
			c.dash.typing = true
			return &c.dash.input, func() bool { return c.dash.typing }
		}, maxDashInput),
		"dashboard's choices": view(func(c *CrossModel) (*string, func() bool) {
			c.dash.pick = &dashPick{searching: true}
			return &c.dash.pick.search[0], func() bool { return c.dash.pick != nil && c.dash.pick.searching }
		}, 40),
		"list's filter": {func(msg tea.Msg) { m.Update(msg) }, &l.filter, func() bool { return l.filtering }, 100},
		"diff's search": {func(msg tea.Msg) { d.Update(msg) }, &d.mo.word, func() bool { return d.mo.slash }, searchMax},
	}
}

// Every entry of one line takes a paste, as text: its first line, without control
// characters, up to the entry's limit. No word of it is a key.
func TestEveryLineTakesAPaste(t *testing.T) {
	t.Parallel()
	for name, s := range pasteSites(t) {
		for _, word := range []string{"enter", "esc", "backspace", "tab", "y", "q", " ", "ctrl+c"} {
			*s.text = "a"
			s.send(tea.PasteMsg{Content: word})
			if *s.text != "a"+word || !s.on() {
				t.Fatalf("%s: pasted %q: %q, typing %v", name, word, *s.text, s.on())
			}
		}
		*s.text = "a"
		s.send(tea.PasteMsg{Content: "\r\nb\x1b[31m\u202e/字\r\nsecond\n"})
		if want := "ab[31m/字"; *s.text != want {
			t.Errorf("%s: pasted lines: %q, want %q", name, *s.text, want)
		}
		*s.text = ""
		s.send(tea.PasteMsg{Content: strings.Repeat("字", s.max*2)})
		if *s.text != strings.Repeat("字", s.max) {
			t.Errorf("%s: %d characters, want %d", name, len([]rune(*s.text)), s.max)
		}
	}
}

// A paste puts the cursor back on the first row and takes the words' mark off, as a letter
// typed does.
func TestPasteEditsAsTyped(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	c.dash.typing, c.dash.bad = true, []int{0}
	c.Update(tea.PasteMsg{Content: "x"})
	if c.dash.bad != nil {
		t.Error("the words' mark stays")
	}
	c.dash.typing = false
	c.pick = &regPickState{filtering: true, cursor: 3}
	c.Update(tea.PasteMsg{Content: "x"})
	if c.pick.cursor != 0 {
		t.Errorf("the candidates' cursor %d", c.pick.cursor)
	}
	c.pick = nil
	c.ghReg = &ghRegState{list: true, filtering: true, cursor: 3}
	c.Update(tea.PasteMsg{Content: "x"})
	if c.ghReg.cursor != 0 {
		t.Errorf("the owner's repositories' cursor %d", c.ghReg.cursor)
	}
	c.ghReg = nil
	c.dash.pick = &dashPick{searching: true, cur: [3]int{3, 2, 2}}
	c.Update(tea.PasteMsg{Content: "x"})
	if c.dash.pick.cur != [3]int{0, 2, 2} {
		t.Errorf("the dashboard's choices' cursors %v", c.dash.pick.cur)
	}

	c, _, _ = remoteModel(t, nil)
	c.page = pageRepos
	items, _ := c.layout(c.width)
	if len(items) < 2 {
		t.Fatalf("%d repositories", len(items))
	}
	last := len(items) - 1
	c.filtering, c.picked, c.cursor, c.selKey = true, true, last, items[last].key()
	c.Update(tea.PasteMsg{Content: "acme"})
	if items, _ = c.layout(c.width); c.cursor != 0 || len(items) < 2 {
		t.Errorf("the repositories' cursor %d of %d", c.cursor, len(items))
	}

	m := New(context.Background(), Options{Poll: -1})
	for _, id := range []string{"chg_1", "chg_2"} {
		m.board = append(m.board, readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: id, Head: "feat/x", State: "open", Turn: "user"}})
	}
	l := m.theList()
	l.filtering, l.cursor = true, 1
	m.Update(tea.PasteMsg{Content: "feat"})
	if l.cursor != 0 || l.filter != "feat" {
		t.Errorf("the changes' cursor %d, filter %q", l.cursor, l.filter)
	}
}

// Under what takes the keys, an entry of the view takes no paste; nor does one being saved.
func TestViewPasteUnderOthers(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*CrossModel){
		"question":        func(c *CrossModel) { c.confirm = &confirmState{} },
		"place's":         func(c *CrossModel) { c.given.ask = &remoteAskState{} },
		"web keys":        func(c *CrossModel) { c.wk = &webKeys{} },
		"keys' list":      func(c *CrossModel) { c.help = true },
		"worktree":        func(c *CrossModel) { c.wtPick = &wtPick{} },
		"on the way":      func(c *CrossModel) { c.way.line = "…" },
		"a screen inside": func(c *CrossModel) { c.inner = New(context.Background(), Options{}) },
	} {
		c, _, _ := remoteModel(t, nil)
		c.dash.typing = true
		set(c)
		c.Update(tea.PasteMsg{Content: "x"})
		if c.dash.input != "" {
			t.Errorf("%s: pasted under it: %q", name, c.dash.input)
		}
	}
	c, _, _ := remoteModel(t, nil)
	c.pick = &regPickState{filtering: true, saving: true}
	c.Update(tea.PasteMsg{Content: "x"})
	c.ghReg = &ghRegState{busy: true}
	c.Update(tea.PasteMsg{Content: "x"})
	if c.pick.filter != "" || c.ghReg.input != "" {
		t.Error("pasted while it is saved")
	}
}

// The preview's input (e on the dashboard) takes a paste as well.
func TestPeekInputTakesAPaste(t *testing.T) {
	t.Parallel()
	r := peekRigOn(t, 120, 40, nil)
	r.c.dash.tab = tabAgent
	peekPress(r.c, "k", "j")
	peekPress(r.c, "e")
	if !r.c.peekTyping() {
		t.Fatal("e: no input")
	}
	r.c.Update(tea.PasteMsg{Content: "貼った文"})
	if got := r.c.peek.m.input.ta.Value(); !strings.Contains(got, "貼った文") {
		t.Errorf("the input: %q", got)
	}
}

// pasteOver are what can be over a screen typed in.
var pasteOver = map[string]func(*Model){
	"question":            func(m *Model) { m.confirm = &confirmState{} },
	"late question":       func(m *Model) { m.confirm = &confirmState{late: true} },
	"web keys":            func(m *Model) { m.wk = &webKeys{} },
	"keys' list":          func(m *Model) { m.help = true },
	"N's choice":          func(m *Model) { m.gh.pick = &pickState{prs: []review.OpenPR{{}}} },
	"O's choice":          func(m *Model) { m.others = &othersPick{} },
	"the view's question": func(m *Model) { m.outAsk = true },
}

// Under a question, the keys' list, a choice or W's keys, no entry of the screen takes a
// paste: @'s note, a reference's value, the list's filter.
func TestScreensPasteUnderOthers(t *testing.T) {
	t.Parallel()
	pasted := func(over func(*Model)) (note, ref, filter string) {
		m, _ := keysInput(t, i18n.Ja, nil)
		m.input = nil
		press(m, "@")
		a, ok := m.top().(*askView)
		if !ok {
			t.Fatal("@ opened no screen")
		}
		for a.field != askNote {
			press(m, "tab")
		}
		over(m)
		m.Update(tea.PasteMsg{Content: "x"})
		note = a.ta.Value()

		m = New(context.Background(), Options{})
		v := &refsView{}
		m.pushView(v)
		over(m)
		m.Update(tea.PasteMsg{Content: "x"})

		m = New(context.Background(), Options{})
		m.theList().filtering = true
		over(m)
		m.Update(tea.PasteMsg{Content: "x"})
		return note, v.newKey, m.theList().filter
	}
	if n, r, f := pasted(func(*Model) {}); n != "x" || r != "x" || f != "x" {
		t.Errorf("pasted with nothing over: %q %q %q", n, r, f)
	}
	for name, over := range pasteOver {
		if n, r, f := pasted(over); n != "" || r != "" || f != "" {
			t.Errorf("%s: pasted under it: note %q, reference %q, filter %q", name, n, r, f)
		}
	}
}

// The input's own question (and what else takes its keys) keeps a paste out of the text.
func TestInputPasteUnderItsQuestion(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"question", "late question", "web keys", "the view's question"} {
		m, _ := keysInput(t, i18n.Ja, nil)
		pasteOver[name](m)
		m.Update(tea.PasteMsg{Content: "x"})
		if got := m.input.ta.Value(); got != "ab" {
			t.Errorf("%s: pasted under it: %q", name, got)
		}
	}
}

// A paste answers nothing: not a question, not a confirmation screen, not the keys' list or
// a choice.
func TestPasteIsNoKey(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"y", "Y", "enter", "esc", "\r", "q"} {
		said := false
		m := New(context.Background(), Options{})
		m.ask("?", func() tea.Cmd { said = true; return nil })
		m.Update(tea.PasteMsg{Content: text})
		if m.confirm == nil || said {
			t.Errorf("%q answered the question", text)
		}
		m.confirm = nil
		for name, over := range pasteOver {
			over(m)
			m.Update(tea.PasteMsg{Content: text})
			if !m.stopped(stopsLate) {
				t.Errorf("%q closed %s", text, name)
			}
			m.confirm, m.wk, m.help, m.gh.pick, m.others, m.outAsk = nil, nil, false, nil, nil, false
		}
		mv := &mergeView{}
		m.pushView(mv)
		m.Update(tea.PasteMsg{Content: text})
		if m.top() != view(mv) || mv.busy {
			t.Errorf("%q did something on the confirmation screen", text)
		}

		c, _, _ := remoteModel(t, nil)
		c.confirm = &confirmState{yes: func() tea.Cmd { said = true; return nil }}
		c.Update(tea.PasteMsg{Content: text})
		if c.confirm == nil || said {
			t.Errorf("%q answered the view's question", text)
		}
	}
}

// What passes the limit is cut between characters as they are seen: か with its mark, or a
// flag, is taken whole or not at all, and what was there stays.
func TestLineCutKeepsCharactersWhole(t *testing.T) {
	t.Parallel()
	const ga = "か\u3099" // か and the mark, two code points
	for _, tc := range []struct{ was, add, want string }{
		{"abc", ga, "abc"},
		{"ab", ga + "x", "ab" + ga},
		{"ab", "🇯🇵🇯🇵", "ab🇯🇵"},
		{"abc", "🇯🇵", "abc"},
		{"abか", "\u3099x", "abか\u3099"},
		{"abcか", "\u3099", "abcか"},
		{"", "abcdef", "abcd"},
	} {
		in := searchInput
		in.max = 4
		text := tc.was
		in.add(&text, tc.add)
		if text != tc.want {
			t.Errorf("%q and %q: %q, want %q", tc.was, tc.add, text, tc.want)
		}
	}
}
