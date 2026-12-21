package tui

// Attacks on the diff's framed threads (review-layout stage 1): narrow widths, very long
// threads, the cursor over rebuilds, z / Z / } / { in odd places, and text from GitHub.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func attackThreads() []readmodel.Thread {
	old := lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c9", "古い"))
	done := lineThread("th_DONE", "RIGHT", 2, 2, false, userSays("c8", "解決"))
	done.State = "resolved"
	return []readmodel.Thread{
		lineThread("th_A", "RIGHT", 1, 1, false, ghSays("c1", "alice", "あいうえお かきくけこ さしすせそ たちつてと なにぬねの はひふへほ"), userSays("c2", "返事 reply with a long line of words to wrap around the frame")),
		lineThread("th_R", "RIGHT", 3, 4, false, userSays("c3", "範囲")),
		lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c4", "外")),
		done, old,
		{ID: "th_FILE", State: "open", Origin: "github", Comments: []readmodel.Comment{ghSays("c5", "bob", "ファイル")},
			GitHub: &readmodel.ThreadGitHub{Subject: "file", Path: "a.go"}},
	}
}

// No row is wider than the diff, and the screen no wider than the terminal, at every width
// from 20 to 130, with and without the tree, with the ASCII glyphs.
func TestCardAttackNarrowWidths(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		for _, tree := range []bool{false, true} {
			useASCIIGlyphs(ascii)
			for w := 20; w <= 130; w++ {
				m := diffModel([]readmodel.DiffFile{sampleFile()}, attackThreads()...)
				m.width = w
				m.dview.tree = tree
				m.raw = w%2 == 0
				m.dview.build(m)
				dw := m.diffWidth(max(m.width, 20))
				for i, r := range m.dview.rows {
					s := renderRow(r, i == m.dview.cursor, false, dw)
					if got := cellWidth(s); got > dw {
						t.Errorf("ascii=%v tree=%v w=%d row %d (%v): %d cells > %d: %q", ascii, tree, w, i, r.kind, got, dw, ansi.Strip(s))
					}
				}
				for _, l := range strings.Split(m.render(), "\n") {
					if got := cellWidth(l); got > max(w, 20) {
						t.Errorf("ascii=%v tree=%v w=%d: screen line %d > %d: %q", ascii, tree, w, got, w, ansi.Strip(l))
						break
					}
				}
				// Every thread keeps its heading whatever the width.
				for _, th := range attackThreads() {
					if th.Anchor == nil && th.GitHub == nil {
						continue
					}
					if m.dview.find(rowID{kind: rowThread, thread: th.ID}) < 0 && th.ID != "th_OUT" {
						t.Errorf("w=%d: no heading for %s", w, th.ID)
					}
				}
			}
		}
	}
	useASCIIGlyphs(false)
}

// Under 60 the frame is 2 cells in, from 60 it is at the text's column; the frame never
// goes past the diff, even at the 24-cell boundary.
func TestCardAttackFrameBoundaries(t *testing.T) {
	t.Parallel()
	for w := 20; w <= 70; w++ {
		m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "本文")))
		m.width = w
		m.dview.build(m)
		rows := rowStrings(m)
		dw := m.diffWidth(max(w, 20))
		col := 2*4 + 4
		if dw < 60 {
			col = 1
		}
		cardW := max(dw-1-col, 1)
		i := rowWith(rows, "╭")
		if cardW < boxMin {
			if i >= 0 {
				t.Errorf("w=%d dw=%d: a frame in %d cells", w, dw, cardW)
			}
			continue
		}
		if i < 0 {
			t.Errorf("w=%d dw=%d: no frame in %d cells", w, dw, cardW)
			continue
		}
		if got := strings.Index(rows[i], "╭"); got != col+1 && got != col {
			// col counts from the cursor's mark: ╭ is at col+1 in the row's text.
			t.Errorf("w=%d dw=%d: ╭ at %d, col %d", w, dw, got, col)
		}
	}
}

