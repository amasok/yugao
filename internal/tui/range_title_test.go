package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// rangeModel is the diff's tab of the made change (canvasModel) on range mode: since the
// first commit, or the fix commits of its first thread, whose plan is accepted.
func rangeModel(t *testing.T, w, h int, mode string) *Model {
	t.Helper()
	m := canvasModel(t, w, h)
	press(m, "3")
	if !onTop[*diffView](m) {
		t.Fatalf("not the diff:\n%s", screenOf(m))
	}
	one, five, nine := strings.Repeat("1", 40), strings.Repeat("5", 40), strings.Repeat("9", 40)
	m.ov.BaseOID, m.ov.ReviewedOID = strings.Repeat("b", 40), one // (the fake's base is one too)
	th := &m.ov.Threads[0]
	th.Plan.State = "accepted"
	th.FixCommits = []readmodel.FixCommit{{OID: five, Source: "explicit"}, {OID: nine, Source: "trailer"}}
	sort := m.diff.Files[0]
	sort.Commit = &readmodel.FileCommit{OID: nine, Subject: "sort: put tasks with no due date last"}
	test := readmodel.DiffFile{Path: "sort_test.go", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "add", New: 1, Text: "package main"}}}}}
	d := &readmodel.Diff{Range: mode, BaseOID: one, HeadOID: nine, Files: []readmodel.DiffFile{sort, test}}
	if mode == app.RangeThread {
		d.FixCommits = []string{five, nine}
		m.dview.rng = rangeState{mode: mode, thread: th.ID, diff: d, back: &rangeBack{}}
	} else if mode != app.RangeAll {
		m.dview.rng = rangeState{mode: mode, diff: d}
	}
	if mode == app.RangeSent {
		m.ov.State, m.ov.PRNumber, m.ov.SentOID = "published", 42, one
	}
	return m
}

// The heading says the range in words, as much of it as fits (design-review.md 4 章).
func TestRangeTitleForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode string
		want []string // the longest first
	}{
		{app.RangeSinceReview, []string{
			"範囲: [前回から] 1111111…9999999 ・ 2 コミット ・ + 修正が入った",
			"範囲: [前回から] 1111111…9999999 ・ 2 コミット", "範囲: [前回から] 1111111…9999999", "範囲: [前回から]"}},
		{app.RangeThread, []string{
			"範囲: [th_9F2A の修正コミット] 1111111…9999999 (2 件)",
			"範囲: [th_9F2A の修正コミット] 1111111…9999999", "範囲: [th_9F2A の修正コミット]"}},
		{app.RangeAll, []string{"範囲: 全体 (main から)", "範囲: 全体"}},
	} {
		m := rangeModel(t, 120, 30, tc.mode)
		for i, want := range tc.want {
			if got := m.rangeTitle(cellWidth(want)); got != want {
				t.Errorf("%s: %q, want %q", tc.mode, got, want)
			}
			next := tc.want[min(i+1, len(tc.want)-1)]
			if got := m.rangeTitle(cellWidth(want) - 1); got != next {
				t.Errorf("%s: a cell less: %q, want %q", tc.mode, got, next)
			}
		}
	}
	m := rangeModel(t, 120, 30, app.RangeSinceReview)
	m.ov.Threads[0].FixCommits = []readmodel.FixCommit{{OID: strings.Repeat("9", 40), Lost: true}, {OID: strings.Repeat("1", 40)}}
	m.ov.Threads[4].FixCommits = nil
	if got := m.rangeTitle(200); strings.Contains(got, "修正が入った") {
		t.Errorf("a lost fix commit, or one before the hand-off, is told: %q", got)
	}
	m.lang = i18n.En
	if got := m.rangeTitle(200); got != "range: [since last time] 1111111…9999999 · 2 commits" {
		t.Errorf("English: %q", got)
	}
	// The head handed off is gone: the whole change is shown, no number, no note under it.
	m = rangeModel(t, 120, 30, app.RangeSinceReview)
	m.ov.ReviewedOID = strings.Repeat("7", 40)
	if s := screenOf(m); strings.Contains(s, "コミット ・") || strings.Contains(s, "は、渡したあとの") {
		t.Errorf("rewritten:\n%s", s)
	}
}

// The panel's title has the file's commit: with its subject, its id alone, or not at all;
// what the file and its subject are named does not reach the terminal as it is.
func TestDiffPanelTitleCommit(t *testing.T) {
	t.Parallel()
	m := rangeModel(t, 120, 30, app.RangeSinceReview)
	const file = "sort.go (1/2)"
	full := file + " ・ 9999999 sort: put tasks with no due date last"
	id := file + " ・ 9999999"
	if got := m.diffPanelTitle(cellWidth(full)); got != full {
		t.Errorf("%q", got)
	}
	if got := m.diffPanelTitle(cellWidth(id) + 1 + 20); cellWidth(got) > cellWidth(id)+21 || !strings.HasPrefix(got, id+" sort: put") {
		t.Errorf("20 cells of the subject: %q", got)
	}
	for w, want := range map[int]string{cellWidth(id) + 20: id, cellWidth(id): id, cellWidth(id) - 1: file} {
		if got := m.diffPanelTitle(w); got != want {
			t.Errorf("%d cells: %q, want %q", w, got, want)
		}
	}
	m.dview.rng.diff.Files[0].Commit = nil
	if got := m.diffPanelTitle(100); got != file {
		t.Errorf("no commit: %q", got)
	}
	m.dview.rng.diff.Files[0].Commit = &readmodel.FileCommit{OID: strings.Repeat("9", 40), Subject: termsafe.TextOf("a\x1b[2J\nb")}
	if got := m.diffPanelTitle(100); strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("%q", got)
	}
}

