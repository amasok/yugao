package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The diff of a layer of a stack (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 1 章,
// design-tui.md 5 章, tasks.md 5): the design's three pictures (diff, diff-upper,
// diff-all) on ovStackQuery's stack, #368 on #366 on #364 on main.

// DiffRange is the change's diff from the trunk (the fakes have no other range).
func (q *fakeQuery) DiffRange(_ context.Context, _ actor.Actor, in app.DiffInput) (readmodel.Diff, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(in.Change)
	if err != nil {
		return readmodel.Diff{}, err
	}
	if in.Range != app.RangeTrunk || c.trunk == nil {
		return readmodel.Diff{}, fmt.Errorf("no diff of the range %q in the fakes", in.Range)
	}
	d := *c.trunk
	d.Range, d.HeadOID = app.RangeTrunk, c.ov.HeadOID
	return d, nil
}

// StackMarks are the marks the test set for the range and the file, the asking recorded.
func (q *fakeQuery) StackMarks(_ context.Context, _ actor.Actor, in app.StackMarksInput) (readmodel.StackMarks, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(in.Change)
	if err != nil {
		return readmodel.StackMarks{}, err
	}
	key := in.Range + "/" + in.Path
	c.marksReads = append(c.marksReads, key)
	mk := c.marks[key]
	mk.Range, mk.HeadOID = in.Range, c.ov.HeadOID
	if mk.Lines == nil {
		mk.Lines = map[int]int{}
	}
	return mk, nil
}

func dl(kind string, old, new int, text string) readmodel.DiffLine {
	return readmodel.DiffLine{Kind: kind, Old: old, New: new, Text: termsafe.TextOf(text)}
}

// sortGo366 is sort.go's diff of #366 as the design's picture has it.
func sortGo366() readmodel.DiffFile {
	return readmodel.DiffFile{Path: "sort.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 4, OldLines: 7, NewStart: 4, NewLines: 11,
		Lines: []readmodel.DiffLine{
			dl("context", 4, 4, ""), dl("context", 5, 5, "// byDue sorts tasks by due date."), dl("context", 6, 6, "func byDue(tasks []Task) {"),
			dl("del", 7, 0, "    sort.Slice(tasks, func(i, j int) bool {"), dl("add", 0, 7, "    sort.SliceStable(tasks, func(i, j int) bool {"),
			dl("del", 8, 0, "        return tasks[i].Due.Before(tasks[j].Due)"), dl("add", 0, 8, "        a, b := tasks[i].Due, tasks[j].Due"),
			dl("add", 0, 9, "        if a.IsZero() != b.IsZero() {"), dl("add", 0, 10, "            return !a.IsZero()"),
			dl("add", 0, 11, "        }"), dl("add", 0, 12, "        return a.Before(b)"),
			dl("context", 9, 13, "    })"), dl("context", 10, 14, "}")}}}}
}

// sortGo368 is sort.go's diff of #368, on #366's.
func sortGo368() readmodel.DiffFile {
	return readmodel.DiffFile{Path: "sort.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 4, OldLines: 11, NewStart: 4, NewLines: 9,
		Lines: []readmodel.DiffLine{
			dl("context", 4, 4, ""), dl("context", 5, 5, "// byDue sorts tasks by due date."), dl("context", 6, 6, "func byDue(tasks []Task) {"),
			dl("del", 7, 0, "    sort.SliceStable(tasks, func(i, j int) bool {"), dl("del", 8, 0, "        a, b := tasks[i].Due, tasks[j].Due"),
			dl("add", 0, 7, "    slices.SortStableFunc(tasks, func(x, y Task) int {"), dl("add", 0, 8, "        a, b := x.Due, y.Due"),
			dl("context", 9, 9, "        if a.IsZero() != b.IsZero() {"),
			dl("del", 10, 0, "            return !a.IsZero()"), dl("add", 0, 10, "            return zeroLast(a, b)"),
			dl("context", 11, 11, "        }"),
			dl("del", 12, 0, "        return a.Before(b)"), dl("add", 0, 12, "        return a.Compare(b)"),
			dl("context", 13, 13, "    })"), dl("context", 14, 14, "}")}}}}
}

