package tui

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/tui/late"
)

var sgrRe = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// assertTermSafe fails when s holds anything but SGR sequences, line breaks and tabs among
// its control characters, or a direction-changing or tag character.
func assertTermSafe(t *testing.T, what, s string) {
	t.Helper()
	s = sgrRe.ReplaceAllString(s, "")
	for _, r := range s {
		bad := (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r <= 0x9f) ||
			(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200e || r == 0x200f || r == 0x061c ||
			(r >= 0xe0000 && r <= 0xe007f)
		if bad {
			t.Fatalf("%s: U+%04X reached the screen:\n%q", what, r, s)
		}
	}
}

const hostile = "# Title\x1b]52;c;ZXZpbA==\x07\n\n" +
	"[label](https://evil.example/\x1b]8;;https://evil2.example\x1b\\x)\n\n" +
	"\x1b[2J\x1b[1;1Hhome \u202eRTL\u2066 \U000E0041tag \u009b31m c1\n\n" +
	"```\n\x1b]0;title\x07code\n```\n\n" +
	"<script>alert(1)</script>\n\n" +
	"[a](https://evil.example/ok) text\n\n" +
	"![img](https://evil.example/i.png \"t\x1b]8;;\")\n\n" +
	"| a | b\x1b[31m |\n|---|---|\n| \x1b]8;;http://x\x07c | d |\n"

func mdFixture(t *testing.T, base, head string) *fixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("docs/d.md", base)
	r.Commit("base")
	r.Feature("feat/x", "docs/d.md", head)
	return openFixture(t, r)
}

// handOff hands the change to the agent (the user's draft), so that the agent may ask for a review.
func handOff(t *testing.T, f *fixture) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Body: "全体への下書き"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
}

// mdThread is lineThread on a.md.
func mdThread(id, side string, start, line int, outdated bool, comments ...readmodel.Comment) readmodel.Thread {
	th := lineThread(id, side, start, line, outdated, comments...)
	th.Anchor.Path = "a.md"
	if th.Anchor.Current != nil {
		th.Anchor.Current.Path = "a.md"
	}
	return th
}

func (r *run) openPreview(path string) {
	r.t.Helper()
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("d")
	r.waitFor(path + " (1/1)")
	r.waitFor("p プレビュー")
	r.key("p")
	r.waitFor(path + "  プレビュー")
}

// What a hostile file holds never reaches the terminal, drawn or raw.
func TestPreviewHostileFile(t *testing.T) {
	t.Parallel()
	f := mdFixture(t, "base\n", hostile)
	r := start(t, f.options())
	r.openPreview("docs/d.md")
	r.waitUntil("drawn", screenWait, func(s string) bool { return strings.Contains(s, "Title") && !strings.Contains(s, "# Title") })
	r.waitFor("⟨https://evil.example/ok⟩")
	assertTermSafe(t, "drawn", r.raw())
	r.settle()
	assertTermSafe(t, "all drawn", r.raw())
	r.key("m")
	r.waitFor("# Title")
	assertTermSafe(t, "raw", r.raw())
	// And the diff screen (p back) with the same file.
	r.key("p")
	r.waitFor("docs/d.md (1/1)")
	assertTermSafe(t, "diff", r.raw())
}

