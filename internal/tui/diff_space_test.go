package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The changes of spaces alone hidden (w, diff_space.go).

// DiffSpaces is what anchor.Spaces tells of the change's diff, its lines as they are shown.
func (q *fakeQuery) DiffSpaces(_ context.Context, _ actor.Actor, in app.DiffSpacesInput) (readmodel.DiffSpaces, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c, err := q.find(in.Change)
	if err != nil {
		return readmodel.DiffSpaces{}, err
	}
	c.spaceReads++
	d := c.diff
	base := c.ov.BaseOID
	if in.Range == app.RangeTrunk && c.trunk != nil {
		d, base = *c.trunk, c.trunk.BaseOID
	}
	switch {
	case c.spaceErr != nil:
		return readmodel.DiffSpaces{}, c.spaceErr
	case in.Base != base || in.Head != c.ov.HeadOID:
		return readmodel.DiffSpaces{}, app.ErrChanged
	}
	return readmodel.FromSpaces(anchor.Spaces(anchorFiles(d.Files))), nil
}

// anchorFiles are files as git's diff has them.
func anchorFiles(files []readmodel.DiffFile) []anchor.File {
	out := make([]anchor.File, len(files))
	for i, f := range files {
		out[i] = anchor.File{Path: f.Path.String(), OldPath: f.OldPath.String(), Status: anchor.FileStatus(f.Status), Binary: f.Binary}
		for _, h := range f.Hunks {
			ah := anchor.Hunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines}
			for _, l := range h.Lines {
				kind := anchor.Context
				switch l.Kind {
				case "add":
					kind = anchor.Add
				case "del":
					kind = anchor.Del
				}
				ah.Lines = append(ah.Lines, anchor.Line{Kind: kind, Old: l.Old, New: l.New, Text: l.Text.String()})
			}
			out[i].Hunks = append(out[i].Hunks, ah)
		}
	}
	return out
}

// spaceHunkOf is a hunk from old and new lines starting at the two numbers: " a" is a line of
// both sides, "-a" and "+a" a removed and an added one.
func spaceHunkOf(old, new int, lines ...string) readmodel.DiffHunk {
	h := readmodel.DiffHunk{OldStart: old, NewStart: new}
	for _, s := range lines {
		l := readmodel.DiffLine{Kind: "context", Text: termsafe.Text(s[1:])}
		if s[0] == '-' {
			l.Kind = "del"
		} else if s[0] == '+' {
			l.Kind = "add"
		}
		if l.Kind != "add" {
			l.Old = old + h.OldLines
			h.OldLines++
		}
		if l.Kind != "del" {
			l.New = new + h.NewLines
			h.NewLines++
		}
		h.Lines = append(h.Lines, l)
	}
	return h
}

// spacesHidden has the spaces of the diff on m hidden, as w does once they are told.
func spacesHidden(m *Model) {
	sp := readmodel.FromSpaces(anchor.Spaces(anchorFiles(m.shown().Files)))
	m.dview.space = spaceState{on: true, got: map[string]*readmodel.DiffSpaces{m.spaceKey(): &sp}}
}

func spaceFile(path string, hunks ...readmodel.DiffHunk) readmodel.DiffFile {
	return readmodel.DiffFile{Path: termsafe.Text(path), Status: "modified", Hunks: hunks}
}

// spaceFiles are a file put into a for and lined up below it, one put in only, a Python file
// put in, and one with no change of spaces.
func spaceFiles() []readmodel.DiffFile {
	return []readmodel.DiffFile{
		spaceFile("upload.go",
			spaceHunkOf(17, 17, " func upload() {", "-req := build()", "-res := send(req)", "+for i := range 3 {", "+\treq := build()", "+\tres := send(req)", "+}", " }"),
			spaceHunkOf(42, 44, " var (", "-a = 1", "-bb = 2", "+a  = 1", "+\tbb = 2", " )")),
		spaceFile("util.go", spaceHunkOf(5, 5, " x", "-one", "+\tone", " y")),
		spaceFile("tool.py", spaceHunkOf(1, 1, " if x:", "-  return", "+    return", " y")),
		spaceFile("z.go", spaceHunkOf(1, 1, "-old", "+new")),
	}
}

// spaceLine is what is before text on its row of the diff's screen: its numbers and sign.
func spaceLine(m *Model, text string) string {
	for _, l := range strings.Split(screenOf(m), "\n") {
		if i := strings.LastIndex(l, text); i > 0 {
			before := l[:i]
			if at := strings.LastIndex(before, gl().Sep); at >= 0 {
				before = before[at+len(gl().Sep):]
			}
			return strings.Join(strings.Fields(before), " ")
		}
	}
	return ""
}