// sortGoTrunk is sort.go's diff of #366 from main: #364 added the file's function, #366
// rewrote its middle.
func sortGoTrunk() readmodel.DiffFile {
	f := readmodel.DiffFile{Path: "sort.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 14,
		Lines: []readmodel.DiffLine{dl("context", 1, 1, "package tasknote"), dl("context", 2, 2, "")}}}}
	for i, s := range []string{`import "sort"`, "", "// byDue sorts tasks by due date.", "func byDue(tasks []Task) {",
		"    sort.SliceStable(tasks, func(i, j int) bool {", "        a, b := tasks[i].Due, tasks[j].Due", "        if a.IsZero() != b.IsZero() {",
		"            return !a.IsZero()", "        }", "        return a.Before(b)", "    })", "}"} {
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, dl("add", 0, i+3, s))
	}
	f.Hunks[0].Lines = append(f.Hunks[0].Lines, dl("context", 3, 15, "// end"))
	f.Hunks[0].NewLines = 15
	return f
}

func otherFile(path string, layer int) readmodel.DiffFile {
	return readmodel.DiffFile{Path: termsafe.TextOf(path), Status: "modified", Layer: layer, Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
		Lines: []readmodel.DiffLine{dl("del", 1, 0, "old"), dl("add", 0, 1, "new")}}}}
}

// diffStackModel is the design's stack with its diffs, #366 open on its diff's tab, w
// cells wide. The marks are not read yet (pumpMarks).
func diffStackModel(t *testing.T, w int, o ovStackOpt) (*Model, *fakeQuery) {
	t.Helper()
	q := ovStackQuery(t, o)
	for _, c := range q.changes {
		switch c.ov.ID {
		case stk366:
			c.diff.Files = []readmodel.DiffFile{sortGo366(), otherFile("sort_test.go", 0)}
			trunkSort := sortGoTrunk()
			trunkSort.Layer = 2
			c.trunk = &readmodel.Diff{BaseOID: stackOID("0"), FromLayer: 1,
				Files: []readmodel.DiffFile{trunkSort, otherFile("sort_test.go", 2), otherFile("task.go", 1)}}
			c.marks = map[string]readmodel.StackMarks{
				"all/sort.go":   {Lines: map[int]int{7: 3, 8: 3, 12: 3}},
				"trunk/sort.go": {Lines: map[int]int{3: 1, 4: 1, 5: 1, 6: 1, 7: 2, 8: 2, 9: 2, 10: 2, 11: 2, 12: 2, 13: 1, 14: 1}},
			}
			if o.stale {
				c.marks = map[string]readmodel.StackMarks{"all/sort.go": {Shifted: true}, "trunk/sort.go": {Shifted: true}}
			}
		case stk368:
			c.diff.Files = []readmodel.DiffFile{sortGo368(), otherFile("list.go", 0), otherFile("list_test.go", 0)}
		case stk364:
			c.diff.Files = []readmodel.DiffFile{otherFile("task.go", 0), sortGoTrunk()}
		}
	}
	m, _ := navModel(t, q)
	m.width, m.height = w, 30
	navPump(m, m.restore(navPlace{kind: navDiff, change: stk366}))
	m.syncNav()
	if m.changeID != stk366 || m.diffFile() == nil || !onTop[*diffView](m) {
		t.Fatalf("not on #366's diff: %q top %T", m.changeID, m.top())
	}
	return m, q
}

// pumpMarks runs the reads of the marks the screen asks for, as Update starts them.
func pumpMarks(m *Model) {
	for i := 0; i < 5; i++ {
		cmd := m.marksCmd()
		if cmd == nil {
			return
		}
		navPump(m, cmd)
	}
}

// cursorOnLine puts the diff's cursor on the line whose head's number is n (old: the removed
// line of that old number).
func cursorOnLine(t *testing.T, m *Model, n int, old bool) {
	t.Helper()
	m.dview.build(m)
	for i, r := range m.dview.rows {
		if r.kind == rowLine && (old && r.line.Kind == "del" && r.line.Old == n || !old && r.line.Kind != "del" && r.line.New == n) {
			m.dview.cursor = i
			return
		}
	}
	t.Fatalf("no line %d (old %v)", n, old)
}

// treeRowOf is the file tree's row of the file named name in the screen s: from the name
// to the tree's right edge ("" for none).
func treeRowOf(s, name string) string {
	for _, l := range strings.Split(s, "\n") {
		if i := strings.Index(l, name+" "); i >= 0 {
			row, _, _ := strings.Cut(l[i:], "│")
			return strings.TrimSpace(row)
		}
	}
	return ""
}

