package tui

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The files of the diff marked seen (file_seen.go).

func seenFiles(paths ...string) []readmodel.DiffFile {
	var files []readmodel.DiffFile
	for _, p := range paths {
		f := sampleFile()
		f.Path = termsafe.Text(p)
		files = append(files, f)
	}
	return files
}

// seenModel is the diff's screen of a change with files, read from the fakes, whose marks
// can be written.
func seenModel(w, h int, files []readmodel.DiffFile) (*Model, *fakeQuery, *fakeChange) {
	c := newFakeChange("chg_seen0000001", "feat/x", "題", "", nil, files, nil)
	q := &fakeQuery{changes: []*fakeChange{c}}
	opt := q.options()
	opt.Seen, opt.Poll, opt.SyncPoll = &fakeSeen{q: q}, -1, -1
	m := New(context.Background(), opt)
	m.width, m.height = w, h
	pumpUpdate(m, m.enter(c.ov.ID))
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.clamp(m)
	screenOf(m) // (the tree's width)
	return m, q, c
}

// seenKeys presses keys, what each started done before the next (but the wait of ] and [).
func seenKeys(m *Model, keys ...string) {
	for _, k := range keys {
		_, cmd := m.Update(keyMsg(k))
		if k != "]" && k != "[" {
			pumpUpdate(m, cmd)
		}
	}
}

// moveHead is another commit on c: fn changes its files.
func moveHead(m *Model, q *fakeQuery, c *fakeChange, head string, fn func(files []readmodel.DiffFile) []readmodel.DiffFile) {
	q.write(c.ov.ID, func(c *fakeChange) {
		c.ov.HeadOID = strings.Repeat(head, 40)
		c.diff.Files = fn(slices.Clone(c.diff.Files))
	})
	pumpUpdate(m, m.reload())
}

func editFile(path, text string) func(files []readmodel.DiffFile) []readmodel.DiffFile {
	return func(files []readmodel.DiffFile) []readmodel.DiffFile {
		for i := range files {
			if string(files[i].Path) == path {
				f := sampleFile()
				f.Path = files[i].Path
				f.Hunks[0].Lines[4].Text = termsafe.Text(text)
				files[i] = f
			}
		}
		return files
	}
}

func wantStatus(t *testing.T, m *Model, want string) {
	t.Helper()
	if m.status != want || m.isErr {
		t.Errorf("status %q (error %v), want %q", m.status, m.isErr, want)
	}
}

// v marks the file on show and stays on it; ]v goes to the next not seen, past those seen
// and round the end, and H comes back; v again takes the mark off.
func TestDiffSeenKeys(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go"))
	wantOnScreen(t, screenOf(m), "ファイル 3 ・ 残り 3", "v 見た")
	onLine(t, m, "three")
	cur := m.dview.cursor
	seenKeys(m, "v")
	if m.dview.file != 0 || m.dview.cursor != cur || len(c.fileSeen) != 1 {
		t.Fatalf("v moved, or marked nothing: file %d, line %d, %d marks", m.dview.file, m.dview.cursor, len(c.fileSeen))
	}
	wantStatus(t, m, "✓ a.go を見た ・ 残り 2 ・ ]v で次へ ・ v で外す")
	wantOnScreen(t, screenOf(m), "▌✓ M a.go", "   M b.go", "ファイル 3 ・ 残り 2", "a.go (1/3) ・ ✓ 見た", "v 見たを外す")
	seenKeys(m, "]", "v")
	if m.dview.file != 1 {
		t.Fatalf("]v went to file %d", m.dview.file)
	}
	seenKeys(m, "H")
	if m.dview.file != 0 || m.dview.cursor != cur {
		t.Errorf("H after ]v: file %d, line %d", m.dview.file, m.dview.cursor)
	}
	seenKeys(m, "]", "v", "v", "]", "v")
	if m.dview.file != 2 {
		t.Fatalf("]v after b.go: file %d", m.dview.file)
	}
	seenKeys(m, "]", "v")
	wantStatus(t, m, "ほかに見ていないファイルはありません")
	seenKeys(m, "n", "[", "v") // (n: no more files)
	if m.dview.file != 2 {
		t.Errorf("[v with only this one left: file %d", m.dview.file)
	}
	m.gotoFile(0)
	seenKeys(m, "v")
	wantStatus(t, m, "「見た」を外しました ・ 残り 2")
	if len(c.fileSeen) != 1 {
		t.Errorf("%d marks after one was taken off", len(c.fileSeen))
	}
	seenKeys(m, "[", "v")
	if m.dview.file != 2 {
		t.Errorf("[v from the first: file %d", m.dview.file)
	}
	wantStatus(t, m, "先頭まで来たので、最後の見ていないファイルへ移りました")
	seenKeys(m, "]", "v")
	wantStatus(t, m, "最後まで見たので、先頭の見ていないファイルへ移りました")
}