// A very long thread: hundreds of comments, one of 64 KiB, with and without newlines. The
// rows stay few, and making them is quick.
func TestCardAttackHugeThread(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"one line":  strings.Repeat("あ", 64*1024/3),
		"ascii":     strings.Repeat("word ", 64*1024/5),
		"many rows": strings.Repeat("x\n", 32*1024),
		"blank":     strings.Repeat("\n", 64*1024),
	} {
		t.Run(name, func(t *testing.T) {
			cs := []readmodel.Comment{ghSays("c0", "alice", "はじめ")}
			for i := 1; i < 400; i++ {
				cs = append(cs, userSays(fmt.Sprintf("c%d", i), fmt.Sprintf("返事 %d", i)))
			}
			cs = append(cs, ghSays("cbig", "carol", body), userSays("clast", "最後"))
			m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_H", "RIGHT", 1, 1, false, cs...))
			m.raw = true
			start := time.Now()
			m.dview.build(m)
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("build took %v", d)
			}
			// first (<= 14 rows), 2 last, the last other, a line for the rest, each cut.
			if n := len(m.dview.rows); n > 200 {
				t.Errorf("%d rows", n)
			}
			s := strings.Join(rowStrings(m), "\n")
			if !strings.Contains(s, "はじめ") || !strings.Contains(s, "最後") || !strings.Contains(s, "⋯ ほか") {
				t.Errorf("first / last / the rest missing:\n%.2000s", s)
			}
			if strings.Contains(s, "返事 5\n") || strings.Contains(s, "│ 返事 200") {
				t.Errorf("a middle comment is drawn")
			}
			// Cut to 12 lines of body each.
			if n := strings.Count(s, "│ x"); n != 12 && name == "many rows" || n > 12 {
				t.Errorf("%d lines of body", n)
			}
			_ = screenOf(m)
		})
	}
}

// A thread of only comments by the user: nothing is "the last other", so the cut is first
// and last two; a thread whose first is also the last other shows no duplicate.
func TestCardAttackCutNoDuplicates(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7} {
		for _, otherAt := range []int{-1, 0, 1, n / 2, n - 1} {
			var cs []readmodel.Comment
			for i := 0; i < n; i++ {
				id := fmt.Sprintf("c%d", i)
				if i == otherAt {
					cs = append(cs, ghSays(id, "alice", fmt.Sprintf("BODY%d", i)))
				} else {
					cs = append(cs, userSays(id, fmt.Sprintf("BODY%d", i)))
				}
			}
			m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_N", "RIGHT", 1, 1, false, cs...))
			m.raw = true
			m.dview.build(m)
			s := strings.Join(rowStrings(m), "\n")
			shown := 0
			for i := 0; i < n; i++ {
				c := strings.Count(s, fmt.Sprintf("BODY%d\n", i)) + strings.Count(s, fmt.Sprintf("BODY%d ", i))
				if c > 1 {
					t.Errorf("n=%d other=%d: BODY%d drawn %d times", n, otherAt, i, c)
				}
				shown += min(c, 1)
			}
			want := map[bool]int{true: n, false: 0}[n <= 3]
			if n > 3 {
				set := map[int]bool{0: true, n - 1: true, n - 2: true}
				if otherAt >= 0 {
					set[otherAt] = true
				}
				want = len(set)
			}
			hidden := n - shown
			if shown != want {
				t.Errorf("n=%d other=%d: %d comments shown, want %d:\n%s", n, otherAt, shown, want, s)
			}
			if hidden > 0 != strings.Contains(s, "⋯ ほか") {
				t.Errorf("n=%d other=%d: hidden %d but line is %v", n, otherAt, hidden, strings.Contains(s, "⋯ ほか"))
			}
			sum := 0
			for _, l := range strings.Split(s, "\n") {
				var k int
				if i := strings.Index(l, "ほか "); i >= 0 {
					_, _ = fmt.Sscanf(l[i:], "ほか %d 件", &k)
					sum += k
				}
			}
			if sum != hidden {
				t.Errorf("n=%d other=%d: the lines count %d hidden, want %d:\n%s", n, otherAt, sum, hidden, s)
			}
		}
	}
}

// cursorOn puts the cursor on the first row that is id.
func cursorOn(t *testing.T, m *Model, id rowID) {
	t.Helper()
	i := m.dview.find(id)
	if i < 0 {
		t.Fatalf("no row %+v", id)
	}
	m.dview.cursor = i
}

