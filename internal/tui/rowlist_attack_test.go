package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The common part of the lists of rows of 2 lines (#206), attacked on its own: the
// boundary of tallRows, scrollSpan's ends, and itemLines.view over items of mixed height.

func TestAttackTallRowsBoundary(t *testing.T) {
	t.Parallel()
	for room, want := range map[int]bool{-5: false, 0: false, 1: false, 7: false, 8: true, 9: true, 100: true} {
		if got := tallRows(room); got != want {
			t.Errorf("tallRows(%d) = %v, want %v", room, got, want)
		}
	}
}

func TestAttackScrollSpanBounds(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 14; n++ {
		for room := -1; room <= 16; room++ {
			for off := -3; off <= n+3; off++ {
				for s := 0; s < n; s++ {
					for e := s + 1; e <= n; e++ {
						got := scrollSpan(off, s, e, room, n)
						r := max(room, 1)
						if got < 0 || got > max(n-r, 0) {
							t.Fatalf("scrollSpan(%d,%d,%d,%d,%d) = %d out of range", off, s, e, room, n, got)
						}
						if e-s <= r {
							// It fits: all of s..e-1 shows.
							if s < got || e > got+r {
								t.Fatalf("scrollSpan(%d,%d,%d,%d,%d) = %d hides part of the span", off, s, e, room, n, got)
							}
						} else if got > s {
							// Taller than the room: its first lines show.
							t.Fatalf("scrollSpan(%d,%d,%d,%d,%d) = %d hides the span's top", off, s, e, room, n, got)
						}
					}
				}
			}
		}
	}
}

// itemsOf is items of the given heights; the line j of item i reads "i.j".
func itemsOf(heights ...int) *itemLines {
	t := &itemLines{}
	for i, h := range heights {
		var ls []string
		for j := 0; j < h; j++ {
			ls = append(ls, fmt.Sprintf("%d.%d", i, j))
		}
		t.add(ls...)
	}
	return t
}

func plainLines(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = ansi.Strip(l)
	}
	return out
}

// Whatever the heights, the room and the cursor (moved one step at a time, or jumped), the
// cursor's item shows whole when it fits, the top is an item's first line, and no more than
// room lines come out.
func TestAttackItemLinesViewKeepsCursorWhole(t *testing.T) {
	t.Parallel()
	shapes := [][]int{
		{2, 2, 2, 2, 2, 2, 2, 2, 2, 2},
		{1, 2, 2, 1, 3, 2, 1, 2, 4, 2, 1},
		{3, 1, 1, 1, 3, 1},
		{5, 5, 5},
		{1},
		{2},
	}
	for _, heights := range shapes {
		for room := 1; room <= 14; room++ {
			t.Run(fmt.Sprintf("%v/room%d", heights, room), func(t *testing.T) {
				items := itemsOf(heights...)
				check := func(off, cur int, how string) {
					s, e := items.span(cur)
					view := items.view(&off, cur, room, 20)
					if len(view) > room {
						t.Fatalf("%s: %d lines in room %d", how, len(view), room)
					}
					if len(view) == 0 {
						t.Fatalf("%s: no lines", how)
					}
					plain := plainLines(view)
					// The top is the first line of an item.
					if !strings.HasSuffix(strings.TrimRight(plain[0], " "), ".0") && !strings.HasPrefix(plain[0], "▌") {
						t.Fatalf("%s: cur %d, the view starts inside an item: %q", how, cur, plain)
					}
					if h := e - s; h <= room {
						bars := 0
						for _, l := range plain {
							if strings.HasPrefix(l, "▌") {
								bars++
							}
						}
						if bars != h {
							t.Fatalf("%s: cur %d (%d lines) shows %d lines of it in room %d:\n%q", how, cur, h, bars, room, plain)
						}
					} else if !strings.HasPrefix(plain[0], "▌") {
						t.Fatalf("%s: cur %d taller than the room does not show its top: %q", how, cur, plain)
					}
				}
				// One step at a time down and up.
				off := 0
				for cur := 0; cur < len(heights); cur++ {
					check(off, cur, "down")
					s, e := items.span(cur)
					off = scrollSpan(off, s, e, room, len(items.lines))
					items.view(&off, cur, room, 20)
				}
				for cur := len(heights) - 1; cur >= 0; cur-- {
					check(off, cur, "up")
					items.view(&off, cur, room, 20)
				}
				// Jumps from every offset.
				for off0 := 0; off0 < len(items.lines); off0++ {
					for cur := range heights {
						check(off0, cur, fmt.Sprintf("jump from %d", off0))
					}
				}
			})
		}
	}
}

// The bar replaces the first cell and the line's own styles leave no text behind; a wide
// first cell, an empty line and a width of 0 or 1 hold.
func TestAttackSelLineShapes(t *testing.T) {
	t.Parallel()
	for name, line := range map[string]string{
		"plain":    "  title",
		"dim":      stDim.Render("    alice · 5m"),
		"sgr":      "\x1b[1;31m  red\x1b[0m",
		"empty":    "",
		"wide":     "漢字の題",
		"osc":      "\x1b]0;pwn\x07 x",
		"two dims": stDim.Render("a") + stDim.Render("b"),
	} {
		for _, w := range []int{0, 1, 2, 5, 20, 80} {
			for _, head := range []bool{true, false} {
				got := selLine(line, w, head)
				plain := ansi.Strip(got)
				if strings.ContainsAny(got, "\n\r") {
					t.Errorf("%s w%d: a line break: %q", name, w, got)
				}
				if sw := ansi.StringWidth(got); sw > max(w, 1) {
					t.Errorf("%s w%d: %d wide", name, w, sw)
				}
				if w >= 2 && ansi.StringWidth(got) != w {
					t.Errorf("%s w%d: %d wide, want the width asked", name, w, ansi.StringWidth(got))
				}
				for _, bad := range []string{"[1;31m", "[2m", "[0m", "[m", "]0;", "\x1b", "\x07"} {
					if strings.Contains(plain, bad) {
						t.Errorf("%s w%d: %q is left as text: %q", name, w, bad, plain)
					}
				}
				if !strings.HasPrefix(plain, "▌") {
					t.Errorf("%s w%d: no bar: %q", name, w, plain)
				}
			}
		}
	}
}

// An item with no line still takes one, and a cursor out of range (empty list, too far)
// shows lines without marking any.
func TestAttackItemLinesEdges(t *testing.T) {
	t.Parallel()
	var empty itemLines
	off := 5
	if got := empty.view(&off, 0, 8, 20); len(got) != 0 || off != 0 {
		t.Errorf("empty list: %q, off %d", got, off)
	}
	var one itemLines
	one.add()
	if len(one.lines) != 1 {
		t.Fatalf("add() with no lines: %d lines", len(one.lines))
	}
	items := itemsOf(2, 2, 2)
	for _, cur := range []int{-1, 3, 99} {
		off := 0
		got := items.view(&off, cur, 4, 20)
		if len(got) > 4 {
			t.Errorf("cur %d: %d lines", cur, len(got))
		}
		for _, l := range got {
			if strings.Contains(ansi.Strip(l), "▌") {
				t.Errorf("cur %d: a line is marked: %q", cur, ansi.Strip(l))
			}
		}
	}
}
