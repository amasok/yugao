package tui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the diff side by side (openspec/changes/archive/2027-01-02-side-diff tasks.md 3).

func attackFiles(t *testing.T) []readmodel.DiffFile {
	t.Helper()
	one := patchFile(t, "one.go", "@@ -1 +1 @@\n-a\n+b")
	gone := patchFile(t, "gone.go", "@@ -1,2 +0,0 @@\n-a\n-b")
	long := patchFile(t, "long.go", "@@ -1,4 +1,4 @@\n "+strings.Repeat("幅", 90)+"\n-\t"+strings.Repeat("x", 300)+
		"\n+\t\t"+strings.Repeat("い", 99)+"\n-  a b\n+  a  b\n é\u200d👍")
	return []readmodel.DiffFile{
		sideClient(t), patchFile(t, "new.go", "@@ -0,0 +1,2 @@\n+a\n+b"),
		{Path: "x.png", Status: "modified", Binary: true},
		{Path: "b.go", OldPath: "c.go", Status: "renamed"},
		sampleFile(), one, gone, long, spaceFiles()[0],
	}
}

func sideAttackThreads() []readmodel.Thread {
	say := func(id, body string) readmodel.Comment {
		return readmodel.Comment{ID: id, AuthorKind: "user", Author: "user:tui", Body: termsafe.TextOf(body)}
	}
	on := func(th readmodel.Thread) readmodel.Thread {
		th.Anchor.Path = sideClientPath
		if th.Anchor.Current != nil {
			th.Anchor.Current.Path = sideClientPath
		}
		return th
	}
	plan := planThread("th_plan0000001", planOf("waiting", 1, longText(9)))
	return []readmodel.Thread{
		on(lineThread("th_LEFT0000034", "LEFT", 34, 34, false, say("c1", strings.Repeat("消すの?", 30)))),
		on(lineThread("th_RIGHT000018", "RIGHT", 18, 20, false, say("c2", "長い範囲"))),
		on(lineThread("th_LEFT0000021", "LEFT", 21, 26, false, say("c3", "前の範囲"))),
		on(lineThread("th_OLD00000009", "RIGHT", 9, 9, true, say("c4", "古い"))),
		plan,
		lineThread("th_LEFT0000003", "LEFT", 3, 3, false, say("c5", longText(5))),
	}
}

// sideInvariants is what holds after every drawing of the diff.
func sideInvariants(m *Model) error {
	s := screenOf(m)
	w := max(m.width, 20)
	for i, l := range strings.Split(s, "\n") {
		if n := cellWidth(l); n > w {
			return fmt.Errorf("line %d is %d cells of %d: %q", i, n, w, l)
		}
	}
	d := m.dview
	if m.input != nil || m.confirm != nil || len(d.rows) == 0 {
		return nil
	}
	if d.cursor < 0 || d.cursor >= len(d.rows) {
		return fmt.Errorf("cursor %d of %d rows", d.cursor, len(d.rows))
	}
	var half sideOn
	var cw int
	if !m.sideBy {
		return nil // (one column is as it was)
	}
	if d.sides != nil {
		if len(d.sides.rows) != len(d.rows) {
			return fmt.Errorf("sides of %d rows, %d rows", len(d.sides.rows), len(d.rows))
		}
		if !d.sides.rows[d.cursor].on.has(d.side) {
			return fmt.Errorf("on side %d, the row is on %d", d.side, d.sides.rows[d.cursor].on)
		}
		half, cw = []sideOn{onLeft, onRight}[d.side], d.sideCol
	}
	if d.sides == nil || w < 60 || m.height < 14 {
		return nil // (too small to look for the row)
	}
	drawn := func(half sideOn, cw int) string {
		return strings.TrimRight(ansi.Strip(fitStyled(d.drawRow(m, d.drawing(m), d.cursor, half, cw), cw)), " ")
	}
	// A note or a band level with itself is drawn once over the two.
	want := drawn(half, cw)
	if !d.treeFocus && !strings.HasPrefix(want, gl().Bar) {
		return fmt.Errorf("no cursor's mark on side %d of row %d: %q", d.side, d.cursor, want)
	}
	if !strings.Contains(s, want) && !(d.rows[d.cursor].spansBoth() && strings.Contains(s, drawn(onBoth, m.diffWidth(m.diffAreaW())))) {
		return fmt.Errorf("the cursor's row %d %q is not on the screen (side %d):\n%s", d.cursor, want, d.side, s)
	}
	return nil
}

