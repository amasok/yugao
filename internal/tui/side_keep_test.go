package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Side by side kept (openspec/changes/archive/2027-01-02-side-diff design.md 7 章), and the lines changed in
// spaces only (~) as each side has them (2 and 8 章).

// | is kept by the layout every screen of the TUI shares, from the lines and from the tree,
// and the next one starts with it.
func TestSideKept(t *testing.T) {
	t.Parallel()
	l := &fakeLayout{memoryLayout: memoryLayout{left: splitDefault}}
	screen := func() *Model {
		m := sideModel(t, 130, 30)
		m.sideBy = false
		m.opt.Layout = l
		m.dview.build(m)
		return m
	}
	a, b := screen(), screen()
	if a.dview.sides != nil {
		t.Fatal("side by side with nothing kept")
	}
	runToEnd(a, keyCmd(a, "|"))
	if !l.side || l.saves != 1 || a.dview.sides == nil {
		t.Errorf("|: kept %v in %d writes, shown %v", l.side, l.saves, a.dview.sides != nil)
	}
	if screenOf(b); b.dview.sides == nil {
		t.Error("the other screen is in one column")
	}
	if next := screen(); next.dview.sides == nil {
		t.Error("the next one starts in one column")
	}
	a.dview.treeFocus = true
	runToEnd(a, keyCmd(a, "|"))
	if l.side || l.saves != 2 || a.dview.sides != nil {
		t.Errorf("| in the tree: kept %v in %d writes, shown %v", l.side, l.saves, a.dview.sides != nil)
	}
	// Refused in a range: nothing is changed or written.
	a.dview.treeFocus = false
	onDiffLine(t, a, "add", 19)
	press(a, "V")
	if a.dview.anchor < 0 {
		t.Fatal("no range")
	}
	runToEnd(a, keyCmd(a, "|"))
	if l.side || l.saves != 2 {
		t.Errorf("in a range: kept %v in %d writes", l.side, l.saves)
	}
}

// What cannot be kept is said, and holds on the screen.
func TestSideNotKept(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 130, 30)
	m.opt.Layout = &fakeLayout{memoryLayout: memoryLayout{left: splitDefault}, err: errors.New("だめ\x1b[31m")}
	m.Update(keyCmd(m, "|")())
	if !strings.HasPrefix(m.status, "差分の並べ方を残せません (この TUI の中では効きます): だめ") || strings.Contains(m.status, "\x1b") || !m.isErr {
		t.Errorf("%q", m.status)
	}
	if screenOf(m); m.dview.sides == nil {
		t.Error("it does not hold")
	}
}

// The overview's split moved on a screen given no layout leaves the diff as it was chosen.
func TestSideStaysOnSplit(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 40, "説明")
	m.sideBy = true
	press(m, ">")
	if m.opt.Layout == nil || !m.sideChosen() {
		t.Error("one column after >")
	}
}

// spacedModel is a file whose lines moved in, their spaces hidden, side by side.
func spacedModel(t *testing.T, w int, lines ...string) *Model {
	t.Helper()
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(lines, "\n"))})
	m.width, m.height, m.sideBy = w, 30, true
	spacesHidden(m)
	m.dview.build(m)
	if m.dview.sides == nil {
		t.Fatal("not side by side")
	}
	return m
}

func pairRow(t *testing.T, m *Model) int {
	t.Helper()
	i := slices.IndexFunc(m.dview.rows, func(r row) bool { return r.kind == rowLine && isPair(r.line) })
	if i < 0 {
		t.Fatal("no line with its spaces hidden")
	}
	return i
}

// A ~ line has its own text, and its own number, on each side; what colours it is looked up by
// the line that is shown. In one column it is the line after.
func TestSideSpacesOwnText(t *testing.T) {
	t.Parallel()
	m := spacedModel(t, 120, "@@ -1,4 +1,5 @@", " top", "-gone", "-x = get(a)", "+if ok {", "+new", "+    x  =  get(a)", " end")
	d, i := m.dview, pairRow(t, m)
	cell := func(half sideOn, w int) string {
		return strings.TrimRight(ansi.Strip(d.drawRow(m, diffDrawing{lo: -1, hi: -1}, i, half, w)), " ")
	}
	if got := cell(onLeft, d.sideCol); got != "    3 ~ x = get(a)" {
		t.Errorf("before: %q", got)
	}
	if got := cell(onRight, d.sideCol); got != "    4 ~     x  =  get(a)" {
		t.Errorf("after: %q", got)
	}
	if got := cell(onBoth, 60); got != "    3    4 ~     x  =  get(a)" {
		t.Errorf("one column: %q", got)
	}
	for _, half := range []sideOn{onLeft, onRight, onBoth} {
		r := d.searchRowOn(m, i, half)
		if l := m.diffFile().Hunks[r.hunk].Lines[r.codeAt]; l.Text != r.line.Text || (l.Kind == "del") != (half == onLeft) {
			t.Errorf("on %v: %q is drawn by what is known of %s %q", half, r.line.Text, l.Kind, l.Text)
		}
	}
}

