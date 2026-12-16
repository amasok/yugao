package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var attackSGR = regexp.MustCompile("\x1b\\[[0-9;]*m")

// strayEscape is what is left of s once yugao's own SGR is taken out, when it still has
// an ESC, a C1 CSI or a BEL.
func strayEscape(s string) string {
	rest := attackSGR.ReplaceAllString(s, "")
	if strings.ContainsAny(rest, "\x1b\u009b\u009d\x07") {
		return rest
	}
	return ""
}

const attackEvil = "# 見出し\x1b[2J\x1b]8;;https://evil.example/\x07リンク\x1b]8;;\x07\u009b31m> 引用\u009d0;title\x07 `code`"

// The PR's title, body and author from GitHub carry ESC, CSI (U+009B) and OSC: on the
// overview, drawn or raw (m), at every width, none of them reaches the terminal.
func TestAttackOverviewRawNoEscape(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.ov.State = "published"
	m.ov.PR = &readmodel.PRState{
		Title:  termsafe.TextOf(attackEvil),
		Body:   termsafe.TextOf(attackEvil),
		Author: &readmodel.PRAuthor{Login: termsafe.TextOf("a\x1b[31mb\u009b")},
	}
	m.ov.LastRoundMessage = termsafe.TextOf(attackEvil)
	m.stack = []view{m.stack[0], m.newTabs(tabOverview)}
	for _, raw := range []bool{false, true} {
		m.raw = raw
		for w := 20; w <= 140; w += 7 {
			m.width = w
			if rest := strayEscape(m.render()); rest != "" {
				t.Fatalf("raw=%v width %d: escape left: %q", raw, w, rest)
			}
		}
	}
}

// m is one switch in the process: it keeps across the tabs and the screens opened over
// them, and the diff's comment bodies stay clean raw.
func TestAttackRawIsOneAcrossTabs(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "m")
	if !m.raw {
		t.Fatal("m did not switch to raw")
	}
	typ(m, "3")
	if !m.raw {
		t.Fatal("changing tab dropped raw")
	}
	typ(m, "1", "m")
	if m.raw {
		t.Fatal("raw came back by itself")
	}
}

// Narrow widths (20 to 99) and wide ones, with a long Japanese title, branch, body and file
// name: no line of the screen is wider than the width, and nothing panics.
func TestAttackWidthSweep(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても長い日本語の題名", 8)
	file := readmodel.DiffFile{Path: termsafe.TextOf("internal/" + strings.Repeat("日本語のディレクトリ/", 5) + "とても長いファイル名.go"), Status: "modified",
		Hunks: sampleFile().Hunks}
	th := lineThread("th_A", "RIGHT", 3, 3, false, readmodel.Comment{ID: "cm_1", AuthorKind: "agent", Author: "agent:mcp:x", Body: termsafe.TextOf(long + "\n" + long)})
	th.Role, th.Status = "agent", []string{"new", "unreplied"}
	m := diffModel([]readmodel.DiffFile{file, {Path: "b.go", Status: "added"}}, th)
	m.ov.Title, m.ov.Body = termsafe.TextOf(long), termsafe.TextOf(long+"\n\n- "+long+"\n> "+long)
	m.ov.Head = termsafe.TextOf(long)
	m.stack = []view{m.stack[0], m.newTabs(tabOverview)}
	for _, raw := range []bool{false, true} {
		m.raw = raw
		for _, tab := range []tabKind{tabOverview, tabDiff} {
			m.top().(*tabsView).cur = tab
			for w := 20; w <= 140; w++ {
				m.width, m.height = w, 30
				for _, l := range strings.Split(m.render(), "\n") {
					if got := ansi.StringWidth(l); got > w {
						t.Fatalf("raw=%v tab %d width %d: line of %d cells: %q", raw, tab, w, got, ansi.Strip(l))
					}
				}
				if tab == tabDiff && w < navWide {
					press(m, "t")
					for _, l := range strings.Split(m.render(), "\n") {
						if got := ansi.StringWidth(l); got > w {
							t.Fatalf("tree shown, width %d: line of %d cells: %q", w, got, ansi.Strip(l))
						}
					}
					press(m, "t")
				}
			}
		}
	}
}

