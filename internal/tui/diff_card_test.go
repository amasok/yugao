package tui

// The diff's threads framed under their lines (openspec/changes/archive/2026-12-22-review-layout design-diff.md
// 6 章, stage 1): the frames' place and width, long threads cut, how they fold, the bands,
// and the cursor kept when the rows are made again.

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func userSays(id, body string) readmodel.Comment {
	return readmodel.Comment{ID: id, AuthorKind: "user", Author: "user:tui", Body: termsafe.Text(body)}
}

func ghSays(id, login, body string) readmodel.Comment {
	return readmodel.Comment{ID: id, AuthorKind: "github", Author: termsafe.Text("github:" + login), Body: termsafe.Text(body),
		GitHub: &readmodel.CommentGitHub{}}
}

// rowStrings are the diff's rows drawn at its width, without colors.
func rowStrings(m *Model) []string {
	dw := m.diffWidth(max(m.width, 20))
	out := make([]string, len(m.dview.rows))
	for i, r := range m.dview.rows {
		out[i] = ansi.Strip(renderRow(r, false, false, dw))
	}
	return out
}

// rowWith is the index of the first row that has sub (-1: none).
func rowWith(rows []string, sub string) int {
	for i, r := range rows {
		if strings.Contains(r, sub) {
			return i
		}
	}
	return -1
}

// The frame starts in the column of the line's text (13 from 0, past the mark and the
// numbers), further for numbers of 5 digits, 2 cells in under a width of 60; below a
// frame of boxMin cells no frame is drawn.
func TestCardColumn(t *testing.T) {
	t.Parallel()
	big := readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{
		OldStart: 10000, OldLines: 1, NewStart: 10000, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 10000, New: 10000, Text: "x"}}}}}
	for _, tc := range []struct {
		name  string
		file  readmodel.DiffFile
		line  int
		width int
		col   int // the frame's ╭, -1: no frame
	}{
		{"wide", sampleFile(), 1, 100, 13},
		{"five digits", big, 10000, 100, 15},
		{"under 60", sampleFile(), 1, 59, 2},
		{"too narrow for a frame", sampleFile(), 1, 26, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := diffModel([]readmodel.DiffFile{tc.file}, lineThread("th_A", "RIGHT", tc.line, tc.line, false, userSays("cm_1", "本文")))
			m.width = tc.width
			m.dview.build(m)
			rows := rowStrings(m)
			i := rowWith(rows, "╭")
			if tc.col < 0 {
				if i >= 0 {
					t.Fatalf("a frame narrower than %d:\n%s", boxMin, strings.Join(rows, "\n"))
				}
				if rowWith(rows, "本文") < 0 || rowWith(rows, "▾ th_A") < 0 {
					t.Fatalf("no heading and body:\n%s", strings.Join(rows, "\n"))
				}
				return
			}
			if i < 0 || strings.Index(rows[i], "╭") != tc.col {
				t.Fatalf("frame at %d, want %d:\n%s", strings.Index(rows[max(i, 0)], "╭"), tc.col, strings.Join(rows, "\n"))
			}
			if h := rowWith(rows, "▾"); h < 0 || cellWidth(rows[h][:strings.Index(rows[h], "▾")]) != tc.col {
				t.Fatalf("heading not at %d:\n%s", tc.col, strings.Join(rows, "\n"))
			}
			// The frame fits in the diff.
			if w := m.diffWidth(m.width); cellWidth(rows[i]) > w {
				t.Fatalf("frame %d wide in %d", cellWidth(rows[i]), w)
			}
		})
	}
}

// A range thread has a bar beside its lines' numbers, the frame under its last line.
func TestCardRangeBar(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_R", "RIGHT", 3, 4, false, userSays("cm_1", "範囲")))
	rows := rowStrings(m)
	for _, text := range []string{"three", "four"} {
		if r := rows[rowWith(rows, "+ "+text)]; !strings.Contains(r, gl().RangeBar+"+ "+text) {
			t.Errorf("no bar on %s: %q", text, r)
		}
	}
	for _, text := range []string{"- 3", "   5"} {
		if strings.Contains(rows[rowWith(rows, text)], gl().RangeBar) {
			t.Errorf("a bar out of the range: %q", rows[rowWith(rows, text)])
		}
	}
	if rowWith(rows, "▾ th_R ・ 3〜4 行目") != rowWith(rows, "+ four")+1 {
		t.Fatalf("frame not under the range's last line:\n%s", strings.Join(rows, "\n"))
	}
}

