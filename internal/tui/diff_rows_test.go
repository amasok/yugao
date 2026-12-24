package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// rowPlan is the diff's rows, one a line, as what each is and where it points: a line by its
// hunk and its number in it (what c, V and the search join on), with the shape of its range's
// bar (|1), a thread's heading by its mark and its indent (@12), a thread's frames as the
// elements they are of with the count of their rows.
func rowPlan(m *Model) string {
	var out []string
	last, n := "", 0
	flush := func() {
		if last != "" {
			out = append(out, fmt.Sprintf("    %s x%d", last, n))
		}
		last, n = "", 0
	}
	for _, r := range m.dview.rows {
		if r.kind == rowCard {
			if id := r.thread + "/" + r.block; r.nth == 0 || last != id {
				flush()
				last = id
			}
			n++
			continue
		}
		flush()
		text := strings.TrimRight(ansi.Strip(r.text), " "+gl().Rule)
		switch r.kind {
		case rowInfo:
			s := "info"
			if r.warn {
				s += " warn"
			}
			if r.dim {
				s += " dim"
			}
			if r.block != "" {
				s += " [" + r.block + "]"
			}
			out = append(out, s+" "+text)
		case rowHunk:
			out = append(out, text)
		case rowLarge:
			out = append(out, "large "+text)
		case rowLine:
			s := fmt.Sprintf("%d:%d %s %d/%d %s", r.hunk, r.lineAt, r.line.Kind, r.line.Old, r.line.New, r.line.Text)
			if r.ranged {
				s += fmt.Sprintf(" |%d", r.rangeShape)
			}
			out = append(out, s)
		case rowThread:
			out = append(out, fmt.Sprintf("  %s %s @%d", string([]rune(text)[:1]), r.thread, r.indent))
		default:
			out = append(out, fmt.Sprintf("kind %d", r.kind))
		}
	}
	flush()
	return strings.Join(out, "\n")
}

// planFile has lines out of the diff before, between and after its two hunks, and sides whose
// numbers part after the first one's lines added.
func planFile() readmodel.DiffFile {
	return readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{
		OldStart: 10, OldLines: 4, NewStart: 10, NewLines: 5,
		Lines: []readmodel.DiffLine{
			{Kind: "context", Old: 10, New: 10, Text: "ten"},
			{Kind: "context", Old: 11, New: 11, Text: "eleven"},
			{Kind: "del", Old: 12, Text: "gone"},
			{Kind: "add", New: 12, Text: "twelve"},
			{Kind: "add", New: 13, Text: "thirteen"},
			{Kind: "context", Old: 13, New: 14, Text: "last"},
		}}, {
		OldStart: 40, OldLines: 1, NewStart: 50, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 40, New: 50, Text: "fifty"}},
	}}}
}

// planThreads are threads at every place build puts one: the file's top, a line of each side,
// some on one line, ranges, the lines out of the hunks, the file's end; and those it does not
// put (on the pull request, its title, another file).
func planThreads() []readmodel.Thread {
	says := func(id string) readmodel.Comment { return userSays("c_"+id, "本文") }
	at := func(id, side string, start, line int) readmodel.Thread {
		return lineThread(id, side, start, line, false, says(id))
	}
	done := at("DONE", "RIGHT", 11, 11)
	done.State = "resolved"
	draft := at("DRAFT", "RIGHT", 13, 14)
	draft.Comments[0].Draft = true
	question := lineThread("ASKED", "RIGHT", 50, 50, false) // (no comment: a talk only)
	question.Question, question.Talk = true, &readmodel.ThreadTalk{Says: 1}
	other := at("OTHER", "RIGHT", 10, 10)
	other.Anchor.Path, other.Anchor.Current.Path = "b.go", "b.go"
	return []readmodel.Thread{
		at("AFTER", "RIGHT", 90, 90),
		at("LEFTCTX", "LEFT", 13, 13),
		at("RIGHTCTX", "RIGHT", 14, 14),
		done,
		at("RANGE", "RIGHT", 12, 13),
		draft, // (over a line of RANGE: the first one's bar)
		at("DEL", "LEFT", 11, 12),
		at("OUT45", "RIGHT", 45, 45),
		at("OUT30", "RIGHT", 30, 30),
		at("OUT30B", "RIGHT", 30, 30),
		at("OUTL30", "LEFT", 30, 30),
		at("OUTL45", "LEFT", 45, 45), // (after the second hunk on its side, OUT45 before it)
		at("BEFORE", "RIGHT", 3, 3),
		question,
		lineThread("OLD", "RIGHT", 9, 9, true, says("OLD")),
		{ID: "FILE", State: "open", Origin: "github", Comments: []readmodel.Comment{ghSays("c_FILE", "bob", "ファイル")},
			GitHub: &readmodel.ThreadGitHub{Subject: "file", Path: "a.go"}},
		{ID: "WIDE", State: "open", Comments: []readmodel.Comment{says("WIDE"), says("WIDE2")}},
		{ID: "TITLE", State: "open", About: &readmodel.ThreadAbout{Part: "title"}, Comments: []readmodel.Comment{says("TITLE")}},
		other,
	}
}

