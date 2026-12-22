package tui

// The lines the diff reads for its threads (openspec/changes/archive/2026-12-22-review-layout design-diff.md
// 2.5・2.6, stage 2): an outdated thread's lines where it was made once it is opened, the
// head's lines under the band of a thread outside the hunks, read once an overview.

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// codeModel is diffModel reading the lines through q.
func codeModel(q *fakeQuery, threads ...readmodel.Thread) *Model {
	m := diffModel([]readmodel.DiffFile{sampleFile()}, threads...)
	m.opt.Query = q
	m.dview.built = "" // (made without the Query by diffModel)
	m.dview.build(m)
	return m
}

// readCodes runs the reads the diff asks for, as the program would, until none is left.
func readCodes(m *Model) {
	for range 4 {
		cmd := m.diffCodeCmd()
		if cmd == nil {
			return
		}
		runCodes(m, cmd)
	}
}

// keys handles keys without the commands Update adds (the reads are run by readCodes).
func keys(m *Model, ks ...string) {
	for _, k := range ks {
		m.update(keyMsg(k))
	}
	m.dview.build(m)
}

func runCodes(m *Model, cmd tea.Cmd) {
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			if c != nil {
				runCodes(m, c)
			}
		}
	case codeMsg:
		m.update(msg)
	}
}

func originOf(lines ...readmodel.OriginLine) readmodel.OriginCode {
	return readmodel.OriginCode{Lines: lines}
}

func codeLine(n int, text string, target bool) readmodel.OriginLine {
	return readmodel.OriginLine{N: n, Text: termsafe.Text(text), Target: target}
}

// An outdated thread folded reads nothing; opened, it says it reads, then shows the lines
// OriginCode gave under its heading and before its frames, the thread's line marked. They
// are read once: drawing again and folding and opening do not read again.
func TestDiffCodeOutdatedOrigin(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("origin/th_OLD", originOf(codeLine(7, "// byDue sorts", false), codeLine(8, "func byDue() {", false),
		codeLine(9, "\tsort.Slice(x)", true)))
	old := lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c1", "古い本文"))
	old.Anchor.CommitOID = "5246227abcdef"
	m := codeModel(q, old)
	readCodes(m)
	if n := q.reads("origin/th_OLD"); n != 0 {
		t.Fatalf("a folded outdated thread read its lines %d times", n)
	}
	rows := rowStrings(m)
	head := rowWith(rows, "▸ th_OLD")
	if head < 0 {
		t.Fatalf("no outdated thread:\n%s", strings.Join(rows, "\n"))
	}
	m.dview.cursor = m.dview.find(rowID{kind: rowThread, thread: "th_OLD"})
	keys(m, "z")
	rows = rowStrings(m)
	if rowWith(rows, "元の行を読んでいます…") < 0 {
		t.Errorf("no reading line before the read:\n%s", strings.Join(rows, "\n"))
	}
	readCodes(m)
	rows = rowStrings(m)
	s := strings.Join(rows, "\n")
	title, target, body := rowWith(rows, "元の行 (5246227 の a.go)"), rowWith(rows, "sort.Slice(x)"), rowWith(rows, "古い本文")
	if title != rowWith(rows, "▾ th_OLD")+1 || rowWith(rows, "// byDue sorts") != title+1 || target != title+3 || body < target {
		t.Errorf("the lines it was made on are not under its heading, before its frame:\n%s", s)
	}
	if !strings.Contains(rows[target], gl().RangeBar) || strings.Contains(rows[title+1], gl().RangeBar) {
		t.Errorf("the thread's line is not the one marked:\n%s", s)
	}
	if strings.Contains(s, "元の行を読んでいます") {
		t.Errorf("still reading:\n%s", s)
	}
	keys(m, "z", "z")
	readCodes(m)
	if n := q.reads("origin/th_OLD"); n != 1 {
		t.Errorf("read %d times, want once", n)
	}
	// A read of the overview again reads them again (a fix here may have changed them).
	m.ovGen++
	readCodes(m)
	if n := q.reads("origin/th_OLD"); n != 2 {
		t.Errorf("read %d times after the overview read again, want 2", n)
	}
}