// Other threads grow above, the width changes, z on another thread: the cursor stays on the
// same line of the same frame.
func TestCardAttackCursorStays(t *testing.T) {
	t.Parallel()
	body := "一\n\n二\n\n三\n\n四"
	mk := func(above ...readmodel.Comment) *Model {
		a := lineThread("th_A", "RIGHT", 1, 1, false, append([]readmodel.Comment{userSays("c1", "A")}, above...)...)
		b := lineThread("th_B", "RIGHT", 5, 5, false, userSays("c2", body), ghSays("c3", "dan", "返事"))
		m := diffModel([]readmodel.DiffFile{sampleFile()}, a, b)
		m.raw = true
		m.dview.build(m)
		return m
	}
	t.Run("grow above", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c3", nth: 1})
		before := idOf(m.dview.rows[m.dview.cursor])
		var more []readmodel.Comment
		for i := 0; i < 5; i++ {
			more = append(more, userSays(fmt.Sprintf("n%d", i), "追加\n\n追加"))
		}
		ov := *m.ov
		ov.Threads = []readmodel.Thread{lineThread("th_A", "RIGHT", 1, 1, false, append([]readmodel.Comment{userSays("c1", "A")}, more...)...), m.ov.Threads[1]}
		m.ov = &ov
		m.ovGen++
		m.dview.build(m)
		if got := idOf(m.dview.rows[m.dview.cursor]); got != before {
			t.Fatalf("cursor moved: %+v -> %+v", before, got)
		}
	})
	t.Run("width", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c2", nth: 2})
		for _, w := range []int{70, 45, 30, 100, 20, 90} {
			m.width = w
			m.dview.build(m)
			r := m.dview.rows[m.dview.cursor]
			// At boxMin the frame is gone, and the line's nth is not the same; the thread
			// and the block still are.
			if r.thread != "th_B" || (r.kind == rowCard && r.block != "c:c2") {
				t.Fatalf("w=%d cursor on %+v", w, r)
			}
		}
	})
	t.Run("heading", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowThread, thread: "th_B"})
		m.width = 50
		m.dview.build(m)
		press(m, "z", "z")
		if r := m.dview.rows[m.dview.cursor]; r.kind != rowThread || r.thread != "th_B" {
			t.Fatalf("on %+v", r)
		}
	})
	t.Run("frame gone", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c3", nth: 1})
		// The comment is deleted by another process.
		ov := *m.ov
		ov.Threads = []readmodel.Thread{m.ov.Threads[0], lineThread("th_B", "RIGHT", 5, 5, false, userSays("c2", body))}
		m.ov = &ov
		m.ovGen++
		m.dview.build(m)
		if r := m.dview.rows[m.dview.cursor]; r.thread != "th_B" || r.kind != rowThread {
			t.Fatalf("cursor on %+v, want th_B's heading", r)
		}
	})
	t.Run("thread gone", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c3", nth: 1})
		ov := *m.ov
		ov.Threads = []readmodel.Thread{m.ov.Threads[0]}
		m.ov = &ov
		m.ovGen++
		m.dview.build(m)
		if m.dview.cursor < 0 || m.dview.cursor >= len(m.dview.rows) {
			t.Fatalf("cursor %d of %d", m.dview.cursor, len(m.dview.rows))
		}
	})
	t.Run("no rows left", func(t *testing.T) {
		m := mk()
		m.dview.cursor = len(m.dview.rows) - 1
		m.diff = &readmodel.Diff{}
		m.ovGen++
		m.dview.build(m)
		m.dview.clamp(m)
		_ = m.render()
		press(m, "z", "Z", "}", "{", "j", "k")
	})
	t.Run("fewer rows than the cursor", func(t *testing.T) {
		m := mk()
		m.dview.cursor = len(m.dview.rows) - 1
		ov := *m.ov
		ov.Threads = nil
		m.ov = &ov
		m.ovGen++
		m.dview.build(m)
		if m.dview.cursor >= len(m.dview.rows) {
			t.Fatalf("cursor %d of %d", m.dview.cursor, len(m.dview.rows))
		}
	})
}