// kindsOf are the kinds of the rows of lines and folds of the diff, a letter each.
func kindsOf(m *Model) string {
	m.dview.build(m)
	var b strings.Builder
	for _, r := range m.dview.rows {
		switch {
		case r.kind == rowSpace:
			b.WriteByte('f')
		case r.kind == rowHunk:
			b.WriteByte('@')
		case r.kind != rowLine:
		case isPair(r.line):
			b.WriteByte('~')
		default:
			b.WriteByte(map[string]byte{"context": ' ', "add": '+', "del": '-'}[r.line.Kind])
		}
	}
	return b.String()
}

func wantKinds(t *testing.T, what string, m *Model, want string) {
	t.Helper()
	if got := kindsOf(m); got != want {
		t.Errorf("%s: rows %q, want %q\n%s", what, got, want, screenOf(m))
	}
}

const (
	spaceShown  = "@ --++++ @ --++ "
	spaceHidden = "@ +~~+ f"
)

// w hides the changes of spaces of the languages whose spaces say nothing, says how many,
// and w again shows them all.
func TestDiffSpacesHidden(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, spaceFiles())
	wantKinds(t, "at first", m, spaceShown)
	if c.spaceReads != 0 || strings.Contains(screenOf(m), "空白") {
		t.Errorf("before w: %d reads\n%s", c.spaceReads, screenOf(m))
	}
	seenKeys(m, "w")
	wantKinds(t, "hidden", m, spaceHidden)
	scr := screenOf(m)
	wantOnScreen(t, scr, "空白だけの変更を隠しました ・ このファイル 4 行 ・ 全体 5 行 (もう一度 w で戻す)",
		"upload.go (1/4) ・ 空白だけの 4 行を隠し中", "⋯ 45〜46 行目は空白だけの変更 (2 行) ・ enter で開く", "w 空白を戻す")
	if strings.Contains(scr, "@@ -42") {
		t.Errorf("a hunk folded has its heading:\n%s", scr)
	}
	if s := spaceLine(m, "req := build()"); s != "18 19 ~" {
		t.Errorf("the pair is %q", s)
	}
	for _, l := range strings.Split(scr, "\n") {
		if marked := strings.Contains(l, "空白"+strings.Repeat(" ", 1)+gl().Sep); strings.Contains(l, "util.go") != marked && strings.Contains(l, ".go") && strings.Contains(l, "M ") {
			t.Errorf("the mark of spaces alone: %q", l)
		}
	}

	seenKeys(m, "n")
	wantKinds(t, "spaces alone", m, "f")
	wantOnScreen(t, screenOf(m), "⋯ 6 行目は空白だけの変更 (1 行) ・ enter で開く")
	seenKeys(m, "n")
	wantKinds(t, "Python", m, "@ -+ ")
	wantOnScreen(t, screenOf(m), "空白に意味があるかもしれないファイルです ・ 空白だけが変わった 1 行は隠していません")
	if strings.Contains(screenOf(m), "隠し中") {
		t.Errorf("the title says of a file with nothing hidden:\n%s", screenOf(m))
	}
	seenKeys(m, "w")
	wantKinds(t, "Python, shown", m, "@ -+ ")
	if strings.Contains(screenOf(m), "空白に意味") {
		t.Error("said with nothing hidden")
	}
	seenKeys(m, "N", "N")
	wantKinds(t, "shown again", m, spaceShown)
	seenKeys(m, "w")
	if c.spaceReads != 1 {
		t.Errorf("%d reads of one diff", c.spaceReads)
	}
}

// The row of a hunk folded is opened by enter, and stays so.
func TestDiffSpacesOpened(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, spaceFiles())
	seenKeys(m, "w", "G")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowSpace {
		t.Fatalf("the last row is %+v", r)
	}
	wantOnScreen(t, screenOf(m), "enter 開く  v 見た  n/N ファイル  w 空白を戻す")
	seenKeys(m, "c")
	if m.input != nil {
		t.Error("c on a hunk folded opened an input")
	}
	seenKeys(m, "enter")
	wantKinds(t, "opened", m, "@ +~~+ @ ~~ ")
	if r := m.dview.rows[m.dview.cursor]; !isPair(r.line) || r.line.New != 45 {
		t.Errorf("the cursor is on %+v", r.line)
	}
	seenKeys(m, "n", "N")
	wantKinds(t, "after another file", m, "@ +~~+ @ ~~ ")
}