// What OriginCode says it cannot read, and an error reading, are shown in the thread's
// place: not lines.
func TestDiffCodeOutdatedMissing(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("origin/th_OLD", readmodel.OriginCode{Missing: "元のコミットが手元にありません"})
	old := lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c1", "古い本文"))
	m := codeModel(q, old)
	m.dview.setOpen(m, "th_OLD", true)
	readCodes(m)
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "元の行は読めません (元のコミットが手元にありません)") {
		t.Errorf("no missing line:\n%s", s)
	}

	q2 := &fakeQuery{codeErr: errors.New("boom\x1b[31m")}
	m2 := codeModel(q2, old)
	m2.dview.setOpen(m2, "th_OLD", true)
	readCodes(m2)
	s := strings.Join(rowStrings(m2), "\n")
	if !strings.Contains(s, "元の行は読めません (boom") || strings.Contains(s, "\x1b[31m") {
		t.Errorf("no error line, or the error's escape drawn:\n%q", s)
	}
}

// A RIGHT thread outside the hunks has the head's lines under its band, in the columns of
// the diff's lines; a LEFT one has its band only, and nothing is read for it.
func TestDiffCodeOutsideHead(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, "return nil", true)))
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	left := lineThread("th_LFT", "LEFT", 12, 12, false, userSays("c2", "左の本文"))
	m := codeModel(q, out, left)
	rows := rowStrings(m)
	band := rowWith(rows, "⋯ 10 行目 (差分の外)")
	if band < 0 || !strings.Contains(rows[band+1], "head の行を読んでいます…") {
		t.Errorf("no reading line under the band:\n%s", strings.Join(rows, "\n"))
	}
	readCodes(m)
	rows = rowStrings(m)
	s := strings.Join(rows, "\n")
	band = rowWith(rows, "⋯ 10 行目 (差分の外)")
	line := rowWith(rows, "return nil")
	if line != band+1 || rowWith(rows, "▾ th_OUT") != line+1 {
		t.Errorf("the head's line is not between the band and the thread:\n%s", s)
	}
	// The text in the column of a line's text in the diff (13 from 0, design-diff.md 2.2),
	// the number in the new numbers' column.
	if strings.Index(rows[line], "return nil") != 13 || strings.Index(rows[rowWith(rows, "three")], "three") != 13 ||
		!strings.HasPrefix(rows[line], "        10   ") {
		t.Errorf("the head's line is not in the diff's columns:\n%q", rows[line])
	}
	lb := rowWith(rows, "⋯ 12 行目 (差分の外)")
	if lb < 0 || rowWith(rows, "▾ th_LFT") != lb+1 {
		t.Errorf("the LEFT thread's band is not alone:\n%s", s)
	}
	if n := q.reads("head/th_LFT"); n != 0 {
		t.Errorf("the head was read for a LEFT thread %d times", n)
	}
	if n := q.reads("head/th_OUT"); n != 1 {
		t.Errorf("the head was read %d times, want once", n)
	}
}

// A head's line past 9999 in a file whose hunks have 4-digit numbers keeps its text in the
// column of the diff's text: the number takes the old numbers' cells.
func TestDiffCodeOutsideWideNumber(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_FAR", originOf(codeLine(12345, "far away", true)))
	far := lineThread("th_FAR", "RIGHT", 12345, 12345, false, userSays("c1", "遠い本文"))
	m := codeModel(q, far)
	readCodes(m)
	rows := rowStrings(m)
	line := rowWith(rows, "far away")
	if line < 0 || strings.Index(rows[line], "far away") != 13 || !strings.Contains(rows[line], "12345   far away") {
		t.Errorf("the head's line is out of the text's column:\n%s", strings.Join(rows, "\n"))
	}
}

// What HeadCode says it cannot read is shown under the band.
func TestDiffCodeOutsideMissing(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", readmodel.OriginCode{Missing: "今の head にこの位置の行がありません"})
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	readCodes(m)
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "head の行は読めません (今の head にこの位置の行がありません)") {
		t.Errorf("no missing line:\n%s", s)
	}
}

// A read of a change closed meanwhile is dropped.
func TestDiffCodeDroppedAfterChange(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	cmd := m.diffCodeCmd()
	if cmd == nil {
		t.Fatal("nothing read")
	}
	*m.dview = *newDiffView()
	runCodes(m, cmd)
	if len(m.dview.codes) != 0 {
		t.Errorf("a read of the change before is kept: %v", m.dview.codes)
	}
}