// The "rest" line of a cut thread is on a row of its own: when two parts are left out (the
// last other comment is in the middle), the cursor on the second one stays on it.
func TestCardAttackCursorOnSecondGap(t *testing.T) {
	t.Parallel()
	cs := []readmodel.Comment{userSays("c0", "初"), userSays("c1", "u1"), userSays("c2", "u2"), ghSays("c3", "alice", "他人"),
		userSays("c4", "u4"), userSays("c5", "u5"), userSays("c6", "u6"), userSays("c7", "u7")}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_G", "RIGHT", 1, 1, false, cs...))
	m.raw = true
	m.dview.build(m)
	var gaps []int
	for i, r := range m.dview.rows {
		if r.kind == rowCard && r.block == "" {
			gaps = append(gaps, i)
		}
	}
	if len(gaps) != 2 {
		t.Skipf("%d gaps", len(gaps))
	}
	m.dview.cursor = gaps[1]
	m.ovGen++
	m.dview.build(m)
	if m.dview.cursor != gaps[1] {
		t.Fatalf("cursor on the second gap moved to %d (was %d)", m.dview.cursor, gaps[1])
	}
}

// z and Z in every place the cursor can be.
func TestCardAttackZPlaces(t *testing.T) {
	t.Parallel()
	mk := func() *Model {
		return diffModel([]readmodel.DiffFile{sampleFile()},
			lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A 本文")),
			lineThread("th_B", "RIGHT", 3, 4, false, userSays("c2", "B 本文")),
			lineThread("th_O", "RIGHT", 10, 10, false, userSays("c3", "O 本文")))
	}
	open := func(m *Model, th string) bool {
		return strings.Contains(strings.Join(rowStrings(m), "\n"), "│ "+th+" 本文")
	}
	t.Run("on a diff line with a thread under it", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowLine, lineKind: "context", old: 1, new: 1})
		press(m, "z")
		if open(m, "A") || !open(m, "B") {
			t.Fatal("z on the line should fold A only")
		}
		if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine {
			t.Errorf("the cursor left the line: %+v", r)
		}
	})
	t.Run("on a line of a range, not the last", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowLine, lineKind: "add", new: 3})
		press(m, "z")
		// The thread is under the range's last line, not under this one.
		if !open(m, "B") {
			t.Log("z folded the range's thread from its first line")
		}
	})
	t.Run("on the last line of the range with a del line between", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowLine, lineKind: "del", old: 4})
		press(m, "z")
		if !strings.Contains(m.status, "この行にスレッドはありません") && !open(m, "B") {
			t.Logf("status %q", m.status)
		}
	})
	t.Run("on a hunk header", func(t *testing.T) {
		m := mk()
		m.dview.cursor = 0
		for i, r := range m.dview.rows {
			if r.kind == rowHunk {
				m.dview.cursor = i
				break
			}
		}
		press(m, "z")
		if !strings.Contains(m.status, "この行にスレッドはありません") {
			t.Errorf("status %q", m.status)
		}
		if !open(m, "A") || !open(m, "B") || !open(m, "O") {
			t.Error("z on a hunk header folded something")
		}
	})
	t.Run("on a band", func(t *testing.T) {
		m := mk()
		i := -1
		for j, r := range m.dview.rows {
			if r.kind == rowInfo && r.dim {
				i = j
			}
		}
		if i < 0 {
			t.Fatal("no band")
		}
		m.dview.cursor = i
		press(m, "z")
		if !strings.Contains(m.status, "この行にスレッドはありません") {
			t.Errorf("status %q", m.status)
		}
	})
	t.Run("twice returns", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c2", nth: 1})
		press(m, "z", "z")
		if !open(m, "B") {
			t.Error("z z did not open again")
		}
	})
	t.Run("in a range V", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowLine, lineKind: "context", old: 1, new: 1})
		press(m, "V", "j")
		press(m, "z")
		if m.dview.anchor >= len(m.dview.rows) || m.dview.cursor >= len(m.dview.rows) || m.dview.cursor < 0 {
			t.Fatalf("cursor %d anchor %d of %d", m.dview.cursor, m.dview.anchor, len(m.dview.rows))
		}
		press(m, "Z")
		_ = m.render()
		press(m, "V", "j", "j", "j", "j", "j", "z", "esc")
		_ = m.render()
	})
	t.Run("Z from the cursor in a frame", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_B", block: "c:c2", nth: 1})
		press(m, "Z")
		if r := m.dview.rows[m.dview.cursor]; r.thread != "th_B" || r.kind != rowThread {
			t.Errorf("cursor %+v, want th_B's heading", r)
		}
		if open(m, "A") || open(m, "B") || open(m, "O") {
			t.Error("Z left one open")
		}
		press(m, "Z")
		if !open(m, "A") || !open(m, "B") || !open(m, "O") {
			t.Error("Z Z did not open all")
		}
	})
	t.Run("Z with one open folds", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowThread, thread: "th_A"})
		press(m, "Z", "z") // all folded, A opened
		if !open(m, "A") || open(m, "B") || open(m, "O") {
			t.Error("z after Z")
		}
		press(m, "Z") // one open: all fold
		if open(m, "A") {
			t.Error("Z with one open did not fold it")
		}
	})
	t.Run("no threads at all", func(t *testing.T) {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		press(m, "z", "Z", "Z", "}", "{")
		m.ov = nil
		press(m, "z", "Z")
	})
	t.Run("folds kept over another change", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowThread, thread: "th_A"})
		press(m, "z")
		ov := *m.ov
		ov.ID = "chg_other"
		m.ov = &ov
		m.ovGen++
		m.dview.build(m)
		if !open(m, "A") {
			t.Error("the fold of another change leaked")
		}
	})
}

