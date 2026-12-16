package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The history keeps 100 places however many are visited: pos stays on the last, H goes back
// over all of them and stops at the oldest kept, and L comes all the way forward.
func TestNavAttackHundredBoundary(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter")
	for i := 0; i < 130; i++ {
		typ(m, "d", "1") // the diff's tab and back to the overview's
		if n := len(m.nav.places); n > navMax || m.nav.pos != n-1 {
			t.Fatalf("round %d: places %d pos %d", i, n, m.nav.pos)
		}
	}
	for i := 0; i < navMax-1; i++ {
		typ(m, "H")
		if m.nav.pos != navMax-2-i {
			t.Fatalf("H %d: pos %d", i, m.nav.pos)
		}
	}
	if m.nav.pos != 0 {
		t.Fatalf("pos %d after going back over all", m.nav.pos)
	}
	typ(m, "H")
	if m.nav.pos != 0 || !strings.Contains(m.status, "これより前の場所はありません") {
		t.Errorf("H at the oldest: pos %d status %q", m.nav.pos, m.status)
	}
	for i := 0; i < navMax-1; i++ {
		typ(m, "L")
	}
	if m.nav.pos != navMax-1 {
		t.Errorf("pos %d after L over all", m.nav.pos)
	}
	typ(m, "L")
	if !strings.Contains(m.status, "これより先の場所はありません") {
		t.Errorf("L at the latest: status %q", m.status)
	}
}

// A visit after going back, at the cap, drops the way ahead and does not grow past the cap.
func TestNavAttackVisitAtCapAfterBack(t *testing.T) {
	t.Parallel()
	var n navStack
	for i := 0; i < 250; i++ {
		n.visit(navPlace{kind: navDiff, change: "c", fileIdx: i, file: termsafe.PathText(string(rune('a'+i%26)) + string(rune('a'+i/26)))})
		if len(n.places) > navMax || n.pos != len(n.places)-1 {
			t.Fatalf("visit %d: places %d pos %d", i, len(n.places), n.pos)
		}
	}
	if len(n.places) != navMax || n.pos != navMax-1 {
		t.Fatalf("places %d pos %d", len(n.places), n.pos)
	}
	n.pos = 10
	n.visit(navPlace{kind: navThreads, change: "c"})
	if len(n.places) != 12 || n.pos != 11 {
		t.Errorf("after a visit from 10: places %d pos %d", len(n.places), n.pos)
	}
	// Same spot rewrites, never adds.
	n.visit(navPlace{kind: navThreads, change: "c", cursor: 4})
	if len(n.places) != 12 || n.places[11].cursor != 4 {
		t.Errorf("same spot: places %d", len(n.places))
	}
}

// Places gone back to whose thread is gone, whose file is gone, or whose rows are fewer do
// not panic and show something drawable.
func TestNavAttackGoneTargets(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	c.ov.Threads = []readmodel.Thread{fakeWholeThread("thr_fake0000001", fakeComment("cmt_1", me, "x"))}
	m, _ := navModel(t, q)
	typ(m, "enter", "t", "enter")
	if !onTop[*threadView](m) {
		t.Fatalf("thread: top %T", m.top())
	}
	typ(m, "esc", "1", "d", "G") // esc on the comments' tab would leave the review screen
	if !onTop[*diffView](m) {
		t.Fatalf("diff: top %T", m.top())
	}
	typ(m, "esc", "esc")
	// The thread and the diff's file are gone, and the diff is one row.
	q.write(c.ov.ID, func(c *fakeChange) {
		c.ov.Threads = []readmodel.Thread{}
		c.diff.Files = []readmodel.DiffFile{{Path: "z.go", Status: "added", Hunks: []readmodel.DiffHunk{{
			NewStart: 1, NewLines: 1, Lines: []readmodel.DiffLine{{Kind: "add", New: 1, Text: "z"}}}}}}
	})
	for i := 0; i < 10; i++ {
		typ(m, "L")
		_ = screenOf(m)
	}
	for i := 0; i < 10; i++ {
		typ(m, "H")
		_ = screenOf(m)
	}
	// Going to the diff place by gh.
	typ(m, "g", "h")
	h, ok := m.top().(*historyView)
	if !ok {
		t.Fatalf("gh: top %T", m.top())
	}
	for i := range m.nav.places {
		h.cur = i
		typ(m, "enter")
		_ = screenOf(m)
		if !onTop[*historyView](m) {
			// went somewhere: come back to the history by gh
			typ(m, "g", "h")
			h, ok = m.top().(*historyView)
			if !ok {
				t.Fatalf("gh again: top %T", m.top())
			}
		}
	}
}