// A hunk of spaces alone is not folded with a thread (of either side, resolved too), a line
// an agent pointed at, or a match of the search in it, nor where the cursor is sent.
func TestDiffSpacesNotFolded(t *testing.T) {
	t.Parallel()
	open := "@ +~~+ @ ~~ "
	at := func(side string, start, line int, state string) readmodel.Thread {
		return readmodel.Thread{ID: "th_SP", State: state, Comments: []readmodel.Comment{{Body: "なぜ"}},
			Anchor: &readmodel.Anchor{Path: "upload.go", Side: side, StartLine: start, Line: line,
				Current: &readmodel.Position{Path: "upload.go", StartLine: start, Line: line}}}
	}
	for _, tc := range []struct {
		name   string
		th     readmodel.Thread
		under  int // the head's line the thread is under
		says   string
		folded bool
	}{
		{"the head's side", at("RIGHT", 0, 45, "open"), 45, "", false},
		{"the base's side", at("LEFT", 0, 43, "open"), 45, "元の 43 行目", false},
		{"the base's side, resolved", at("LEFT", 0, 44, "resolved"), 46, "元の 44 行目", false},
		{"a range of the base's side", at("LEFT", 43, 44, "open"), 46, "元の 43〜44 行目", false},
		{"another hunk", at("RIGHT", 0, 19, "open"), 19, "", true},
	} {
		for _, w := range []int{60, 120} {
			m, q, c := seenModel(w, 40, spaceFiles())
			q.write(c.ov.ID, func(c *fakeChange) { c.ov.Threads = []readmodel.Thread{tc.th} })
			pumpUpdate(m, m.reload())
			seenKeys(m, "w")
			want := open
			if tc.folded {
				want = spaceHidden
			}
			wantKinds(t, tc.name, m, want)
			d := m.dview
			i := d.find(rowID{kind: rowThread, thread: "th_SP"})
			if i < 1 || d.rows[i-1].line.New != tc.under {
				t.Errorf("%s: under %+v", tc.name, d.rows[max(i-1, 0)].line)
			}
			if i > 0 && tc.says != "" && !strings.Contains(d.rows[i].text, tc.says) {
				t.Errorf("%s, width %d: heading %q", tc.name, w, d.rows[i].text)
			}
			if i > 0 && tc.says == "" && strings.Contains(d.rows[i].text, "元の") {
				t.Errorf("%s: heading %q", tc.name, d.rows[i].text)
			}
		}
	}

	m, _, _ := seenModel(120, 40, spaceFiles())
	seenKeys(m, "w")
	m.dview.startSearch(m, "bb")
	wantKinds(t, "a match", m, open)
	seenKeys(m, "esc")
	wantKinds(t, "the search ended", m, spaceHidden)
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowSpace {
		t.Errorf("the cursor left the hunk folded again: %+v", r)
	}

	m, _, _ = seenModel(120, 40, spaceFiles())
	seenKeys(m, "w")
	m.dview.gotoLine(m, 46)
	wantKinds(t, "gone to by its number", m, open)
	if r := m.dview.rows[m.dview.cursor]; r.line.New != 46 {
		t.Errorf(":46 is on %+v", r.line)
	}

	m, _, _ = seenModel(120, 40, spaceFiles())
	seenKeys(m, "w")
	m.dview.want = &navPlace{file: "upload.go", line: 45}
	m.applyDiffWant()
	wantKinds(t, "gone to from a list", m, open)
	if r := m.dview.rows[m.dview.cursor]; r.line.New != 45 {
		t.Errorf("the list's line is on %+v", r.line)
	}

	m, _, _ = seenModel(120, 40, spaceFiles())
	seenKeys(m, "w")
	m.conv.key = m.convKey()
	m.conv.msgs = []readmodel.Message{{ID: "msg_1", AuthorKind: "agent", Path: "upload.go", Line: 46}}
	if m.agentPointed("upload.go")[46] {
		wantKinds(t, "pointed at", m, open)
	} else {
		t.Error("the agent's line is not on the diff")
	}
}