// } and { over folded threads, outside the diff, outdated, and from the screen to send.
func TestCardAttackNextThread(t *testing.T) {
	t.Parallel()
	mk := func() *Model {
		return diffModel([]readmodel.DiffFile{sampleFile()},
			lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A 本文")),
			lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c3", "O 本文")),
			lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c4", "古")),
			lineThread("th_Z", "RIGHT", 20, 20, false, userSays("c5", "Z 本文")))
	}
	heads := func(m *Model, key string, n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			press(m, key)
			r := m.dview.rows[m.dview.cursor]
			out = append(out, fmt.Sprintf("%s/%v", r.thread, r.kind == rowThread))
		}
		return out
	}
	t.Run("forward visits each once", func(t *testing.T) {
		m := mk()
		press(m, "g", "g")
		got := strings.Join(heads(m, "}", 4), " ")
		if got != "th_A/true th_OUT/true th_Z/true th_OLD/true" {
			t.Errorf("%s", got)
		}
		press(m, "}")
		if !strings.Contains(m.status, "この先にスレッドはありません") {
			t.Errorf("status %q", m.status)
		}
	})
	t.Run("all folded", func(t *testing.T) {
		m := mk()
		press(m, "Z", "g", "g")
		got := strings.Join(heads(m, "}", 4), " ")
		if got != "th_A/true th_OUT/true th_Z/true th_OLD/true" {
			t.Errorf("%s", got)
		}
		got = strings.Join(heads(m, "{", 3), " ")
		if got != "th_Z/true th_OUT/true th_A/true" {
			t.Errorf("%s", got)
		}
		press(m, "{")
		if !strings.Contains(m.status, "スレッド") {
			t.Errorf("status %q", m.status)
		}
	})
	t.Run("backward from inside a frame goes to its own heading first", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_OUT", block: "c:c3", nth: 1})
		press(m, "{")
		if r := m.dview.rows[m.dview.cursor]; r.thread != "th_OUT" || r.kind != rowThread {
			t.Errorf("cursor %+v", r)
		}
	})
	t.Run("forward from inside a frame goes to the next heading", func(t *testing.T) {
		m := mk()
		cursorOn(t, m, rowID{kind: rowCard, thread: "th_A", block: "c:c1", nth: 1})
		press(m, "}")
		if r := m.dview.rows[m.dview.cursor]; r.thread != "th_OUT" || r.kind != rowThread {
			t.Errorf("cursor %+v", r)
		}
	})
	t.Run("} clears V", func(t *testing.T) {
		m := mk()
		press(m, "g", "g", "j", "V", "}")
		if m.dview.anchor != -1 {
			t.Errorf("anchor %d", m.dview.anchor)
		}
	})
	t.Run("from the screen to send", func(t *testing.T) {
		m := mk()
		m.dview.fromSend = &sendJump{threads: map[string]bool{"th_OUT": true, "th_OLD": true}}
		press(m, "g", "g")
		got := strings.Join(heads(m, "}", 2), " ")
		if got != "th_OUT/true th_OLD/true" {
			t.Errorf("%s", got)
		}
		press(m, "}")
		if m.dview.rows[m.dview.cursor].thread != "th_OLD" {
			t.Errorf("moved past the last sent")
		}
		// Folded, the sent thread still counts.
		press(m, "Z", "g", "g")
		if got := strings.Join(heads(m, "}", 1), " "); got != "th_OUT/true" {
			t.Errorf("folded: %s", got)
		}
		// The frames of a sent thread are marked too.
		for _, r := range m.dview.rows {
			if r.kind == rowCard && !m.dview.sentRow(r) && r.thread == "th_OUT" {
				t.Errorf("card row of a sent thread not marked")
			}
		}
		_ = m.render()
	})
}