func TestSideAttackRandomKeys(t *testing.T) {
	t.Parallel()
	keys := [][]string{{"|"}, {"h"}, {"l"}, {"h"}, {"l"}, {"j"}, {"j"}, {"j"}, {"k"}, {"ctrl+d"}, {"ctrl+u"}, {"G"}, {"g", "g"},
		{"}"}, {"{"}, {"z"}, {"Z"}, {"w"}, {"n"}, {"N"}, {"t"}, {"f"}, {"A"}, {"V"}, {"c", "esc"}, {"/", "e", "enter"},
		{":", "4", "2", "enter"}, {"esc"}, {"ctrl+w", "h"}, {"ctrl+w", "l"}, {"enter"}, {"m"}, {"v"}}
	for seed := range uint64(16) {
		rnd := rand.New(rand.NewPCG(seed, 7))
		files := attackFiles(t)
		m := diffModel(files, sideAttackThreads()...)
		reset := func() {
			m.stack, m.input, m.confirm = nil, nil, nil
			m.pushView(m.newTabs(tabDiff))
		}
		reset()
		m.fseen.marks = map[[32]byte][32]byte{}
		m.width, m.height, m.sideBy = 130, 30, true
		if seed%2 == 0 {
			spacesHidden(m)
		}
		var log []string
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("seed %d: panic %v after %v (%dx%d)", seed, p, log[max(0, len(log)-30):], m.width, m.height)
				}
			}()
			screenOf(m)
			for range 250 {
				switch x := rnd.IntN(20); x {
				case 0:
					m.width = []int{40, 80, 95, 96, 100, 126, 127, 128, 148, 160, 220}[rnd.IntN(11)]
					log = append(log, fmt.Sprint("w=", m.width))
				case 1:
					m.height = 8 + rnd.IntN(45)
					log = append(log, fmt.Sprint("h=", m.height))
				case 2:
					m.gotoFile(rnd.IntN(len(m.diff.Files)))
					log = append(log, fmt.Sprint("file=", m.dview.file))
				case 3:
					m.convPane = !m.convPane
					log = append(log, "pane")
				case 4:
					if rnd.IntN(3) == 0 { // the diff read again
						next := attackFiles(t)
						rnd.Shuffle(len(next), func(i, j int) { next[i], next[j] = next[j], next[i] })
						m.diff = &readmodel.Diff{Files: next[:rnd.IntN(len(next)+1)]}
						m.dview.clamp(m)
						if len(m.diff.Files) == 0 {
							m.diff = &readmodel.Diff{Files: next}
							m.dview.clamp(m)
						}
						log = append(log, "reread")
					}
				default:
					k := keys[rnd.IntN(len(keys))]
					log = append(log, strings.Join(k, " "))
					press(m, k...)
				}
				if top, ok := m.top().(*tabsView); !ok || top == nil {
					reset()
					log = append(log, "reset")
				}
				if rnd.IntN(4) == 0 {
					continue // not drawn before the next key
				}
				if err := sideInvariants(m); err != nil {
					t.Fatalf("seed %d: %v\nafter %v (%dx%d pane %v)", seed, err, log[max(0, len(log)-30):], m.width, m.height, m.convPane)
				}
			}
		}()
	}
}

// twoProposals is a thread of one's own change with a reply proposal and a plan, both
// waiting, each with a long line of code whose end says which it is.
func twoProposals(side string) readmodel.Thread {
	body := func(mark string, n int) string {
		ls := []string{}
		for i := range n {
			ls = append(ls, fmt.Sprintf("- %s所%02d", mark, i+1))
		}
		return strings.Join(ls, "\n") + "\n\n```\nrm " + strings.Repeat("a", 70) + " " + mark + "尾\n```"
	}
	th := planThread("th_plan0000001", planOf("waiting", 2, body("案", 5)))
	th.Anchor.Side, th.Stage = side, "plan_waiting"
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r_1", Body: termsafe.TextOf(body("返", 5)), WrittenBy: "agent:mcp:claude",
		AuthorKind: "agent", Proposal: "waiting", State: "draft", Version: 1, At: time.Now()}
	return th
}