func cursorLine(m *Model) readmodel.DiffLine {
	d := m.dview
	if d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return readmodel.DiffLine{}
	}
	return d.rows[d.cursor].line
}

func reads(q *fakeQuery, id string) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, _ := q.find(id)
	return append([]string(nil), c.marksReads...)
}

// The design's picture "diff": the range in the heading, ↑ #368 right of the lines the
// layer over changes again, ↑ on the file in the tree, and the line under the diff.
func TestDiffStackLayerOnly(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	// Before the marks are read there are none, and the tree's file has no mark.
	s := screenOf(m)
	if strings.Contains(s, "↑ #368") || strings.Contains(treeRowOf(s, "M sort.go"), "↑") {
		t.Errorf("marks before they are read:\n%s", s)
	}
	pumpMarks(m)
	cursorOnLine(t, m, 7, false)
	s = screenOf(m)
	noLinePast(t, s, 120)
	for _, want := range []string{"範囲: この段だけ (下の #364 から)", "sort.go (1/2)", "J 下の段 ・ K 上の段",
		"7 行目 ・ この行は上の #368 でまた変わる ・ K で #368 の同じ行へ", "R 土台から全部"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for n, marked := range map[string]bool{"sort.SliceStable(tasks": true, "a, b := tasks[i].Due": true, "return a.Before(b)": true,
		"if a.IsZero()": false, "return !a.IsZero()": false, "sort.Slice(tasks": false} {
		l := stackLineWith(s, n)
		if l == "" || strings.HasSuffix(l, "↑ #368") != marked {
			t.Errorf("%q marked = %v, want %v: %q", n, !marked, marked, l)
		}
	}
	if l := treeRowOf(s, "M sort.go"); !strings.HasSuffix(l, "↑") {
		t.Errorf("the tree's file has no ↑: %q", l)
	}
	if l := treeRowOf(s, "M sort_test.go"); l == "" || strings.Contains(l, "↑") {
		t.Errorf("a file not opened is marked: %q", l)
	}
	// Only the file open was asked for.
	if got := reads(q, stk366); len(got) != 1 || got[0] != "all/sort.go" {
		t.Errorf("marks read: %v, want the open file's only", got)
	}
	// A line with no mark has its number only.
	cursorOnLine(t, m, 9, false)
	if s := screenOf(m); !strings.Contains(s, " 9 行目\n") && !strings.Contains(s, " 9 行目 ") || strings.Contains(s, "9 行目 ・ この行は上") {
		t.Errorf("line 9's note:\n%s", s)
	}
	m.lang = i18n.En
	en := screenOf(m)
	noLinePast(t, en, 120)
	for _, want := range []string{"range: this layer only (from #364 below)", "R all from trunk"} {
		if !strings.Contains(en, want) {
			t.Errorf("no %q:\n%s", want, en)
		}
	}
}

// The marks stay when the row is narrow: the line's text is cut, not the mark.
func TestDiffStackMarkKeptWhenNarrow(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 80, ovStackOpt{})
	pumpMarks(m)
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		m.lang = lang
		s := screenOf(m)
		noLinePast(t, s, 80)
		if l := stackLineWith(s, "sort.SliceStable"); !strings.HasSuffix(l, "↑ #368") {
			t.Errorf("the mark was cut at 80 cells: %q\n%s", l, s)
		}
	}
}

// The marks come after the cursor moved: it stays on its line.
func TestDiffStackMarksLateKeepCursor(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	cmd := m.marksCmd()
	if cmd == nil {
		t.Fatal("no read of the marks was started")
	}
	if again := m.marksCmd(); again != nil {
		t.Error("the same marks were asked for twice")
	}
	cursorOnLine(t, m, 10, false)
	at, off := m.dview.cursor, m.dview.off
	msg := cmd()
	typ(m, "j") // (a key while they are read)
	at++
	navPumpMsg(m, msg)
	_ = screenOf(m)
	if m.dview.cursor != at || m.dview.off != off || cursorLine(m).New != 11 {
		t.Errorf("the cursor moved: row %d (line %d), want %d (line 11)", m.dview.cursor, cursorLine(m).New, at)
	}
	if s := screenOf(m); !strings.HasSuffix(stackLineWith(s, "return a.Before(b)"), "↑ #368") {
		t.Errorf("the marks are not shown once read:\n%s", s)
	}
	// Marks read for a file left meanwhile are not put on another.
	m2, _ := diffStackModel(t, 120, ovStackOpt{})
	cmd = m2.marksCmd()
	msg = cmd()
	typ(m2, "n")
	navPumpMsg(m2, msg)
	if s := screenOf(m2); strings.Contains(stackLineWith(s, "+ new"), "↑ #368") || len(m2.dview.marks.got) != 0 {
		t.Errorf("marks of sort.go on sort_test.go:\n%s", s)
	}
}