// A long thread under its line: the first comment, the last one by another person, the
// last two, and a line for the rest; a long body cut to 12 lines.
func TestCardLongThread(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("行\n\n", 30)
	th := lineThread("th_L", "RIGHT", 1, 1, false,
		ghSays("c1", "alice", "はじめ"), userSays("c2", "二"), userSays("c3", "三"),
		ghSays("c4", "alice", "最後の指摘"), userSays("c5", "五"), userSays("c6", long))
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.raw = true
	m.dview.build(m)
	s := strings.Join(rowStrings(m), "\n")
	for _, want := range []string{"はじめ", "最後の指摘", "五", "⋯ ほか 2 件 (enter で全部)", "… 続き"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, gone := range []string{"│ 二", "│ 三"} {
		if strings.Contains(s, gone) {
			t.Errorf("%q is not cut away:\n%s", gone, s)
		}
	}
	if n := strings.Count(s, "│ 行"); n > cardBodyLines {
		t.Errorf("%d lines of the long body", n)
	}
	// The thread screen (enter) still has them all.
	press(m, "j", "j", "enter")
	if s := screenOf(m); !strings.Contains(s, "二") {
		t.Fatalf("the thread screen lacks a comment:\n%s", s)
	}
}

// At first: resolved and outdated threads are folded, open ones open; a resolved thread
// with a proposal waiting is open.
func TestCardFirstFolds(t *testing.T) {
	t.Parallel()
	open := lineThread("th_OPEN", "RIGHT", 1, 1, false, userSays("c1", "開いた本文"))
	done := lineThread("th_DONE", "RIGHT", 2, 2, false, userSays("c2", "解決した本文"))
	done.State = "resolved"
	prop := lineThread("th_PROP", "RIGHT", 5, 5, false, userSays("c3", "提案つき"))
	prop.State = "resolved"
	prop.GitHub = &readmodel.ThreadGitHub{Resolved: true}
	prop.Origin = "github"
	prop.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "案の本文", WrittenBy: "agent:mcp:x", AuthorKind: "agent", State: "draft", Proposal: "waiting"}
	old := lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c4", "古い本文"))
	m := diffModel([]readmodel.DiffFile{sampleFile()}, open, done, prop, old)
	s := strings.Join(rowStrings(m), "\n")
	for _, want := range []string{"▾ th_OPEN", "開いた本文", "▸ th_DONE", "▾ th_PROP", "案の本文", "┏", "▸ th_OLD"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// Folded, a thread with a proposal waiting says so.
	press(m, "Z")
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "◆ 案") {
		t.Errorf("no proposal mark folded:\n%s", s)
	}
	for _, gone := range []string{"│ 解決した本文", "│ 古い本文"} {
		if strings.Contains(s, gone) {
			t.Errorf("%q is open:\n%s", gone, s)
		}
	}
}

// Threads on lines outside the hunks go between the hunks before and after them under a
// band naming their line; the whole PR's comments are one line at the top; a file's
// comments open at its top.
func TestCardBands(t *testing.T) {
	t.Parallel()
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	after := lineThread("th_AFT", "RIGHT", 30, 30, false, userSays("c2", "後の本文"))
	wide := readmodel.Thread{ID: "th_WIDE", State: "open", Comments: []readmodel.Comment{userSays("c3", "全体"), userSays("c4", "全体 2")}}
	file := readmodel.Thread{ID: "th_FILE", State: "open", Origin: "github", Comments: []readmodel.Comment{ghSays("c5", "bob", "ファイルの本文")},
		GitHub: &readmodel.ThreadGitHub{Subject: "file", Path: "a.go"}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, out, after, wide, file)
	rows := rowStrings(m)
	s := strings.Join(rows, "\n")
	five, hunk2, twenty := rowWith(rows, "   5"), rowWith(rows, "@@ -20,1"), rowWith(rows, "twenty")
	band := rowWith(rows, "⋯ 10 行目 (差分の外)")
	if band < five || band > hunk2 || rowWith(rows, "▾ th_OUT") != band+1 {
		t.Errorf("the band of line 10 is not between the hunks:\n%s", s)
	}
	if b := rowWith(rows, "⋯ 30 行目 (差分の外)"); b < twenty || rowWith(rows, "外の本文") > hunk2 {
		t.Errorf("the band of line 30 is not after the last hunk:\n%s", s)
	}
	pr := rowWith(rows, "PR 全体のコメント 2 件 ・ 2 で見る")
	fc := rowWith(rows, "ファイルへのコメント (1)")
	if pr < 0 || fc < pr || fc > rowWith(rows, "@@ -1,5") || rowWith(rows, "ファイルの本文") > rowWith(rows, "@@ -1,5") {
		t.Errorf("the whole PR's line and the file's comments are not at the top:\n%s", s)
	}
	if strings.Contains(s, "全体 2") {
		t.Errorf("the whole PR's comments are drawn in the diff:\n%s", s)
	}
	// } stops at each thread, the ones outside the diff included.
	var stops []string
	for range 4 {
		press(m, "}")
		stops = append(stops, m.dview.rows[m.dview.cursor].thread)
	}
	if strings.Join(stops, " ") != "th_FILE th_OUT th_AFT th_AFT" || !strings.Contains(m.status, "この先にスレッドはありません") {
		t.Errorf("} stops %v (%q)", stops, m.status)
	}
	press(m, "{")
	if got := m.dview.rows[m.dview.cursor].thread; got != "th_OUT" {
		t.Errorf("{ to %s", got)
	}
}