// A proposal, its long line of code to the end too, is taken by a only when all of it was on
// the screen drawn just before: with two proposals in a thread, on both sides, after the
// screen changed its size.
func TestSideAttackReadFirstTwoProposals(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	rnd := rand.New(rand.NewPCG(3, 11))
	for _, side := range []string{"LEFT", "RIGHT"} {
		for _, pane := range []bool{false, true} {
			for _, tab := range []bool{false, true} {
				mk := func() (*Model, *convWrites) {
					m, w := planModel(t, twoProposals(side))
					m.stack = nil
					m.pushView(m.newTabs(tabDiff))
					m.width, m.height, m.sideBy, m.convPane = 170, 40, true, pane
					m.dview.build(m)
					return m, w
				}
				m0, _ := mk()
				var at []int
				for i, r := range m0.dview.rows {
					if r.inThread() && r.thread == id {
						at = append(at, i)
					}
				}
				for n := range 60 {
					m, w := mk()
					screenOf(m)
					m.dview.cursor = at[rnd.IntN(len(at))]
					if tab {
						press(m, "tab")
					}
					size := func() {
						m.width = []int{96, 100, 127, 160, 170, 220}[rnd.IntN(6)]
						m.height = 10 + rnd.IntN(45)
					}
					size()
					screenOf(m)
					if rnd.IntN(2) == 0 {
						size()
					}
					// The first a alone: once it opened one, the next takes it by design.
					s := screenOf(m)
					runCmd(m, keyCmd(m, "a"))
					got := w.got()
					if got == "" {
						continue
					}
					mark := "返"
					if strings.HasPrefix(got, "accept-plan") {
						mark = "案"
					}
					at1 := fmt.Sprintf("%s pane %v tab %v #%d %dx%d: %q taken", side, pane, tab, n, m.width, m.height, got)
					for i := range 5 {
						if x := fmt.Sprintf("%s所%02d", mark, i+1); !strings.Contains(s, x) {
							t.Fatalf("%s without %s:\n%s", at1, x, s)
						}
					}
					if !strings.Contains(s, mark+"尾") {
						t.Fatalf("%s with the end of its code not shown:\n%s", at1, s)
					}
				}
			}
		}
	}
}

// A side is half as wide as one column: what a frame cannot fold there (a table, a long
// word, a long URL, code) is not lost at its right and then taken by the first a.
func TestSideAttackReadFirstWide(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("abcdefg ", 12)
	word := strings.Repeat("z", 150)
	bodies := map[string]string{
		"table":       "| 左 | 右 |\n|---|---|\n| " + long + "| " + long + "TAIL |",
		"wide table":  "|a|b|c|d|e|f|g|h|i|j|\n|-|-|-|-|-|-|-|-|-|-|\n" + strings.Repeat("|cellcell", 9) + "|TAIL|",
		"word":        word + "TAIL",
		"url":         "[x](https://example.com/" + word + "TAIL)",
		"code":        "```\n" + word + "TAIL\n```",
		"inline code": "`" + word + "TAIL`",
		"heading":     "# " + long + long + "TAIL",
		"quote":       "> > > > " + word + "TAIL",
		"nested":      "- a\n  - b\n    - c\n      - d\n        - " + word + "TAIL",
		"wide":        strings.Repeat("幅", 80) + "TAIL",
	}
	for name, body := range bodies {
		for _, w := range []int{96, 127, 170} {
			m, wr := sidePlan(t, "RIGHT", body, false)
			m.width, m.height = w, 200
			onHeading(t, m, "th_plan0000001")
			s := screenOf(m)
			if m.dview.sides == nil {
				t.Fatal("not side by side")
			}
			runCmd(m, keyCmd(m, "a"))
			if wr.got() == "" {
				continue
			}
			// (folded anywhere, the mark may be over two lines: the frame's text, joined)
			var text strings.Builder
			for _, l := range strings.Split(s, "\n") {
				if p := strings.Split(l, "┃"); len(p) >= 3 {
					text.WriteString(strings.TrimSpace(p[1]))
				}
			}
			if !strings.Contains(text.String(), "TAIL") {
				t.Errorf("%s at %d: taken with its end not on the screen:\n%s", name, w, s)
			}
		}
	}
}

