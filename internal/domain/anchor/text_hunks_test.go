package anchor

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// put applies hunks to before, checking that they are numbered as git numbers them.
func put(t *testing.T, before string, hunks []Hunk) string {
	t.Helper()
	a := strings.Split(before, "\n")
	var out []string
	next := 0
	for _, h := range hunks {
		at := h.OldStart - 1
		if h.OldLines == 0 {
			at = h.OldStart
		}
		if at < next {
			t.Fatalf("hunks out of order: %+v", hunks)
		}
		out = append(out, a[next:at]...)
		start := len(out) + 1
		if h.NewLines == 0 {
			start = len(out)
		}
		if h.NewStart != start {
			t.Fatalf("NewStart = %d, want %d: %+v", h.NewStart, start, h)
		}
		dels, adds := 0, 0
		for _, l := range h.Lines {
			switch l.Kind {
			case Del:
				if a[at+dels] != l.Text || l.Old != at+dels+1 {
					t.Fatalf("removed %+v, line %d is %q", l, at+dels+1, a[at+dels])
				}
				dels++
			case Add:
				out = append(out, l.Text)
				if l.New != len(out) {
					t.Fatalf("added %+v at line %d", l, len(out))
				}
				adds++
			default:
				t.Fatalf("a context line: %+v", l)
			}
		}
		if dels != h.OldLines || adds != h.NewLines || dels+adds == 0 {
			t.Fatalf("counts: %+v", h)
		}
		next = at + dels
	}
	return strings.Join(append(out, a[next:]...), "\n")
}

// The hunks turn before into after, whatever the texts, and the same text has none.
func TestTextHunksApply(t *testing.T) {
	cases := [][2]string{{"", ""}, {"", "a"}, {"a", ""}, {"a\nb", "a\nb"}, {"a", "a\n"}, {"a\na\na", "a\na"}, {"a\nb\nc", "x\nb\ny"}}
	r := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		text := func() string {
			ls := make([]string, r.IntN(9))
			for i := range ls {
				ls[i] = string(rune('a' + r.IntN(3)))
			}
			return strings.Join(ls, "\n")
		}
		cases = append(cases, [2]string{text(), text()})
	}
	for _, c := range cases {
		hs := TextHunks(c[0], c[1])
		if got := put(t, c[0], hs); got != c[1] {
			t.Fatalf("%q to %q: applied %q (%+v)", c[0], c[1], got, hs)
		}
		if (len(hs) == 0) != (c[0] == c[1]) {
			t.Fatalf("%q to %q: %d hunks", c[0], c[1], len(hs))
		}
	}
}

// Past the bound, what is between the common start and end is one hunk.
func TestTextHunksBound(t *testing.T) {
	long := func(s string) string { return "top\n" + strings.Repeat(s+"\nsame\n", 1000) + "end" }
	before, after := long("a"), long("b")
	hs := TextHunks(before, after)
	if len(hs) != 1 || hs[0].OldStart != 2 || hs[0].NewStart != 2 || hs[0].OldLines != 1999 || hs[0].NewLines != 1999 {
		t.Fatalf("%d hunks", len(hs))
	}
	if got := put(t, before, hs); got != after {
		t.Fatal("applied to another text")
	}
	if !slices.IsSortedFunc(hs[0].Lines, func(a, b Line) int {
		return map[LineKind]int{Del: 0, Add: 1}[a.Kind] - map[LineKind]int{Del: 0, Add: 1}[b.Kind]
	}) {
		t.Error("the lines added come before those removed")
	}
}