// The notes around the diff take their lines from its room: the screen keeps its height, and
// the keys move by what shows.
func TestRangeNotes(t *testing.T) {
	t.Parallel()
	const note = "[前回から] は、渡したあとの全部のコミットです ・ この範囲のファイル 2"
	const showing = "修正コミットの差分を出しています (esc で元の範囲と場所に戻る) ・ この差分にはコメントを付けられません"
	for _, tc := range []struct {
		mode  string
		w, h  int
		want  string
		there bool
	}{
		{app.RangeSinceReview, 120, 30, note, true},
		{app.RangeSinceReview, 80, 24, note, true},
		{app.RangeSinceReview, 120, 12, note, false},
		{app.RangeAll, 120, 30, "この範囲のファイル", false},
		{app.RangeThread, 120, 30, showing, true},
		{app.RangeThread, 120, 30, showing + " ・ sort.go:7", false}, // the tree says it
		{app.RangeThread, 80, 24, "この差分にはコメントを付けられません ・ sort.go:7", true},
		{app.RangeThread, 80, 10, "この差分にはコメントを付けられません", true},
	} {
		m := rangeModel(t, tc.w, tc.h, tc.mode)
		s := screenOf(m)
		if strings.Contains(s, tc.want) != tc.there {
			t.Errorf("%s %dx%d: %q there: %v\n%s", tc.mode, tc.w, tc.h, tc.want, !tc.there, s)
		}
		lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		if len(lines) > tc.h {
			t.Errorf("%s %dx%d: %d lines", tc.mode, tc.w, tc.h, len(lines))
		}
		for _, l := range lines {
			if cellWidth(l) > tc.w {
				t.Errorf("%s %dx%d: %d cells: %q", tc.mode, tc.w, tc.h, cellWidth(l), l)
			}
		}
		above, under := m.rangeNotes(tc.w-1, 20)
		all := *m
		all.dview = newRangeless(m)
		if got, want := m.diffRoom(tc.w-1, 20), all.diffRoom(tc.w-1, 20)-noteLines(above, under); got != want {
			t.Errorf("%s: %d rows show, want %d", tc.mode, got, want)
		}
	}
}

// newRangeless is a diff view as m's, on the whole change.
func newRangeless(m *Model) *diffView {
	v := *m.dview
	v.rng = rangeState{}
	return &v
}

// The tree of the fix commits' diff (F): each file's lines, and under them the thread, its
// plan and the commits, less of it in a lower screen, nothing when there is no room.
func TestFixTree(t *testing.T) {
	t.Parallel()
	m := rangeModel(t, 120, 30, app.RangeThread)
	tree := func(room int) string { return strings.Join(plainLines(m.treeRows(26, room, false)), "\n") }
	all := tree(20)
	for _, want := range []string{"M sort.go", "+2 −1", "+1   ", "直したスレッド", " th_9F2A sort.go:7", "対応案 v1 ✓", "コミット",
		" 9999999 4 分前", "Yugao-Thread", " 5555555 1 時間前"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	if strings.Index(all, " 9999999") > strings.Index(all, " 5555555") {
		t.Errorf("not the newest first:\n%s", all)
	}
	if strings.Count(all, "Yugao-Thread") != 1 {
		t.Errorf("the commit linked by hand has the trailer's mark:\n%s", all)
	}
	for room := range 20 {
		if n := len(m.treeRows(26, room, false)); n > max(room, 1) {
			t.Errorf("%d lines in a room of %d", n, room)
		}
		for _, l := range m.treeRows(26, room, false) {
			if cellWidth(l) > 26 {
				t.Errorf("%d cells: %q", cellWidth(l), l)
			}
		}
	}
	if s := tree(7); strings.Contains(s, "直したスレッド") {
		t.Errorf("shown in a low screen:\n%s", s)
	}
	// Many commits: three and how many more.
	oids := []string{strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40), strings.Repeat("5", 40), strings.Repeat("9", 40)}
	m.dview.rng.diff.FixCommits = oids
	if s := tree(20); !strings.Contains(s, "ほか 2 件") || strings.Contains(s, "bbbbbbb") || !strings.Contains(s, "ccccccc") {
		t.Errorf("many commits:\n%s", s)
	}
	// No plan, and a commit the thread's list says is lost is not in the diff's.
	m.ov.Threads[0].Plan = nil
	m.dview.rng.diff.FixCommits = oids[4:]
	if s := tree(20); strings.Contains(s, "対応案") || strings.Contains(s, "5555555") {
		t.Errorf("no plan, one commit:\n%s", s)
	}
	// A binary file has no lines to count.
	m.dview.rng.diff.Files[1].Binary, m.dview.rng.diff.Files[1].Hunks = true, nil
	if s := tree(20); !strings.Contains(s, tBinary.In(m.lang)) {
		t.Errorf("a binary file:\n%s", s)
	}
	// The other ranges have neither.
	m = rangeModel(t, 120, 30, app.RangeSinceReview)
	if s := tree(20); strings.Contains(s, "−1") || strings.Contains(s, "直したスレッド") {
		t.Errorf("since the hand-off:\n%s", s)
	}
}