// On the file tree and on the list of files, v and ]v are of the file under the cursor.
func TestDiffSeenOnTreeAndList(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go"))
	seenKeys(m, "h", "j", "v")
	wantStatus(t, m, "✓ b.go を見た ・ 残り 2")
	if m.dview.file != 0 || m.dview.treeCur != 1 || !m.dview.treeFocus {
		t.Errorf("v on the tree moved: file %d, tree %d", m.dview.file, m.dview.treeCur)
	}
	wantOnScreen(t, screenOf(m), "✓ M b.go", "▸ ファイル 3 ・ 残り 2", "v 見た/外す", "l 差分へ戻る")
	seenKeys(m, "]", "v")
	if m.dview.treeCur != 2 || m.dview.file != 0 {
		t.Errorf("]v on the tree: tree %d, file %d", m.dview.treeCur, m.dview.file)
	}
	fv := &filesView{}
	m.pushView(fv)
	seenKeys(m, "v")
	wantOnScreen(t, screenOf(m), "ファイル 3 ・ 見た 2 ・ 残り 1", "▌✓ M a.go", " ✓ M b.go", "]v 次の見ていないもの")
	seenKeys(m, "]", "v")
	if fv.cur != 2 || len(c.fileSeen) != 2 {
		t.Errorf("]v on the list: %d, %d marks", fv.cur, len(c.fileSeen))
	}
	seenKeys(m, "v")
	wantStatus(t, m, "✓ 全部見ました (3 ファイル) ・ 手元の印だけ。GitHub と「送るもの」には影響しません")
	seenKeys(m, "]", "v")
	wantStatus(t, m, "見ていないファイルはありません")
}

// A commit that changes one file seen takes its mark off, and only its: said once.
func TestDiffSeenChanged(t *testing.T) {
	t.Parallel()
	m, q, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go"))
	seenKeys(m, "v", "]", "v", "v", "]", "v")
	moveHead(m, q, c, "c", editFile("b.go", "THREE"))
	wantStatus(t, m, "↻ 見たあとに 1 ファイルが変わりました ・ ]v で次の見ていないファイルへ")
	wantOnScreen(t, screenOf(m), " ✓ M a.go", " ↻ M b.go", "残り 2")
	m.setStatus("")
	pumpUpdate(m, m.reload())
	wantStatus(t, m, "")
	m.gotoFile(1)
	wantOnScreen(t, screenOf(m), "b.go (2/3) ・ ↻ 見たあとに変わった")
	seenKeys(m, "v")
	wantOnScreen(t, screenOf(m), "▌✓ M b.go", "b.go (2/3) ・ ✓ 見た")
	// Put back as it was: another content, so changed again.
	moveHead(m, q, c, "d", editFile("b.go", "three"))
	wantStatus(t, m, "↻ 見たあとに 1 ファイルが変わりました ・ ]v で次の見ていないファイルへ")

	// Those changed before the change was opened are not news.
	again := New(context.Background(), m.opt)
	again.width, again.height = 120, 40
	pumpUpdate(again, again.enter(c.ov.ID))
	again.pushView(again.dview)
	pumpUpdate(again, again.reload())
	wantStatus(t, again, "")
	wantOnScreen(t, screenOf(again), " ↻ M b.go")
}

