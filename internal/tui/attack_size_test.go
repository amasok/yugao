package tui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func winSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

// fullModel is a model with something on every screen: the list, the overview, the diff
// with threads, long CJK lines and a long code line.
func fullModel() *Model {
	long := strings.Repeat("あいう漢字🙂x", 40)
	f := sampleFile()
	lt := termsafe.Text(long)
	f.Hunks[0].Lines = append(f.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: 6, Text: lt}, readmodel.DiffLine{Kind: "add", New: 7, Text: "\t\ttabbed\t" + lt})
	user := readmodel.Comment{ID: "cm_u", AuthorKind: "user", Author: "user:tui", Body: lt + "\n" + lt}
	agentC := readmodel.Comment{ID: "cm_a", AuthorKind: "agent", Author: "agent:mcp:" + lt, Body: "● あなた\n" + lt}
	m := diffModel([]readmodel.DiffFile{f, {Path: "新しい/" + lt + ".go", OldPath: "old.go", Status: "renamed", Hunks: sampleFile().Hunks}, {Path: "b.bin", Binary: true, Status: "added"}},
		lineThread("th_RIGHT000004", "RIGHT", 3, 4, false, agentC, user),
		lineThread("th_OLD00000009", "RIGHT", 9, 9, true, user),
		readmodel.Thread{ID: "th_WHOLE0000001", State: "open", Comments: []readmodel.Comment{user}},
	)
	m.ov.Title, m.ov.Body, m.ov.LastRoundMessage = lt, lt+"\n"+lt, lt
	m.ov.BaseOID, m.ov.HeadOID = strings.Repeat("a", 40), strings.Repeat("b", 40)
	m.diff.BaseOID, m.diff.HeadOID = m.ov.BaseOID, m.ov.HeadOID // the diff of that head
	m.commits = []readmodel.Commit{{OID: strings.Repeat("c", 40), Subject: lt}}
	m.board = []readmodel.BoardItem{m.ov.BoardItem}
	m.boardOK = true
	m.banner = "エージェントがレビューを頼みました (ラウンド 1) ─ " + long
	return m
}

// Whatever the size of the terminal (even smaller than the screens' minimum), every
// screen draws without a crash and, from the minimum (20 wide), within the width.
func TestSmallTerminals(t *testing.T) { t.Parallel(); smallTerminals(t, false) }

// The frame is as tall as the terminal and no wider (the keys, the banner and the help
// wrap or are cut to fit).
func TestSmallTerminalsFit(t *testing.T) { t.Parallel(); smallTerminals(t, true) }

