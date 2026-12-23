package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the frame of a rewrite (#253): nothing it changes may be left out of what a
// accepts, at any size, and nothing of the texts may break the screen.

// sgrAttack are the escapes a screen may hold: colours and links.
var sgrAttack = regexp.MustCompile("\x1b\\[[0-9;:]*m|\x1b\\]8;[^\x07\x1b]*(\x07|\x1b\\\\)")

// planRows are the rows of the rewrite's frame as drawn, each checked to fit in w.
func planRows(t *testing.T, m *Model, w int) string {
	t.Helper()
	b := theBody(t, m)
	var out strings.Builder
	for i := range b.rows {
		s := b.draw(m, i, false, false, false, w)
		if cellWidth(s) > w {
			t.Fatalf("w %d: %d cells: %q", w, cellWidth(s), s)
		}
		if rest := sgrAttack.ReplaceAllString(s, ""); strings.ContainsAny(rest, "\x1b\x07\r\n\t\u202e\u2066") {
			t.Fatalf("w %d: a control in %q", w, rest)
		}
		if b.rows[i].block == "plan" {
			out.WriteString(s + "\n")
		}
	}
	return out.String()
}

func TestAttackRewriteEveryWidth(t *testing.T) {
	hostile := "\x1b[2J\x1b]0;x\x07\u202e\u2066\r"
	from := "前\n" + hostile + "Z\n後"
	to := "前\n" + hostile + strings.Repeat("鬱", 60) + "\n\t" + strings.Repeat("Ω", 60) + "\n後"
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for w := 24; w <= 200; w += 1 {
				m, _ := rewriteModel(t, w, 300, from, strPtr(hostile+strings.Repeat("纛", 60)), &to)
				m.lang = l
				press(m, "z", "z", "a")
				rows := planRows(t, m, w)
				for _, c := range []string{"鬱", "Ω", "纛"} {
					if n := strings.Count(rows, c); n != 60 {
						t.Fatalf("w %d %s ascii %v: %d of 60 %s:\n%s", w, l, ascii, n, c, rows)
					}
				}
			}
		}
		useASCIIGlyphs(false)
	}
}

// At whatever size the screen is, what a accepts at once was all on it.
func TestAttackRewriteFirstA(t *testing.T) {
	t.Parallel()
	var from, to []string
	for i := range 3 { // (short enough for the frame not to be cut)
		from = append(from, fmt.Sprintf("o%02d", i))
		to = append(to, fmt.Sprintf("n%02d", i))
	}
	body := strings.Join(to, "\n")
	accepted := 0
	defer func() {
		if accepted == 0 {
			t.Error("no size accepted at once: nothing was checked")
		}
	}()
	for _, w := range []int{24, 40, 80, 120} {
		for h := 6; h <= 60; h++ {
			m, rec := rewriteModel(t, w, h, strings.Join(from, "\n"), strPtr("新しい題"), &body)
			before := screenOf(m)
			act(m, "a")
			if len(rec.calls) == 0 {
				continue
			}
			accepted++
			for _, s := range append(append([]string{"新しい題"}, to...), from...) {
				if !strings.Contains(before, s) {
					t.Fatalf("%dx%d: accepted with %q off the screen:\n%s", w, h, s, before)
				}
			}
		}
	}
}

// Past the limit of the line diff, and a body of one very long line: every line put is
// drawn, and the first a only opens it.
func TestAttackRewriteHuge(t *testing.T) {
	t.Parallel()
	var from, to []string
	for i := range 1100 {
		from = append(from, fmt.Sprintf("o%04d", i))
		to = append(to, fmt.Sprintf("n%04d", i))
	}
	for name, c := range map[string]struct {
		from, to, mark string
		n              int
	}{
		"past the diff": {strings.Join(from, "\n"), strings.Join(to, "\n"), "+ n", 1100},
		"one long line": {"短い", strings.Repeat("鬱", 20000), "鬱", 20000},
		"only removed":  {strings.Join(from, "\n"), "", "− o", 1100},
		"many blank":    {"a", "a" + strings.Repeat("\n", 3000) + "末尾", "+ ", 3000},
	} {
		m, rec := rewriteModel(t, 100, 40, c.from, nil, &c.to)
		act(m, "a")
		if len(rec.calls) != 0 {
			t.Errorf("%s: the first a wrote", name)
			continue
		}
		if n := strings.Count(planRows(t, m, 100), c.mark); n < c.n {
			t.Errorf("%s: %d of %d drawn", name, n, c.n)
		}
	}
}

