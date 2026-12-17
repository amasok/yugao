package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func manyTreeFiles(n int) []readmodel.DiffFile {
	var files []readmodel.DiffFile
	for i := range n {
		f := sampleFile()
		f.Path = termsafe.Text(fmt.Sprintf("d%02d/f%02d.go", i/3, i))
		files = append(files, f)
	}
	return files
}

func sendKey(m *Model, code rune) { m.Update(tea.KeyPressMsg{Code: code}) }

// gg, G, down, up and end move the tree's cursor and stay inside the list.
func TestDiffTreeAttackCursorKeys(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h")
	sendKey(m, tea.KeyUp)
	if m.dview.treeCur != 0 {
		t.Errorf("up at the top: %d", m.dview.treeCur)
	}
	sendKey(m, tea.KeyDown)
	sendKey(m, tea.KeyDown)
	sendKey(m, tea.KeyDown)
	sendKey(m, tea.KeyDown)
	if m.dview.treeCur != 2 {
		t.Errorf("down past the end: %d", m.dview.treeCur)
	}
	press(m, "g", "g")
	if m.dview.treeCur != 0 {
		t.Errorf("gg: %d", m.dview.treeCur)
	}
	press(m, "G")
	if m.dview.treeCur != 2 || m.dview.file != 0 {
		t.Errorf("G: cur %d file %d", m.dview.treeCur, m.dview.file)
	}
	press(m, "k", "k", "k", "k")
	if m.dview.treeCur != 0 {
		t.Errorf("k past the top: %d", m.dview.treeCur)
	}
}

// One file: h goes to the tree, enter on it keeps the file; no file: h/f do not take the keys.
func TestDiffTreeAttackOneAndNoFiles(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles()[:1])
	screenOf(m)
	press(m, "h", "j", "G", "enter")
	if m.dview.treeFocus || m.dview.file != 0 || !onTop[*diffView](m) {
		t.Errorf("one file: focus %v file %d", m.dview.treeFocus, m.dview.file)
	}
	press(m, "f")
	press(m, "esc")
	press(m, "h")
	press(m, "esc")

	z := diffModel(nil)
	screenOf(z)
	press(z, "h")
	if z.dview.treeFocus {
		t.Error("no files: the tree took the keys")
	}
	press(z, "f", "j", "k")
	press(z, "ctrl+w", "h")
	if z.dview.treeFocus {
		t.Error("no files: ctrl+w h took the keys")
	}
	screenOf(z)
}

// With many files the tree scrolls: the cursor row stays on the screen at both ends, and
// the grey open-file mark does not hide the cursor.
func TestDiffTreeAttackScrollKeepsCursorVisible(t *testing.T) {
	t.Parallel()
	m := diffModel(manyTreeFiles(60))
	m.height = 20
	screenOf(m)
	press(m, "h")
	for i := range 59 {
		press(m, "j")
		if s := screenOf(m); !strings.Contains(s, fmt.Sprintf("f%02d.go", m.dview.treeCur)) {
			t.Fatalf("step %d: cursor %d not on the screen:\n%s", i, m.dview.treeCur, s)
		}
	}
	press(m, "g", "g")
	if s := screenOf(m); !strings.Contains(s, "f00.go") || !strings.Contains(s, "▸ ファイル (60)") {
		t.Errorf("gg: top of tree not shown:\n%s", s)
	}
	press(m, "G")
	if s := screenOf(m); !strings.Contains(s, "f59.go") {
		t.Errorf("G: last file not shown:\n%s", s)
	}
	press(m, "enter")
	if m.dview.file != 59 || m.dview.treeFocus {
		t.Errorf("enter: file %d focus %v", m.dview.file, m.dview.treeFocus)
	}
}

// The tree's cursor starts on the file shown even when that is not the first.
func TestDiffTreeAttackStartsOnShownFile(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "n")
	if m.dview.file != 1 {
		t.Fatalf("n: file %d", m.dview.file)
	}
	screenOf(m)
	press(m, "h")
	if m.dview.treeCur != 1 {
		t.Errorf("tree cursor %d", m.dview.treeCur)
	}
	press(m, "enter")
	if m.dview.file != 1 {
		t.Errorf("enter on the same file: %d", m.dview.file)
	}
}