const planAll = `info dim 変更全体のコメント 2 件 ・ 2 で見る
info dim [band:file] ── ファイルへのコメント (1)
  ▾ FILE @12
    FILE/c:c_FILE x3
info dim [band:out:RIGHT:3] ── ⋯ 3 行目 (差分の外)
  ▾ BEFORE @12
    BEFORE/c:c_BEFORE x3
@@ -10,4 +10,5 @@
0:0 context 10/10 ten
0:1 context 11/11 eleven |1
  ▸ DONE @12
0:2 del 12/0 gone |1
  ▾ DEL @12
    DEL/c:c_DEL x3
0:3 add 0/12 twelve |1
0:4 add 0/13 thirteen |1
  ▾ RANGE @12
    RANGE/c:c_RANGE x3
0:5 context 13/14 last |0
  ▾ RIGHTCTX @12
    RIGHTCTX/c:c_RIGHTCTX x3
  ▾ DRAFT @12
    DRAFT/c:c_DRAFT x3
  ▾ LEFTCTX @12
    LEFTCTX/c:c_LEFTCTX x3
info dim [band:out:RIGHT:30] ── ⋯ 30 行目 (差分の外)
  ▾ OUT30 @12
    OUT30/c:c_OUT30 x3
  ▾ OUT30B @12
    OUT30B/c:c_OUT30B x3
info dim [band:out:LEFT:30] ── ⋯ 30 行目 (差分の外)
  ▾ OUTL30 @12
    OUTL30/c:c_OUTL30 x3
info dim [band:out:RIGHT:45] ── ⋯ 45 行目 (差分の外)
  ▾ OUT45 @12
    OUT45/c:c_OUT45 x3
@@ -40,1 +50,1 @@
1:0 context 40/50 fifty
  ▾ ASKED @12
info dim [band:out:LEFT:45] ── ⋯ 45 行目 (差分の外)
  ▾ OUTL45 @12
    OUTL45/c:c_OUTL45 x3
info dim [band:out:RIGHT:90] ── ⋯ 90 行目 (差分の外)
  ▾ AFTER @12
    AFTER/c:c_AFTER x3
info dim [band:outdated] ── 古くなったスレッド (1) ── 今の差分に元の行がありません
  ▸ OLD @12`

// planSince: on the base's side no thread nor bar, and none out of the hunks.
const planSince = `info warn ⚠ 注記
info dim 変更全体のコメント 2 件 ・ 2 で見る
info dim [band:file] ── ファイルへのコメント (1)
  ▾ FILE @12
    FILE/c:c_FILE x3
@@ -10,4 +10,5 @@
0:0 context 10/10 ten
0:1 context 11/11 eleven
  ▸ DONE @12
0:2 del 12/0 gone
0:3 add 0/12 twelve |1
0:4 add 0/13 thirteen |1
  ▾ RANGE @12
    RANGE/c:c_RANGE x3
0:5 context 13/14 last |0
  ▾ RIGHTCTX @12
    RIGHTCTX/c:c_RIGHTCTX x3
  ▾ DRAFT @12
    DRAFT/c:c_DRAFT x3
@@ -40,1 +50,1 @@
1:0 context 40/50 fifty
  ▾ ASKED @12
info dim [band:outdated] ── 古くなったスレッド (1) ── 今の差分に元の行がありません
  ▸ OLD @12`