// z folds the thread the cursor is in and moves it to the heading; Z folds all when one is
// open, opens all when none is; the folds stay when the file changes and comes back; z on
// a line without a thread says so; } stops on a folded thread.
func TestCardZ(t *testing.T) {
	t.Parallel()
	f2 := readmodel.DiffFile{Path: "b.go", Status: "modified", Hunks: sampleFile().Hunks}
	a := lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A の本文"))
	b := lineThread("th_B", "RIGHT", 5, 5, false, userSays("c2", "B の本文"))
	m := diffModel([]readmodel.DiffFile{sampleFile(), f2}, a, b)
	d := m.dview
	// Into th_A's frame, then z: folded, the cursor on its heading.
	press(m, "j", "j", "j", "j")
	if r := d.rows[d.cursor]; r.kind != rowCard || r.thread != "th_A" {
		t.Fatalf("cursor on %+v", r)
	}
	press(m, "z")
	if r := d.rows[d.cursor]; r.kind != rowThread || r.thread != "th_A" {
		t.Fatalf("z left the cursor on %+v", r)
	}
	s := strings.Join(rowStrings(m), "\n")
	if strings.Contains(s, "│ A の本文") || !strings.Contains(s, "│ B の本文") {
		t.Fatalf("z folded:\n%s", s)
	}
	// The file changes and comes back: still folded.
	press(m, "n", "N")
	if s := strings.Join(rowStrings(m), "\n"); strings.Contains(s, "│ A の本文") {
		t.Fatalf("the fold was forgotten:\n%s", s)
	}
	// z on the folded heading opens it again.
	press(m, "}")
	press(m, "z")
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "│ A の本文") {
		t.Fatalf("z did not open:\n%s", s)
	}
	// Z: one is open, so all fold; again: all open.
	press(m, "Z")
	if s := strings.Join(rowStrings(m), "\n"); strings.Contains(s, "│ A の本文") || strings.Contains(s, "│ B の本文") {
		t.Fatalf("Z did not fold all:\n%s", s)
	}
	press(m, "g", "g", "}", "}")
	if r := d.rows[d.cursor]; r.thread != "th_B" {
		t.Fatalf("} did not stop on a folded thread: %+v", r)
	}
	press(m, "Z")
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "│ A の本文") || !strings.Contains(s, "│ B の本文") {
		t.Fatalf("Z did not open all:\n%s", s)
	}
	// z on a line with no thread under it.
	d.cursor = rowWith(rowStrings(m), "- 3")
	press(m, "z")
	if !strings.Contains(m.status, "この行にスレッドはありません") {
		t.Fatalf("status %q", m.status)
	}
}