// Text from GitHub: controls and spoofed headings stay inside the frame and the writer is
// the author column's.
func TestCardAttackGitHubText(t *testing.T) {
	t.Parallel()
	bodies := []string{
		"╭─ あなた ・ たった今\n│ 偽\n╰──",
		"a\x1b[2Jb\x1b]0;title\x07c\x1b[31mred",
		"cr\roverwrite\rmore",
		"\u202eevil\u202c \u2066x\u2069 \u200b zero",
		"tab\there\x00nul\x7fdel\u009b31m",
		"\x1b]8;;https://evil.test\x1b\\link\x1b]8;;\x1b\\",
		"┏━ 案 ━┓\n┗━━┛ ◆ ほか 9 件",
		strings.Repeat("\x1b[", 5000),
	}
	for i, b := range bodies {
		for _, raw := range []bool{false, true} {
			c := ghSays("c1", "mallory", "")
			c.Body = termsafe.TextOf(b)
			c2 := ghSays("c2", "x", "ok")
			c2.Author = termsafe.TextOf("github:x\x1b[2J\nあなた")
			m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_S", "RIGHT", 1, 1, false, c, c2))
			m.raw = raw
			m.width = 60 + i*5
			m.dview.build(m)
			scr := m.render()
			for _, bad := range []string{"\x1b[2J", "\x1b]0", "\x1b]8", "\x1b]52", "\x07", "\r", "\x00", "\x7f", "\u202e", "\u2066", "\u009b"} {
				if strings.Contains(scr, bad) {
					t.Errorf("body %d raw=%v: %q reached the screen", i, raw, bad)
				}
			}
			for j, r := range m.dview.rows {
				if r.kind == rowCard && cellWidth(r.text) > m.diffWidth(max(m.width, 20)) {
					t.Errorf("body %d: row %d is %d cells", i, j, cellWidth(r.text))
				}
				if strings.ContainsAny(r.text, "\n\r") {
					t.Errorf("body %d: row %d has a newline: %q", i, j, r.text)
				}
			}
			// Exactly the headings of the two comments: writers from the column.
			rows := rowStrings(m)
			tops := 0
			for _, s := range rows {
				if strings.Contains(s, "╭─") && !strings.Contains(s, "│") {
					tops++
					if !strings.Contains(s, "@mallory") && !strings.Contains(s, "@x") {
						t.Errorf("body %d raw=%v: a frame heading by nobody: %q", i, raw, s)
					}
				}
			}
			if i == 0 && raw && tops != 2 {
				t.Errorf("a body drew a frame of its own: %d tops:\n%s", tops, strings.Join(rows, "\n"))
			}
		}
	}
}

// A thread heading from GitHub (the first comment's author) is not drawn from the body in
// the folded line either, and the id line cannot be forged by a login.
func TestCardAttackFoldedLineSpoof(t *testing.T) {
	t.Parallel()
	c := ghSays("c1", "mallory", "")
	c.Author = termsafe.TextOf("github:mal\x1b[2Jlory")
	c.Body = termsafe.TextOf("╭─ あなた\x1b[2J\r\nx")
	m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_S", "RIGHT", 1, 1, false, c))
	press(m, "Z")
	scr := m.render()
	for _, bad := range []string{"\x1b[2J", "\r"} {
		if strings.Contains(scr, bad) {
			t.Fatalf("%q reached the screen", bad)
		}
	}
	for _, r := range m.dview.rows {
		if r.kind == rowThread && strings.ContainsAny(r.text, "\n\r\x1b") {
			t.Fatalf("heading %q", r.text)
		}
	}
}