// A hostile summary, description, comment and typed text are cleaned on every screen that draws Markdown.
// On wire: the summary and the description go through the store's own writes and reads.
func TestMarkdownHostileBodies(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	body := hostile
	handOff(t, f)
	if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: body}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, body); err != nil {
		t.Fatal(err)
	}
	title := "t"
	if _, err := f.other.Review.UpdateDescription(ctx, agent, "", f.change, &title, &body); err != nil {
		t.Logf("UpdateDescription: %v", err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	// The overview read (its list of threads shows): t is not taken while it is being read,
	// and on a busy machine it was not yet read when "d 差分" (on the keys' line from the
	// start) showed (#149). Each key below waits for the screen it goes to, not a time.
	r.waitFor("スレッド (")
	assertTermSafe(t, "overview", r.raw())
	r.settle() // the Markdown is drawn off the UI's goroutine
	assertTermSafe(t, "overview drawn", r.raw())
	r.key("m")
	r.settle()
	assertTermSafe(t, "overview raw", r.raw())
	const threadsKeys, threadKeys = "f 絞る  ? すべて", "r 書く"
	r.key("t")
	r.waitFor(threadsKeys)
	for i := 0; i < 2; i++ {
		r.key("enter")
		r.waitFor(threadKeys)
		r.settle()
		assertTermSafe(t, "thread", r.raw())
		r.key("m")
		r.settle()
		assertTermSafe(t, "thread raw", r.raw())
		r.key("m", "q")
		r.waitFor(threadsKeys)
		r.key("j")
	}
	r.key("1") // the overview's tab
	r.waitFor("d 差分")
	r.key("C")
	r.waitFor("全体のコメント")
	r.tm.Send(tea.PasteMsg{Content: hostile})
	r.key("ctrl+p")
	r.waitFor("整形の確認")
	r.settle()
	assertTermSafe(t, "input preview", r.raw())
}

// A file over 1 MiB, over 5,000 blocks, or nested too deep is not previewed.
func TestPreviewTooBig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, head, want string
		wire             bool // the size is git's (cat-file -s): the store and git, not the fake
	}{
		{"1MiB", strings.Repeat("x", 1<<20) + "\n", "プレビューしません", true},
		{"blocks", strings.Repeat("p\n\n", 5001), "プレビューしません", false},
		{"deep", strings.Repeat("> ", 300) + "x\n", "プレビューしません", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opt Options
			if tc.wire {
				opt = mdFixture(t, "base\n", tc.head).options()
			} else {
				q, _ := fakeMD("base\n", tc.head)
				opt = q.options()
			}
			r := start(t, opt)
			r.openPreview("docs/d.md")
			r.waitUntil(tc.want, screenWait, func(s string) bool { return strings.Contains(s, "プレビューしません") })
			r.key("c", "j", "G", "m")
			r.settle()
			if s := r.screen(); !strings.Contains(s, tc.want) {
				t.Errorf("previewed after the keys:\n%s", s)
			}
		})
	}
}

// Just under the limits still previews (the 5,000th block, a file of exactly 1 MiB).
func TestPreviewJustUnderLimits(t *testing.T) {
	t.Parallel()
	q, _ := fakeMD("base\n", strings.Repeat("p\n\n", 4999)+"last block\n")
	r := start(t, q.options())
	r.openPreview("docs/d.md")
	r.waitFor("┃~")
	r.key("G")
	r.waitFor("last block")
	if strings.Contains(r.screen(), "プレビューしません") {
		t.Fatal("refused at 5,000 blocks")
	}
	// The size is git's (cat-file -s): this one is on the store and git.
	exact := strings.Repeat("y", (1<<20)-1) + "\n"
	f2 := mdFixture(t, "base\n", exact)
	r2 := start(t, f2.options())
	r2.openPreview("docs/d.md")
	r2.waitUntil("loaded or refused", screenWait, func(s string) bool {
		return strings.Contains(s, "┃~") || strings.Contains(s, "プレビューしません")
	})
	if strings.Contains(r2.screen(), "プレビューしません") {
		t.Fatal("refused at exactly 1 MiB")
	}
}

// Scrolling a long file and reading it again many times does not leave goroutines behind,
// and the keys keep working.
func TestPreviewNoGoroutineGrowth(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "**block %d** with *some* `markup` and [a link](https://example.com/%d)\n\n", i, i)
	}
	f := mdFixture(t, "base\n", b.String())
	handOff(t, f)
	r := start(t, f.options())
	r.openPreview("docs/d.md")
	r.waitFor("block 0")
	r.settle()
	before := runtime.NumGoroutine()
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		f.repo.Write("docs/d.md", fmt.Sprintf("round %d\n\n", i)+b.String())
		oid := f.repo.Commit("again")
		if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "again"); err != nil {
			t.Fatal(err)
		}
		r.waitFor("(head " + shortOID(oid))
		for k := 0; k < 20; k++ {
			r.key("ctrl+d")
		}
		handOff(t, f)
	}
	r.key("G")
	r.waitFor("block 2999")
	r.key("g", "g")
	r.waitFor("round 3")
	r.settle()
	// The ones that are ending may still be there for a moment; one left behind stays.
	if !await.Poll(func() bool { return runtime.NumGoroutine() <= before+10 }) {
		t.Errorf("goroutines went from %d to %d", before, runtime.NumGoroutine())
	}
}

