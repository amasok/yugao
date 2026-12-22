package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

const designBase = "# 見出し\n\n変わらない段落。\n\n二つ目の段落。\n\n三つ目の段落。\n\n四つ目の段落。\n\n五つ目の段落。\n"

// designHead adds a paragraph at lines 9 and 10.
const designHead = "# 見出し\n\n変わらない段落。\n\n二つ目の段落。\n\n三つ目の段落。\n\n足した段落の一行目。\n足した段落の二行目。\n\n四つ目の段落。\n\n五つ目の段落。\n"

func newMarkdownFixture(t *testing.T) *fixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("docs/design.md", designBase)
	r.Commit("base")
	r.Feature("feat/x", "docs/design.md", designHead)
	return openFixture(t, r)
}

// spec: 足した段落にコメントする. A comment put on a block in the preview is on the lines
// of the block in the diff (RIGHT), and shows under the same line on the diff screen.
func TestPreviewCommentShowsOnTheDiff(t *testing.T) {
	t.Parallel()
	f := newMarkdownFixture(t)
	ctx := context.Background()
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("M docs/design.md")
	r.key("d")
	r.waitFor("docs/design.md (1/1)")
	r.waitFor("p プレビュー")
	r.key("p")
	r.waitFor("docs/design.md  プレビュー (head ")
	r.waitFor("足した段落の一行目。")

	// A block the diff does not reach takes no line comment.
	r.key("g", "g", "j")
	r.key("c")
	r.waitFor(tPrevNoLineComment.In(i18n.Ja))

	// Blocks: the heading, 変わらない, 二つ目, 三つ目, the added paragraph.
	r.key("j", "j", "j")
	r.key("c")
	r.waitFor("docs/design.md の 9〜10 行 (RIGHT) に付けます")
	r.typeText("ここを直して")
	r.key("ctrl+s")
	r.waitFor("会話に置きました") // (one's own change: a talk with the agent, design-local.md 3 章)
	r.waitFor("ここを直して")

	ths, err := f.tui.Query.Threads(ctx, me, f.change, app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	a := ths[0].Anchor
	if a == nil || a.Path != "docs/design.md" || a.Side != "RIGHT" || a.StartLine != 9 || a.Line != 10 {
		t.Fatalf("anchor = %+v", a)
	}

	r.key("p")
	// The heading of the thread says あなた too, and the preview shows the comment: wait for
	// the comment's frame on the diff, and look at the screen that has it.
	var shown string
	r.waitUntil("the comment's frame on the diff", screenWait, func(s string) bool {
		shown = s
		return strings.Contains(s, "docs/design.md (1/1)") && strings.Contains(s, "╭─ あなた ・ ")
	})
	lines := strings.Split(shown, "\n")
	found := false
	for i, l := range lines {
		if strings.Contains(l, "+ 足した段落の二行目。") {
			found = true
			if i+2 >= len(lines) || !strings.Contains(lines[i+1], "▾ ") || !strings.Contains(lines[i+2], "あなた ・ ") {
				t.Fatalf("the thread is not under line 10 on the diff:\n%s", r.screen())
			}
		}
	}
	if !found {
		t.Fatalf("line 10 is not on the diff:\n%s", r.screen())
	}

	// And a thread put on the diff shows under its block in the preview.
	r.key("p")
	r.waitFor("プレビュー (head ")
	r.waitFor("ここを直して  (1 件)") // (a talk with no comment: its first word, folded)
	lines = strings.Split(r.screen(), "\n")
	found = false
	for i, l := range lines {
		if strings.Contains(l, "足した段落の二行目。") {
			found = true
			if i+1 >= len(lines) || !strings.Contains(lines[i+1], "ここを直して  (1 件)") {
				t.Fatalf("the thread is not under its block in the preview:\n%s", r.screen())
			}
		}
	}
	if !found {
		t.Fatalf("the block is not in the preview:\n%s", r.screen())
	}
}

// A long link definition that 5,000 blocks mention: laying out the preview makes the
// sources (each nearly 64 KiB with the definition) of the blocks near the screen only,
// not 300 MB of them.
func TestPreviewMakesSourcesNearTheScreenOnly(t *testing.T) {
	var b strings.Builder
	b.WriteString("[a]: https://e.example/" + strings.Repeat("u", 60000) + "\n")
	for range 4900 {
		b.WriteString("\n[a]\n")
	}
	doc, err := mdrender.NewDoc([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	m := diffModel([]readmodel.DiffFile{{Path: "a.md", Status: "modified"}})
	m.pview = &previewView{path: "a.md", doc: doc}
	m.pushView(m.pview)
	// The bound is in the CPU time of the process, not on the clock (#149): under
	// go test ./... the other packages' tests take the cores, and the time on the clock
	// grew past it with no more work done. Laying out is work on the processor alone
	// (the drawing goroutine's too), so on one core its CPU time is its time on the clock.
	// The test is not parallel: every goroutine of the process counts.
	start, cpu0 := time.Now(), processCPU()
	for range 5 {
		screenOf(m)
		m.key(keyMsg("G"))
		m.key(keyMsg("ctrl+u"))
	}
	cpu, wall := processCPU()-cpu0, time.Since(start)
	t.Logf("laying out: %v of CPU time, %v on the clock", cpu, wall)
	if cpu > 3*time.Second {
		t.Errorf("laying out took %v of CPU time (%v on the clock)", cpu, wall)
	}
	if n := len(m.pview.src); n > 200 {
		t.Errorf("%d sources made", n)
	}
}

// m in the preview shows the raw lines of the file.
func TestPreviewRawToggle(t *testing.T) {
	t.Parallel()
	f := newMarkdownFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("M docs/design.md")
	r.key("d")
	r.waitFor("p プレビュー")
	r.key("p")
	r.waitFor("足した段落の一行目。")
	r.waitUntil("drawn heading", screenWait, func(s string) bool { return !strings.Contains(s, "# 見出し") && strings.Contains(s, "見出し") })
	r.key("m")
	r.waitFor("# 見出し")
	r.waitFor("┃+ 足した段落の一行目。")
}

// A file that is not Markdown has no preview.
func TestPreviewOnlyForMarkdown(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	if strings.Contains(screenOf(m), "p プレビュー") {
		t.Error("p is offered for a.go")
	}
	m.key(keyMsg("p"))
	if !onTop[*diffView](m) || !strings.Contains(m.status, ".md・.markdown") {
		t.Errorf("p on a.go: screen %T, status %q", m.top(), m.status)
	}
}

func hunkLines(from, to int, kind string, oldFrom int) []readmodel.DiffLine {
	var ls []readmodel.DiffLine
	for n := from; n <= to; n++ {
		l := readmodel.DiffLine{Kind: kind, New: n}
		if kind == "context" {
			l.Old = oldFrom + n - from
		}
		ls = append(ls, l)
	}
	return ls
}

// spec: fenced code の中を変える. Line 12 of a code block at 10-14 changed: the block is
// marked changed and a comment goes on the lines of the hunk inside the block.
func TestPreviewMarksChangedCode(t *testing.T) {
	t.Parallel()
	src := "a\n\nb\n\nc\n\nd\n\ne\n```go\nx\nold\ny\n```\n\nf\n"
	src = strings.Replace(src, "old", "new", 1)
	blocks := mdrender.Blocks([]byte(src))
	var hl []readmodel.DiffLine
	hl = append(hl, hunkLines(9, 11, "context", 9)...)
	hl = append(hl, readmodel.DiffLine{Kind: "del", Old: 12})
	hl = append(hl, readmodel.DiffLine{Kind: "add", New: 12})
	hl = append(hl, hunkLines(13, 15, "context", 13)...)
	f := &readmodel.DiffFile{Path: "a.md", Hunks: []readmodel.DiffHunk{{OldStart: 9, OldLines: 7, NewStart: 9, NewLines: 7, Lines: hl}}}
	marks, runs, _ := previewMarks(blocks, f)
	if len(runs) != 0 {
		t.Errorf("runs = %+v", runs)
	}
	for i, b := range blocks {
		got := marks[i]
		switch {
		case b.StartLine == 10:
			if b.EndLine != 14 || got.mark != markChanged || got.start != 10 || got.line != 14 {
				t.Errorf("code block %+v: %+v", b, got)
			}
		case b.StartLine == 9: // "e": a context line of the hunk
			if got.mark != markNear || got.start != 9 || got.line != 9 {
				t.Errorf("block %+v: %+v", b, got)
			}
		case b.EndLine < 9:
			if got.mark != "" || got.line != 0 {
				t.Errorf("block %+v out of the hunk: %+v", b, got)
			}
		}
	}
}

// spec: 入れ子のリストの項目. Only the item with the changed line is marked.
func TestPreviewMarksNestedListItem(t *testing.T) {
	t.Parallel()
	src := "- a\n  - a1\n  - a2\n- b\n  - b1\n  - b2\n"
	blocks := mdrender.Blocks([]byte(src))
	if len(blocks) != 2 {
		t.Fatalf("blocks = %+v", blocks)
	}
	var hl []readmodel.DiffLine
	hl = append(hl, hunkLines(2, 4, "context", 2)...)
	hl = append(hl, readmodel.DiffLine{Kind: "del", Old: 5}, readmodel.DiffLine{Kind: "add", New: 5})
	hl = append(hl, hunkLines(6, 6, "context", 6)...)
	f := &readmodel.DiffFile{Path: "a.md", Hunks: []readmodel.DiffHunk{{OldStart: 2, OldLines: 5, NewStart: 2, NewLines: 5, Lines: hl}}}
	marks, _, _ := previewMarks(blocks, f)
	// The first item reaches the hunk's context (lines 2 and 3) but has no added line.
	if marks[0].mark != markNear || marks[1].mark != markChanged || marks[1].start != 4 || marks[1].line != 6 {
		t.Errorf("marks = %+v", marks)
	}
}

// Two hunks overlap a block: the one with more added lines takes the comment, the first one
// on a tie.
func TestPreviewPicksTheHunkWithMoreAdds(t *testing.T) {
	t.Parallel()
	blocks := []mdrender.Block{{Kind: mdrender.KindCode, StartLine: 1, EndLine: 30}}
	h1 := readmodel.DiffHunk{NewStart: 2, NewLines: 4, Lines: append(append(hunkLines(2, 3, "context", 2), readmodel.DiffLine{Kind: "add", New: 4}), hunkLines(5, 5, "context", 4)...)}
	h2 := readmodel.DiffHunk{NewStart: 20, NewLines: 5, Lines: append(append(hunkLines(20, 20, "context", 19), readmodel.DiffLine{Kind: "add", New: 21}, readmodel.DiffLine{Kind: "add", New: 22}), hunkLines(23, 24, "context", 20)...)}
	marks, _, _ := previewMarks(blocks, &readmodel.DiffFile{Hunks: []readmodel.DiffHunk{h1, h2}})
	if marks[0].start != 20 || marks[0].line != 24 || marks[0].mark != markAdd {
		t.Errorf("mark = %+v", marks[0])
	}
	h2.Lines = append(append(hunkLines(20, 20, "context", 19), readmodel.DiffLine{Kind: "add", New: 21}), hunkLines(22, 23, "context", 20)...)
	marks, _, _ = previewMarks(blocks, &readmodel.DiffFile{Hunks: []readmodel.DiffHunk{h1, h2}})
	if marks[0].start != 2 || marks[0].line != 5 {
		t.Errorf("tie: mark = %+v", marks[0])
	}
}

// Lines removed with nothing added are a run, after the head's line before them.
func TestPreviewDeletedRun(t *testing.T) {
	t.Parallel()
	blocks := mdrender.Blocks([]byte("a\n\nb\n"))
	hl := []readmodel.DiffLine{{Kind: "context", Old: 1, New: 1}, {Kind: "context", Old: 2, New: 2},
		{Kind: "del", Old: 3}, {Kind: "del", Old: 4}, {Kind: "del", Old: 5}, {Kind: "context", Old: 6, New: 3}}
	marks, runs, left := previewMarks(blocks, &readmodel.DiffFile{Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 6, NewStart: 1, NewLines: 3, Lines: hl}}})
	if len(runs) != 1 || runs[0].after != 2 || runs[0].n != 3 {
		t.Fatalf("runs = %+v", runs)
	}
	if left[4].run != 0 || left[6].run != -1 || left[6].newLine != 3 {
		t.Errorf("left = %+v", left)
	}
	if marks[0].mark != markNear || marks[1].mark != markNear {
		t.Errorf("marks = %+v", marks)
	}
	// The run shows between the two blocks, with a LEFT thread under it.
	m := diffModel([]readmodel.DiffFile{{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 6, NewStart: 1, NewLines: 3, Lines: hl}}}},
		readmodel.Thread{ID: "th_aaaaaaaaaaaaaaaaaaaaaaaaaa", State: "open",
			Anchor:   &readmodel.Anchor{Path: "a.md", Side: "LEFT", StartLine: 4, Line: 4, Current: &readmodel.Position{Path: "a.md", StartLine: 4, Line: 4}},
			Comments: []readmodel.Comment{{ID: "cm_1", Body: "消してよい?", AuthorKind: "user"}}})
	doc, err := mdrender.NewDoc([]byte("a\n\nb\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.pview = &previewView{path: "a.md", doc: doc}
	m.pushView(m.pview)
	scr := screenOf(m)
	ia, irun, ith, ib := strings.Index(scr, "┃  a"), strings.Index(scr, "消えた 3 行"), strings.Index(scr, "消してよい?"), strings.Index(scr, "┃  b")
	if ia < 0 || irun < ia || ith < irun || ib < ith {
		t.Fatalf("order: a %d, run %d, thread %d, b %d:\n%s", ia, irun, ith, ib, scr)
	}
}