// The cursor stays on its line as w is pressed: on the pair of a removed line, on the row of
// a hunk folded, and back in it.
func TestDiffSpacesCursor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		kind     string
		old, new int
		pair     int // the head's line of the pair it is on when hidden (0: the row folded)
		back     int // and once shown again: the line's number, for a removed one the next
	}{
		{"an added line", "add", 0, 19, 19, 19},
		{"a removed line", "del", 19, 0, 20, 20},
		{"in a hunk folded", "context", 42, 44, 0, 44},
		{"a removed line of a hunk folded", "del", 44, 0, 0, 44},
	} {
		m, _, _ := seenModel(120, 40, spaceFiles())
		onRow(t, m, func(r row) bool {
			return r.kind == rowLine && r.line.Kind == tc.kind && r.line.Old == tc.old && r.line.New == tc.new
		})
		seenKeys(m, "w")
		r := m.dview.rows[m.dview.cursor]
		if tc.pair == 0 && r.kind != rowSpace || tc.pair > 0 && (!isPair(r.line) || r.line.New != tc.pair) {
			t.Errorf("%s: hidden, on %+v", tc.name, r)
		}
		seenKeys(m, "w")
		r = m.dview.rows[m.dview.cursor]
		if r.kind != rowLine || max(r.line.New, r.line.Old+1) != tc.back {
			t.Errorf("%s: shown again, on %+v", tc.name, r)
		}
	}
	// The hunk's heading too, which a fold has not.
	m, _, _ := seenModel(120, 40, spaceFiles())
	onRow(t, m, func(r row) bool { return r.kind == rowHunk && strings.Contains(r.text, "-42") })
	seenKeys(m, "w")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowSpace {
		t.Errorf("a heading: on %+v", r)
	}
}

// Where w does nothing, it says why.
func TestDiffSpacesRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		mod  func(m *Model)
		want string
	}{
		{"a range picked", func(m *Model) { m.dview.anchor = m.dview.cursor }, tSpaceInRange.In(i18n.Ja)},
		{"from the screen to send", func(m *Model) { m.dview.fromSend = &sendJump{} }, tSpaceSending.In(i18n.Ja)},
		{"not read", func(m *Model) { m.diff = nil }, tSeenReading.In(i18n.Ja)},
		{"no file", func(m *Model) { m.diff = &readmodel.Diff{} }, tSpaceNone.In(i18n.Ja)},
	} {
		m, _, _ := seenModel(120, 40, spaceFiles())
		onLine(t, m, "}")
		tc.mod(m)
		m.Update(keyMsg("w"))
		if m.status != tc.want || m.dview.space.on {
			t.Errorf("%s: %q, on %v", tc.name, m.status, m.dview.space.on)
		}
	}
	m, _, _ := seenModel(120, 40, spaceFiles()[3:])
	seenKeys(m, "w")
	wantStatus(t, m, "空白だけの変更はありません")
	if m.dview.space.on || strings.Contains(screenOf(m), "w 空白を戻す") {
		t.Error("on with nothing to hide")
	}
	m, _, _ = seenModel(120, 40, spaceFiles()[2:])
	seenKeys(m, "w")
	wantStatus(t, m, "隠した行はありません ・ 空白に意味があるかもしれない 1 行はそのままです")
	wantOnScreen(t, screenOf(m), "空白に意味があるかもしれないファイルです")
}

// The diff opened from the screen to send shows every line, whatever w was before, and w is
// as it was after it.
func TestDiffSpacesNotWhenSending(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, spaceFiles())
	seenKeys(m, "w")
	m.dview.fromSend = &sendJump{nth: 1, of: 1}
	wantKinds(t, "from the screen to send", m, spaceShown)
	scr := screenOf(m)
	if strings.Contains(scr, "隠し中") || strings.Contains(scr, "w 空白を戻す") || m.hidesLines() {
		t.Errorf("says it hides:\n%s", scr)
	}
	m.dview.fromSend = nil
	wantKinds(t, "back", m, spaceHidden)
}

// Another change is opened with every line shown; the same one's new commit is told again.
func TestDiffSpacesOfTheChange(t *testing.T) {
	t.Parallel()
	m, q, c := seenModel(120, 40, spaceFiles())
	other := newFakeChange("chg_seen0000002", "feat/y", "別", "", nil, spaceFiles(), nil)
	q.changes = append(q.changes, other)
	seenKeys(m, "w")
	moveHead(m, q, c, "c", func(files []readmodel.DiffFile) []readmodel.DiffFile {
		files[0] = spaceFile("upload.go", spaceHunkOf(1, 1, "-a", "+\ta", "-b", "+\tb", "+c"))
		return files
	})
	wantKinds(t, "another commit", m, "@~~+")
	if c.spaceReads != 2 {
		t.Errorf("%d reads of two diffs", c.spaceReads)
	}
	pumpUpdate(m, m.enter(other.ov.ID))
	m.dview.clamp(m)
	wantKinds(t, "another change", m, spaceShown)
}

