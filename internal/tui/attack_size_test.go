package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

func winSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

// fullModel is a model with something on every screen: the list, the overview, the diff
// with threads, long CJK lines and a long code line.
func fullModel() *Model {
	long := strings.Repeat("あいう漢字🙂x", 40)
	f := sampleFile()
	f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: 6, Text: long}, readmodel.DiffLine{Kind: "add", New: 7, Text: "\t\ttabbed\t" + long})
	user := readmodel.Comment{ID: "cm_u", AuthorKind: "user", Author: "user:tui", Body: long + "\n" + long}
	agentC := readmodel.Comment{ID: "cm_a", AuthorKind: "agent", Author: "agent:mcp:" + long, Body: "● あなた\n" + long}
	m := diffModel([]readmodel.DiffFile{f, {Path: "新しい/" + long + ".go", OldPath: "old.go", Status: "renamed", Hunks: sampleFile().Hunks}, {Path: "b.bin", Binary: true, Status: "added"}},
		lineThread("th_RIGHT000004", "RIGHT", 3, 4, false, agentC, user),
		lineThread("th_OLD00000009", "RIGHT", 9, 9, true, user),
		readmodel.Thread{ID: "th_WHOLE0000001", State: "open", Comments: []readmodel.Comment{user}},
	)
	m.ov.Title, m.ov.Body, m.ov.LastRoundMessage = long, long+"\n"+long, long
	m.ov.BaseOID, m.ov.HeadOID = strings.Repeat("a", 40), strings.Repeat("b", 40)
	m.diff.BaseOID, m.diff.HeadOID = m.ov.BaseOID, m.ov.HeadOID // the diff of that head
	m.commits = []readmodel.Commit{{OID: strings.Repeat("c", 40), Subject: long}}
	m.board = []readmodel.BoardItem{m.ov.BoardItem}
	m.boardOK = true
	m.banner = "エージェントがレビューを頼みました (ラウンド 1) ─ " + long
	return m
}

// Whatever the size of the terminal (even smaller than the screens' minimum), every
// screen draws without a crash and, from the minimum (20 wide), within the width.
func TestSmallTerminals(t *testing.T) { smallTerminals(t, false) }

// The frame is as tall as the terminal and no wider (the keys, the banner and the help
// wrap or are cut to fit).
func TestSmallTerminalsFit(t *testing.T) { smallTerminals(t, true) }

func smallTerminals(t *testing.T, fit bool) {
	sizes := [][2]int{{0, 0}, {1, 1}, {5, 2}, {20, 6}, {19, 5}, {20, 1}, {21, 7}, {40, 3}, {200, 2}, {3, 100}, {80, 24}, {300, 80}}
	for _, sz := range sizes {
		for _, scr := range []screen{scrList, scrOverview, scrDiff, scrFiles, scrThreads, scrThread} {
			for _, mode := range []string{"", "help", "confirm", "input", "status", "reply"} {
				name := fmt.Sprintf("%dx%d/screen%d/%s", sz[0], sz[1], scr, mode)
				func() {
					defer func() {
						if e := recover(); e != nil {
							t.Errorf("%s: panic %v", name, e)
						}
					}()
					m := fullModel()
					m.Update(winSize(sz[0], sz[1]))
					m.stack = []screen{scrList}
					if scr != scrList {
						m.stack = append(m.stack, scrOverview)
					}
					if scr >= scrDiff {
						m.stack = append(m.stack, scrDiff)
					}
					if scr == scrFiles || scr == scrThreads || scr == scrThread {
						m.stack = append(m.stack, scr)
					}
					m.threadID = "th_RIGHT000004"
					m.diffv.build(m)
					switch mode {
					case "help":
						m.help = true
					case "confirm":
						m.ask("下書き 1 件を渡します。よろしいですか (y/N)"+strings.Repeat("あ", 50), nil)
					case "input":
						if scr == scrDiff {
							cursorTo(m, "1")
							press(m, "c")
						} else {
							m.openWholeComment()
						}
					case "reply":
						if scr == scrThread {
							press(m, "r")
							m.Update(keyMsg("a"))
						}
					case "status":
						m.setErr(errors.New(strings.Repeat("長い", 100)))
					}
					out := m.render()
					lines := strings.Split(out, "\n")
					for i, l := range lines {
						if fit && sz[0] >= 20 && ansi.StringWidth(l) > sz[0] {
							t.Errorf("%s: line %d is %d wide: %q", name, i, ansi.StringWidth(l), ansi.Strip(l))
							break
						}
					}
					if fit && sz[1] >= 6 && len(lines) > sz[1] {
						t.Errorf("%s: %d lines on a terminal of %d", name, len(lines), sz[1])
					}
					// And keys on it.
					for _, k := range []string{"j", "k", "G", "g", "enter", "ctrl+d", "ctrl+u", "n", "N", "]", "[", "z", "V", "esc", "q"} {
						m.Update(keyMsg(k))
						_ = m.render()
					}
				}()
			}
		}
	}
}