// navPumpMsg hands msg to the model and runs what it starts.
func navPumpMsg(m *Model, msg any) {
	_, cmd := m.update(msg)
	navPump(m, cmd)
}

// The lower layer changed: no mark, and the heading and the diff's first row say that
// the lower layer's changes may be mixed in.
func TestDiffStackStaleLower(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{stale: true})
	pumpMarks(m)
	s := screenOf(m)
	noLinePast(t, s, 120)
	if !strings.Contains(s, "範囲: この段だけ ・ ⚠ 下の #364 が変わった") {
		t.Errorf("the heading does not warn:\n%s", s)
	}
	if !strings.Contains(s, "⚠ 下の #364 が変わったので、下の変更が混ざることがあります") {
		t.Errorf("the diff does not say what it means:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if strings.HasSuffix(strings.Trim(l, " │"), "↑ #368") {
			t.Errorf("a mark on a shifted layer: %q", l)
		}
	}
	// From the trunk, the layers of the lines are not told either.
	typ(m, "R")
	pumpMarks(m)
	s = screenOf(m)
	if !strings.Contains(s, "段がずれているので") || strings.HasSuffix(stackLineWith(s, `import "sort"`), "#364") {
		t.Errorf("from the trunk of a shifted layer:\n%s", s)
	}
	_ = q
}

