package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #206 stage 2 attack: the 2 line / 1 line border, the cursor out of range, the first line
// of a view, widths, and the comments' tab's paging.

// nastyPaths are file names that try the width of a row.
func nastyPaths(n int) []string {
	base := []string{
		"P%d/short.go",
		"P%d/" + strings.Repeat("長い名前", 30) + ".go",
		"P%d/" + strings.Repeat("a", 300) + ".go",
		"P%d/\x1b[31mred\x1b[0m\x1b]0;title\x07.go",
		"P%d/tab\tand\nnewline\r.go",
		"P%d/ｗｉｄｅ全角🙂.go",
	}
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(base[i%len(base)], i)
	}
	return out
}

func attackFilesModel(t *testing.T, n int) *Model {
	t.Helper()
	m, _ := viewModel(t, nil)
	var fs []readmodel.DiffFile
	for i, p := range nastyPaths(n) {
		f := readmodel.DiffFile{Path: termsafe.PathText(p), Status: "modified"}
		if i%3 == 1 {
			f.OldPath = termsafe.PathText("old/" + p)
			f.Status = "renamed"
		}
		if i%4 == 3 {
			f.Binary = true
		}
		fs = append(fs, f)
	}
	m.diff = &readmodel.Diff{Files: fs}
	m.pushView(m.dview)
	m.dview.clamp(m)
	return m
}

// The file list never draws more than room lines nor a line wider than w, whatever the
// cursor (out of range too), the names, the width and the room; and its first line is a
// file's first line, never the second of one cut off above.
func TestAttackFilesViewShapes(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 1, 2, 5, 9, 30} {
		m := attackFilesModel(t, n)
		for _, w := range []int{1, 2, 3, 6, 12, 24, 80, 200} {
			for _, room := range []int{1, 2, 3, 7, 8, 9, 15, 40} {
				for _, cur := range []int{-100, -1, 0, 1, n - 1, n, n + 50} {
					v := &filesView{cur: cur}
					ls := v.lines(m, w, room)
					if len(ls) > room && n > 0 {
						t.Fatalf("n %d w %d room %d cur %d: %d lines", n, w, room, cur, len(ls))
					}
					for _, l := range ls {
						if strings.ContainsAny(ansi.Strip(l), "\n\r\x1b\x07") {
							t.Fatalf("n %d w %d: control in %q", n, w, l)
						}
						if cw := ansi.StringWidth(l); cw > w {
							t.Fatalf("n %d w %d room %d cur %d: width %d: %q", n, w, room, cur, cw, ansi.Strip(l))
						}
					}
					if n > 0 && len(ls) == 0 {
						t.Fatalf("n %d w %d room %d cur %d: nothing drawn", n, w, room, cur)
					}
				}
			}
		}
	}
}

// The border: 7 lines of room is 1 line a file, 8 is 2 lines a file (4 files), at any
// width; and the cursor's file is whole and marked in both.
func TestAttackFilesViewTallBorder(t *testing.T) {
	t.Parallel()
	m := attackFilesModel(t, 12)
	for _, w := range []int{30, 80} {
		for cur := range 12 {
			v := &filesView{cur: cur}
			one := v.lines(m, w, 7)
			if len(one) != 7 {
				t.Fatalf("room 7 cur %d: %d lines, want 7 files of 1 line", cur, len(one))
			}
			two := v.lines(m, w, 8)
			if len(two) != 8 {
				t.Fatalf("room 8 cur %d: %d lines, want 4 files of 2 lines", cur, len(two))
			}
			marked := 0
			for _, l := range two {
				if strings.HasPrefix(ansi.Strip(l), "▌") {
					marked++
				}
			}
			if marked != 2 {
				t.Errorf("room 8 cur %d: %d marked lines, want 2:\n%s", cur, marked, ansi.Strip(strings.Join(two, "\n")))
			}
			if !strings.HasPrefix(ansi.Strip(two[0]), "▌") && strings.HasPrefix(strings.TrimLeft(ansi.Strip(two[0]), " "), "+") {
				t.Errorf("room 8 cur %d starts on a second line: %q", cur, ansi.Strip(two[0]))
			}
			for _, l := range one {
				if strings.HasPrefix(ansi.Strip(l), "▌") {
					goto ok
				}
			}
			t.Errorf("room 7 cur %d: the cursor is not marked", cur)
		ok:
		}
	}
}

