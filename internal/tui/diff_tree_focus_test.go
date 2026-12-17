package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// treeFiles are three files for the file tree (#205).
func treeFiles() []readmodel.DiffFile {
	var files []readmodel.DiffFile
	for _, p := range []string{"a.go", "b.go", "c.go"} {
		f := sampleFile()
		f.Path = termsafe.Text(p)
		files = append(files, f)
	}
	return files
}

// h and ctrl+w h go to the file tree beside the diff; j/k move in it, enter shows the
// file and gives the keys back to the diff, without the full list (#205).
func TestDiffTreeFocus(t *testing.T) {
	t.Parallel()
	for _, into := range [][]string{{"h"}, {"ctrl+w", "h"}, {"f"}} {
		m := diffModel(treeFiles())
		screenOf(m) // the tree is drawn beside the diff (width 100)
		press(m, into...)
		if !m.dview.treeFocus || !onTop[*diffView](m) {
			t.Fatalf("%v: focus %v, top %T", into, m.dview.treeFocus, m.top())
		}
		s := screenOf(m)
		if !strings.Contains(s, "▸ ファイル (3)") || !strings.Contains(s, "enter そのファイルへ") {
			t.Errorf("%v: the tree's focus is not shown:\n%s", into, s)
		}
		press(m, "j", "j", "j", "k")
		if m.dview.treeCur != 1 || m.dview.file != 0 {
			t.Fatalf("%v: tree cursor %d, file %d", into, m.dview.treeCur, m.dview.file)
		}
		press(m, "enter")
		if m.dview.treeFocus || m.dview.file != 1 || !onTop[*diffView](m) {
			t.Errorf("%v: after enter focus %v file %d top %T", into, m.dview.treeFocus, m.dview.file, m.top())
		}
	}
}

// l, ctrl+w l and esc go back to the diff without choosing; esc does not leave the screen.
func TestDiffTreeBack(t *testing.T) {
	t.Parallel()
	for _, back := range [][]string{{"l"}, {"ctrl+w", "l"}, {"esc"}} {
		m := diffModel(treeFiles())
		screenOf(m)
		press(m, "h", "j")
		press(m, back...)
		if m.dview.treeFocus || m.dview.file != 0 || !onTop[*diffView](m) {
			t.Errorf("%v: focus %v file %d top %T", back, m.dview.treeFocus, m.dview.file, m.top())
		}
		if s := screenOf(m); strings.Contains(s, "▸ ファイル") {
			t.Errorf("%v: still shown as focused:\n%s", back, s)
		}
	}
}

// On the tree, the diff's keys for lines do nothing (c opens no input), and j moves the
// tree's cursor, not the diff's.
func TestDiffTreeSwallowsLineKeys(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h", "j", "c", "V")
	if m.input != nil || m.dview.anchor >= 0 || m.dview.cursor != 0 {
		t.Errorf("input %v anchor %d cursor %d", m.input != nil, m.dview.anchor, m.dview.cursor)
	}
}

// Under a width of 100 with the tree hidden, f is the full list as before and h says the
// tree is not shown; with t showing it, h goes to it, and t hiding it gives the keys back.
func TestDiffTreeNarrow(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	m.width = 80
	screenOf(m)
	press(m, "h")
	if m.dview.treeFocus || m.status != tTreeNotShown.In(m.lang) {
		t.Errorf("h without the tree: focus %v status %q", m.dview.treeFocus, m.status)
	}
	press(m, "f")
	if _, ok := m.top().(*filesView); !ok {
		t.Fatalf("f without the tree: top %T", m.top())
	}
	press(m, "q", "t")
	screenOf(m)
	press(m, "h")
	if !m.dview.treeFocus {
		t.Fatal("h with t's tree: no focus")
	}
	press(m, "t")
	if m.dview.treeFocus {
		t.Error("t hid the tree but the keys stay on it")
	}
	press(m, "f")
	if _, ok := m.top().(*filesView); !ok {
		t.Errorf("f after t hid the tree: top %T", m.top())
	}
}

// The tree drawn narrower (the window shrank) gives the keys back to the diff.
func TestDiffTreeGoneOnResize(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h")
	m.width = 80
	screenOf(m)
	if m.dview.treeFocus {
		t.Error("the tree is gone but the keys stay on it")
	}
}