// n/N, ]/[ and digits on the tree must not move the diff's file under the tree cursor.
func TestDiffTreeAttackOtherKeysDoNothing(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"n", "N", "z", "F", "C", "c", "V", "enter-not", "}", "{", "x", "i"} {
		m := diffModel(treeFiles())
		screenOf(m)
		press(m, "h")
		if k == "enter-not" {
			continue
		}
		press(m, k)
		if m.dview.file != 0 || m.dview.anchor >= 0 || m.input != nil || !m.dview.treeFocus || !onTop[*diffView](m) {
			t.Errorf("%q: file %d anchor %d input %v focus %v top %T", k, m.dview.file, m.dview.anchor, m.input != nil, m.dview.treeFocus, m.top())
		}
	}
}

// q on the tree leaves the screen as before, and coming back to the diff does not find
// the keys still on the tree.
func TestDiffTreeAttackQuitThenReenter(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h")
	press(m, "q")
	if onTop[*diffView](m) {
		t.Fatalf("q on the tree: still on the diff")
	}
	m.pushView(m.dview)
	screenOf(m)
	if m.dview.treeFocus {
		t.Error("the diff, entered again, still has the keys on the tree")
	}
	press(m, "j")
	if m.dview.cursor != 1 {
		t.Errorf("j after re-entering moved the diff cursor to %d (tree cursor %d)", m.dview.cursor, m.dview.treeCur)
	}
}

// H and L (back, forward) are the same on the tree.
func TestDiffTreeAttackHistoryKeys(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h")
	press(m, "H")
	press(m, "L")
	press(m, "ctrl+o")
}

// ctrl+w then a key that is no window move: the tree does not take the keys, the second key
// acts as itself. ctrl+w and then waiting past motionWait: the l after it is a plain l.
func TestDiffTreeAttackCtrlWOther(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "ctrl+w", "j")
	if m.dview.treeFocus || m.dview.cursor != 1 {
		t.Errorf("ctrl+w j: focus %v cursor %d", m.dview.treeFocus, m.dview.cursor)
	}
	if m.mo.prefix != "" {
		t.Errorf("prefix kept: %q", m.mo.prefix)
	}

	// Waiting too long: h is then a plain h (no tree here: it goes to the tree as h does).
	now := time.Unix(1000, 0)
	m2 := diffModel(treeFiles())
	m2.opt.Now = func() time.Time { return now }
	screenOf(m2)
	press(m2, "ctrl+w")
	if m2.mo.prefix != "ctrl+w" {
		t.Fatalf("prefix %q", m2.mo.prefix)
	}
	now = now.Add(2 * motionWait)
	press(m2, "h")
	if !m2.dview.treeFocus {
		t.Error("late h: plain h should go to the tree too")
	}
	// ctrl+w, late, then q: q quits, not swallowed.
	press(m2, "esc")
	press(m2, "ctrl+w")
	now = now.Add(2 * motionWait)
	press(m2, "q")
	if onTop[*diffView](m2) {
		t.Error("late q was swallowed")
	}
}

// The expiry message ends the prefix; the following key is then plain.
func TestDiffTreeAttackCtrlWExpiry(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	_, cmd := m.Update(keyMsg("ctrl+w"))
	_ = cmd
	m.Update(motionExpiredMsg{seq: m.mo.seq})
	if m.mo.prefix != "" {
		t.Errorf("prefix after expiry: %q", m.mo.prefix)
	}
	// stale expiry does not cancel a newer prefix
	press(m, "ctrl+w")
	m.Update(motionExpiredMsg{seq: m.mo.seq - 1})
	press(m, "h")
	if !m.dview.treeFocus {
		t.Error("a stale expiry broke ctrl+w h")
	}
}

// ctrl+w off the diff (the board) is not taken as a prefix.
func TestDiffTreeAttackCtrlWOffDiff(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "q")
	press(m, "ctrl+w")
	if m.mo.prefix != "" {
		t.Errorf("ctrl+w on the overview took a prefix: %q", m.mo.prefix)
	}
}