// The design's picture "diff-all": R goes to all from the trunk; the heading names the
// layers in it, each added line has its layer, the tree's file of the lower layer alone
// has its number, and comments go on the open layer's lines only.
func TestDiffStackFromTrunk(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	pumpMarks(m)
	typ(m, "R")
	if m.dview.rng.mode != app.RangeTrunk || m.shown() == nil {
		t.Fatalf("R: range %q, diff %v, status %q", m.dview.rng.mode, m.shown() != nil, m.status)
	}
	pumpMarks(m)
	cursorOnLine(t, m, 7, false)
	s := screenOf(m)
	noLinePast(t, s, 120)
	for _, want := range []string{"範囲: [main から全部] #364 + #366 ・ 上の #368 は入らない", "sort.go (1/3)",
		"下の #364 の分も入っています ・ コメントは #366 の行にだけ書けます", "7 行目 ・ #366 で入った行", "R この段だけ"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for text, want := range map[string]string{`import "sort"`: "#364", "func byDue(tasks": "#364", "sort.SliceStable(tasks": "#366",
		"return a.Before(b)": "#366", "    })": "#364"} {
		if l := stackLineWith(s, text); !strings.HasSuffix(l, " "+want) {
			t.Errorf("%q: %q, want its end %s", text, l, want)
		}
	}
	if l := stackLineWith(s, "package tasknote"); l == "" || strings.HasSuffix(l, "#364") || strings.HasSuffix(l, "#366") {
		t.Errorf("a line older than the stack is marked: %q", l)
	}
	if l := treeRowOf(s, "M task.go"); !strings.HasSuffix(l, "#364") {
		t.Errorf("the lower layer's file: %q", l)
	}
	if l := treeRowOf(s, "M sort_test.go"); l == "" || strings.Contains(l, "#36") {
		t.Errorf("this layer's file is marked: %q", l)
	}
	if got := reads(q, stk366); len(got) != 2 || got[1] != "trunk/sort.go" {
		t.Errorf("marks read: %v", got)
	}

	// c: a line of the lower layer is refused and says where to go; a line this layer put
	// opens the input.
	cursorOnLine(t, m, 3, false)
	typ(m, "c")
	if m.input != nil || m.status != "この行は #364 のものです ・ J で #364 へ" {
		t.Errorf("c on #364's line: input %v, status %q", m.input != nil, m.status)
	}
	cursorOnLine(t, m, 1, false)
	typ(m, "c")
	if m.input != nil || m.status != "この行は #366 の差分にないので、コメントを付けられません" {
		t.Errorf("c on a line older than the stack: input %v, status %q", m.input != nil, m.status)
	}
	// Lines 13 and 14 are #364's by their commit, but they are in #366's own diff as
	// context: they take a comment.
	for _, n := range []int{7, 13} {
		cursorOnLine(t, m, n, false)
		typ(m, "c")
		if m.input == nil {
			t.Fatalf("c on line %d: no input, status %q", n, m.status)
		}
		typ(m, "esc")
	}
	// R again: this layer only.
	typ(m, "R")
	if m.inRange() || !strings.Contains(screenOf(m), "範囲: この段だけ (下の #364 から)") {
		t.Errorf("R from the trunk: range %q", m.dview.rng.mode)
	}
}

// A removed line of the diff from the trunk takes no comment (the base's side is the
// trunk's, not the layer's).
func TestDiffStackFromTrunkRemovedLine(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	typ(m, "R", "n")
	if f := m.diffFile(); f == nil || f.Path != "sort_test.go" {
		t.Fatalf("not on sort_test.go: %+v", f)
	}
	cursorOnLine(t, m, 1, true)
	typ(m, "c")
	if m.input != nil || m.status != tDiffTrunkNoRemoved.In(m.lang) {
		t.Errorf("c on a removed line: input %v, status %q", m.input != nil, m.status)
	}
}

// The bottom layer has nothing under it: R does not offer the trunk, and the heading
// names the trunk.
func TestDiffStackBottomLayer(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	typ(m, "J")
	if m.changeID != stk364 {
		t.Fatalf("J: on %q, status %q", m.changeID, m.status)
	}
	if s := screenOf(m); !strings.Contains(s, "範囲: この段だけ (main から)") || strings.Contains(s, "R 土台から全部") {
		t.Errorf("the bottom layer:\n%s", s)
	}
	if m.nextRange() != app.RangeAll {
		t.Errorf("R on the bottom layer goes to %q", m.nextRange())
	}
}

// The design's picture "diff-upper": K goes to the same line of the layer over (the line
// whose old number is this layer's line), and J back to the line it came from.
func TestDiffStackSameLine(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	pumpMarks(m)
	cursorOnLine(t, m, 7, false)
	typ(m, "K")
	if m.changeID != stk368 || !onTop[*diffView](m) {
		t.Fatalf("K: on %q (%T), status %q", m.changeID, m.top(), m.status)
	}
	if f, l := m.diffFile(), cursorLine(m); f == nil || f.Path != "sort.go" || l.Kind != "del" || l.Old != 7 {
		t.Fatalf("K: on %+v of %v, want the removed line 7 of sort.go", l, f)
	}
	s := screenOf(m)
	noLinePast(t, s, 120)
	for _, want := range []string{"範囲: この段だけ (下の #366 から)", "sort.go (1/3)", "元の 7 行目 ・ #366 の 7 行目から来た ・ J か H で戻る"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// Off that line the note is the line's own.
	typ(m, "j")
	if s := screenOf(m); strings.Contains(s, "から来た") {
		t.Errorf("the note stays off the line:\n%s", s)
	}
	// J from a line the layer over added: the lower layer's line nearest before it.
	cursorOnLine(t, m, 10, false)
	typ(m, "J")
	if l := cursorLine(m); m.changeID != stk366 || l.Kind == "del" || l.New != 10 {
		t.Fatalf("J: on %q %+v, want line 10 of #366", m.changeID, l)
	}
	if s := screenOf(m); !strings.Contains(s, "10 行目 ・ #368 の 10 行目から来た ・ K か H で戻る") {
		t.Errorf("no note of where J came from:\n%s", s)
	}
	// H goes back to where J was pressed.
	typ(m, "H")
	if m.changeID != stk368 {
		t.Errorf("H: on %q", m.changeID)
	}
}

// Where there is no line for it: the top of the file; with no such file, the first file
// with the keys on the tree; and layers that moved against each other give no line.
func TestDiffStackNoSameLine(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	// sort_test.go is not in #368's diff.
	typ(m, "n")
	cursorOnLine(t, m, 1, false)
	typ(m, "K")
	if m.changeID != stk368 || m.dview.file != 0 || m.status != "#368 に sort_test.go の変更はありません" || !m.dview.treeFocus {
		t.Errorf("K with no such file: on %q file %d tree %v, status %q", m.changeID, m.dview.file, m.dview.treeFocus, m.status)
	}
	// Line 14 of #368's sort.go is line 14 of #366, in the diff; a line outside #364's
	// hunks is not in its diff.
	m, _ = diffStackModel(t, 120, ovStackOpt{})
	cursorOnLine(t, m, 4, false)
	typ(m, "J")
	if f := m.diffFile(); m.changeID != stk364 || f == nil || f.Path != "sort.go" {
		t.Fatalf("J: on %q %+v, status %q", m.changeID, f, m.status)
	}
	if l := cursorLine(m); l.New != 4 || l.Kind != "add" {
		t.Errorf("J to #364: on %+v, want its line 4", l)
	}
	// Shifted layers: the file's top, and it is said.
	m, _ = diffStackModel(t, 120, ovStackOpt{stale: true})
	cursorOnLine(t, m, 7, false)
	typ(m, "J")
	if f := m.diffFile(); m.changeID != stk364 || f == nil || f.Path != "sort.go" || m.dview.cursor != 0 ||
		m.status != "#364 に対応する行がありません ・ ファイルの先頭です" {
		t.Errorf("J on a shifted layer: on %q %+v row %d, status %q", m.changeID, f, m.dview.cursor, m.status)
	}
}

// baseLine: a head's line outside the hunks is moved by what the hunks before it add.
func TestBaseLine(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	for n, want := range map[int]int{1: 1, 3: 3, 4: 4, 6: 6, 7: 7, 8: 8, 9: 8, 12: 8, 13: 9, 14: 10, 15: 11, 30: 26} {
		if got := m.baseLine("sort.go", n); got != want {
			t.Errorf("line %d of the head is line %d of the base, want %d", n, got, want)
		}
	}
	if got := m.baseLine("untouched.go", 5); got != 5 {
		t.Errorf("a file the change does not touch: %d", got)
	}
}

// The store changed under the screen (the layer over may have a new head, which the
// screen does not know): the marks are read again, those shown staying until they come.
func TestDiffStackMarksReadAgainWhenTheStoreChanges(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	pumpMarks(m)
	if pumpMarks(m); len(reads(q, stk366)) != 1 {
		t.Fatalf("marks read: %v", reads(q, stk366))
	}
	// #368 no longer changes the lines again.
	q.mu.Lock()
	c, _ := q.find(stk366)
	c.marks = map[string]readmodel.StackMarks{}
	q.mu.Unlock()
	m.dvKnown = true
	navPumpMsg(m, dvMsg{v: m.dv + 1})
	if s := screenOf(m); !strings.HasSuffix(stackLineWith(s, "sort.SliceStable"), "↑ #368") {
		t.Errorf("the marks went before the new ones came:\n%s", s)
	}
	cmd := m.marksCmd()
	if cmd == nil {
		t.Fatal("the marks are not read again after the store changed")
	}
	navPump(m, cmd)
	if s := screenOf(m); strings.Contains(stackLineWith(s, "sort.SliceStable"), "↑ #368") || strings.Contains(treeRowOf(s, "M sort.go"), "↑") {
		t.Errorf("the old marks stay:\n%s", s)
	}
	if got := reads(q, stk366); len(got) != 2 || m.marksCmd() != nil {
		t.Errorf("marks read: %v, want twice", got)
	}
}

// J on a file the open layer renamed: the layer under has it by its old name, from the
// diff from the trunk too.
func TestDiffStackRenamedFile(t *testing.T) {
	t.Parallel()
	for _, trunk := range []bool{false, true} {
		m, q := diffStackModel(t, 120, ovStackOpt{})
		m.diff.Files[0].OldPath, m.diff.Files[0].Status = "order.go", "renamed"
		for _, c := range q.changes {
			if c.ov.ID == stk364 {
				f := sortGoTrunk()
				f.Path = "order.go"
				c.diff.Files = []readmodel.DiffFile{otherFile("task.go", 0), f}
			}
		}
		if trunk {
			typ(m, "R")
			pumpMarks(m)
		}
		cursorOnLine(t, m, 7, false)
		typ(m, "J")
		if f := m.diffFile(); m.changeID != stk364 || f == nil || f.Path != "order.go" {
			t.Errorf("trunk %v: J on %q %+v, status %q", trunk, m.changeID, f, m.status)
		}
	}
	// K: the file the layer over renamed, before a new file of the old name.
	m, q := diffStackModel(t, 120, ovStackOpt{})
	for _, c := range q.changes {
		if c.ov.ID == stk368 {
			moved := sortGo368()
			moved.Path, moved.OldPath, moved.Status = "order.go", "sort.go", "renamed"
			c.diff.Files = []readmodel.DiffFile{otherFile("sort.go", 0), moved}
		}
	}
	cursorOnLine(t, m, 7, false)
	typ(m, "K")
	if f, l := m.diffFile(), cursorLine(m); m.changeID != stk368 || f == nil || f.Path != "order.go" || l.Old != 7 {
		t.Errorf("K: on %q %+v line %+v, status %q", m.changeID, f, l, m.status)
	}
}

// A line that is not in the diff of the layer J or K goes to: the nearest line of its
// diff before it, and that is said.
func TestDiffStackOutsideHunkLandsBefore(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	for _, c := range q.changes {
		if c.ov.ID == stk368 {
			f := sortGo368()
			f.Hunks = []readmodel.DiffHunk{{OldStart: 4, OldLines: 2, NewStart: 4, NewLines: 2,
				Lines: []readmodel.DiffLine{dl("context", 4, 4, ""), dl("context", 5, 5, "// byDue")}}}
			c.diff.Files = []readmodel.DiffFile{f}
		}
	}
	cursorOnLine(t, m, 13, false)
	typ(m, "K")
	if l := cursorLine(m); m.changeID != stk368 || l.Old != 5 || m.status != "その行は #368 の差分の外です ・ 前のいちばん近い行です" {
		t.Errorf("K: on %q %+v, status %q, want line 5", m.changeID, l, m.status)
	}
	if s := screenOf(m); strings.Contains(s, "から来た") {
		t.Errorf("a line that is not the same says it came from it:\n%s", s)
	}
}

// From the trunk: a range from a lower layer's line to the open layer's is refused for
// the lower layer's line, and a file both layers change has no lower layer's mark.
func TestDiffStackFromTrunkRangeAndSharedFile(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{})
	q.mu.Lock()
	c, _ := q.find(stk366)
	c.trunk.Files[1].Layer = 1 // sort_test.go: its last commit is #364's (a merge of it)
	q.mu.Unlock()
	typ(m, "R")
	pumpMarks(m)
	if l := treeRowOf(screenOf(m), "M sort_test.go"); l == "" || strings.Contains(l, "#364") {
		t.Errorf("a file this layer changes too: %q", l)
	}
	if got := m.trunkRefusal("sort.go", false, 2, 7); got != "この行は #364 のものです ・ J で #364 へ" {
		t.Errorf("a range from #364's line: %q", got)
	}
}

// R works before the layer's own diff is read, and when its read failed: the diff from
// the trunk is drawn and J goes down without it (no lower layer's mark on a file then).
func TestDiffStackFromTrunkWithoutOwnDiff(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	m.diff, m.stats, m.gitKey, m.gitBusy = nil, nil, "", "busy"
	typ(m, "R")
	if m.dview.rng.mode != app.RangeTrunk || m.shown() == nil {
		t.Fatalf("R: range %q, status %q", m.dview.rng.mode, m.status)
	}
	s := screenOf(m)
	if l := treeRowOf(s, "M task.go"); l == "" || strings.Contains(l, "#364") {
		t.Errorf("a lower layer's mark with the layer's own diff unread: %q\n%s", l, s)
	}
	cursorOnLine(t, m, 7, false)
	typ(m, "J")
	if m.changeID != stk364 {
		t.Errorf("J: on %q, status %q", m.changeID, m.status)
	}
}

// TestDiffStackShow prints the three pictures as they are drawn, at 120 and at 80 cells
// (go test -run TestDiffStackShow -v): what the design's pictures are compared with.
func TestDiffStackShow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _ := diffStackModel(t, w, ovStackOpt{})
			m.lang = lang
			pumpMarks(m)
			cursorOnLine(t, m, 7, false)
			s := screenOf(m)
			noLinePast(t, s, w)
			t.Logf("diff, %d cells, %v:\n%s", w, lang, s)
			typ(m, "R")
			pumpMarks(m)
			cursorOnLine(t, m, 7, false)
			s = screenOf(m)
			noLinePast(t, s, w)
			t.Logf("diff-all, %d cells, %v:\n%s", w, lang, s)
			typ(m, "R")
			cursorOnLine(t, m, 7, false)
			typ(m, "K")
			pumpMarks(m)
			s = screenOf(m)
			noLinePast(t, s, w)
			t.Logf("diff-upper, %d cells, %v:\n%s", w, lang, s)
		}
	}
}