// A drawing that has not finished does not freeze the keys: the screen answers within a second
// even while a big drawing goes on. The bound stays on the clock (#149): how soon the screen
// answers is what it checks, and the CPU time would not see a key waiting for the drawing.
func TestPreviewStaysResponsive(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, "| a | b | c |\n|---|---|---|\n| %d | %s | z |\n\n", i, strings.Repeat("cell ", 200))
	}
	q, _ := fakeMD("base\n", b.String())
	opt := q.options()
	opt.Markdown = mdrender.New()
	r := start(t, opt)
	r.openPreview("docs/d.md")
	start := time.Now()
	r.key("m")
	r.waitFor("原文で出します")
	if d := time.Since(start); d > slow(2*time.Second) {
		t.Errorf("m took %v", d)
	}
	r.key("m", "G")
	r.waitUntil("moved", slow(3*time.Second), func(s string) bool { return strings.Contains(s, "cell") })
	r.key("q")
	r.waitFor("docs/d.md (1/1)")
}

// A comment put on a block after the head moved is on the new head's lines, and the preview shows the
// new head's text (not the old one).
func TestPreviewHeadMoves(t *testing.T) {
	t.Parallel()
	f := mdFixture(t, "one\n\ntwo\n", "one\n\ntwo\n\nadded\n")
	handOff(t, f)
	ctx := context.Background()
	r := start(t, f.options())
	r.openPreview("docs/d.md")
	r.waitFor("added")
	f.repo.Write("docs/d.md", "NEW HEAD\n\nINTRO\n\none\n\ntwo\n\nadded\n")
	newHead := f.repo.Commit("move")
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "moved"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("(head " + shortOID(newHead))
	r.waitFor("INTRO")
	r.key("G")
	r.key("c")
	r.waitFor("docs/d.md の 9 行 (RIGHT) に付けます")
	r.typeText("新しい head に")
	r.key("ctrl+s")
	r.waitFor("会話に置きました") // (one's own change: a talk with the agent)
	ths, err := f.tui.Query.Threads(ctx, me, f.change, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, th := range ths {
		if a := th.Anchor; a != nil {
			found = true
			if a.Path != "docs/d.md" || a.Line != 9 || a.StartLine != 9 {
				t.Fatalf("anchor = %+v", a)
			}
		}
	}
	if !found {
		t.Fatalf("no line thread: %+v", ths)
	}
}

// A hostile symlink named .md is read as the link's text only.
func TestPreviewSymlinkNotFollowed(t *testing.T) {
	t.Parallel()
	r0 := gitfixture.New(t)
	r0.Write("a.go", "1\n")
	r0.Commit("base")
	r0.Branch("feat/x")
	if err := symlink("/etc/hosts", r0.Dir+"/link.md"); err != nil {
		t.Skip(err)
	}
	r0.Commit("link")
	f := openFixture(t, r0)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("d")
	r.waitFor("p プレビュー")
	r.key("p")
	r.waitFor("/etc/hosts")
	if strings.Contains(r.screen(), "localhost") {
		t.Fatalf("the link was followed:\n%s", r.screen())
	}
}

// loadedPreview is a model on the preview of docs/d.md with the real use cases.
func loadedPreview(t *testing.T, base, head string) *Model {
	t.Helper()
	f := mdFixture(t, base, head)
	m := realModel(t, f)
	cmd := m.openPreview()
	if cmd == nil {
		t.Fatalf("no preview: %q", m.status)
	}
	m.Update(cmd())
	return m
}

// fakePreview is loadedPreview on the fakes (fakeMD): the same model, without git and the
// store (#147 段 6b; TestFakeMatchesWire keeps fakeMD to mdFixture's reads).
func fakePreview(t *testing.T, base, head string) *Model {
	t.Helper()
	m := fakeModel(fakeMD(base, head))
	cmd := m.openPreview()
	if cmd == nil {
		t.Fatalf("no preview: %q", m.status)
	}
	m.Update(cmd())
	return m
}

// previewFiles are the heads of docs/d.md the small screens are tried on (mdFixture's
// base "base\n" is none of their lines).
var previewFiles = map[string]string{"empty": "", "blank": "\n\n\n", "one": "x", "crlf": "a\r\n\r\nb\r\n", "long": strings.Repeat("あ漢🙂", 100) + "\n\n- " + strings.Repeat("y", 300) + "\n"}

// Whatever the width and the height, and whatever the file (empty, blank lines only, one
// block), the preview does not crash on any key.
func TestPreviewSmallAndEmpty(t *testing.T) {
	t.Parallel()
	sizes := [][2]int{{0, 0}, {1, 1}, {5, 2}, {10, 3}, {19, 5}, {20, 6}, {40, 10}, {120, 40}}
	for name, head := range previewFiles {
		for _, sz := range sizes {
			label := fmt.Sprintf("%s/%dx%d", name, sz[0], sz[1])
			func() {
				defer func() {
					if e := recover(); e != nil {
						t.Errorf("%s: panic %v", label, e)
					}
				}()
				m := fakePreview(t, "base\n", head)
				m.Update(winSize(sz[0], sz[1]))
				for _, k := range []string{"j", "k", "g", "g", "G", "ctrl+d", "ctrl+u", "}", "{", "enter", "m", "m", "c", "esc", "C", "esc", "q", "p", "q"} {
					press(m, k)
					_ = screenOf(m)
					if onTop[*previewView](m) || onTop[*diffView](m) {
						continue
					}
					break
				}
			}()
		}
	}
}

// A CRLF file keeps its line numbers (the blocks are on the lines git counts) and shows no \r.
func TestPreviewCRLF(t *testing.T) {
	t.Parallel()
	m := loadedPreview(t, "a\r\n\r\nb\r\n", "a\r\n\r\nb\r\n\r\nc\r\nd\r\n")
	scr := m.render()
	if strings.Contains(scr, "\r") {
		t.Fatalf("a CR reached the screen: %q", scr)
	}
	press(m, "G")
	press(m, "c")
	if m.input == nil || !strings.Contains(m.input.title, "5〜6 行") {
		t.Fatalf("comment target: %+v / %q (want lines 5-6 of the CRLF file)", m.input, m.status)
	}
}

// A file that was only added: every block is marked as added and a comment goes on the
// block's own lines.
func TestPreviewMarksAddedFile(t *testing.T) {
	t.Parallel()
	src := "# a\n\npara one\npara two\n\n- x\n- y\n\n```\ncode\n```\n"
	blocks := mdrender.Blocks([]byte(src))
	var ls []readmodel.DiffLine
	for n := 1; n <= 11; n++ {
		ls = append(ls, readmodel.DiffLine{Kind: "add", New: n})
	}
	f := &readmodel.DiffFile{Path: "a.md", Status: "added", Hunks: []readmodel.DiffHunk{{OldStart: 0, OldLines: 0, NewStart: 1, NewLines: 11, Lines: ls}}}
	marks, runs, _ := previewMarks(blocks, f)
	if len(runs) != 0 {
		t.Errorf("runs = %+v", runs)
	}
	for i, b := range blocks {
		if marks[i].mark != markAdd || marks[i].start != b.StartLine || marks[i].line != b.EndLine {
			t.Errorf("block %+v: %+v", b, marks[i])
		}
	}
}

func previewOf(t *testing.T, src string, f readmodel.DiffFile, ths ...readmodel.Thread) (*Model, string) {
	t.Helper()
	m := diffModel([]readmodel.DiffFile{f}, ths...)
	doc, err := mdrender.NewDoc([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	m.pview = &previewView{path: termsafe.Text(f.Path), doc: doc}
	m.pushView(m.pview)
	return m, screenOf(m)
}

func cmt(body string) readmodel.Comment {
	return readmodel.Comment{ID: "cm_" + body, Body: termsafe.Text(body), AuthorKind: "user"}
}

// Lines removed before the first line of the file show above the first block, and lines
// removed at the end show under the last one.
func TestPreviewRunsAtTopAndEnd(t *testing.T) {
	t.Parallel()
	top := readmodel.DiffFile{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "del", Old: 1}, {Kind: "del", Old: 2}, {Kind: "context", Old: 3, New: 1}}}}}
	_, scr := previewOf(t, "b\n\nc\n", top, mdThread("th_TOP0000000001", "LEFT", 2, 2, false, cmt("上の消した行")))
	ib, irun, ith := strings.Index(scr, "┃  b"), strings.Index(scr, "消えた 2 行"), strings.Index(scr, "上の消した行")
	if irun < 0 || ib < irun || ith < irun || ith > ib {
		t.Errorf("top: run %d thread %d b %d:\n%s", irun, ith, ib, scr)
	}
	end := readmodel.DiffFile{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 2, OldLines: 4, NewStart: 2, NewLines: 2,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 2, New: 2}, {Kind: "context", Old: 3, New: 3}, {Kind: "del", Old: 4}, {Kind: "del", Old: 5}}}}}
	_, scr = previewOf(t, "a\n\nb\n", end, mdThread("th_END00000001", "LEFT", 5, 5, false, cmt("末尾の消した行")))
	ib, irun, ith = strings.Index(scr, "┃  b"), strings.Index(scr, "消えた 2 行"), strings.Index(scr, "末尾の消した行")
	if ib < 0 || irun < ib || ith < irun {
		t.Errorf("end: b %d run %d thread %d:\n%s", ib, irun, ith, scr)
	}
}