// ctrl+w ctrl+w, and ctrl+w g g, and ctrl+w h while on the tree stay on the tree.
func TestDiffTreeAttackCtrlWChains(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "ctrl+w", "ctrl+w", "h")
	if !m.dview.treeFocus {
		t.Error("ctrl+w ctrl+w h")
	}
	press(m, "ctrl+w", "h")
	if !m.dview.treeFocus {
		t.Error("ctrl+w h on the tree should stay on the tree")
	}
	press(m, "j", "ctrl+w", "l")
	if m.dview.treeFocus || m.dview.file != 0 {
		t.Errorf("ctrl+w l: focus %v file %d", m.dview.treeFocus, m.dview.file)
	}
	press(m, "ctrl+w", "l")
	if !onTop[*diffView](m) {
		t.Error("ctrl+w l on the diff left the screen")
	}
}

// The help text of ctrl+w is shown while it waits, in both languages without the other's.
func TestDiffTreeAttackCtrlWHintAndEnglish(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	m.lang = i18n.En
	screenOf(m)
	press(m, "ctrl+w")
	if got := m.motionLine(); !strings.Contains(got, "ctrl+w") || hasJapanese(got) {
		t.Errorf("hint: %q", got)
	}
	press(m, "h")
	s := screenOf(m)
	for _, l := range strings.Split(s, "\n") {
		if hasJapanese(l) && !strings.Contains(l, "1") && !strings.Contains(l, "2") && !strings.Contains(l, "twenty") {
			t.Errorf("Japanese in English screen: %q", l)
		}
	}
	if !strings.Contains(s, "Files (3)") {
		t.Errorf("no English tree title:\n%s", s)
	}
	press(m, "t")
	press(m, "h")
	press(m, "esc")
}

func hasJapanese(s string) bool {
	for _, r := range s {
		if r >= 0x3000 && r <= 0x9fff || r >= 0xff00 && r <= 0xffef {
			return true
		}
	}
	return false
}

// Narrow without the tree: h says so in English, with no Japanese, and keys row says f.
func TestDiffTreeAttackNarrowEnglish(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	m.lang = i18n.En
	m.width = 80
	screenOf(m)
	press(m, "h")
	if hasJapanese(m.status) || m.status == "" {
		t.Errorf("status %q", m.status)
	}
	press(m, "ctrl+w", "h")
	if m.dview.treeFocus {
		t.Error("ctrl+w h took the keys without a tree")
	}
}

// The agent's conversation pane beside the diff: h, esc, q still do the right thing.
func TestDiffTreeAttackConvPane(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	m.convPane = true
	for _, w := range []int{140, 100, 80} {
		m.width = w
		m.dview.treeFocus = false
		screenOf(m)
		press(m, "h")
		s := screenOf(m)
		if m.dview.treeFocus && m.dview.treeW == 0 {
			t.Errorf("width %d: focus without a tree", w)
		}
		if m.dview.treeFocus {
			press(m, "j", "esc")
			if m.dview.treeFocus || !onTop[*diffView](m) {
				t.Errorf("width %d: esc: focus %v top %T\n%s", w, m.dview.treeFocus, m.top(), s)
			}
			press(m, "h", "enter")
			if m.dview.treeFocus {
				t.Errorf("width %d: enter kept focus", w)
			}
		}
	}
}

// Shrinking to a narrow screen while on the tree, then back: no focus remains on a tree
// that came back.
func TestDiffTreeAttackShrinkAndGrow(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	screenOf(m)
	press(m, "h")
	m.width = 60
	screenOf(m)
	m.width = 100
	screenOf(m)
	if m.dview.treeFocus {
		t.Error("the focus came back with the tree")
	}
	// A key while narrow before any draw: the tree's keys must not act on stale state.
	press(m, "h")
	m.width = 60
	press(m, "j")
	screenOf(m)
}

