package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on v, ]v and [v (file_seen.go, #432).

// A diff with no file takes the keys and writes nothing, on the diff and on the list.
func TestAttackSeenEmptyDiff(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, nil)
	seenKeys(m, "v", "]", "v", "[", "v")
	m.pushView(&filesView{})
	seenKeys(m, "v", "]", "v", "[", "v", "v")
	screenOf(m)
	if len(c.fileSeen) != 0 || m.fseen.busy != 0 || m.isErr {
		t.Errorf("%d marks, busy %d, %q", len(c.fileSeen), m.fseen.busy, m.status)
	}
}

// The files go from under the cursors of the list and the tree: the keys write no mark on a
// file that is not there, and ]v still finds those left.
func TestAttackSeenFilesShrinkUnderCursor(t *testing.T) {
	t.Parallel()
	for _, on := range []string{"tree", "list", "diff"} {
		m, q, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go", "d.go"))
		fv := &filesView{}
		switch on {
		case "tree":
			seenKeys(m, "h", "G")
		case "list":
			m.pushView(fv)
			seenKeys(m, "G")
		default:
			m.gotoFile(3)
		}
		moveHead(m, q, c, "c", func(f []readmodel.DiffFile) []readmodel.DiffFile { return f[:2] })
		screenOf(m)
		seenKeys(m, "]", "v", "[", "v", "v")
		screenOf(m)
		if m.isErr || len(c.fileSeen) > 1 {
			t.Errorf("%s: %d marks, %q", on, len(c.fileSeen), m.status)
		}
		for k := range c.fileSeen {
			if k != m.diff.Files[0].PathKey && k != m.diff.Files[1].PathKey {
				t.Errorf("%s: a mark on a file that is gone", on)
			}
		}
	}
}

// Keys hit fast while the first mark is on its way: one mark, on the file v was pressed on,
// whatever the screen shows by the time it is written.
func TestAttackSeenFastKeysWhileWriting(t *testing.T) {
	t.Parallel()
	for name, meanwhile := range map[string]func(m *Model){
		"another file":  func(m *Model) { seenKeys(m, "n", "v", "v") },
		"the tree":      func(m *Model) { seenKeys(m, "h", "j", "j", "v") },
		"the list":      func(m *Model) { m.pushView(&filesView{cur: 2}); seenKeys(m, "v", "v") },
		"left the diff": func(m *Model) { seenKeys(m, "q") },
		"range":         func(m *Model) { seenKeys(m, "R", "v") },
		"read again":    func(m *Model) { pumpUpdate(m, m.reload()) },
	} {
		m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go", "c.go"))
		_, write := m.Update(keyMsg("v"))
		meanwhile(m)
		pumpUpdate(m, write)
		screenOf(m)
		if len(c.fileSeen) != 1 || c.fileSeen[m.diff.Files[0].PathKey] != m.diff.Files[0].Digest || m.fseen.busy != 0 || m.isErr {
			t.Errorf("%s: %d marks, busy %d, %q", name, len(c.fileSeen), m.fseen.busy, m.status)
		}
		if s, _ := m.seenOf(&m.diff.Files[0]); s != readmodel.FileSeen {
			t.Errorf("%s: the mark is not shown", name)
		}
	}
}

// v typed into an input is a letter of it, not a mark.
func TestAttackSeenTypedIntoSearch(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go"))
	seenKeys(m, "/", "v", "]", "v")
	wantOnScreen(t, screenOf(m), "/v]v")
	if len(c.fileSeen) != 0 || m.dview.file != 0 {
		t.Errorf("%d marks, file %d", len(c.fileSeen), m.dview.file)
	}
}

// What is said of files changed keeps an error on the screen, and comes once after it.
func TestAttackSeenChangedKeepsError(t *testing.T) {
	t.Parallel()
	m, q, c := seenModel(120, 40, seenFiles("a.go", "b.go"))
	seenKeys(m, "v")
	m.setErr(errors.New("no network"))
	moveHead(m, q, c, "c", editFile("a.go", "THREE"))
	if !m.isErr || m.status != "no network" {
		t.Fatalf("the error is gone: %q (error %v)", m.status, m.isErr)
	}
	m.setStatus("")
	pumpUpdate(m, m.reload())
	wantStatus(t, m, "↻ 見たあとに 1 ファイルが変わりました ・ ]v で次の見ていないファイルへ")
	m.setStatus("")
	pumpUpdate(m, m.reload())
	wantStatus(t, m, "")
}

// Long wide names, names with control characters and marks of each kind, on the diff, the
// tree and the list: no line is wider than the screen and no control character comes out.
func TestAttackSeenWidthsOddNames(t *testing.T) {
	t.Parallel()
	odd := []string{
		strings.Repeat("深い階層/", 14) + strings.Repeat("あ", 50) + ".go",
		"a\x1b[2Jb\rc\nd\te.go",
		"\u202egnp.exe",
		strings.Repeat("e\u0301", 90) + ".go",
	}
	var raw []anchor.File
	for _, p := range odd {
		raw = append(raw, anchor.File{Path: p, Status: anchor.Modified, Hunks: []anchor.Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
			Lines: []anchor.Line{{Kind: anchor.Del, Old: 1, Text: "x"}, {Kind: anchor.Add, New: 1, Text: "y"}}}}})
	}
	for _, w := range []int{60, 80, 120} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, q, c := seenModel(w, 24, readmodel.FromDiff(raw))
			m.lang = l
			check := func(where string) {
				t.Helper()
				s := screenOf(m)
				for _, line := range strings.Split(s, "\n") {
					if cellWidth(line) > w {
						t.Errorf("%d %v %s: %d cells: %q", w, l, where, cellWidth(line), line)
					}
				}
				if strings.ContainsAny(s+m.status, "\x1b\r\t\u202e") {
					t.Errorf("%d %v %s: a control character: %q %q", w, l, where, m.status, s)
				}
			}
			seenKeys(m, "v")
			check("seen")
			moveHead(m, q, c, "c", func(f []readmodel.DiffFile) []readmodel.DiffFile {
				f[0].Digest = [32]byte{7}
				return f
			})
			check("changed")
			m.pushView(&filesView{})
			check("list")
			seenKeys(m, "j", "v", "j", "v", "j", "v", "k", "k", "k", "v")
			check("list, all seen")
			if _, left, _ := m.seenCount(); left != 0 {
				t.Errorf("%d %v: %d left", w, l, left)
			}
		}
	}
}

// While a range's diff is on its way, v puts no mark.
func TestAttackSeenRangeNotReadYet(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, seenFiles("a.go", "b.go"))
	m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, nil
	seenKeys(m, "v", "]", "v")
	screenOf(m)
	if len(c.fileSeen) != 0 || m.fseen.busy != 0 {
		t.Errorf("%d marks, busy %d", len(c.fileSeen), m.fseen.busy)
	}
}