// What is read for a diff left is not put on another, and a failure shows every line.
func TestDiffSpacesLate(t *testing.T) {
	t.Parallel()
	m, q, c := seenModel(120, 40, spaceFiles())
	m.Update(keyMsg("w"))
	wantStatus(t, m, "空白を調べています")
	wantOnScreen(t, screenOf(m), "upload.go (1/4) ・ 空白を調べています")
	if !m.hidesLines() {
		t.Error("what is being read is not said to hide lines")
	}
	if m.spaceCmd() != nil {
		t.Error("read twice")
	}
	m.dview.space.busy = ""
	msg := m.spaceCmd()()
	d := *m.diff
	d.Files, d.HeadOID = d.Files[1:], strings.Repeat("e", 40)
	m.diff, m.ov.HeadOID = &d, d.HeadOID
	m.update(msg)
	if len(m.dview.space.got) != 0 || m.dview.space.busy != "" || !m.spacesReading() {
		t.Errorf("taken for another diff: %+v", m.dview.space)
	}
	wantKinds(t, "being read", m, "@ -+ ")

	m, _, c = seenModel(120, 40, spaceFiles())
	c.spaceErr = errors.New("offline")
	seenKeys(m, "w")
	if m.dview.space.on || !m.isErr || m.status != "offline" {
		t.Errorf("failed: on %v, %q", m.dview.space.on, m.status)
	}
	wantKinds(t, "failed", m, spaceShown)

	// The diff is another by now: every line is shown, and it is asked for once.
	m, _, c = seenModel(120, 40, spaceFiles())
	c.spaceErr = app.ErrChanged
	seenKeys(m, "w")
	if c.spaceReads != 1 || m.isErr || m.hidesLines() || m.dview.space.on {
		t.Errorf("changed: %d reads, %q", c.spaceReads, m.status)
	}
	wantStatus(t, m, "差分が変わりました。空白は隠していません (w でもう一度)")
	wantKinds(t, "changed", m, spaceShown)
	c.spaceErr = nil
	seenKeys(m, "w")
	wantKinds(t, "asked for again", m, spaceHidden)
	_ = q
}

// What is read while a range is being picked or a comment typed hides nothing until that
// ends: the lines picked stay those picked, and the push is not seen meanwhile.
func TestDiffSpacesReadUnderARange(t *testing.T) {
	t.Parallel()
	late := func(t *testing.T) (*Model, func()) {
		m, _, _ := seenModel(120, 40, spaceFiles())
		cursorOnLine(t, m, 18, true)
		m.Update(keyMsg("w"))
		m.dview.space.busy = ""
		read := m.spaceCmd()
		return m, func() { m.Update(read()) }
	}
	m, arrive := late(t)
	seenKeys(m, "V", "j")
	from, to := m.dview.anchor, m.dview.cursor
	arrive()
	wantKinds(t, "in the range", m, spaceShown)
	if m.dview.anchor != from || m.dview.cursor != to || m.dview.rows[from].line.Kind != "del" || !m.hidesLines() {
		t.Errorf("the range moved: %d to %d, was %d to %d", m.dview.anchor, m.dview.cursor, from, to)
	}
	seenKeys(m, "esc")
	wantKinds(t, "the range ended", m, spaceHidden)
	if m.dview.space.held || m.dview.rows[m.dview.cursor].line.Old != 19 {
		t.Errorf("on %+v", m.dview.rows[m.dview.cursor].line)
	}

	m, arrive = late(t)
	seenKeys(m, "c")
	if m.input == nil {
		t.Fatal("no comment being typed")
	}
	arrive()
	wantKinds(t, "typing", m, spaceShown)
	seenKeys(m, "esc")
	wantKinds(t, "typed", m, spaceHidden)
}

// What says that lines are hidden is in the warning colour, how to show them again dim.
func TestDiffSpacesColours(t *testing.T) {
	t.Parallel()
	for w, title := range map[int]string{80: tSpaceTitleShort.F(i18n.Ja, 4), 120: tSpaceTitle.N(i18n.Ja, 4, 4)} {
		m, _, _ := seenModel(w, 30, spaceFiles())
		seenKeys(m, "w")
		inks := inkRuns(strings.Split(m.View().Content, "\n")[2])
		if !slices.ContainsFunc(inks, func(r inkRun) bool { return r.text == title && r.ink == darkPalette.Warn }) {
			t.Errorf("width %d: %q is not in the warning colour: %+v", w, title, inks)
		}
		if !strings.Contains(m.status, stDim.Render(tSpaceBack.In(i18n.Ja))) && !strings.Contains(m.status, stDim.Render(tSpaceBackShort.In(i18n.Ja))) {
			t.Errorf("width %d: %q", w, m.status)
		}
		if got := (&filesView{}).title(m); !strings.Contains(got, stWarn.Render("空白を隠し中")) {
			t.Errorf("the files' title: %q", got)
		}
	}
}