// The restored diff, whose file is gone, is on the first file with the cursor in the rows.
func TestNavAttackDiffFileGoneAndRowsFewer(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "G")
	if m.dview.cursor < 3 {
		t.Fatalf("cursor %d", m.dview.cursor)
	}
	typ(m, "esc")
	q.write(c.ov.ID, func(c *fakeChange) {
		c.diff.Files = []readmodel.DiffFile{{Path: "z.go", Status: "added", Hunks: []readmodel.DiffHunk{{
			NewStart: 1, NewLines: 1, Lines: []readmodel.DiffLine{{Kind: "add", New: 1, Text: "z"}}}}}}
	})
	navPump(m, m.loadOverview())
	navPump(m, m.loadGit(true))
	typ(m, "H", "L", "L")
	_ = screenOf(m)
	if onTop[*diffView](m) {
		d := m.dview
		if d.cursor < 0 || d.cursor >= len(d.rows) {
			t.Errorf("cursor %d of %d rows", d.cursor, len(d.rows))
		}
		if f := m.diffFile(); f == nil || f.Path != "z.go" {
			t.Errorf("file %v", f)
		}
	}
}

// Letters typed in a comment's input are letters, not keys that move.
func TestNavAttackInputTakesLetters(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "j", "j")
	press(m, "c")
	if m.input == nil {
		t.Fatalf("no input after c: top %T", m.top())
	}
	placesBefore, pos := len(m.nav.places), m.nav.pos
	press(m, "H", "L", "g", "]", ":", "[", "g", "h") // (not typ: the input's blink timer would be waited for)
	if m.input == nil {
		t.Fatalf("input closed")
	}
	got := m.input.ta.Value()
	if !strings.Contains(got, "HLg]:[gh") {
		t.Errorf("input holds %q", got)
	}
	if len(m.nav.places) != placesBefore || m.nav.pos != pos || m.mo.prefix != "" || m.mo.colon {
		t.Errorf("history moved or a key waits: places %d pos %d prefix %q colon %v", len(m.nav.places), m.nav.pos, m.mo.prefix, m.mo.colon)
	}
	if onTop[*historyView](m) {
		t.Error("gh opened the history from the input")
	}
}

// Typing a name on the + line of the review's screens takes H, L, g, ], : as letters.
func TestNavAttackReviewerPlusLine(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"pub", "send"} {
		q, _ := fakeFixture()
		m, _ := navModel(t, q)
		typ(m, "enter")
		before := len(m.nav.places)
		var in **nameInput
		switch name {
		case "pub":
			v := &pubView{add: &nameInput{}}
			m.pushView(v)
			in = &v.add
		default:
			v := &sendAllView{resp: &readmodel.RespondPreview{}, add: &nameInput{}}
			m.pushView(v)
			in = &v.add
		}
		typ(m, "H", "L", "g", "]", ":", "g", "h")
		if *in == nil {
			t.Fatalf("%s: the name line closed", name)
		}
		if got := (*in).text; got != "HLggh" { // (] and : are not name letters)
			t.Errorf("%s: name %q", name, got)
		}
		if len(m.nav.places) != before || m.mo.prefix != "" || m.mo.colon {
			t.Errorf("%s: places %d (was %d) prefix %q colon %v", name, len(m.nav.places), before, m.mo.prefix, m.mo.colon)
		}
	}
}

// A first letter that waited more than a second is a key of its own; the second letter
// never reaches a screen as a half of the pair.
func TestNavAttackPrefixTimeout(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, clock := navModel(t, q)
	typ(m, "enter", "d")
	for _, first := range []string{"g", "]", "["} {
		keyCmd(m, first)
		clock.t = clock.t.Add(motionWait + time.Millisecond)
		typ(m, "h") // would be gh if on time
		if onTop[*historyView](m) {
			t.Errorf("%s then h after >1s opened the history", first)
		}
		m.mo.prefix = ""
	}
	// Exactly on the second counts.
	keyCmd(m, "g")
	clock.t = clock.t.Add(motionWait)
	typ(m, "h")
	if !onTop[*historyView](m) {
		t.Errorf("g h at exactly 1s: top %T", m.top())
	}
}