// Where v puts no mark, it says why, and writes nothing.
func TestDiffSeenRefused(t *testing.T) {
	t.Parallel()
	back := seenFiles("back.go")[0]
	digestFiles([]readmodel.DiffFile{back})
	for _, tc := range []struct {
		name string
		mod  func(m *Model)
		want string
	}{
		{"a range picked", func(m *Model) { m.dview.anchor = m.dview.cursor }, tSeenInRange.In(i18n.Ja)},
		{"one thread's fixes", func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff }, tSeenFixOnly.In(i18n.Ja)},
		{"from the trunk", func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeTrunk, m.diff }, tSeenTrunk.In(i18n.Ja)},
		{"no whole diff", func(m *Model) { m.gitErr = "x" }, tSeenNoWhole.In(i18n.Ja)},
		{"the head moved, the diff not read", func(m *Model) { m.ov.HeadOID = "new" }, tSeenReading.In(i18n.Ja)},
		{"the range on the head before", func(m *Model) {
			d := *m.diff
			d.HeadOID = "old"
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &d
		}, tSeenReading.In(i18n.Ja)},
		{"the marks not read", func(m *Model) { m.fseen.marks = nil }, tSeenNoMarks.In(i18n.Ja)},
		{"put back in the whole", func(m *Model) {
			d := *m.diff
			d.Files = seenFiles("back.go")
			digestFiles(d.Files)
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &d
		}, tSeenPutBack.In(i18n.Ja)},
	} {
		m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go"))
		onLine(t, m, "three")
		tc.mod(m)
		m.Update(keyMsg("v"))
		if m.status != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, m.status, tc.want)
		}
		if len(c.fileSeen) != 0 || m.fseen.busy != 0 {
			t.Errorf("%s: a mark was written", tc.name)
		}
	}
}

// The marks are of the whole change's diff, whatever range they are put on; a file the
// whole does not have is not counted nor gone to.
func TestDiffSeenOnRange(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go"))
	d := *m.diff
	d.Files = seenFiles("a.go", "back.go", "c.go")
	digestFiles(d.Files)
	for i := range d.Files {
		d.Files[i].Digest = [32]byte{9} // (the range's own, never to be written)
	}
	m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &d
	screenOf(m)
	seenKeys(m, "v")
	wantStatus(t, m, "✓ a.go を見た ・ 残り 1 ・ 変更全体について付けました")
	if want := map[[32]byte][32]byte{m.diff.Files[0].PathKey: m.diff.Files[0].Digest}; !maps.Equal(c.fileSeen, want) {
		t.Errorf("not the whole diff's digest is written")
	}
	seenKeys(m, "]", "v")
	if m.dview.file != 2 {
		t.Errorf("]v did not pass the file put back: file %d", m.dview.file)
	}
	seenKeys(m, "v")
	wantStatus(t, m, "✓ この範囲は全部見ました (2 ファイル) ・ 変更全体について付けました")
}

// A path given twice (its type changed) is one file to see.
func TestDiffSeenPathTwice(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, seenFiles("a.go", "b", "b", "c.go"))
	wantOnScreen(t, screenOf(m), "残り 3")
	seenKeys(m, "]", "v", "v")
	if m.dview.file != 1 {
		t.Fatalf("]v: file %d", m.dview.file)
	}
	if s := screenOf(m); strings.Count(s, "✓ M b") != 2 || !strings.Contains(s, "残り 2") {
		t.Errorf("one mark is not on both:\n%s", s)
	}
	seenKeys(m, "]", "v", "v", "[", "v")
	if m.dview.file != 0 {
		t.Errorf("[v: file %d", m.dview.file)
	}
}

// An overview read before a mark was written does not take it off the screen; another
// process's marks come with the next one; one whose marks cannot be read shows none.
func TestDiffSeenRead(t *testing.T) {
	t.Parallel()
	m, q, c := seenModel(120, 40, seenFiles("a.go", "b.go"))
	old := m.loadOverview()()
	seenKeys(m, "v")
	m.ovRead = readSpan{} // (as if it were the newer of the two)
	m.Update(old)
	if s, _ := m.seenOf(&m.diff.Files[0]); s != readmodel.FileSeen {
		t.Error("a reading begun before the mark took it off")
	}
	q.write(c.ov.ID, func(c *fakeChange) {
		c.fileSeen = map[[32]byte][32]byte{m.diff.Files[1].PathKey: m.diff.Files[1].Digest}
	})
	pumpUpdate(m, m.reload())
	if s := screenOf(m); !strings.Contains(s, " ✓ M b.go") || strings.Contains(s, " ✓ M a.go") {
		t.Errorf("another process's marks are not shown:\n%s", s)
	}
	q.write(c.ov.ID, func(c *fakeChange) { c.fileSeenErr = errors.New("broken") })
	m.setStatus("")
	pumpUpdate(m, m.reload())
	if s := screenOf(m); m.isErr || strings.Contains(s, "残り") || !strings.Contains(s, "ファイル (2)") {
		t.Errorf("the marks not read keep something from the screen:\n%s", s)
	}
}