// uniformView with a mark off, a room of 0 or less, a negative start and a lot of items
// shows what itemLines.view shows (marked or not).
func TestAttackUniformViewEdges(t *testing.T) {
	t.Parallel()
	for _, h := range []int{1, 2, 4} {
		for _, n := range []int{1, 2, 9, 40} {
			for _, room := range []int{-3, 0, 1, 2, 5, 8, 100} {
				for _, mark := range []bool{true, false} {
					for _, cur := range []int{-9, -1, 0, n / 2, n - 1, n, n + 9} {
						for _, start := range []int{-5, 0, 7, 10000} {
							draw := func(i int) []string {
								out := make([]string, h)
								for j := range out {
									out[j] = fmt.Sprintf("  i%dl%d", i, j)
								}
								return out
							}
							var all itemLines
							for i := range n {
								all.add(draw(i)...)
							}
							offA, offB := start, start
							want := all.viewMarked(&offA, cur, max(room, 1), 20, mark)
							got := uniformView(n, h, &offB, cur, room, 20, mark, draw)
							if strings.Join(got, "\n") != strings.Join(want, "\n") || offA != offB {
								t.Fatalf("h %d n %d room %d mark %v cur %d start %d: got off %d %q, want off %d %q", h, n, room, mark, cur, start, offB, got, offA, want)
							}
							if offB < 0 {
								t.Fatalf("negative off %d", offB)
							}
						}
					}
				}
			}
		}
	}
}

// uniformView draws only the items in sight: how many items it asks for does not grow with
// the number of items.
func TestAttackUniformViewDrawsOnlyWhatShows(t *testing.T) {
	t.Parallel()
	for _, cur := range []int{0, 5000, 99999} {
		asked := 0
		off := 0
		_ = uniformView(100000, 2, &off, cur, 8, 40, true, func(i int) []string {
			asked++
			return []string{"a", "b"}
		})
		if asked > 12 {
			t.Errorf("cur %d: drew %d items for a room of 8", cur, asked)
		}
	}
}

// A big diff's file list is drawn quickly, as the cursor goes down it.
func TestAttackFilesViewBigIsQuick(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	var fs []readmodel.DiffFile
	for i := range 20000 {
		fs = append(fs, readmodel.DiffFile{Path: termsafe.PathText(fmt.Sprintf("d%d/f%d.go", i%90, i)), Status: "modified"})
	}
	m.diff = &readmodel.Diff{Files: fs}
	m.pushView(m.dview)
	m.dview.clamp(m)
	v := &filesView{}
	start := time.Now()
	for i := range 200 {
		v.cur = i * 97
		if ls := v.lines(m, 100, 30); len(ls) == 0 {
			t.Fatal("nothing drawn")
		}
	}
	if took := time.Since(start); took > slow(3*time.Second) {
		t.Errorf("200 frames of 20000 files took %v", took)
	}
}

// comRows is the first line of every thread of the tab as drawn (by its entries), and the
// number of lines drawn above the thread's row for its group's heading.
func comRows(m *Model, v *commentsTab) (pos []int) {
	at := 0
	for _, e := range v.entries(m) {
		if e.th != nil {
			pos = append(pos, at)
		}
		ls, _ := v.entryLines(m, e, v.listW, false)
		at += len(ls)
	}
	return pos
}

// pageTarget by an oracle: ctrl+d/ctrl+f go to the farthest thread whose row is within
// step lines below the cursor's (the next one at least), ctrl+u/ctrl+b the same above.
func oracleTarget(pos []int, cur, step int) int {
	t := cur
	if step > 0 {
		for k := cur + 1; k < len(pos); k++ {
			if pos[k]-pos[cur] <= step {
				t = k
			}
		}
		if t == cur && cur+1 < len(pos) {
			t = cur + 1
		}
		return t
	}
	for k := cur - 1; k >= 0; k-- {
		if pos[cur]-pos[k] <= -step {
			t = k
		}
	}
	if t == cur && cur > 0 {
		t = cur - 1
	}
	return t
}