// The matches of a ~ line: those in the text before are marked on the side before alone, and
// the one n went to on each side that has it. How many there are and where n stops is as in
// one column.
func TestSideSpacesFound(t *testing.T) {
	t.Parallel()
	m := spacedModel(t, 120, "@@ -1,3 +1,3 @@", " top", "-a b, a b, a b", "+\ta b, a  b, a  b", " end")
	search(m, "a b")
	d, i := m.dview, pairRow(t, m)
	one := diffModel(m.diff.Files)
	one.width, one.height = 120, 30
	spacesHidden(one)
	search(one, "a b")
	marked := func(half sideOn) (out []string) {
		r := d.searchRowOn(m, i, half)
		for n, h := range r.found {
			s := r.line.Text.String()[h.from:h.to]
			if n == r.foundAt {
				s = "[" + s + "]"
			}
			out = append(out, s)
		}
		return out
	}
	for n, want := range []struct{ left, right []string }{
		{[]string{"[a b]", "a b", "a b"}, []string{"[a b]"}},
		{[]string{"a b", "[a b]", "a b"}, []string{"a b"}},
		{[]string{"a b", "a b", "[a b]"}, []string{"a b"}},
		{[]string{"[a b]", "a b", "a b"}, []string{"[a b]"}},
	} {
		if n > 0 {
			press(m, "n")
			press(one, "n")
		}
		if got := marked(onLeft); !slices.Equal(got, want.left) {
			t.Errorf("match %d, before: %q, want %q", n, got, want.left)
		}
		if got := marked(onRight); !slices.Equal(got, want.right) {
			t.Errorf("match %d, after: %q, want %q", n, got, want.right)
		}
		if got, was := m.searchLine(80), one.searchLine(80); got != was || d.cursor != one.dview.cursor {
			t.Errorf("match %d: %q on row %d, in one column %q on row %d", n, got, d.cursor, was, one.dview.cursor)
		}
	}
	if s := m.render(); strings.Count(s, stFoundOn.Render("a b")) != 2 {
		t.Errorf("the match gone to is not marked on both sides:\n%s", ansi.Strip(s))
	}
}

// The two texts of a ~ line may take another number of cells: each side is as tall as its own,
// whole on the screen with the cursor on it, and the next lines are level again.
func TestSideSpacesFolded(t *testing.T) {
	t.Parallel()
	words := strings.TrimSpace(strings.Repeat("word ", 8))
	deep := strings.Repeat("\t", 5)
	for name, tc := range map[string]struct {
		was, now string
		tall     [2]int
	}{
		"moved in":  {words, deep + words, [2]int{1, 2}},
		"moved out": {deep + words, words, [2]int{2, 1}},
		"both":      {words + " " + words, deep + words + " " + words, [2]int{2, 3}},
	} {
		m := spacedModel(t, 110, "@@ -1,3 +1,4 @@", " top", "-"+tc.was, "+"+tc.now, " end", "+more")
		d, i := m.dview, pairRow(t, m)
		d.cursor = i
		r := d.sides.rows[i]
		if got := [2]int{r.height(sideLeft), r.height(sideRight)}; got != tc.tall {
			t.Errorf("%s: %v cells, want %v\n%s", name, got, tc.tall, screenOf(m))
		}
		for side, text := range []string{tc.was, tc.now} {
			half := [2]sideOn{onLeft, onRight}[side]
			var got []string
			for n := range r.height(side) {
				got = append(got, strings.Fields(d.partOn(m, i, n, half))...)
			}
			if !slices.Equal(got, strings.Fields(text)) {
				t.Errorf("%s, side %d: %q is drawn", name, side, got)
			}
		}
		for _, side := range []int{sideLeft, sideRight} {
			d.side = side
			if !d.shownWhole(i, i+1, d.sideRoom) {
				t.Errorf("%s: the line is not whole on the screen", name)
			}
			press(m, "j")
			if last := d.rows[d.cursor]; last.line.Text != "end" {
				t.Errorf("%s: j goes to %q", name, last.line.Text)
			}
			tops := d.shownFrom(d.sideRoom)
			if l, r := d.sides.first[sideLeft][d.cursor]-tops[0], d.sides.first[sideRight][d.cursor]-tops[1]; tops != [2]int{} && l != r {
				t.Errorf("%s: the next line is at %d and %d", name, l, r)
			}
			d.cursor = i
		}
	}
}

// partOn is the text of cell n of row i on a side.
func (d *diffView) partOn(m *Model, i, n int, half sideOn) string {
	r := d.searchRowOn(m, i, half).onSide(half)
	if f := d.foldOn(i, half); f != nil {
		r = r.foldedAt(f, n)
	}
	return r.code()
}

// A comment from either side of a ~ line goes to the same line of the head as before.
func TestSideSpacesComment(t *testing.T) {
	t.Parallel()
	m := spacedModel(t, 120, "@@ -7,3 +9,4 @@", " top", "-x", "+  x", " end", "+more")
	for _, side := range []int{sideLeft, sideRight} {
		m.dview.cursor, m.dview.side = pairRow(t, m), side
		if path, on, start, line, bad := m.lineTarget(); path != "a.go" || on != "RIGHT" || start != 10 || line != 10 || bad != "" {
			t.Errorf("side %d: %s %s %d-%d %q", side, path, on, start, line, bad)
		}
	}
}

// What is said when it is not kept, in English.
func TestSideUnkeptEnglish(t *testing.T) {
	t.Parallel()
	if got := i18n.Message(i18n.En, i18n.Errorf(tSideUnkept, errors.New("no"))); got != "side by side or one column cannot be kept (it holds in this TUI): no" {
		t.Error(termsafe.Text(got))
	}
}