// The unchanged lines left out are counted: with those drawn they are all there are.
func TestAttackRewriteSkippedCounted(t *testing.T) {
	t.Parallel()
	var from []string
	for i := range 40 {
		from = append(from, fmt.Sprintf("k%02d", i))
	}
	skipped := regexp.MustCompile(`変わらない (\d+) 行`)
	for _, changed := range [][]int{{0}, {39}, {0, 39}, {10, 15}, {10, 16}, {10, 17}, {1, 2, 3}} {
		to := append([]string{}, from...)
		for _, i := range changed {
			to[i] = fmt.Sprintf("X%02d", i)
		}
		s := strings.Join(to, "\n")
		m, _ := rewriteModel(t, 100, 100, strings.Join(from, "\n"), nil, &s)
		press(m, "z", "z", "a")
		rows := planRows(t, m, 100)
		// (the old k-numbers: the unchanged lines drawn, and the lines removed)
		total := len(regexp.MustCompile(`k\d\d`).FindAllString(rows, -1))
		for _, x := range skipped.FindAllStringSubmatch(rows, -1) {
			var n int
			fmt.Sscan(x[1], &n)
			total += n
		}
		if total != 40 {
			t.Errorf("%v: %d of 40 lines told:\n%s", changed, total, rows)
		}
	}
}

// A rewrite made on other texts, taken from the dashboard's row: however often a is
// pressed, there and on the tab it opens, nothing is accepted (the fake has no
// AcceptRewrite: a call would panic).
func TestAttackRewriteStaleFromTheDashboard(t *testing.T) {
	t.Parallel()
	put := func(ch *fakeChange) {
		rw := readmodel.PlanRewriteOf(review.Rewrite{Title: strPtr("別の題"), Base: strings.Repeat("0", 64)})
		rw.Stale = true
		th := aboutThread("th_body", review.PartTitle, 0, 0, "短く")
		th.Stage = string(review.TalkPlanWaiting)
		th.Plan = &readmodel.Plan{Body: "一行", WrittenBy: "agent:mcp:claude", AuthorKind: "agent", State: "waiting", Version: 1, Rewrite: rw}
		ch.ov.Threads = append(ch.ov.Threads, th)
		ch.drafts = []readmodel.DraftItem{{Thread: "th_body", Kind: kindPlan, Body: "一行", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
			Proposal: "waiting", Request: resReqA, Version: 1, Rewrite: rw}}
	}
	hv, wr := hereResults(t, 160, 44, "user", put)
	c := hv.c
	for range 10 {
		if rows := c.dashRows(); rows[c.dash.cursor(rows)].Kind == readmodel.DashResult {
			break
		}
		press2(c, "j")
	}
	crossScreen(c)
	press2(c, "a", "a", "a")
	if got := wr.got(); got != "" {
		t.Errorf("wrote %q (%q):\n%s", got, c.status, crossScreen(c))
	}
	if c.inner == nil || !strings.Contains(crossScreen(c), "もとの本文が変わりました") {
		t.Errorf("not told that it cannot be accepted:\n%s", crossScreen(c))
	}
}

// A rewrite waiting on a thread the user resolved is still accepted (as shown).
func TestAttackRewriteOnResolved(t *testing.T) {
	t.Parallel()
	m, rec := rewriteModel(t, 100, 60, bodyExample, nil, strPtr(bodyShorter))
	m.ov.Threads[0] = resolvedThread(m.ov.Threads[0])
	m.ovGen++
	press(m, "z")
	act(m, "a", "a")
	if len(rec.calls) != 1 {
		t.Errorf("%q, %q:\n%s", rec.calls, m.status, screenOf(m))
	}
}
