package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What is left of something keeps to its cells however the terminal counts emoji of several
// runes, until it says how it does (mode 2027; clustersWhole).

const manyThumbs = "👍🏽👍🏽👍🏽👍🏽👍🏽👍🏽"

// rightStays checks that the last panel of the screen s starts no farther on any of its lines
// than on its top one, by the most cells the terminal may draw, and that text is left of it.
func rightStays(t *testing.T, name, s, text string) {
	t.Helper()
	start, seen := -1, false
	for _, l := range strings.Split(ansi.Strip(s), "\n") {
		if i := strings.LastIndex(l, glyphsCurrent.Round.TopLeft); i > 0 {
			start = widestCells(l[:i])
			continue
		}
		if start < 0 || !strings.HasPrefix(l, glyphsCurrent.Round.Left) {
			continue
		}
		at, i, state := 0, 0, byte(0)
		for i < len(l) && at < start {
			w, n, next := nextWidest(l[i:], state)
			at, i, state = at+w, i+n, next
		}
		seen = seen || strings.Contains(l[:i], text)
		if at != start || !strings.HasPrefix(l[i:], glyphsCurrent.Round.Left) {
			t.Errorf("%s: the right does not start at %d: %q", name, start, l)
		}
		if !strings.HasSuffix(l[:i], glyphsCurrent.Round.Right) {
			t.Errorf("%s: the left panel has no right side: %q", name, l)
		}
	}
	if start < 0 || !seen {
		t.Errorf("%s: no right panel, or no %q left of it:\n%s", name, text, ansi.Strip(s))
	}
}

func TestBesidesKeepsTheRight(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 140, 30)
	prs := slices.Clone(c.others.PRs)
	for i := range prs {
		prs[i].Title, prs[i].Author = termsafe.TextOf(manyThumbs+" title"), termsafe.TextOf(manyThumbs)
	}
	giveView(c, othersRead{others: readmodel.Others{ReadAt: c.others.ReadAt, Viewer: "me", PRs: prs}})
	rightStays(t, "the dashboard", c.render(), "👍🏽")
	// The columns f picks from, with the word looked for in the two on the left.
	rpress(c, "f")
	word := strings.Repeat(manyThumbs, 3)
	c.dash.pick.search = [3]string{word, word, ""}
	rightStays(t, "the columns of f", c.render(), "👍🏽")
	c.width = 60 // (without frames)
	ends := map[int]bool{}
	for _, l := range strings.Split(ansi.Strip(c.render()), "\n") {
		if i := strings.LastIndex(l, glyphsCurrent.Sep); i > 0 && strings.Count(l, glyphsCurrent.Sep) == 2 {
			ends[widestCells(l[:i])] = true
		}
	}
	if len(ends) != 1 {
		t.Errorf("the last column of f without frames starts at %v", ends)
	}

	m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Rows[2].Name = termsafe.TextOf(manyThumbs + ".go:3")
	})
	rightStays(t, "what is to be sent", m.render(), "👍🏽")
}

// So do the columns with a line between them alone: the overview's, and the file tree of a low
// screen, which has no frames.
func TestColumnsKeepTheRight(t *testing.T) {
	t.Parallel()
	over := theirsModel(120, 40, manyThumbs+" ok 👨‍👩‍👧 thanks", sentThreads()...)
	low := diffModel([]readmodel.DiffFile{patchFile(t, manyThumbs+".go", "@@ -1,1 +1,2 @@\n a\n+b"), patchFile(t, "b.go", "@@ -1,1 +1,2 @@\n a\n+b")})
	low.width, low.height = 140, 8
	for name, m := range map[string]*Model{"the overview": over, "the tree of a low screen": low} {
		seen, ends := false, map[int]bool{}
		for _, l := range strings.Split(screenOf(m), "\n") {
			l = strings.Trim(l, glyphsCurrent.Sep) // (the frame around them)
			if left, _, ok := strings.Cut(l, glyphsCurrent.Sep); ok {
				ends[widestCells(left)] = true
				seen = seen || strings.Contains(left, "👍🏽")
			}
		}
		if !seen || len(ends) != 1 {
			t.Errorf("%s: emoji on the left %v, the line between is at %v\n%s", name, seen, ends, screenOf(m))
		}
	}
}

// The lines of text with no such emoji are put side by side as they are, to the byte.
func TestBesidesAsIs(t *testing.T) {
	t.Parallel()
	a := panel("左 …", []string{"幅 あいう", stAdd.Render("+ added é"), "● ▌ ─", "👍 ok", strings.Repeat("長い", 40)}, 40, 8, true)
	b := panel("右", []string{"b"}, 30, 8, false)
	for i, l := range besides(a, 40, b) {
		if l != a[i]+b[i] {
			t.Errorf("line %d: %q, not %q", i, l, a[i]+b[i])
		}
	}
}

// The rows of the title and body's screen are made again once the terminal says it draws such
// an emoji whole: the frames are broken for the other count till then. (It changes what the
// process counts with.)
func TestBodyRowsAgainOnClusters(t *testing.T) {
	t.Cleanup(func() { clustersWhole.Store(false) })
	text := strings.Repeat("👍🏽", 30)
	m, _ := bodyModel(t, 80, 40, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, text))
	press(m, "c")
	lines := func() (n int) {
		for _, l := range strings.Split(screenOf(m), "\n") {
			if strings.Contains(l, "👍🏽") {
				n++
			}
		}
		return n
	}
	before := lines()
	clustersWhole.Store(true)
	if after := lines(); before < 2 || after >= before {
		t.Errorf("drawn in %d lines, and in %d once they are whole", before, after)
	}
}
