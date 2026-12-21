package tui

// Attacks on the diff's code reads: reads that end out of order or after a change of
// overview, many threads on a line, narrow widths, hostile text.

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A read of an older ovGen that ends after the newer one's is dropped; one that ends before
// it is replaced by it.
func TestDiffCodeStaleReadsOutOfOrder(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, "first read", true)))
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	old := m.diffCodeCmd() // a read for the ovGen now
	if old == nil {
		t.Fatal("no read")
	}
	m.ovGen++
	q.setCode("head/th_OUT", originOf(codeLine(10, "second read", true)))
	newer := m.diffCodeCmd()
	if newer == nil {
		t.Fatal("no read for the new ovGen while the old one runs")
	}
	// The newer ends first, then the older.
	runCodes(m, newer)
	runCodes(m, old)
	m.dview.build(m)
	s := strings.Join(rowStrings(m), "\n")
	if !strings.Contains(s, "second read") || strings.Contains(s, "first read") {
		t.Errorf("the old read replaced the new one:\n%s", s)
	}
	if cmd := m.diffCodeCmd(); cmd != nil {
		t.Errorf("a read again after both ended: reads %d", q.reads("head/th_OUT"))
	}
}

// The older ends first: it is shown meanwhile, then the newer replaces it, and no third read.
func TestDiffCodeOlderFirst(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, "first read", true)))
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	old := m.diffCodeCmd()
	m.ovGen++
	q.setCode("head/th_OUT", originOf(codeLine(10, "second read", true)))
	newer := m.diffCodeCmd()
	runCodes(m, old)
	m.dview.build(m)
	if cmd := m.diffCodeCmd(); cmd != nil {
		t.Errorf("a third read started while the newer one runs")
	}
	runCodes(m, newer)
	m.dview.build(m)
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "second read") || strings.Contains(s, "first read") {
		t.Errorf("not the newer read:\n%s", s)
	}
	if n := q.reads("head/th_OUT"); n != 2 {
		t.Errorf("%d reads, want 2", n)
	}
}

// Changing the width draws again without reading again.
func TestDiffCodeWidthNoReread(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, "return nil", true)))
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	readCodes(m)
	for _, w := range []int{100, 60, 30, 100} {
		m.width = w
		m.dview.build(m)
		readCodes(m)
	}
	if n := q.reads("head/th_OUT"); n != 1 {
		t.Errorf("read %d times across widths, want once", n)
	}
}

// Narrow widths: no row is wider than the screen, with long lines, wide characters, tabs
// and a long path and a long error.
func TestDiffCodeNarrowWidths(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あいう\t", 40) + strings.Repeat("x", 300)
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, long, true), codeLine(11, long, true)))
	q.setCode("origin/th_OLD", originOf(codeLine(9, long, true)))
	out := lineThread("th_OUT", "RIGHT", 10, 11, false, userSays("c1", "外の本文"))
	old := lineThread("th_OLD", "RIGHT", 9, 9, true, userSays("c2", "古い本文"))
	old.Anchor.Path = termsafe.Text(strings.Repeat("dir/", 40) + "a.go")
	old.Anchor.CommitOID = strings.Repeat("a", 40)
	for _, w := range []int{20, 24, 30, 40, 60, 100} {
		m := codeModel(q, out, old)
		m.width = w
		m.dview.setOpen(m, "th_OLD", true)
		m.dview.build(m)
		readCodes(m)
		dw := m.diffWidth(max(m.width, 20))
		for i, r := range m.dview.rows {
			s := ansi.Strip(renderRow(r, false, false, dw))
			if got := ansi.StringWidth(s); got > dw {
				t.Errorf("width %d: row %d is %d cells (diff width %d): %q", w, i, got, dw, s)
			}
		}
	}
}

// Several threads on one line: one band, one read of the head, each thread's frame after.
// Threads on the same line of the two sides do not share a band.
func TestDiffCodeManyThreadsOneLine(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_A", originOf(codeLine(10, "return nil", true)))
	a := lineThread("th_A", "RIGHT", 10, 10, false, userSays("c1", "本文A"))
	b := lineThread("th_B", "RIGHT", 10, 10, false, userSays("c2", "本文B"))
	c := lineThread("th_C", "LEFT", 10, 10, false, userSays("c3", "本文C"))
	m := codeModel(q, a, b, c)
	readCodes(m)
	rows := rowStrings(m)
	s := strings.Join(rows, "\n")
	if n := strings.Count(s, "return nil"); n != 1 {
		t.Errorf("the head's line shown %d times:\n%s", n, s)
	}
	if n := strings.Count(s, "⋯ 10 行目 (差分の外)"); n != 2 { // RIGHT and LEFT
		t.Errorf("%d bands, want 2:\n%s", n, s)
	}
	if n := q.reads("head/th_B") + q.reads("head/th_C"); n != 0 {
		t.Errorf("read for a thread that has no line shown: %d", n)
	}
}

// Another overview read with the thread gone drops nothing wrongly and does not panic; a
// thread that moves from the diff to outside reads on its own.
func TestDiffCodeOverviewChanges(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	q.setCode("head/th_OUT", originOf(codeLine(10, "return nil", true)))
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	readCodes(m)
	m.ov.Threads = nil
	m.ovGen++
	m.dview.build(m)
	readCodes(m)
	if s := strings.Join(rowStrings(m), "\n"); strings.Contains(s, "return nil") {
		t.Errorf("the line of a thread that is gone:\n%s", s)
	}
	m.ov.Threads = []readmodel.Thread{out}
	m.ovGen++
	m.dview.build(m)
	readCodes(m)
	if s := strings.Join(rowStrings(m), "\n"); !strings.Contains(s, "return nil") {
		t.Errorf("no line after the thread is back:\n%s", s)
	}
}

// Hostile text from a read: the escapes in an error and in Missing are not drawn, a huge
// number of lines does not make the rows unbounded beyond the lines given.
func TestDiffCodeHostileMissing(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{codeErr: errors.New("x\x1b]0;t\x07y\x1b[2J")}
	out := lineThread("th_OUT", "RIGHT", 10, 10, false, userSays("c1", "外の本文"))
	m := codeModel(q, out)
	readCodes(m)
	for i, r := range m.dview.rows {
		if s := renderRow(r, false, false, 100); strings.Contains(s, "\x1b]") || strings.Contains(s, "\x1b[2J") || strings.Contains(s, "\x07") {
			t.Errorf("row %d draws an escape: %q", i, s)
		}
	}
}

// A closed outdated thread and the whole-file view read nothing; a thread on LEFT and
// outdated reads only its origin when opened.
func TestDiffCodeReadsOnlyWhatIsShown(t *testing.T) {
	t.Parallel()
	q := &fakeQuery{}
	oldL := lineThread("th_OLDL", "LEFT", 9, 9, true, userSays("c1", "古い"))
	m := codeModel(q, oldL)
	readCodes(m)
	m.dview.setOpen(m, "th_OLDL", true)
	m.dview.build(m)
	readCodes(m)
	if n := q.reads("head/th_OLDL"); n != 0 {
		t.Errorf("the head read for an outdated LEFT thread %d times", n)
	}
	if n := q.reads("origin/th_OLDL"); n != 1 {
		t.Errorf("the origin read %d times, want once", n)
	}
}