// failingMarks is a SeenMarker whose MarkFileSeen fails.
type failingMarks struct {
	SeenMarker
	err error
}

func (f failingMarks) MarkFileSeen(context.Context, actor.Actor, app.FileSeenInput) error {
	return f.err
}

// A mark not written is not shown; one on its way is waited for; one of a change left is
// put on nothing.
func TestDiffSeenWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err   error
		want  string
		isErr bool
	}{
		{app.ErrChanged, "差分が変わりました。読み直しました", false},
		{errors.New("disk full"), "disk full", true},
	} {
		m, _, _ := seenModel(120, 40, seenFiles("a.go", "b.go"))
		m.opt.Seen = failingMarks{err: tc.err}
		seenKeys(m, "v")
		if m.status != tc.want || m.isErr != tc.isErr || len(m.fseen.marks) != 0 || m.fseen.busy != 0 {
			t.Errorf("%v: %q (error %v), %d marks", tc.err, m.status, m.isErr, len(m.fseen.marks))
		}
	}
	m, _, _ := seenModel(120, 40, seenFiles("a.go", "b.go"))
	_, first := m.Update(keyMsg("v"))
	if _, second := m.Update(keyMsg("v")); second != nil && m.fseen.busy == 0 {
		t.Error("v is taken again while a mark is written")
	}
	pumpUpdate(m, first)
	if len(m.fseen.marks) != 1 {
		t.Errorf("%d marks after v twice at once", len(m.fseen.marks))
	}
	_, late := m.Update(keyMsg("v"))
	m.changeID, m.fseen = "chg_other", fileSeenState{marks: map[[32]byte][32]byte{{1}: {2}}}
	pumpUpdate(m, late)
	if len(m.fseen.marks) != 1 || m.fseen.at != 0 {
		t.Error("the end of a write is put on another change")
	}
}

// The marks at each width, and in ASCII: no line is wider than the screen, and the file's
// name and its mark are both on the diff's title.
func TestDiffSeenWidths(t *testing.T) {
	t.Parallel()
	long := "internal/" + strings.Repeat("deep/", 12) + "retry.go"
	for _, w := range []int{60, 80, 120} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _, _ := seenModel(w, 24, seenFiles(long, "docs/upload.md"))
			m.lang = l
			seenKeys(m, "v")
			s := screenOf(m)
			for _, line := range strings.Split(s, "\n") {
				if cellWidth(line) > w {
					t.Errorf("%d %v: %d cells: %q", w, l, cellWidth(line), line)
				}
			}
			wantOnScreen(t, s, "retry.go (1/2)", tPanelSeen.In(l))
			if w < navWide {
				wantOnScreen(t, s, tPanelLeft.F(l, 1))
			}
			seenKeys(m, "]")
			if hint := tHintBracketDiff.In(l); w >= 80 {
				wantOnScreen(t, screenOf(m), hint)
			} else {
				wantOnScreen(t, screenOf(m), "]v")
			}
		}
	}
}

// What is said of a mark counts the files of the range it was put on: with another on the
// screen by then, or none read yet, it counts none. All seen fits the narrow screens whole.
func TestDiffSeenSaid(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(m *Model){
		"not read yet":       func(m *Model) { m.dview.rng.mode = app.RangeSinceReview },
		"one thread's fixes": func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff },
	} {
		m, _, _ := seenModel(120, 40, seenFiles("a.go", "b.go"))
		_, late := m.Update(keyMsg("v"))
		move(m)
		pumpUpdate(m, late)
		if m.status != "✓ a.go を見た" {
			t.Errorf("%s: %q", name, m.status)
		}
	}
	m, _, _ := seenModel(120, 40, seenFiles("a.go", "b.go"))
	m.dview.rng.mode = app.RangeSinceReview // (its diff on its way)
	for _, keys := range [][]string{{"v"}, {"]", "v"}} {
		m.setStatus("")
		press(m, keys...)
		wantStatus(t, m, "差分を読み直しています")
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m, _, _ := seenModel(80, 24, seenFiles("a.go", "b.go"))
		m.lang = l
		seenKeys(m, "v", "]", "v", "v")
		wantOnScreen(t, screenOf(m), tSeenAllShort.F(l, 2))
	}
}