// Everything removed (an empty head) shows the run and no crash.
func TestPreviewRunWithoutBlocks(t *testing.T) {
	t.Parallel()
	f := readmodel.DiffFile{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 2, NewStart: 0, NewLines: 0,
		Lines: []readmodel.DiffLine{{Kind: "del", Old: 1}, {Kind: "del", Old: 2}}}}}
	_, scr := previewOf(t, "", f)
	if !strings.Contains(scr, "空のファイルです") || !strings.Contains(scr, "消えた 2 行") {
		t.Errorf("screen:\n%s", scr)
	}
}

// A thread on a blank line between two blocks shows under the block above it; one on a
// line past the end, or at line 0, is in the "not in the diff" group.
func TestPreviewThreadBetweenBlocksAndOutside(t *testing.T) {
	t.Parallel()
	f := readmodel.DiffFile{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 3,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 1, New: 1}, {Kind: "add", New: 2}, {Kind: "context", Old: 2, New: 3}}}}}
	_, scr := previewOf(t, "a\n\nb\n", f,
		mdThread("th_GAP0000000001", "RIGHT", 2, 2, false, cmt("間の空行")),
		mdThread("th_PAST000000001", "RIGHT", 99, 99, false, cmt("範囲の外")),
		mdThread("th_ZERO00000001", "RIGHT", 0, 0, false, cmt("ゼロ行")),
		mdThread("th_OLD0000000001", "RIGHT", 1, 1, true, cmt("古い")))
	ia, ig, ib := strings.Index(scr, "┃  a"), strings.Index(scr, "間の空行"), strings.Index(scr, "┃  b")
	if ia < 0 || ig < ia || ib < ig {
		t.Errorf("gap thread: a %d gap %d b %d:\n%s", ia, ig, ib, scr)
	}
	if g, past := strings.Index(scr, "差分の外の行のスレッド"), strings.Index(scr, "範囲の外"); g < 0 || past < g || past > ia {
		t.Errorf("a thread past the end is not in the lost group: group %d thread %d a %d:\n%s", g, past, ia, scr)
	}
	for _, s := range []string{"範囲の外", "ゼロ行", "古い", "古くなったスレッド", "差分の外の行のスレッド"} {
		if !strings.Contains(scr, s) {
			t.Errorf("%q is not on the screen:\n%s", s, scr)
		}
	}
}