const planNoThreads = `@@ -10,4 +10,5 @@
0:0 context 10/10 ten
0:1 context 11/11 eleven
0:2 del 12/0 gone
0:3 add 0/12 twelve
0:4 add 0/13 thirteen
0:5 context 13/14 last
@@ -40,1 +50,1 @@
1:0 context 40/50 fifty`

// planNoLines are the line's threads under one band, in the order they came: of a file
// whose lines are not shown.
const planNoLines = `info dim [band:lines] ── ファイルへのコメント (15)
  ▾ AFTER @12
    AFTER/c:c_AFTER x3
  ▾ LEFTCTX @12
    LEFTCTX/c:c_LEFTCTX x3
  ▾ RIGHTCTX @12
    RIGHTCTX/c:c_RIGHTCTX x3
  ▸ DONE @12
  ▾ RANGE @12
    RANGE/c:c_RANGE x3
  ▾ DRAFT @12
    DRAFT/c:c_DRAFT x3
  ▾ DEL @12
    DEL/c:c_DEL x3
  ▾ OUT45 @12
    OUT45/c:c_OUT45 x3
  ▾ OUT30 @12
    OUT30/c:c_OUT30 x3
  ▾ OUT30B @12
    OUT30B/c:c_OUT30B x3
  ▾ OUTL30 @12
    OUTL30/c:c_OUTL30 x3
  ▾ OUTL45 @12
    OUTL45/c:c_OUTL45 x3
  ▾ BEFORE @12
    BEFORE/c:c_BEFORE x3
  ▾ ASKED @12
  ▸ OLD @12`

// planFolded is plan with every thread folded.
func planFolded(plan string) string {
	var out []string
	for _, l := range strings.Split(plan, "\n") {
		if !strings.HasPrefix(l, "    ") {
			out = append(out, strings.Replace(l, "▾", "▸", 1))
		}
	}
	return strings.Join(out, "\n")
}

// The rows of the diff: which line, thread, band and note comes after which, and what each
// points at, for the forms of a file and of its range (#350).
func TestDiffRowPlan(t *testing.T) {
	t.Parallel()
	binary := readmodel.DiffFile{Path: "a.go", OldPath: "old.go", Status: "renamed", Binary: true}
	big := planFile()
	big.Marked = true
	for i := range largeLines {
		big.Hunks[1].Lines = append(big.Hunks[1].Lines, readmodel.DiffLine{Kind: "add", New: 51 + i, Text: "x"})
	}
	fixes := func(m *Model) rangeState {
		return rangeState{mode: app.RangeThread, thread: "RANGE", diff: &readmodel.Diff{BaseOID: "1111111111", HeadOID: "2222222222", Files: m.diff.Files}}
	}
	for _, tc := range []struct {
		name  string
		file  readmodel.DiffFile
		setup func(m *Model)
		want  string
	}{
		{"all", planFile(), func(*Model) {}, planAll},
		{"narrow", planFile(), func(m *Model) { m.width = 59 }, strings.ReplaceAll(planAll, "@12", "@1")},
		{"head's lines read", planFile(), func(m *Model) {
			q := &fakeQuery{}
			q.setCode("head/OUT30", originOf(codeLine(29, "before", false), codeLine(30, "thirty", true)))
			q.setCode("head/OUT45", readmodel.OriginCode{Missing: "なし"})
			// (nothing to show of the others)
			for _, id := range []string{"BEFORE", "AFTER"} {
				q.setCode("head/"+id, originOf())
			}
			m.opt.Query = q
			m.dview.built = "" // (made without the Query by diffModel)
			readCodes(m)
		}, strings.NewReplacer(
			"  ▾ OUT30 @", "info dim [band:out:RIGHT:30:code:0]       29   before\ninfo dim [band:out:RIGHT:30:code:1]       30   thirty\n  ▾ OUT30 @",
			"  ▾ OUT45 @", "info dim [band:out:RIGHT:45:code:0]       head の行は読めません (なし)\n  ▾ OUT45 @",
		).Replace(planAll)},
		{"all folded", planFile(), func(m *Model) { press(m, "Z") }, planFolded(planAll)},
		{"since the last hand-off", planFile(), func(m *Model) {
			m.ov.BaseOID = "base"
			m.dview.rng = rangeState{mode: app.RangeSinceReview, diff: &readmodel.Diff{BaseOID: "seen", HeadOID: "head", Note: "注記", Files: m.diff.Files}}
		}, planSince},
		{"fix commits", planFile(), func(m *Model) { m.dview.rng = fixes(m) }, planNoThreads},
		{"fix commits of another's", planFile(), func(m *Model) {
			m.findThread("RANGE").GitHub = &readmodel.ThreadGitHub{Theirs: true}
			m.dview.rng = fixes(m)
		}, "info スレッドを立てた 1111111 から今の head 2222222 まで (このファイルだけ)  (RANGE 本文)\n" +
			"info dim この差分にはコメントを付けられません\n" + planNoThreads},
		{"binary", binary, func(*Model) {}, `info dim 変更全体のコメント 2 件 ・ 2 で見る
info R old.go → a.go
info dim [band:file] ── ファイルへのコメント (1)
  ▾ FILE @12
    FILE/c:c_FILE x3
info バイナリ
` + planNoLines},
		{"big", big, func(*Model) {}, `info dim 変更全体のコメント 2 件 ・ 2 で見る
info warn ⚠ 見えない文字・向きを変える文字・改行などを含む (⟨U+202E⟩ のように見える形で出す)
info dim [band:file] ── ファイルへのコメント (1)
  ▾ FILE @12
    FILE/c:c_FILE x3
large 大きいので畳んだ (5007 行。enter で開く)
` + planNoLines},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := diffModel([]readmodel.DiffFile{tc.file}, planThreads()...)
			tc.setup(m)
			m.dview.build(m)
			if got := rowPlan(m); got != tc.want {
				t.Errorf("rows:\n%s\nwant:\n%s", got, tc.want)
			}
			// What the search joins on is the line drawn, whatever is put between them.
			for i, r := range m.dview.rows {
				if r.kind == rowLine && tc.file.Hunks[r.hunk].Lines[r.lineAt] != r.line {
					t.Errorf("row %d points at %d:%d, not its line", i, r.hunk, r.lineAt)
				}
			}
		})
	}
}