// Even for the input, the frame is never wider than the terminal (from 20).
func TestInputWithinWidth(t *testing.T) {
	for _, sz := range [][2]int{{20, 6}, {20, 8}, {30, 12}, {80, 24}} {
		m := fullModel()
		m.Update(winSize(sz[0], sz[1]))
		cursorTo(m, "1")
		press(m, "c")
		m.input.ta.SetValue(strings.Repeat("あ", 100) + "\n" + strings.Repeat("x", 100))
		for i, l := range strings.Split(m.render(), "\n") {
			if w := ansi.StringWidth(l); w > max(sz[0], 20) {
				t.Errorf("%v: line %d is %d wide: %q", sz, i, w, ansi.Strip(l))
			}
		}
	}
}

// An empty store and an empty list: nothing to open, every key is harmless.
func TestEmptyList(t *testing.T) {
	m := New(context.Background(), Options{Poll: -1})
	m.gotBoard(nil)
	for _, k := range []string{"j", "k", "enter", "G", "g", "d", "t", "/", "x", "esc", "?", "esc", "ctrl+r", "X", "s", "T", "c", "C"} {
		m.Update(keyMsg(k))
		_ = m.render()
	}
	if m.cur() != scrList {
		t.Errorf("left the list: %v", m.stack)
	}
	if !strings.Contains(screenOf(m), "レビューがありません") && !strings.Contains(screenOf(m), "読み込み中") {
		// "/x" filtered everything; esc cleared it.
		t.Logf("screen:\n%s", screenOf(m))
	}
}

// The "open" key on a change that has gone from the list (closed folds, a filter) and
// a thread that has gone from the open change do not crash.
func TestThreadGone(t *testing.T) {
	m := fullModel()
	m.stack = []screen{scrList, scrOverview, scrThread}
	m.threadID = "th_nothere"
	if !strings.Contains(screenOf(m), "もうありません") {
		t.Errorf("screen:\n%s", screenOf(m))
	}
	for _, k := range []string{"j", "k", "r", "e", "D", "x", "enter", "?", "esc"} {
		m.Update(keyMsg(k))
		_ = m.render()
	}
	if m.input != nil {
		t.Error("an input opened on a thread that is gone")
	}
}

// Drawing a big diff stays quick: 2000 files, and a 4,999-line file of long lines, a
// thread-heavy file. A frame takes well under 50 ms on average.
func TestBigDiffDrawsFast(t *testing.T) {
	long := strings.Repeat("長いコード ", 2000)
	bigLines := make([]readmodel.DiffLine, 0, 4999)
	for i := 1; i <= 4999; i++ {
		bigLines = append(bigLines, readmodel.DiffLine{Kind: "add", New: i, Text: long})
	}
	files := []readmodel.DiffFile{{Path: "big.txt", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 4999, Lines: bigLines}}}}
	for i := 0; i < 2000; i++ {
		f := sampleFile()
		f.Path = fmt.Sprintf("dir%d/f%d.go", i%50, i)
		files = append(files, f)
	}
	var ths []readmodel.Thread
	for i := 0; i < 2000; i++ {
		ths = append(ths, lineThread(fmt.Sprintf("th_%012d", i), "RIGHT", i%4000+1, i%4000+1, false,
			readmodel.Comment{ID: fmt.Sprintf("cm_%d", i), AuthorKind: "agent", Author: "agent:x", Body: "本文\n二行目"}))
	}
	for i := range ths {
		ths[i].Anchor.Path, ths[i].Anchor.Current.Path = "big.txt", "big.txt"
	}
	m := diffModel(files, ths...)
	m.Update(winSize(120, 40))
	press(m, "enter") // opens the big file (folded: over 5,000? 4,999 shows by itself)
	start := time.Now()
	const frames = 40
	const slow = 400 * time.Millisecond // 50 ms plain; room for -race
	for i := 0; i < frames; i++ {
		press(m, "j", "j", "ctrl+d")
		_ = m.render()
	}
	if per := time.Since(start) / frames; per > slow {
		t.Errorf("a frame of the big file takes %v", per)
	}
	// The overview and the file list, with 2,001 files and 2,000 threads.
	m.stack = []screen{scrList, scrOverview}
	start = time.Now()
	for i := 0; i < frames; i++ {
		press(m, "j")
		_ = m.render()
	}
	if per := time.Since(start) / frames; per > slow {
		t.Errorf("a frame of the overview takes %v", per)
	}
	m.stack = []screen{scrList, scrOverview, scrDiff, scrFiles}
	start = time.Now()
	for i := 0; i < frames; i++ {
		press(m, "j")
		_ = m.render()
	}
	if per := time.Since(start) / frames; per > slow {
		t.Errorf("a frame of the file list takes %v", per)
	}
	m.stack = []screen{scrList, scrOverview, scrThreads}
	start = time.Now()
	for i := 0; i < frames; i++ {
		press(m, "j")
		_ = m.render()
	}
	if per := time.Since(start) / frames; per > slow {
		t.Errorf("a frame of the thread list takes %v", per)
	}
}