// J on a row of both sides goes to the lower layer's line, the number the row has first.
func TestDiffSpacesLowerLayer(t *testing.T) {
	t.Parallel()
	m, _ := diffStackModel(t, 120, ovStackOpt{})
	d := *m.diff
	d.Files = slices.Clone(d.Files)
	d.Files[0].Hunks = []readmodel.DiffHunk{spaceHunkOf(5, 5, " x", "-a", "-b", "-c", "+n", "+\ta", "+\tb", "+\tc")}
	m.diff = &d
	spacesHidden(m)
	m.dview.build(m)
	cursorOnLine(t, m, 8, false)
	if l := m.dview.rows[m.dview.cursor].line; l.Old != 7 {
		t.Fatalf("on %+v", l)
	}
	p := navPlace{}
	m.stackDiffWant(&p, -1, &m.ov.Stack.Layers[0])
	if p.stackLine != 7 || p.stackFromLine != 8 {
		t.Errorf("goes to line %d from %d", p.stackLine, p.stackFromLine)
	}
}

// p on a hunk folded shows the preview at its lines.
func TestDiffSpacesPreview(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, []readmodel.DiffFile{spaceFile("a.md", spaceHunkOf(1, 1, "-x", "+y"), spaceHunkOf(30, 30, "-a\r", "+a"))})
	seenKeys(m, "w", "G")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowSpace {
		t.Fatalf("on %+v", r)
	}
	m.Update(keyMsg("p"))
	if !onTop[*previewView](m) || m.pview.wantLine != 30 {
		t.Errorf("%T at line %d", m.top(), m.pview.wantLine)
	}
}

// The push is not recorded as seen while w hides a line of any file, on the file on the
// screen or not, nor while it is told; shown again, it is.
func TestToSendPushSeenWithSpacesHidden(t *testing.T) {
	t.Parallel()
	for _, reading := range []bool{false, true} {
		m, _, f, _ := sendFixture(t, 120, 40, i18n.Ja)
		typ(m, "3")
		d := *m.shown()
		d.Files = append([]readmodel.DiffFile{spaceFile("a.go", spaceHunkOf(1, 1, "-old", "+new"))}, spaceFiles()[1])
		d.BaseOID, d.HeadOID = sendFrom, m.ov.HeadOID
		m.diff = &d
		m.dview.file = 0
		m.dview.space.on = true
		if !reading {
			sp := readmodel.FromSpaces(anchor.Spaces(anchorFiles(d.Files)))
			m.dview.space.got = map[string]*readmodel.DiffSpaces{m.spaceKey(): &sp}
		}
		navPump(m, m.markPushSeen())
		if got := f.called("mark push"); len(got) != 0 {
			t.Errorf("reading %v: marked with lines hidden: %q", reading, got)
		}
		m.Update(keyMsg("w"))
		navPump(m, m.markPushSeen())
		if m.dview.space.on || m.pushSeen == "" {
			t.Errorf("reading %v: on %v, not marked once every line is shown", reading, m.dview.space.on)
		}
	}
}

// v says how many lines of the file were hidden; the mark is the same as with them shown.
func TestDiffSpacesSeen(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, spaceFiles())
	seenKeys(m, "w", "v")
	wantStatus(t, m, "✓ upload.go を見た ・ 残り 3 ・ ]v で次へ ・ v で外す ・ 空白だけの 4 行は隠れていました")
	if len(c.fileSeen) != 1 || c.fileSeen[m.diff.Files[0].PathKey] != m.diff.Files[0].Digest {
		t.Errorf("marks %v", c.fileSeen)
	}
	m.width = 80
	seenKeys(m, "n", "v")
	wantStatus(t, m, "✓ util.go を見た ・ 残り 2 ・ 空白だけの 1 行は隠れていました")
	seenKeys(m, "n", "v")
	wantStatus(t, m, "✓ tool.py を見た ・ 残り 1 ・ ]v で次へ ・ v で外す")
}

// The title keeps how many are hidden, the rest giving way to it.
func TestDiffSpacesTitle(t *testing.T) {
	t.Parallel()
	files := spaceFiles()
	files[0].Path = "internal/upload/upload_long_name.go"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{60, 80, 100, 120} {
			m, _, _ := seenModel(w, 40, files)
			m.lang = l
			seenKeys(m, "w", "v")
			title := strings.Split(screenOf(m), "\n")
			want := tSpaceTitle.N(l, 4, 4)
			if w < navWide {
				want = tSpaceTitleShort.F(l, 4)
			}
			if !slices.ContainsFunc(title, func(s string) bool { return strings.Contains(s, "name.go") && strings.Contains(s, want) }) {
				t.Errorf("%v, width %d: no %q in the title\n%s", l, w, want, screenOf(m))
			}
			notWider(t, screenOf(m), w)
			// How many are not hidden is not cut off either.
			m.gotoFile(2)
			if s := screenOf(m); !strings.Contains(s, tSpaceKeptNote.F(l, 1)) && !strings.Contains(s, tSpaceKeptShort.F(l, 1)) {
				t.Errorf("%v, width %d: how many are kept is cut\n%s", l, w, s)
			}
		}
	}
}