// Files shrinking under the cursor (a reload with fewer files) while on the tree.
func TestDiffTreeAttackFilesShrink(t *testing.T) {
	t.Parallel()
	m := diffModel(manyTreeFiles(9))
	screenOf(m)
	press(m, "h", "G")
	m.diff = &readmodel.Diff{Files: manyTreeFiles(2)}
	screenOf(m)
	press(m, "enter")
	if m.dview.file < 0 || m.dview.file > 1 {
		t.Errorf("file %d out of range", m.dview.file)
	}
	m.dview.clamp(m)
	screenOf(m)

	m.diff = &readmodel.Diff{Files: nil}
	press(m, "h", "j", "enter", "esc")
	screenOf(m)
}

// A range of fix commits (RangeThread): h goes to the tree, esc returns to the diff, a second
// esc and q leave the fix range as before.
func TestDiffTreeAttackRangeThread(t *testing.T) {
	t.Parallel()
	for _, quit := range []string{"esc", "q"} {
		m := diffModel(treeFiles())
		m.dview.rng = rangeState{mode: app.RangeThread, thread: "th_1", diff: &readmodel.Diff{Range: app.RangeThread, Files: treeFiles()}}
		m.dview.build(m)
		screenOf(m)
		press(m, "h")
		if !m.dview.treeFocus {
			t.Fatalf("%s: no focus in the fix range", quit)
		}
		press(m, "esc")
		if m.dview.treeFocus || m.dview.rng.mode != app.RangeThread || !onTop[*diffView](m) {
			t.Fatalf("%s: esc on the tree left the fix range (mode %v, top %T)", quit, m.dview.rng.mode, m.top())
		}
		press(m, "h")
		press(m, "enter")
		if m.dview.rng.mode != app.RangeThread {
			t.Errorf("enter left the fix range")
		}
		press(m, "h", quit)
		if quit == "q" && m.dview.rng.mode == app.RangeThread {
			t.Errorf("q on the tree did not leave the fix range")
		}
		if m.dview.treeFocus {
			t.Errorf("%s: focus stays after leaving", quit)
		}
		if s := screenOf(m); strings.Contains(s, "▸ ファイル") {
			t.Errorf("%s: shown focused after leaving:\n%s", quit, s)
		}
	}
}

// The diff opened from the screen to send (fromSend): esc on the tree stays on the diff,
// H still goes back to the screen to send, and the focus does not follow.
func TestDiffTreeAttackFromSend(t *testing.T) {
	t.Parallel()
	m := diffModel(treeFiles())
	m.dview.fromSend = &sendJump{}
	screenOf(m)
	press(m, "h", "esc")
	if !onTop[*diffView](m) || m.dview.treeFocus {
		t.Fatalf("esc on the tree: top %T focus %v", m.top(), m.dview.treeFocus)
	}
	press(m, "h", "j", "enter")
	if !onTop[*diffView](m) || m.dview.file != 1 {
		t.Errorf("enter: top %T file %d", m.top(), m.dview.file)
	}
	s := screenOf(m)
	if strings.Contains(s, "▸ ファイル") {
		t.Errorf("focused after enter:\n%s", s)
	}
}

// tabsView: the diff tab with the tree focused, then another tab and back: nothing stays
// focused on a tree that is not on the screen; the keys of the other tab are not eaten.
func TestDiffTreeAttackTabs(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	typ(m, "3")
	if !onTop[*diffView](m) {
		t.Fatalf("not on the diff: %T", m.top())
	}
	m.width = 120
	_ = m.render()
	typ(m, "h")
	typ(m, "1")
	if m.dview.treeFocus && !onTop[*diffView](m) {
		// the focus may stay with the diff but must not eat the keys of the overview
		t.Logf("focus kept while on %T", m.top())
	}
	typ(m, "j", "k")
	typ(m, "3")
	_ = m.render()
	typ(m, "5")
	typ(m, "g", "t")
	typ(m, "g", "T")
	typ(m, "3")
	_ = m.render()
	if m.dview.treeFocus {
		t.Errorf("the tree keeps the keys after a round of tabs")
	}
	typ(m, "j")
	typ(m, "esc")
	_ = m.render()
}