// c, on whatever row and side the keys left the cursor, is on that row's line: a removed one
// on the base, any other on the head; and with the changes of spaces hidden too.
func TestSideAttackTarget(t *testing.T) {
	t.Parallel()
	for _, space := range []bool{false, true} {
		rnd := rand.New(rand.NewPCG(5, 5))
		m := diffModel(attackFiles(t), sideAttackThreads()...)
		m.stack = nil
		m.pushView(m.newTabs(tabDiff))
		m.fseen.marks = map[[32]byte][32]byte{}
		m.width, m.height, m.sideBy = 130, 30, true
		if space {
			spacesHidden(m)
		}
		keys := []string{"h", "l", "j", "j", "k", "ctrl+d", "ctrl+u", "}", "{", "G"}
		pairs := 0
		defer func() {
			if space && pairs == 0 {
				t.Error("no line with its spaces hidden was visited")
			}
		}()
		for _, file := range []int{0, 4, 5, 7, 8} {
			m.gotoFile(file)
			screenOf(m)
			for range 400 {
				press(m, keys[rnd.IntN(len(keys))])
				screenOf(m)
				d := m.dview
				if d.treeFocus {
					press(m, "l")
				}
				r := d.rows[d.cursor]
				if r.kind != rowLine {
					continue
				}
				want, n := "RIGHT", r.line.New
				if r.line.Kind == "del" {
					want, n = "LEFT", r.line.Old
				}
				_, side, start, line, bad := m.lineTarget()
				if bad != "" || side != want || start != n || line != n {
					t.Fatalf("space %v file %d: %+v (on side %d): %s %d-%d %q", space, file, r.line, d.side, side, start, line, bad)
				}
				// i and @ go by the same line.
				if _, said, left := m.sayLine(); left != (r.line.Kind == "del") || (!left && said != n) {
					t.Fatalf("space %v file %d: %+v: @ on %d, base %v", space, file, r.line, said, left)
				}
				if isPair(r.line) {
					pairs++
				}
				if (r.line.Kind == "del" && d.side != sideLeft) || (r.line.Kind == "add" && d.side != sideRight && !isPair(r.line)) {
					t.Fatalf("space %v file %d: %+v on side %d", space, file, r.line, d.side)
				}
				// c and esc leave the cursor and the side where they were.
				at, was := d.cursor, d.side
				press(m, "c")
				screenOf(m)
				press(m, "esc")
				screenOf(m)
				if d.cursor != at || d.side != was {
					t.Fatalf("space %v file %d: after c esc row %d side %d, was %d %d (%+v)", space, file, d.cursor, d.side, at, was, r.line)
				}
			}
		}
	}
}

// | twice leaves one column as it is drawn with | never pressed.
func TestSideAttackOffAgain(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 96, 100, 126, 127, 160, 220} {
		for _, pane := range []bool{false, true} {
			for file := range 9 {
				mk := func() *Model {
					m := diffModel(attackFiles(t), sideAttackThreads()...)
					m.stack = nil
					m.pushView(m.newTabs(tabDiff))
					m.fseen.marks = map[[32]byte][32]byte{}
					m.width, m.height, m.convPane = w, 60, pane
					m.gotoFile(file)
					return m
				}
				a, b := mk(), mk()
				screenOf(a)
				screenOf(b)
				press(b, "|")
				screenOf(b)
				press(b, "|")
				a.status, b.status = "", ""
				// (the plan's age is told in words, the same within a test)
				if x, y := screenOf(a), screenOf(b); x != y {
					t.Fatalf("width %d pane %v file %d:\n%s\nafter | twice:\n%s", w, pane, file, x, y)
				}
			}
		}
	}
}