// The list of files says that spaces are hidden, and which files have nothing else; w works
// there and on the tree.
func TestDiffSpacesOnTheFiles(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, spaceFiles())
	seenKeys(m, "h", "w")
	if !m.dview.space.on || !m.dview.treeFocus {
		t.Error("w on the tree")
	}
	m.pushView(&filesView{})
	scr := screenOf(m)
	wantOnScreen(t, scr, "空白を隠し中", "+1 -1  空白")
	if strings.Count(scr, "-1  空白") != 1 {
		t.Errorf("the files of spaces alone:\n%s", scr)
	}
	seenKeys(m, "w")
	if scr := screenOf(m); m.dview.space.on || strings.Contains(scr, "-1  空白") || strings.Contains(scr, "隠し中") {
		t.Errorf("shown again:\n%s", scr)
	}
}

// n and N stop once on every match, the two lines of a pair counted as one, those the
// removed line has more told apart, and go round.
func TestDiffSpacesSearch(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, []readmodel.DiffFile{
		spaceFile("a.go", spaceHunkOf(1, 1, " id", "-a, id", "-b  id", "+x id", "+a,  id", "+b id", " z")),
		spaceFile("b.go", spaceHunkOf(1, 1, "-id id", "+\tid id", " z")),
	})
	seenKeys(m, "w")
	for _, tc := range []struct {
		term string
		n    int
		was  int
	}{{"id", 6, 0}, {"  id", 2, 1}, {" id", 4, 0}} {
		for _, dir := range []int{1, -1} {
			m.gotoFile(0)
			m.dview.startSearch(m, tc.term)
			hits := m.dview.hits(m)
			if len(hits) != tc.n {
				t.Fatalf("%q: %d matches, want %d", tc.term, len(hits), tc.n)
			}
			start := m.dview.search.at
			seen, was := map[int]bool{}, 0
			for range hits {
				m.dview.searchStep(m, dir)
				at := m.dview.search.at
				if seen[at] {
					t.Errorf("%q by %d: match %d twice", tc.term, dir, at)
				}
				seen[at] = true
				h := hits[at]
				if r := m.dview.rows[m.dview.cursor]; m.dview.file != h.file || r.hunk != h.hunk || r.lineAt != h.line {
					t.Errorf("%q by %d: match %d, the cursor on %+v", tc.term, dir, at, r.line)
				}
				if said := strings.Contains(m.searchLine(100), "元の行の一致"); said != h.was {
					t.Errorf("%q: match %d said %q", tc.term, at, m.searchLine(100))
				} else if said {
					was++
				}
				screenOf(m)
			}
			if m.dview.search.at != start || was != tc.was {
				t.Errorf("%q by %d: ended on %d from %d, %d of old lines, want %d", tc.term, dir, m.dview.search.at, start, was, tc.was)
			}
		}
	}
	// Shown again, the matches are counted again and the one at the cursor is the one gone to.
	m.gotoFile(0)
	m.dview.startSearch(m, "id")
	seenKeys(m, "n", "n")
	r := m.dview.rows[m.dview.cursor]
	seenKeys(m, "w")
	hits := m.dview.hits(m)
	if at := m.dview.search.at; len(hits) != 10 || at < 0 || hitLine(m.shown(), hits[at]).New != r.line.New || m.dview.rows[m.dview.cursor].line.New != r.line.New {
		t.Errorf("shown again: %d matches, on %d, the cursor on %+v", len(hits), at, m.dview.rows[m.dview.cursor].line)
	}
}