func smallTerminals(t *testing.T, fit bool) {
	sizes := [][2]int{{0, 0}, {1, 1}, {5, 2}, {20, 6}, {19, 5}, {20, 1}, {21, 7}, {40, 3}, {200, 2}, {3, 100}, {80, 24}, {300, 80}}
	for _, sz := range sizes {
		for _, scr := range []string{"list", "overview", "diff", "files", "threads", "thread"} {
			for _, mode := range []string{"", "help", "confirm", "input", "status", "reply"} {
				name := fmt.Sprintf("%dx%d/%s/%s", sz[0], sz[1], scr, mode)
				func() {
					defer func() {
						if e := recover(); e != nil {
							t.Errorf("%s: panic %v", name, e)
						}
					}()
					m := fullModel()
					m.Update(winSize(sz[0], sz[1]))
					m.stack = []view{&listView{}}
					if scr != "list" {
						m.pushView(m.oview)
					}
					if scr != "list" && scr != "overview" {
						m.pushView(m.dview)
					}
					switch scr {
					case "files":
						m.pushView(&filesView{})
					case "threads":
						m.pushView(&commentsTab{})
					case "thread":
						m.pushView(&threadView{thread: "th_RIGHT000004"})
					}
					m.dview.build(m)
					switch mode {
					case "help":
						m.help = true
					case "confirm":
						m.ask("下書き 1 件を渡します。よろしいですか (y/N)"+strings.Repeat("あ", 50), nil)
					case "input":
						if scr == "diff" {
							cursorTo(m, "1")
							press(m, "c")
						} else {
							m.openWholeComment()
						}
					case "reply":
						if scr == "thread" {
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
					for _, k := range []string{"j", "k", "G", "g", "g", "enter", "ctrl+d", "ctrl+u", "n", "N", "}", "{", "z", "V", "esc", "q"} {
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
	t.Parallel()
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
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	m.gotBoard(nil)
	for _, k := range []string{"j", "k", "enter", "G", "g", "d", "t", "/", "x", "esc", "?", "esc", "ctrl+r", "X", "s", "T", "c", "C"} {
		m.Update(keyMsg(k))
		_ = m.render()
	}
	if !onTop[*listView](m) {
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
	t.Parallel()
	m := fullModel()
	m.stack = []view{&listView{}, newOverviewView(), &threadView{thread: "th_nothere"}}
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

// bigDiffModel is a diff of a file of n lines of text, files-1 more files and threads
// threads on the first file, opened on the first file at 120×40.
func bigDiffModel(n int, text string, files, threads int) *Model {
	lines := make([]readmodel.DiffLine, 0, n)
	for i := 1; i <= n; i++ {
		lines = append(lines, readmodel.DiffLine{Kind: "add", New: i, Text: termsafe.Text(text)})
	}
	fs := []readmodel.DiffFile{{Path: "big.txt", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: n, Lines: lines}}}}
	for i := 0; i < files-1; i++ {
		f := sampleFile()
		f.Path = termsafe.Text(fmt.Sprintf("dir%d/f%d.go", i%50, i))
		fs = append(fs, f)
	}
	var ths []readmodel.Thread
	for i := 0; i < threads; i++ {
		th := lineThread(fmt.Sprintf("th_%012d", i), "RIGHT", i%n+1, i%n+1, false,
			readmodel.Comment{ID: fmt.Sprintf("cm_%d", i), AuthorKind: "agent", Author: "agent:x", Body: "本文\n二行目"})
		th.Anchor.Path, th.Anchor.Current.Path = "big.txt", "big.txt"
		ths = append(ths, th)
	}
	m := diffModel(fs, ths...)
	m.Update(winSize(120, 40))
	press(m, "enter") // opens the big file (folded: over 5,000? 4,999 shows by itself)
	return m
}

// frameCost is what a frame (keys, then drawing) took: its time and the bytes it allocated.
type frameCost struct {
	took  time.Duration
	bytes uint64
}

func drawFrame(m *Model, keys ...string) frameCost {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	press(m, keys...)
	_ = m.render()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return frameCost{took: took, bytes: after.TotalAlloc - before.TotalAlloc}
}

// Drawing a big diff stays quick: 2000 files, and a 4,999-line file of long lines, a
// thread-heavy file. What a frame costs does not grow with the diff: it is measured
// against the same screens of a small diff, drawn frame by frame in turn with the big one
// so that a busy machine (-race, other tests) slows both alike (#43), and in the bytes a
// frame allocates, which the machine does not change. Drawing every line of the big file,
// or every file or thread on a list, costs hundreds of times the small diff's frame.
func TestBigDiffDrawsFast(t *testing.T) {
	big := bigDiffModel(4999, strings.Repeat("長いコード ", 2000), 2001, 2000)
	small := bigDiffModel(50, "長いコード", 11, 10)
	const frames = 40
	// How many times the small diff's frame the big one may take. Today it is 20 to 50 for
	// the big file and 40 to 60 for the overview (which sums up every file and thread), a
	// few for the lists, with -race or not; drawing 10 screens of the big file instead of
	// one makes it about 400.
	const ratio = 200
	for _, sc := range []struct {
		name  string
		stack func(m *Model) []view
		keys  []string
		bytes uint64 // the most a frame of the big diff may allocate: about 8 times today's
	}{
		{"the big file", nil, []string{"j", "j", "ctrl+d"}, 2 << 20},
		// The overview and the file list, with 2,001 files and 2,000 threads.
		{"the overview", func(*Model) []view { return []view{&listView{}, newOverviewView()} }, []string{"j"}, 16 << 20},
		{"the file list", func(m *Model) []view { return []view{&listView{}, newOverviewView(), m.dview, &filesView{}} }, []string{"j"}, 256 << 10},
		// (The boxes on the panel's ground and the frames' colours of #209 add some 20 KB a
		// frame, the small diff's as much as the big one's.)
		{"the thread list", func(*Model) []view { return []view{&listView{}, newOverviewView(), &commentsTab{}} }, []string{"j"}, 320 << 10},
	} {
		if sc.stack != nil {
			big.stack, small.stack = sc.stack(big), sc.stack(small)
		}
		var b, s frameCost
		for i := 0; i < frames; i++ {
			c := drawFrame(big, sc.keys...)
			b.took, b.bytes = b.took+c.took, b.bytes+c.bytes
			c = drawFrame(small, sc.keys...)
			s.took, s.bytes = s.took+c.took, s.bytes+c.bytes
		}
		t.Logf("%s: big %v %d B, small %v %d B a frame", sc.name, b.took/frames, b.bytes/frames, s.took/frames, s.bytes/frames)
		if b.bytes/frames > sc.bytes {
			t.Errorf("a frame of %s allocates %d bytes (at most %d)", sc.name, b.bytes/frames, sc.bytes)
		}
		// (a tenth of a millisecond a frame for the small diff at least: below that the
		// clock is mostly noise)
		if b.took > ratio*max(s.took, frames*time.Millisecond/10) {
			t.Errorf("a frame of %s takes %v, %d times the small diff's %v (at most %d times)",
				sc.name, b.took/frames, b.took/max(s.took, 1), s.took/frames, ratio)
		}
	}
}

// A file of 5,000 lines is shown without asking; one more is folded (design.md 3.3).
func TestLargeBoundary(t *testing.T) {
	t.Parallel()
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
	if m.dview.anchor >= 0 {
		t.Error("a range started on the folded file")
	}
}

// The agent asks for a review after the user's take-back failed: that is the agent's
// request, and the notice shows (the take-back's flag must not outlive its failure).
func TestFailedTakeBackDoesNotHideRequest(t *testing.T) {
	t.Parallel()
	m := fullModel()
	m.ov.Turn, m.ov.State, m.ov.ID = "agent", "open", "chg_x"
	m.stack = []view{&listView{}, newOverviewView()}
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
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	mk := func(id, turn, state string) readmodel.BoardItem {
		return readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: id, Head: termsafe.Text("h-" + id), Base: "main", Turn: turn, State: state, Round: 2}}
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
