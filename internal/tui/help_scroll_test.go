package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// helpViews are the screens with a part of the key list, by type.
func helpViews(m *Model) map[string]view {
	return map[string]view{
		"agentTab": &agentTab{}, "alignView": &alignView{}, "artifactsView": &artifactsView{}, "artifactView": &artifactView{},
		"askView": &askView{}, "bodyView": &bodyView{}, "commentsTab": &commentsTab{}, "diffView": &diffView{}, "ffView": &ffView{},
		"filesView": &filesView{}, "historyView": &historyView{}, "linkView": &linkView{}, "linkPickView": &linkPickView{},
		"linkedView": &linkedView{}, "listView": &listView{}, "mergeView": &mergeView{}, "nudgeWin": &nudgeWin{picking: true},
		"openspecTab": &openspecTab{}, "overviewView": newOverviewView(), "previewView": &previewView{}, "pubView": &pubView{},
		"refsView": &refsView{}, "responseView": &responseView{}, "restackView": &restackView{}, "sendView": &sendView{},
		"sendItemView": &sendItemView{}, "setBaseView": &setBaseView{}, "tabsView": m.newTabs(tabDiff), "threadView": &threadView{},
	}
}

// solid is lines as one text without their spaces: what a fold must keep.
func solid(lines []string) string {
	return strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), "")
}