func TestAttackPageTargetMatchesOracle(t *testing.T) {
	t.Parallel()
	shapes := map[string][][]int{
		"short":   {{1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}},
		"mixed":   {{1}, {3, 2}, {1}, {40}, {2}, {1}, {1}, {12}, {1}, {5, 5}, {1}, {1}, {30}, {1}, {1}, {2}, {1}, {1}},
		"giants":  {{60}, {60}, {60}, {60}},
		"one":     {{3}},
		"two":     {{1}, {1}},
		"edgeEnd": {{1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {1}, {70}},
	}
	for name, shape := range shapes {
		for _, sz := range [][2]int{{80, 12}, {80, 14}, {80, 30}, {130, 60}, {40, 9}} {
			var ths []readmodel.Thread
			for i, s := range shape {
				ths = append(ths, atkThread(i, s...))
			}
			m, _, _ := comModel(t, sz[0], sz[1], ths...)
			v := viewOf[*commentsTab](m)
			_ = comScreen(m)
			n := len(v.order(m))
			for cur := range n {
				for _, key := range []string{"ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b"} {
					v.cur, v.sel = cur, v.order(m)[cur].ID
					_ = comScreen(m)
					v.cur, v.sel = cur, v.order(m)[cur].ID
					pos := comRows(m, v)
					want := oracleTarget(pos, cur, pageStep(v.room, key))
					got := v.pageTarget(m, key)
					if got != want {
						t.Fatalf("%s %dx%d cur %d %s: pageTarget %d, want %d (room %d, rows %v)", name, sz[0], sz[1], cur, key, got, want, v.room, pos)
					}
					if got < 0 || got >= n {
						t.Fatalf("%s: target %d out of 0..%d", name, got, n-1)
					}
				}
			}
		}
	}
}

// The keys themselves: at the end ctrl+d / ctrl+f stay, at the start ctrl+u / ctrl+b stay,
// a thread taller than the screen is passed one at a time, and nothing panics before the
// first draw.
func TestAttackPageKeysEnds(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	for i := range 6 {
		ths = append(ths, atkThread(i, 50))
	}
	m, _, _ := comModel(t, 80, 20, ths...)
	v := viewOf[*commentsTab](m)
	press(m, "ctrl+d", "ctrl+f", "ctrl+u", "ctrl+b") // before any frame
	_ = comScreen(m)
	press(m, "home", "ctrl+u")
	if v.cur != 0 {
		t.Errorf("ctrl+u at the top: cur %d", v.cur)
	}
	press(m, "ctrl+b")
	if v.cur != 0 {
		t.Errorf("ctrl+b at the top: cur %d", v.cur)
	}
	for i := 1; i <= 5; i++ {
		_ = comScreen(m)
		press(m, "ctrl+f")
		if v.cur != i {
			t.Fatalf("ctrl+f over threads of a screen+: cur %d, want %d", v.cur, i)
		}
	}
	_ = comScreen(m)
	press(m, "ctrl+f", "ctrl+d")
	if v.cur != 5 {
		t.Errorf("ctrl+f/ctrl+d at the end: cur %d", v.cur)
	}
	for i := 4; i >= 0; i-- {
		_ = comScreen(m)
		press(m, "ctrl+b")
		if v.cur != i {
			t.Fatalf("ctrl+b: cur %d, want %d", v.cur, i)
		}
	}
}

// With no threads, or after a filter that leaves none or fewer, the paging keys keep the
// cursor in the filtered list.
func TestAttackPageKeysFiltered(t *testing.T) {
	t.Parallel()
	m, _, _ := comModel(t, 80, 20)
	_ = comScreen(m)
	press(m, "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "f", "ctrl+d")
	_ = comScreen(m)

	var ths []readmodel.Thread
	for i := range 25 {
		th := atkThread(i, 1+i%3)
		if i%5 == 0 {
			th.Status = []string{"waiting"}
		}
		ths = append(ths, th)
	}
	m, _, _ = comModel(t, 80, 20, ths...)
	v := viewOf[*commentsTab](m)
	_ = comScreen(m)
	for _, f := range []string{"f", "f", "f", "f", "f", "F"} {
		press(m, f)
		_ = comScreen(m)
		n := len(v.order(m))
		for _, k := range []string{"ctrl+d", "ctrl+f", "ctrl+u", "ctrl+b", "ctrl+f", "ctrl+f"} {
			press(m, k)
			_ = comScreen(m)
			if n > 0 && (v.cur < 0 || v.cur >= n) {
				t.Fatalf("filter %q key %s: cur %d of %d", f, k, v.cur, n)
			}
		}
	}
}

// The comments' tab at the 2 line / 1 line border: with room 8 or more a thread's row is
// 2 lines; below, 1. No line is wider than the screen.
func TestAttackCommentsTabBorderAndWidth(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	for i := range 6 {
		ths = append(ths, atkThread(i, 1))
	}
	for _, w := range []int{27, 40, 80, 150} {
		for h := 6; h <= 30; h++ {
			m, _, _ := comModel(t, w, h, ths...)
			v := viewOf[*commentsTab](m)
			lines := screenLines(m)
			if v.tall != tallRows(v.room) {
				t.Fatalf("%dx%d: tall %v with room %d", w, h, v.tall, v.room)
			}
			for _, l := range lines {
				if cw := ansi.StringWidth(l); cw > w {
					t.Fatalf("%dx%d: width %d: %q", w, h, cw, l)
				}
			}
			if len(lines) > h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
		}
	}
}

// The GitHub thread's screen at every width and with nasty names and bodies: no line wider
// than the screen, no control byte, the frame only from 24 cells.
func TestAttackResponseCommentsWidths(t *testing.T) {
	t.Parallel()
	// The screen is 20 cells at least (main's clamp): below it no width is promised.
	for w := 20; w <= 140; w++ {
		m := responseModel()
		th := m.findThread("th_ghfirst0001")
		th.Comments[0].Body = termsafe.TextOf("\x1b[31m赤\x1b[0m " + strings.Repeat("長い", 40) + "\n\x1b]0;x\x07" + strings.Repeat("a", 200) + "\r\nタブ\t本文")
		th.Comments = append(th.Comments, readmodel.Comment{ID: "cm_l", Author: "user", AuthorKind: "user", Body: termsafe.TextOf("ローカル\n" + strings.Repeat("w", 90))})
		m.openThread("th_ghfirst0001")
		m.width = w
		s := m.render()
		for _, l := range strings.Split(s, "\n") {
			if cw := ansi.StringWidth(l); cw > w {
				t.Errorf("width %d: line is %d wide: %q", w, cw, ansi.Strip(l))
			}
		}
		plain := ansi.Strip(s)
		if strings.ContainsAny(plain, "\x1b\x07\r") {
			t.Fatalf("width %d: control bytes in the screen", w)
		}
	}
}
