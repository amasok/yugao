package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// A page of the diff is the rows that show, half a page half of them, and the cursor's row
// shows after each move: in the review screen's tab (under the tabs' heading) and on its
// own, with the conversation's pane and without, on every range, low screens too (#270).
func TestDiffPagingIsTheRowsShown(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{app.RangeAll, app.RangeSinceReview, app.RangeSent, app.RangeThread} {
		for _, inTabs := range []bool{true, false} {
			for _, pane := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s tabs=%v pane=%v", mode, inTabs, pane), func(t *testing.T) {
					t.Parallel()
					for _, w := range []int{50, 80, 120, 200} {
						for _, h := range []int{8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 20, 30, 45} {
							diffPagingAt(t, w, h, mode, inTabs, pane)
						}
					}
				})
			}
		}
	}
}

// numberedText is 300 lines, each a paragraph's worth named by its number (attackRows).
func numberedText() termsafe.Text {
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "r%03d line\n", i)
	}
	return termsafe.TextOf(b.String())
}

// shownFrom are the first of the numbered lines on the screen and how many show.
func shownFrom(t *testing.T, m *Model, name string) (first, n int) {
	t.Helper()
	rows := attackRows(screenOf(m))
	if len(rows) == 0 {
		t.Fatalf("%s: no numbered line shows\n%s", name, screenOf(m))
	}
	first, err := strconv.Atoi(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	return first, len(rows)
}

// The overview's tab scrolls by the lines that show, half of them with ctrl+d and ctrl+u,
// under the tabs' heading and inside the panel (#270).
func TestOverviewPagingIsTheLinesShown(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 80, 120, 200} {
		for _, h := range []int{8, 9, 10, 11, 12, 13, 16, 20, 30, 45} {
			m := canvasModel(t, w, h)
			m.raw, m.ov.Body = true, numberedText()
			name := fmt.Sprintf("%dx%d", w, h)
			// Down to where only the description's lines show.
			for i := 0; ; i++ {
				if rows := attackRows(screenOf(m)); len(rows) > 0 && rows[0] >= "080" {
					break
				}
				if i > 400 {
					t.Fatalf("%s: the description is not reached\n%s", name, screenOf(m))
				}
				press(m, "j")
			}
			for _, k := range []string{"ctrl+f", "ctrl+d", "ctrl+f", "ctrl+u", "ctrl+b"} {
				before, n := shownFrom(t, m, name)
				press(m, k)
				after, _ := shownFrom(t, m, name)
				if want := pageStep(n, k); after-before != want {
					t.Errorf("%s: %s scrolled %d, want %d (%d lines show)", name, k, after-before, want, n)
				}
			}
		}
	}
}

// The openspec tab's file scrolls by half of the lines that show of it: under the tabs'
// heading, in the panel and under the file's own heading, so that low screens pass over no
// line (#270).
func TestOpenspecPagingIsHalfTheLinesShown(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 80, 120, 200} {
		for _, h := range []int{14, 15, 16, 17, 18, 20, 24, 30, 45} {
			m, q := specModel(t, w, h)
			files := q.changes[slices.IndexFunc(q.changes, func(c *fakeChange) bool { return c.specFiles != nil })].specFiles
			f := files["add-x/design.md"]
			f.Text = numberedText()
			files["add-x/design.md"] = f
			m.raw = true
			typ(m, "enter")
			name := fmt.Sprintf("%dx%d", w, h)
			for _, k := range []string{"ctrl+d", "ctrl+f", "space", "ctrl+u", "ctrl+b"} {
				before, n := shownFrom(t, m, name)
				press(m, k)
				after, _ := shownFrom(t, m, name)
				want := max(n/2, 1)
				if k == "ctrl+u" || k == "ctrl+b" {
					want = -want
				}
				if after-before != want {
					t.Errorf("%s: %s scrolled %d, want %d (%d lines show)", name, k, after-before, want, n)
				}
			}
		}
	}
}

func diffPagingAt(t *testing.T, w, h int, mode string, inTabs, pane bool) {
	t.Helper()
	m := attackRange(t, w, h, mode, i18n.Ja)
	if mode != app.RangeThread {
		m.ov.Threads = nil // no thread among the rows: each is a line (the fix commits' has none)
	}
	if !inTabs {
		m.stack[len(m.stack)-1] = m.dview
	}
	m.convPane = pane
	name := fmt.Sprintf("%dx%d", w, h)
	press(m, "home", "ctrl+f", "ctrl+f") // (far enough from both ends of the 200 lines for the keys below)
	for _, k := range []string{"ctrl+f", "ctrl+d", "j", "ctrl+f", "ctrl+u", "ctrl+b", "k", "ctrl+d"} {
		shown := attackRows(screenOf(m))
		n := len(shown)
		if n == 0 {
			t.Errorf("%s: no row of the diff shows before %s\n%s", name, k, screenOf(m))
			return
		}
		before := m.dview.cursor
		press(m, k)
		want := map[string]int{"ctrl+f": n, "ctrl+b": -n, "ctrl+d": max(n/2, 1), "ctrl+u": -max(n/2, 1), "j": 1, "k": -1}[k]
		if got := m.dview.cursor - before; got != want {
			t.Errorf("%s: %s moved %d, want %d (%d rows show)", name, k, got, want, n)
		}
		row := m.dview.rows[m.dview.cursor]
		if row.kind != rowLine {
			t.Fatalf("%s: after %s the cursor is on a row of kind %v", name, k, row.kind)
		}
		if at := fmt.Sprintf("%03d", row.line.New); !slices.Contains(attackRows(screenOf(m)), at) {
			t.Errorf("%s: after %s the cursor's row r%s does not show\n%s", name, k, at, screenOf(m))
			return
		}
	}
}