// The matches of the search are marked on their lines with threads put between them.
func TestDiffRowSearchHits(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{planFile()}, planThreads()...)
	search(m, "fifty")
	for i := range m.dview.rows {
		r := m.dview.searchRow(m, i)
		if want := r.kind == rowLine && r.line.Text == "fifty"; (len(r.found) > 0) != want {
			t.Errorf("row %d (%q): %d matches", i, r.line.Text, len(r.found))
		}
	}
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine || r.line.Text != "fifty" {
		t.Errorf("the cursor is on %+v", r)
	}
}

// The start of a range stays on its line when rows are put in and taken out above it, and is
// dropped, saying so, in another file and when the diff is read again.
func TestDiffRowRangeStart(t *testing.T) {
	t.Parallel()
	ranged := func() *Model {
		b := planFile()
		b.Path = "b.go"
		m := diffModel([]readmodel.DiffFile{planFile(), b}, planThreads()...)
		d := m.dview
		d.cursor = d.find(rowID{kind: rowLine, lineKind: "add", new: 12})
		press(m, "V", "j")
		return m
	}
	on := func(t *testing.T, m *Model, anchor, cursor string) {
		t.Helper()
		d := m.dview
		if d.anchor < 0 || d.rows[d.anchor].line.Text.String() != anchor || d.rows[d.cursor].line.Text.String() != cursor {
			t.Fatalf("anchor %d, cursor %d in:\n%s", d.anchor, d.cursor, rowPlan(m))
		}
	}
	m := ranged()
	on(t, m, "twelve", "thirteen")
	was := m.dview.anchor
	m.dview.setOpen(m, "FILE", false)
	m.dview.setOpen(m, "DONE", true)
	m.dview.setOpen(m, "DEL", false)
	m.dview.setOpen(m, "BEFORE", false)
	m.dview.build(m)
	on(t, m, "twelve", "thirteen")
	if m.dview.anchor == was {
		t.Errorf("no row was taken out above the range")
	}

	dropped := func(t *testing.T, m *Model) {
		t.Helper()
		m.dview.build(m)
		if m.dview.anchor != -1 || m.status != tDiffRangeDropped.In(m.lang) {
			t.Errorf("anchor %d, status %q", m.dview.anchor, m.status)
		}
	}
	again := *m.diff
	m.diff = &again
	dropped(t, m)
	m = ranged()
	m.dview.file = 1
	dropped(t, m)
}