// Of random diffs hidden: every line is shown once, the numbers of each side go up, and a
// comment on any row but the removed ones is on the head's line of it, which the diff read
// takes.
func TestDiffSpacesProperty(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(5))
	for n := range 400 {
		var lines []string
		for range 3 {
			lines = append(lines, " c")
			for _, sign := range []string{"-", "+"} {
				for range rng.Intn(6) {
					lines = append(lines, sign+strings.Repeat("\t", rng.Intn(3))+string(rune('a'+rng.Intn(3))))
				}
			}
		}
		f := spaceFile("a.go", spaceHunkOf(10, 20, lines...))
		sp := readmodel.FromSpaces(anchor.Spaces(anchorFiles([]readmodel.DiffFile{f})))
		h := f.Hunks[0]
		shown := map[int]int{}
		lastOld, lastNew := 0, 0
		for _, l := range shownLines(h, &sp.Files[0].Hunks[0]) {
			shown[l.at]++
			if l.del >= 0 {
				shown[l.del]++
				if !isPair(l.DiffLine) || l.Old != h.Lines[l.del].Old || l.New != h.Lines[l.at].New {
					t.Fatalf("pair %+v", l)
				}
			}
			if l.Old > 0 && l.Old <= lastOld || l.New > 0 && l.New <= lastNew {
				t.Fatalf("%d: line %+v after %d, %d", n, l, lastOld, lastNew)
			}
			lastOld, lastNew = max(l.Old, lastOld), max(l.New, lastNew)
		}
		for i := range h.Lines {
			if shown[i] != 1 {
				t.Fatalf("%d: line %d shown %d times", n, i, shown[i])
			}
		}
		if n%20 != 0 {
			continue
		}
		m := diffModel([]readmodel.DiffFile{f})
		m.opt.Query = &fakeQuery{}
		m.dview.space = spaceState{on: true, got: map[string]*readmodel.DiffSpaces{m.spaceKey(): &sp}}
		m.dview.build(m)
		for i, r := range m.dview.rows {
			if r.kind != rowLine || r.line.Kind == "del" {
				continue
			}
			m.dview.cursor = i
			path, side, start, line, why := m.lineTarget()
			if why != "" || side != "RIGHT" || line != r.line.New {
				t.Fatalf("a comment on %+v goes on %s %d (%s)", r.line, side, line, why)
			}
			a := anchor.Anchor{Path: path, Side: anchor.Right, StartLine: start, Line: line, CommitOID: "h"}
			if err := anchor.Validate(a, anchorFiles(m.diff.Files)); err != nil {
				t.Fatalf("%+v: %v", a, err)
			}
		}
	}
}

// w on the real git and reads, to the screen: a Go file put in one more step is one row, the
// same change of a Python file is shown.
func TestDiffSpacesOnWire(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.go", "one\ntwo\n")
	r.Write("b.py", "one\ntwo\n")
	r.Commit("base")
	r.Git("switch", "-c", "feat/x")
	r.Write("a.go", "\tone\n\ttwo\n")
	r.Write("b.py", "\tone\n\ttwo\n")
	r.Commit("put in")
	f := openFixture(t, r)
	run := start(t, f.options())
	run.waitFor("feat/x")
	run.key("enter")
	run.waitFor("M a.go")
	run.key("d")
	run.waitFor("a.go (1/2)")
	run.key("w")
	run.waitFor("⋯ 1〜2 行目は空白だけの変更 (2 行) ・ enter で開く")
	run.waitFor("空白だけの変更を隠しました ・ このファイル 2 行 ・ 全体 2 行")
	run.key("n")
	run.waitFor("空白だけが変わった 2 行は隠していません")
	run.waitFor("- one")
	run.waitFor("+     one")
}

// A file of more lines than are shown without asking is, when what is left of it is few.
func TestDiffSpacesOfABigFile(t *testing.T) {
	t.Parallel()
	var lines []string
	for i := range largeLines {
		lines = append(lines, fmt.Sprintf("-l%d", i))
	}
	for i := range largeLines {
		lines = append(lines, fmt.Sprintf("+\tl%d", i))
	}
	m, _, _ := seenModel(120, 40, []readmodel.DiffFile{spaceFile("a.go", spaceHunkOf(1, 1, lines...))})
	if m.dview.rows[0].kind != rowLarge {
		t.Fatalf("a big file is shown: %+v", m.dview.rows[0])
	}
	seenKeys(m, "w")
	wantKinds(t, "hidden", m, "f")

	// With a line that keeps its hunk from being folded, it is as big as it was.
	hunk := spaceHunkOf(1, 1, append(lines, lines...)...)
	m, _, _ = seenModel(120, 40, []readmodel.DiffFile{spaceFile("a.go", hunk)})
	seenKeys(m, "w")
	wantKinds(t, "folded", m, "f")
	m.dview.search.term = "l4999"
	m.dview.build(m)
	if len(m.dview.rows) != 1 || m.dview.rows[0].kind != rowLarge {
		t.Errorf("%d rows of a big file", len(m.dview.rows))
	}
	m.dview.search.term = ""
	m.dview.build(m)
	m.dview.cursor = 0
	seenKeys(m, "enter")
	if len(m.dview.rows) < 2*largeLines {
		t.Errorf("enter shows %d rows", len(m.dview.rows))
	}
}