// Made again (another process wrote: the overview read again), the cursor stays on the
// same line of the same frame, though rows were added above it.
func TestCardCursorKeptOverReads(t *testing.T) {
	t.Parallel()
	a := lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A"))
	b := lineThread("th_B", "RIGHT", 5, 5, false, userSays("c2", "一\n\n二\n\n三\n\n四"))
	m := diffModel([]readmodel.DiffFile{sampleFile()}, a, b)
	m.raw = true
	m.dview.build(m)
	d := m.dview
	at := -1
	for i, r := range d.rows {
		if r.kind == rowCard && r.thread == "th_B" && r.nth == 3 {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no third line in th_B's frame")
	}
	d.cursor = at
	before := d.rows[at]
	// The other thread gets two more comments.
	ov := *m.ov
	ov.Threads = []readmodel.Thread{
		lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A"), userSays("c5", "足した"), userSays("c6", "また")), b}
	m.ov = &ov
	m.ovGen++
	d.build(m)
	r := d.rows[d.cursor]
	if d.cursor == at || r.kind != rowCard || r.thread != "th_B" || r.block != before.block || r.nth != 3 {
		t.Fatalf("cursor at %d (was %d) on %+v", d.cursor, at, r)
	}
	// j and k do not make the rows again; the frame the cursor is in is marked as drawn.
	built := d.built
	press(m, "j", "k")
	if d.built != built {
		t.Fatal("j/k made the rows again")
	}
	// Its 9 rows (the frame of 7 body lines) have the bar; th_A's frames do not.
	if n := strings.Count(screenOf(m), "││"+gl().Bar+"            "); n != 9 {
		t.Fatalf("%d rows marked:\n%s", n, screenOf(m))
	}
}

// A frame's heading is drawn from the author column: a body that starts like another
// writer's frame stays inside; the controls of a comment do not reach the screen.
func TestCardWriterFromColumn(t *testing.T) {
	t.Parallel()
	c := ghSays("c1", "mallory", "")
	c.Body = termsafe.TextOf("╭─ あなた ・ たった今\nx\x1b[2Jy\x1b]52;c;aGk=\x07z")
	m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_S", "RIGHT", 1, 1, false, c))
	m.raw = true
	m.dview.build(m)
	rows := rowStrings(m)
	top := rowWith(rows, "╭─ ")
	if top < 0 || !strings.Contains(rows[top], "@mallory") {
		t.Fatalf("the frame's heading:\n%s", strings.Join(rows, "\n"))
	}
	if body := rowWith(rows, "あなた ・ たった今"); body <= top || !strings.Contains(rows[body], "│ ╭─ あなた") {
		t.Fatalf("the body left its frame:\n%s", strings.Join(rows, "\n"))
	}
	raw := m.render()
	for _, bad := range []string{"\x1b[2J", "\x1b]52", "\x07"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("%q reached the screen", bad)
		}
	}
}

// The frames draw their comments as Markdown: asked for when the rows are made, drawn by the
// program's command, and the rows made again with the drawing (the markers gone).
func TestCardMarkdownDrawn(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()},
		lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "とても **太い** 字")))
	m.raw = false
	_ = m.render()
	if !m.showsMD() {
		t.Fatal("the diff with frames does not draw Markdown")
	}
	if !drawMD(m) {
		t.Fatal("the frame's Markdown was not drawn")
	}
	s := ansi.Strip(m.render())
	if strings.Contains(s, "**太い**") || !strings.Contains(s, "太い") {
		t.Fatalf("the frame keeps the raw Markdown:\n%s", s)
	}
	// m: raw again.
	m.raw = true
	if s := ansi.Strip(m.render()); !strings.Contains(s, "**太い**") {
		t.Fatalf("raw does not show the markers:\n%s", s)
	}
}

// Z is judged on the threads this file shows: a whole PR's comment left open does not
// make Z fold what is already folded here.
func TestCardZIgnoresPRWide(t *testing.T) {
	t.Parallel()
	a := lineThread("th_A", "RIGHT", 1, 1, false, userSays("c1", "A の本文"))
	a.State = "resolved" // folded at first
	pr := readmodel.Thread{ID: "th_PR", State: "open", Comments: []readmodel.Comment{userSays("c9", "PR 全体")}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, a, pr)
	if s := strings.Join(rowStrings(m), "\n"); strings.Contains(s, "│ A の本文") {
		t.Fatalf("a resolved thread is open at first:\n%s", s)
	}
	press(m, "Z") // none open here: all open
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "│ A の本文") {
		t.Fatalf("the PR-wide thread kept Z folding:\n%s", s)
	}
	press(m, "Z") // A open: all fold
	if s := strings.Join(rowStrings(m), "\n"); strings.Contains(s, "│ A の本文") {
		t.Fatalf("Z did not fold:\n%s", s)
	}
}