// LEFT thread on a context line moves to the head's line; on a changed run, to the first added line.
func TestPreviewLeftThreads(t *testing.T) {
	t.Parallel()
	f := readmodel.DiffFile{Path: "a.md", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 3,
		Lines: []readmodel.DiffLine{
			{Kind: "context", Old: 1, New: 1},
			{Kind: "context", Old: 2, New: 2},
			{Kind: "del", Old: 3}, {Kind: "del", Old: 4},
			{Kind: "add", New: 3},
			{Kind: "context", Old: 5, New: 4}}}}}
	_, scr := previewOf(t, "a\n\nB\n\nc\n", f,
		mdThread("th_L10000000001", "LEFT", 1, 1, false, cmt("文脈の左")),
		mdThread("th_L20000000001", "LEFT", 4, 4, false, cmt("変えた行の左")))
	ia, i1, ib, i2 := strings.Index(scr, "┃  a"), strings.Index(scr, "文脈の左"), strings.Index(scr, "┃~ B"), strings.Index(scr, "変えた行の左")
	if !(ia >= 0 && ia < i1 && i1 < ib && ib < i2) {
		t.Errorf("order a %d t1 %d B %d t2 %d:\n%s", ia, i1, ib, i2, scr)
	}
}

// A block with no overlap is refused with the message and opens no input.
func TestPreviewCommentRefusals(t *testing.T) {
	t.Parallel()
	m := loadedPreview(t, "one\n\ntwo\n\nthree\n\nfour\n\nfive\n\nsix\n\nseven\n", "one\n\ntwo\n\nthree\n\nfour\n\nfive\n\nsix\n\nseven\n\nadded\n")
	press(m, "g", "g", "c")
	if m.input != nil || !strings.Contains(m.status, "差分と重ならない") {
		t.Fatalf("input %v status %q", m.input, m.status)
	}
	// On a thread row, c does not make a line comment either.
	press(m, "G", "c")
	if m.input == nil {
		t.Fatalf("no input on the added block: %q", m.status)
	}
	if !strings.Contains(m.input.title, "(RIGHT)") {
		t.Errorf("title = %q", m.input.title)
	}
}