// hintCasesSeen are the keys' lines of the diff once the marks are read (TestKeyHintsTable).
func hintCasesSeen() []hintCase {
	marks := func(m *Model) {
		digestFiles(m.diff.Files)
		m.fseen.marks = map[[32]byte][32]byte{}
	}
	on := func(files []readmodel.DiffFile, mod func(m *Model), ok func(r row) bool) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, files, func(m *Model) {
				marks(m)
				if mod != nil {
					mod(m)
				}
			})
			if ok != nil {
				onRow(t, m, ok)
			}
			return m
		}
	}
	three := func(r row) bool { return r.kind == rowLine && strings.Contains(string(r.line.Text), "three") }
	sample := []readmodel.DiffFile{sampleFile()}
	md := sampleFile()
	md.Path = "docs/a.md"
	big := readmodel.DiffFile{Path: "big.go", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: largeLines + 1}}}
	for i := range largeLines + 1 {
		big.Hunks[0].Lines = append(big.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Text: "x"})
	}
	return []hintCase{
		{"seen: line", on(sample, nil, three), []string{"c", "V", "v", "n/N", "R", "?"}, []i18n.Text{tKeySee}},
		{"seen: line of a file seen", on(sample, func(m *Model) {
			m.fseen.marks[m.diff.Files[0].PathKey] = m.diff.Files[0].Digest
		}, three), []string{"c", "V", "v", "n/N", "R", "?"}, []i18n.Text{tKeyUnsee}},
		{"seen: line, no last review", on(sample, func(m *Model) { m.ov.ReviewedOID = "" }, three), []string{"c", "V", "v", "n/N", "}/{", "?"}, nil},
		{"seen: theirs, line", on(sample, func(m *Model) { m.ov.Role = "theirs" }, three), []string{"c", "i", "V", "v", "R", "?"}, []i18n.Text{tKeyDraftToSend}},
		{"seen: theirs, line, no last review", on(sample, func(m *Model) { m.ov.Role, m.ov.ReviewedOID = "theirs", "" }, three),
			[]string{"c", "i", "V", "v", "}/{", "?"}, []i18n.Text{tKeyDraftToSend}},
		{"seen: Markdown", on([]readmodel.DiffFile{md}, nil, three), []string{"c", "V", "v", "p", "R", "?"}, nil},
		{"seen: big file", on([]readmodel.DiffFile{big}, nil, func(r row) bool { return r.kind == rowLarge }), []string{"enter", "v", "n/N", "?"}, nil},
		{"seen: binary", on([]readmodel.DiffFile{{Path: "b.png", Status: "added", Binary: true}}, nil, nil), []string{"v", "n/N", "?"}, nil},
		{"spaces hidden: line", on(sample, spacesHidden, three), []string{"c", "V", "v", "n/N", "w", "?"}, []i18n.Text{tKeySpaceBack}},
		{"spaces hidden: theirs, line", on(sample, func(m *Model) { m.ov.Role = "theirs"; spacesHidden(m) }, three), []string{"c", "i", "V", "v", "w", "?"}, nil},
		{"spaces hidden: a hunk folded", on([]readmodel.DiffFile{spaceFile("a.go", spaceHunkOf(1, 1, "-three", "+\tthree"))}, spacesHidden,
			func(r row) bool { return r.kind == rowSpace }), []string{"enter", "v", "n/N", "w", "?"}, []i18n.Text{tKeySpaceOpen}},
		{"seen: hunk's heading", on(sample, nil, func(r row) bool { return r.kind == rowHunk }), []string{"v", "}/{", "n/N", "R", "?"}, nil},
		{"seen: file tree", on(sample, func(m *Model) { m.dview.treeFocus = true }, nil), []string{"enter", "v", "l", "?"}, nil},
		{"seen: file list", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := on(sample, nil, nil)(t, l, w, h)
			m.pushView(&filesView{})
			return m
		}, []string{"enter", "v", "]v", "?"}, nil},
		{"seen: one thread's fixes", on(sample, func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff }, three), []string{"esc", "n/N", "?"}, nil},
	}
}

// v on the real reads and writes, to the screen: the fix commit takes the mark off.
func TestDiffSeenOnWire(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	opt := f.options()
	opt.Seen = f.tui.Review // as cmd/yugao/tui.go does
	r := start(t, opt)
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("d")
	r.waitFor("ファイル 1 ・ 残り 1")
	r.key("v")
	r.waitFor("✓ 全部見ました (1 ファイル)")
	r.waitFor("✓ M a.go")
	r.key("ctrl+r")
	r.waitFor("↻ M a.go")
}