func helpFoldsWhole(t *testing.T) {
	t.Helper()
	check := func(name string, lines []string, w int) {
		t.Helper()
		got := foldHelp(lines, w)
		if a, b := solid(got), solid(lines); a != b {
			t.Errorf("%s at %d: the words changed:\n%s\nwant\n%s", name, w, a, b)
		}
		for _, l := range got {
			if cellWidth(l) > w {
				t.Errorf("%s at %d: %d cells: %q", name, w, cellWidth(l), l)
			}
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{20, 40, 80, 120} {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			m.lang, m.width = l, w
			for name, v := range helpViews(m) {
				check(name, helpLines(m, v, m.askKey()), w)
			}
			check("dashboard", texts(l, append(slices.Clone(dashHelpTexts), tCrossHelpAnywhere, tDashHelpVim, tDashHelpVim2)...), w)
			check("repositories", texts(l, append(slices.Clone(tReposHelp), tReposHelpVim)...), w)
		}
	}
}

// No word of any key list is lost to the fold, and no line is wider than the screen.
func TestHelpFoldKeepsWords(t *testing.T) {
	t.Parallel()
	helpFoldsWhole(t)
	funcs := parseTUIFuncs(t)
	views := helpViews(diffModel(nil))
	for name := range funcs {
		if typ, ok := strings.CutSuffix(name, ".help"); ok && typ != "" && views[typ] == nil { // ("": keyTable, a generic type)
			t.Errorf("%s has a key list that is not in helpViews", typ)
		}
	}
}

// The same on a terminal that draws the ambiguous glyphs two cells wide, and the list drawn.
func TestHelpFoldASCII(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	helpFoldsWhole(t)
	m := helpDiff(40, 24)
	press(m, "?", "G")
	for _, l := range strings.Split(screenOf(m), "\n") {
		if cellWidth(l) > 40 {
			t.Errorf("%d cells: %q", cellWidth(l), l)
		}
	}
}

func TestHelpFoldLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   []string
		w    int
		want []string
	}{
		{"fits", []string{" Diff       V range  c comment on it"}, 36, []string{" Diff       V range  c comment on it"}},
		{"between items", []string{" Diff       V range  c comment on it all"}, 39, []string{" Diff       V range", "            c comment on it all"}},
		{"under the indent", []string{"               a one  b two"}, 45, []string{"               a one  b two"}},
		{"a nested indent", []string{"               a one two  b three four  c five six"}, 46,
			[]string{"               a one two  b three four", "               c five six"}},
		{"no name", []string{" j/k one  gg/G top  n/N the next file"}, 36, []string{" j/k one  gg/G top", "            n/N the next file"}},
		{"beside the lines under it", []string{" A longer name  a one  b two three four five", "             c three"}, 40,
			[]string{" A longer name  a one", "             b two three four five", "             c three"}},
		{"inside an item", []string{"            a one two three four five six"}, 36, []string{"            a one two three four", "            five six"}},
		{"a note", []string{" one two three four five"}, 20, []string{" one two three four", " five"}},
		{"narrow", []string{" Diff       V range  c comment"}, 21, []string{" Diff  V range", "       c comment"}},
		{"colours", []string{"            \x1b[1ma one two three four five six\x1b[m"}, 36,
			[]string{"            \x1b[1ma one two three four\x1b[m", "\x1b[1m            five six\x1b[m"}},
	} {
		got := foldHelp(tc.in, tc.w)
		if tc.name == "colours" { // (where a style begins on a line is not told here)
			if len(got) != 2 || ansi.Strip(got[1]) != "            five six" || !strings.HasSuffix(got[0], "\x1b[m") || !strings.Contains(got[1], "\x1b[1m") {
				t.Errorf("%s: %q", tc.name, got)
			}
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func helpDiff(w, h int) *Model {
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.width, m.height = w, h
	return m
}

// onHelp is an open key list: a screen of a repository, the dashboard or the repositories.
type onHelp struct {
	name   string
	press  func(keys ...string)
	open   func() bool
	at     func() *helpPlace
	lines  func() []string
	screen func() string
	resize func(w, h int)
	below  func() string // the screen under the list
}

func helpPages(t *testing.T, w, h int) []onHelp {
	t.Helper()
	m := helpDiff(w, h)
	out := []onHelp{{"diff", func(ks ...string) { press(m, ks...) }, func() bool { return m.help }, func() *helpPlace { return &m.helpAt },
		m.helpFolded, func() string { return screenOf(m) }, func(w, h int) { m.Update(winSize(w, h)) },
		func() string { return fmt.Sprint(len(m.stack), m.dview.cursor, m.mo.prefix) }}}
	for _, p := range []struct {
		name string
		dash bool
	}{{"dashboard", true}, {"repositories", false}} {
		regs := []app.RegisteredRepo{}
		for i := range 5 {
			regs = append(regs, regOf(fmt.Sprintf("r%d", i))...)
		}
		model := reposModel
		if p.dash {
			model = startModel
		}
		c := model(t, reposOpts(), w, h, regs, map[string]readmodel.CrossRepo{"r0": okRepo("r0", xrow("r0", "c1", "user"), xrow("r0", "c2", "user"))})
		out = append(out, onHelp{p.name, func(ks ...string) { rpress(c, ks...) }, func() bool { return c.help }, func() *helpPlace { return &c.helpAt },
			func() []string { _, l := c.helpFolded(); return l }, func() string { return crossScreen(c) },
			func(w, h int) { c.Update(winSize(w, h)) },
			func() string {
				return fmt.Sprint(c.page, c.cursor, c.dash.sec, c.dash.sel, c.dash.pending, c.inner != nil)
			}})
	}
	return out
}

// The keys that scroll, the ends, g and what follows it, and the keys that close.
func TestHelpScrollKeys(t *testing.T) {
	t.Parallel()
	const h = 24
	for _, p := range helpPages(t, 40, h) {
		below := p.below()
		p.press("?")
		n, room := len(p.lines()), h-5
		last := n - room
		if !p.open() || last <= room {
			t.Fatalf("%s: open %v, %d lines", p.name, p.open(), n)
		}
		for _, tc := range []struct {
			keys string
			want int
		}{
			{"k", 0}, {"ctrl+u", 0}, {"pgup", 0}, {"j", 1}, {"down", 2}, {"k", 1}, {"up", 0},
			{"ctrl+d", room / 2}, {"ctrl+u", 0}, {"ctrl+f", room}, {"ctrl+b", 0}, {"pgdown", room}, {"pgup", 0},
			{"G", last}, {"j", last}, {"ctrl+f", last}, {"G", last}, {"k", last - 1}, {"g", last - 1}, {"g", 0},
			{"end", last}, {"home", 0},
			{"g j", 1}, {"g", 1}, {"j", 2}, {"g", 2}, {"g", 0}, {"g G", last}, {"g g", 0},
		} {
			p.press(strings.Fields(tc.keys)...)
			if !p.open() || p.at().off != tc.want {
				t.Fatalf("%s: %q: open %v at %d, want %d", p.name, tc.keys, p.open(), p.at().off, tc.want)
			}
		}
		for _, keys := range []string{"q", "esc", "enter", "?", "g q", "g ?", "]", "ctrl+w", "space"} {
			p.press("G")
			p.press(strings.Fields(keys)...)
			if p.open() || p.below() != below {
				t.Fatalf("%s: %q: open %v, under it %s, want %s", p.name, keys, p.open(), p.below(), below)
			}
			p.press("?")
			if !p.open() || *p.at() != (helpPlace{}) {
				t.Fatalf("%s: opened again at %+v", p.name, *p.at())
			}
		}
	}
}

// The place at the right end of the heading, the keys' line and the last line of the list.
func TestHelpScrollShown(t *testing.T) {
	t.Parallel()
	for _, p := range helpPages(t, 80, 24) {
		p.press("?")
		n := len(p.lines())
		see := func(first, last int) {
			t.Helper()
			s := strings.Split(p.screen(), "\n")
			if pos := fmt.Sprintf(" %d〜%d / %d", first, last, n); !strings.HasSuffix(s[0], pos) || cellWidth(s[0]) != 80 {
				t.Errorf("%s: heading %q, want %q at its end", p.name, s[0], pos)
			}
			if len(s) != 24 || strings.TrimRight(s[2], " ") != p.lines()[first-1] || strings.TrimRight(s[20], " ") != p.lines()[last-1] {
				t.Errorf("%s: not lines %d to %d:\n%s", p.name, first, last, strings.Join(s, "\n"))
			}
			if s[23] != " "+tHelpScrollKeys.In(i18n.Ja) {
				t.Errorf("%s: keys %q", p.name, s[23])
			}
		}
		see(1, 19)
		p.press("G")
		see(n-18, n)
	}
}

// A banner takes a line of the list's room: its last line is still reached, and k moves it
// from there at once.
func TestHelpScrollUnderBanner(t *testing.T) {
	t.Parallel()
	m := helpDiff(80, 24)
	press(m, "?")
	m.banner = "a banner" // (it came with the list open: ? takes one away)
	press(m, "G")
	n := len(m.helpFolded())
	s := screenOf(m)
	if !strings.Contains(s, "a banner") || !strings.Contains(s, fmt.Sprintf("%d〜%d / %d", n-17, n, n)) || !strings.Contains(s, m.helpFolded()[n-1]) {
		t.Errorf("not the end of the list:\n%s", s)
	}
	if press(m, "k"); m.helpAt.off != n-19 {
		t.Errorf("k from the end: %d, want %d", m.helpAt.off, n-19)
	}
}

// All of it on show: no place, any key closes (the scrolling ones too) and does nothing else.
func TestHelpScrollFits(t *testing.T) {
	t.Parallel()
	for _, p := range helpPages(t, 120, 90) {
		below := p.below()
		for _, k := range []string{"j", "k", "G", "g", "ctrl+d", "home", "q"} {
			p.press("?")
			if s := p.screen(); !p.open() || strings.Contains(s, " / "+fmt.Sprint(len(p.lines()))) || !strings.Contains(s, tDashHelpBack.In(i18n.Ja)) {
				t.Fatalf("%s: open %v:\n%s", p.name, p.open(), s)
			}
			p.press(k)
			if p.open() || p.below() != below {
				t.Errorf("%s: %q: open %v, under it %s, want %s", p.name, k, p.open(), p.below(), below)
			}
		}
	}
}

// The screen changes its size under the open list: the place stays inside it.
func TestHelpScrollResized(t *testing.T) {
	t.Parallel()
	for _, p := range helpPages(t, 40, 24) {
		p.press("?", "G")
		p.resize(80, 24)
		n := len(p.lines())
		if s := p.screen(); !strings.Contains(s, fmt.Sprintf("%d〜%d / %d", n-18, n, n)) {
			t.Errorf("%s: wider:\n%s", p.name, s)
		}
		p.press("k")
		if p.at().off != n-20 {
			t.Errorf("%s: k from the end: %d, want %d", p.name, p.at().off, n-20)
		}
		p.resize(120, 90)
		if s := p.screen(); !strings.Contains(s, tDashHelpBack.In(i18n.Ja)) || strings.Contains(s, "〜"+fmt.Sprint(len(p.lines()))+" /") {
			t.Errorf("%s: all of it:\n%s", p.name, s)
		}
		if p.press("j"); p.open() {
			t.Errorf("%s: j did not close it", p.name)
		}
	}
}

// The place and the way out stay on the narrowest screens, beside a repository's long name
// too, in both languages.
func TestHelpScrollNarrow(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, crumb := range []string{"", "api ›", strings.Repeat("長い", 20) + " ›"} {
			for _, w := range []int{20, 30, 40, 60, 80, 120} {
				m := helpDiff(w, 12)
				m.lang, m.opt.Crumb = l, crumb
				press(m, "?", "G")
				s := strings.Split(screenOf(m), "\n")
				n := len(m.helpFolded())
				if pos := tHelpPos.F(l, n-6, n, n); !strings.HasSuffix(s[0], " "+pos) || cellWidth(s[0]) != w {
					t.Errorf("%v %d %q: heading %q, want %q at its end", l, w, crumb, s[0], pos)
				}
				if k := s[len(s)-1]; !strings.HasSuffix(k, tHelpScrollBack.In(l)) || cellWidth(k) > w {
					t.Errorf("%v %d: keys %q", l, w, k)
				}
			}
		}
	}
}

// The list is folded at each draw and each key.
func BenchmarkHelpFold(b *testing.B) {
	m := helpDiff(40, 24)
	for b.Loop() {
		m.helpFolded()
	}
}