// An old timer's end does not clear a newer first letter.
func TestNavAttackStaleTimer(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	keyCmd(m, "g")
	old := m.mo.seq
	keyCmd(m, "g") // gg
	keyCmd(m, "g")
	if m.mo.prefix != "g" {
		t.Fatalf("prefix %q", m.mo.prefix)
	}
	m.update(motionExpiredMsg{seq: old})
	if m.mo.prefix != "g" {
		t.Errorf("an old timer cleared the new first letter")
	}
	m.update(motionExpiredMsg{seq: m.mo.seq})
	if m.mo.prefix != "" {
		t.Errorf("the right timer did not clear it")
	}
}

// g then ? opens the help: an unknown pair hands its second key over as a key of its own.
func TestNavAttackUnknownSecondKeyIsItsOwn(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	keyCmd(m, "g")
	typ(m, "?")
	if !m.help || m.mo.prefix != "" {
		t.Errorf("g ?: help %v prefix %q", m.help, m.mo.prefix)
	}
}

// A first letter does not outlive a confirmation: g, y, h is not gh.
func TestNavAttackPrefixAcrossConfirm(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	keyCmd(m, "g")
	answered := false
	m.confirm = &confirmState{text: "ok? y/n", yes: func() tea.Cmd { answered = true; return nil }}
	typ(m, "y")
	if !answered {
		t.Fatal("y did not answer")
	}
	typ(m, "h")
	if onTop[*historyView](m) {
		t.Errorf("g, y(confirm), h opened the history")
	}
}

// :<line> boundaries.
func TestNavAttackColonLine(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	start := m.dview.cursor
	// 0, empty, and not a number leave the cursor.
	for _, keys := range [][]string{{":", "0", "enter"}, {":", "enter"}, {":", "0", "0", "0", "enter"}, {":", "a"}, {":", "-", "enter"}} {
		press(m, keys...)
		if m.mo.colon && keys[len(keys)-1] != "enter" {
			t.Errorf("%v: colon stays", keys)
		}
		if m.dview.cursor != start {
			t.Errorf("%v: cursor %d, want %d", keys, m.dview.cursor, start)
		}
		m.mo.colon = false
	}
	// Digits are capped; a huge number goes to the nearest (the last) line.
	press(m, ":")
	for i := 0; i < 30; i++ {
		press(m, "9")
	}
	if len(m.mo.digits) != 7 {
		t.Errorf("digits %q", m.mo.digits)
	}
	press(m, "enter")
	if r := m.dview.rows[m.dview.cursor]; r.line.New != 20 {
		t.Errorf("huge line went to %+v", r)
	}
	// A number the cap lets by, but too big for nothing: Atoi is fine at 7 digits.
	// Leading zeros count as digits of the cap.
	press(m, ":", "0", "0", "0", "0", "0", "0", "0", "5", "enter")
	if m.mo.colon {
		t.Error("colon stays after enter")
	}
	// Backspace on empty leaves the colon mode, then the next key is a plain key.
	press(m, ":", "backspace")
	if m.mo.colon {
		t.Error("backspace on empty did not leave")
	}
	// Another key while typing cancels it and is not taken as H.
	press(m, ":", "1", "H")
	if m.mo.colon || !onTop[*diffView](m) {
		t.Errorf("H in colon: colon %v top %T", m.mo.colon, m.top())
	}
	// : is not the diff's off the diff.
	m2, _ := navModel(t, twoChanges())
	typ(m2, ":")
	if m2.mo.colon {
		t.Error(": on the list started a line")
	}
}

// :<line> on a diff with no file, or only removed lines, says so and does not panic.
func TestNavAttackColonNoLines(t *testing.T) {
	t.Parallel()
	for name, files := range map[string][]readmodel.DiffFile{
		"no files": nil,
		"deleted": {{Path: "d.go", Status: "deleted", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1,
			Lines: []readmodel.DiffLine{{Kind: "del", Old: 1, Text: "x"}}}}}},
		"empty hunks": {{Path: "e.go", Status: "modified"}},
	} {
		m := diffModel(files)
		press(m, ":", "3", "enter")
		_ = screenOf(m)
		if !strings.Contains(m.status, "ありません") && !strings.Contains(m.status, "行") {
			t.Errorf("%s: status %q", name, m.status)
		}
	}
}