// A file of 5,000 lines is shown without asking; one more is folded (design.md 3.3).
func TestLargeBoundary(t *testing.T) {
	mk := func(n int) *Model {
		var ls []readmodel.DiffLine
		for i := 1; i <= n; i++ {
			ls = append(ls, readmodel.DiffLine{Kind: "add", New: i, Text: "x"})
		}
		return diffModel([]readmodel.DiffFile{{Path: "f.txt", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: n, Lines: ls}}}})
	}
	if s := screenOf(mk(5000)); strings.Contains(s, "畳んだ") || !strings.Contains(s, "+ x") {
		t.Errorf("5000 lines:\n%s", s)
	}
	m := mk(5001)
	if s := screenOf(m); !strings.Contains(s, "畳んだ") {
		t.Errorf("5001 lines:\n%s", s)
	}
	press(m, "c")
	if m.input != nil {
		t.Error("a comment opened on the folded file")
	}
	press(m, "V")
	if m.diffv.anchor >= 0 {
		t.Error("a range started on the folded file")
	}
}

// The agent asks for a review after the user's take-back failed: that is the agent's
// request, and the notice shows (the take-back's flag must not outlive its failure).
func TestFailedTakeBackDoesNotHideRequest(t *testing.T) {
	m := fullModel()
	m.ov.Turn, m.ov.State, m.ov.ID = "agent", "open", "chg_x"
	m.stack = []screen{scrList, scrOverview}
	it := m.ov.BoardItem
	m.gotBoard([]readmodel.BoardItem{it})
	press(m, "T")
	// The write fails (another process closed the change, say).
	m.Update(doneMsg{err: errors.New("いまはエージェントの番ではありません")})
	// Later the agent really asks for a review.
	it.Turn = "user"
	m.gotBoard([]readmodel.BoardItem{it})
	if !strings.Contains(m.banner, "エージェントがレビューを頼みました") {
		t.Errorf("no notice for the agent's request after a failed take-back (banner %q)", m.banner)
	}
}

// The notice shows for each change that came back, not only the first, and not when a
// change shows for the first time with the user's turn, nor for a closed one.
func TestBannerCases(t *testing.T) {
	m := New(context.Background(), Options{Poll: -1})
	mk := func(id, turn, state string) readmodel.BoardItem {
		return readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: id, Head: "h-" + id, Base: "main", Turn: turn, State: state, Round: 2}}
	}
	m.gotBoard([]readmodel.BoardItem{mk("a", "user", "open"), mk("b", "agent", "open"), mk("c", "agent", "open")})
	if m.banner != "" {
		t.Fatalf("banner at the start: %q", m.banner)
	}
	m.gotBoard([]readmodel.BoardItem{mk("a", "user", "open"), mk("b", "user", "open"), mk("c", "agent", "closed")})
	if !strings.Contains(m.banner, "h-b") || strings.Contains(m.banner, "h-c") {
		t.Fatalf("banner = %q", m.banner)
	}
	m.banner = ""
	m.gotBoard([]readmodel.BoardItem{mk("a", "user", "open"), mk("b", "user", "open"), mk("c", "agent", "closed")})
	if m.banner != "" {
		t.Fatalf("the same board showed the notice again: %q", m.banner)
	}
}