// gt and gT skip the grey tabs and go round, and 1..5 never leave a grey one on show; the
// stack does not grow, however the keys go.
func TestAttackTabKeysNeverLandOnGrey(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	tabs := m.top().(*tabsView)
	keys := []string{"g", "t", "g", "T", "2", "4", "5", "3", "g", "t", "g", "t", "g", "T", "g", "T", "g", "T", "1", "9", "0"}
	for i := 0; i < 3; i++ {
		for _, k := range keys {
			typ(m, k)
			// 4 opens openspec even when grey (it says no change was found), and 5 leaves it
			// there; gt and gT never land on it, and nothing on agent.
			if tabs.cur == tabAgent || tabs.cur == tabSpec && (k == "t" || k == "T") {
				t.Fatalf("a grey tab on show after %q: %d", k, tabs.cur)
			}
			if len(m.stack) != 2 {
				t.Fatalf("the stack grew after %q: %d", k, len(m.stack))
			}
		}
	}
	// The same tab again is not a new place.
	typ(m, "1")
	n := len(m.nav.places)
	typ(m, "1", "1")
	if len(m.nav.places) != n {
		t.Errorf("1 on the tab shown added places: %d -> %d", n, len(m.nav.places))
	}
}

// With the input open, the tab keys are the text's: 1 and gt do not change the tab.
func TestAttackTabKeysInTheInput(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.stack = []view{m.stack[0], m.newTabs(tabDiff)}
	press(m, "c") // a comment on the line
	if m.input == nil {
		t.Skip("c opens no input on this line")
	}
	press(m, "1", "3", "g", "t")
	if tabs := m.top().(*tabsView); tabs.cur != tabDiff {
		t.Errorf("a key of the text changed the tab: %d", tabs.cur)
	}
	if !strings.Contains(m.input.body(), "13gt") {
		t.Errorf("the text lost the keys: %q", m.input.body())
	}
}

// The diff's tab: t, the colon keys and the preview do not break it, at 80 and 120, and the
// screens stay inside the width.
func TestAttackDiffTabKeys(t *testing.T) {
	t.Parallel()
	for _, w := range []int{40, 80, 99, 100, 120} {
		m := diffModel([]readmodel.DiffFile{sampleFile(), {Path: "dir/b.go", Status: "added"}})
		m.stack = []view{m.stack[0], m.newTabs(tabDiff)}
		m.width, m.height = w, 30
		for _, k := range []string{"t", "t", "j", "j", ":", "J", "K", "t", "p"} {
			press(m, k)
			if _, ok := m.top().(*tabsView); !ok {
				if len(m.stack) < 2 {
					t.Fatalf("width %d key %q: stack %d", w, k, len(m.stack))
				}
			}
			for _, l := range strings.Split(m.render(), "\n") {
				if ansi.StringWidth(l) > w {
					t.Fatalf("width %d key %q: line over the width: %q", w, k, ansi.Strip(l))
				}
			}
		}
	}
}

// gh's history: a tab is a place, so H and L walk the tabs; esc on the overview leaves for
// the list and L comes back to the tabs on the tab it left.
func TestAttackHistoryAcrossTabsAndList(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "3", "esc")
	if !onTop[*listView](m) {
		t.Fatalf("esc on the diff: %T", m.top())
	}
	typ(m, "H")
	if tabs, ok := m.top().(*tabsView); !ok || tabs.cur != tabDiff {
		t.Fatalf("H from the list: %T", m.top())
	}
	typ(m, "H")
	if tabs, ok := m.top().(*tabsView); !ok || tabs.cur != tabOverview {
		t.Fatalf("H again: %T", m.top())
	}
	typ(m, "L", "L")
	if !onTop[*listView](m) {
		t.Fatalf("L, L: %T", m.top())
	}
	for i := 0; i < 20; i++ {
		typ(m, "L")
	}
	if len(m.stack) > 2 {
		t.Errorf("the stack grew by L: %d", len(m.stack))
	}
	// q on the tabs goes to the list from either tab.
	typ(m, "enter", "3", "q")
	if !onTop[*listView](m) {
		t.Errorf("q on the diff's tab: %T", m.top())
	}
}

// Entering from screen 2, switching the tabs, and going back: esc leaves for screen 2 from
// the overview's tab and from the diff's, and gt/gT do not strand the user in the review screen.
func TestAttackCrossTabsAndBack(t *testing.T) {
	t.Parallel()
	c, row := screen2In(t)
	crossPress(c, "3", "g", "t", "g", "T", "3")
	if c.inner == nil || !onTop[*diffView](c.inner) {
		t.Fatalf("not on the diff's tab: %v", c.inner)
	}
	crossPress(c, "esc")
	if c.inner != nil || c.page != pageRepo || cursorKey(t, c) != row {
		t.Fatalf("esc from the diff's tab: inner %v page %v cursor %q", c.inner != nil, c.page, cursorKey(t, c))
	}
}