// Going back to a diff of another change puts the wanted file and row on it when it loads,
// and does not leave a want behind.
func TestNavAttackRestoreOtherChangeDiff(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "G")
	cur := m.dview.cursor
	first := m.changeID
	typ(m, "esc", "esc", "j", "enter", "d") // the second change's diff
	if m.changeID == first {
		t.Fatalf("still on %q", first)
	}
	typ(m, "H", "H", "H", "H") // overview, list... until the first's diff
	// go back by gh to the first's diff place
	typ(m, "g", "h")
	h := m.top().(*historyView)
	for i, p := range m.nav.places {
		if p.kind == navDiff && p.change == first {
			h.cur = i
		}
	}
	typ(m, "enter")
	if !onTop[*diffView](m) || m.changeID != first {
		t.Fatalf("top %T change %q", m.top(), m.changeID)
	}
	if m.dview.want != nil {
		t.Errorf("a want is left after the diff loaded: %+v", m.dview.want)
	}
	if m.dview.cursor != cur {
		t.Errorf("cursor %d, want %d", m.dview.cursor, cur)
	}
}

// A want set while the diff is not read must not be applied to a later, other screen of the
// diff: moving away before the read clears what the screen was asked.
func TestNavAttackStaleWant(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "G")
	first := m.changeID
	typ(m, "esc", "esc", "j", "enter") // the second change's overview
	// Go back to the first's diff without running the reads.
	m.syncNav()
	var idx int
	for i, p := range m.nav.places {
		if p.kind == navDiff && p.change == first {
			idx = i
		}
	}
	m.nav.pos = idx
	_ = m.restore(m.nav.places[idx]) // the reads are not run
	if m.dview.want == nil {
		t.Skip("want is applied at once")
	}
	// The user goes to the list before the diff is read, then opens the second change.
	typ(m, "esc", "esc", "esc")
	typ(m, "j", "enter")
	typ(m, "d")
	if m.dview.want != nil {
		t.Errorf("a stale want stays on the diff of another change: %+v", m.dview.want)
	}
}

// The footer at 80, 100 and 160 columns never overflows, with long Japanese names and a
// pending key.
func TestNavAttackFooterWidths(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	long := strings.Repeat("あ", 60)
	q.write("chg_fake0000001", func(c *fakeChange) { c.ov.Head = termsafe.PathText("feat/" + long) })
	m, _ := navModel(t, q)
	typ(m, "enter", "d", "H", "H", "j", "enter", "d")
	for _, w := range []int{20, 40, 80, 99, 100, 101, 160} {
		m.width = w
		for _, pending := range []string{"", "g", "]"} {
			m.mo.prefix = ""
			if pending != "" {
				keyCmd(m, pending)
			}
			for _, l := range strings.Split(m.render(), "\n") {
				if got := ansi.StringWidth(l); got > w {
					t.Errorf("width %d pending %q: line of %d columns: %q", w, pending, got, ansi.Strip(l))
				}
			}
		}
		m.mo.prefix = ""
	}
	// Also with a question and a typed colon.
	m.width = 80
	keyCmd(m, ":")
	for i := 0; i < 7; i++ {
		keyCmd(m, "9")
	}
	for _, l := range strings.Split(m.render(), "\n") {
		if got := ansi.StringWidth(l); got > 80 {
			t.Errorf("colon: line of %d columns", got)
		}
	}
}

// The history never records the dialogs, and a closed-change place in the footer is not
// offered as where H goes.
func TestNavAttackFooterSkipsGone(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	m, _ := navModel(t, q)
	typ(m, "enter")
	first := m.changeID
	typ(m, "esc", "j", "enter")
	q.write(first, func(c *fakeChange) { c.ov.State = "closed" })
	items, _ := q.Board(context.Background(), me)
	m.gotBoard(items)
	typ(m, "H") // the list between: the closed overview is behind it
	m.width = 160
	s := screenOf(m)
	if strings.Contains(s, "H ← 概要") || !strings.Contains(s, "H ← 一覧") {
		t.Errorf("the footer offers the closed change:\n%s", s)
	}
}