// p on a diff of a file that is not Markdown, a deleted one, or one named *.md in uppercase.
func TestPreviewFileKinds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path, status string
		ok           bool
	}{{"a.MD", "modified", true}, {"a.Markdown", "added", true}, {"a.md.txt", "modified", false}, {"md", "modified", false}, {".md", "modified", true}, {"a.md", "deleted", false}} {
		f := readmodel.DiffFile{Path: termsafe.Text(tc.path), Status: tc.status}
		m := diffModel([]readmodel.DiffFile{f})
		cmd := m.openPreview()
		if (cmd != nil) != tc.ok {
			t.Errorf("%s (%s): cmd %v, want ok=%v (%q)", tc.path, tc.status, cmd != nil, tc.ok, m.status)
		}
	}
}

// A preview read at another head than the diff's takes no comment (it would put the old
// file's lines on the new head).
func TestPreviewStaleHeadTakesNoComment(t *testing.T) {
	t.Parallel()
	m := loadedPreview(t, "one\n\ntwo\n", "one\n\ntwo\n\nadded\n")
	m.pview.headOID = strings.Repeat("0", 40)
	m.pview.built = ""
	press(m, "G", "c")
	if m.input != nil {
		t.Fatalf("a comment was opened on a stale preview: %q", m.input.title)
	}
	if !strings.Contains(m.status, "読み直") {
		t.Errorf("status = %q", m.status)
	}
}

// A head that keeps moving makes at most two more reads of the file.
func TestPreviewRereadsAtMostTwice(t *testing.T) {
	t.Parallel()
	m := loadedPreview(t, "one\n", "one\n\ntwo\n")
	p := m.pview
	reads := 0
	for i := 0; i < 6; i++ {
		msg := late.Of(p.ticket(), previewRead{head: strings.Repeat("1", 40), doc: p.doc})
		if cmd := m.gotPreview(msg); cmd != nil {
			reads++
		}
	}
	if reads != 2 {
		t.Errorf("reads = %d, want 2", reads)
	}
}

// A file name with control or direction characters is not read at all (no git call, no
// comment on it).
func TestPreviewRefusesOddNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"a⟨U+001B⟩.md", "a⟨U+202E⟩.md", "a⟨U+000A⟩b.md", "a⟨U+E0041⟩.md"} { // as readmodel shows them
		m := diffModel([]readmodel.DiffFile{{Path: termsafe.Text(name), Status: "modified", PathAltered: true}})
		m.opt.Query = nil // a read would crash: nothing may be read
		func() {
			defer func() {
				if e := recover(); e != nil {
					t.Errorf("%q: read attempted (%v)", name, e)
				}
			}()
			if cmd := m.openPreview(); cmd != nil {
				cmd()
			}
		}()
	}
}

var _ = app.ErrFileTooLarge
