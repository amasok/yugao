package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// #425: every second item of a list is on a ground a little apart from the panel's.

// stripes tells for each line whether it is on that ground.
func stripes(lines []string) []bool {
	out := make([]bool, len(lines))
	for i, l := range lines {
		out[i] = strings.HasPrefix(l, th().stripeOn)
	}
	return out
}

func TestItemsStriped(t *testing.T) {
	t.Parallel()
	var items itemLines
	items.addHead("head")
	items.add(" a", "   a2")
	items.add(" b", stDim.Render("   b2"))
	items.addHead("head 2")
	items.add(" c")
	items.add(" d")
	items.add(" e")
	items.add(" f")
	off := 0
	got := items.view(&off, 6, 20, 12) // (e is under the cursor)
	want := []bool{false, false, false, true, true, false, false, true, false, true}
	if s := stripes(got); !slices.Equal(s, want) {
		t.Fatalf("%v, want %v\n%q", s, want, got)
	}
	for i, l := range got {
		if want[i] && cellWidth(l) != 12 {
			t.Errorf("line %d is %d cells, want the ground on all 12: %q", i, cellWidth(l), l)
		}
	}
	// A colour in the line ends with a reset: the ground goes on after it, on a panel too.
	if l := got[4]; strings.Contains(strings.TrimSuffix(l, "\x1b[m"), "\x1b[m ") {
		t.Errorf("the ground ends inside the line: %q", l)
	}
	on := th().onPanel(got[4])
	for _, rest := range strings.Split(strings.TrimSuffix(on, "\x1b[m"), "\x1b[m")[1:] {
		if rest != th().panelOn && !strings.HasPrefix(rest, th().panelOn+th().stripeOn) {
			t.Errorf("on a panel the item's ground is lost after a reset: %q", rest)
		}
	}
	if ansi.Strip(got[4]) != "   b2       " {
		t.Errorf("the text changed: %q", ansi.Strip(got[4]))
	}
}

// An item keeps its ground wherever the list is scrolled to, drawn whole or in sight only.
func TestStripeStaysWithItsItem(t *testing.T) {
	t.Parallel()
	for start := range 8 {
		off := start
		got := uniformView(20, 1, &off, -1, 5, 10, false, func(i int) []string { return []string{itoa(i)} })
		for i, s := range stripes(got) {
			if at := off + i; s != (at%2 == 1) {
				t.Errorf("from %d: item %d striped %v", start, at, s)
			}
		}
	}
}

func TestNoStripeWithoutColour(t *testing.T) {
	t.Parallel()
	if s := makeTheme(Colors{NoColor: true}).onStripe("x", 5); s != "x" {
		t.Errorf("NO_COLOR: %q", s)
	}
}

// The body of the repositories: a heading is on the panel's ground, its rows are counted
// from it, with a row under the cursor or none.
func TestCrossBodyStriped(t *testing.T) {
	t.Parallel()
	lines := []crossLine{{" h", -1}, {" a", 0}, {"  a", 0}, {" b", 1}, {"  b", 1}, {" h", -1}, {" c", 2}, {" d", 3}}
	want := []bool{false, false, false, true, true, false, false, true}
	off := 0
	if got := stripes(crossBody(lines, &off, 0, false, 20, 10)); !slices.Equal(got, want) {
		t.Errorf("no row: %v, want %v", got, want)
	}
	if got := stripes(crossBody(lines, &off, 0, true, 20, 10)); !slices.Equal(got, want) {
		t.Errorf("a row: %v, want %v", got, want)
	}
}
