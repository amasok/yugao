package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// rangeFixture is a review of feat/x, which changes lines 3 and 15 of a.go (two hunks),
// with the user's threads on both lines handed off to the agent, and the agent's fix
// commit of line 15 (naming the thread on it in its trailer) on top. The TUI has not
// read the new head yet.
type rangeFixture struct {
	*fixture
	th3, th15 string
	fix       string // the fix commit
}

func lines20(change map[int]string) string {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		s, ok := change[i]
		if !ok {
			s = fmt.Sprintf("l%d", i)
		}
		b.WriteString(s + "\n")
	}
	return b.String()
}

func newRangeFixture(t *testing.T) *rangeFixture {
	t.Helper()
	ctx := context.Background()
	r := gitfixture.New(t)
	r.Write("a.go", lines20(nil))
	r.Commit("base")
	r.Feature("feat/x", "a.go", lines20(map[int]string{3: "three", 15: "fifteen"}))
	f := &rangeFixture{fixture: openFixture(t, r)}
	head := r.OID("feat/x")
	for _, c := range []struct {
		line int
		body string
		id   *string
	}{{3, "三はこれでいい?", &f.th3}, {15, "十五を大文字に", &f.th15}} {
		th, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", Line: c.line, HeadOID: head, Body: c.body})
		if err != nil {
			t.Fatal(err)
		}
		*c.id = string(th.ID)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines20(map[int]string{3: "three", 15: "FIFTEEN"}))
	f.fix = r.Commit("fix fifteen\n\nYugao-Thread: " + f.th15)
	return f
}

// The main flow of the ranges (Issue #9): after the fix commit, ctrl+r reads the new
// head, the overview points the fix commit at its thread, "since the last hand-off" shows
// only the fix with the thread it made outdated marked, F shows the fix commit's diff and
// esc goes back.
func TestRangeSinceReviewAfterFix(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	if strings.Contains(r.screen(), "fix fifteen") {
		t.Fatalf("the TUI read the new head before ctrl+r:\n%s", r.screen())
	}

	r.key("ctrl+r")
	r.waitFor("読み直しました")
	r.waitFor("fix fifteen")
	r.waitFor("→ " + short(f.th15) + " 十五を大文字に")
	r.waitFor("outdated ・")

	r.key("d")
	r.waitFor("範囲: 全体 (main から)")
	r.waitFor("+ three")
	r.key("R")
	r.waitFor("範囲: [前回から]")
	r.waitFor("+ FIFTEEN")
	s := r.screen()
	for _, gone := range []string{"+ three", "三はこれでいい?"} {
		if strings.Contains(s, gone) {
			t.Fatalf("since the last hand-off shows %q, which did not change since:\n%s", gone, s)
		}
	}
	// The thread's heading, folded at the file's end: its id, where it was, who wrote first,
	// its state.
	for _, want := range []string{"- fifteen", "古くなったスレッド (1)", "▸ " + short(f.th15) + " ・ ", "あなた「"} {
		if !strings.Contains(s, want) {
			t.Fatalf("since the last hand-off does not show %q:\n%s", want, s)
		}
	}

	// F on the outdated thread: the fix commit's own diff, then back with esc.
	r.key("}", "F")
	r.waitFor("範囲: [" + short(f.th15) + " の修正コミット]")
	r.waitFor("a.go (1/1) ・ " + shortOID(f.fix) + " fix fifteen")
	// The keys name one way back: esc to the range before F (key-hints design-screens.md 1.2).
	r.waitFor("esc 元の範囲に戻る")
	if s := r.screen(); strings.Count(s, "esc 元の範囲に戻る") != 1 || strings.Contains(s, "q 戻る") {
		t.Fatalf("the fix commits' keys name the way back other than once, by esc:\n%s", s)
	}
	r.key("esc")
	r.waitFor("範囲: [前回から]")

	r.key("R")
	r.waitFor("範囲: 全体 (main から)")
	r.waitFor("三はこれでいい?")
}

// The overview's threads carry their fix commits (Issue #9: Overview に fix_commits).
func TestOverviewHasFixCommits(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	ctx := context.Background()
	if _, err := f.tui.Review.Refresh(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	ov, err := f.tui.Query.Overview(ctx, me, f.change)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]readmodel.FixCommit{}
	for _, th := range ov.Threads {
		got[th.ID] = th.FixCommits
	}
	if fc := got[f.th15]; len(fc) != 1 || fc[0].OID != f.fix || fc[0].Source != "trailer" {
		t.Fatalf("fix commits of the thread on line 15 = %+v", fc)
	}
	if fc := got[f.th3]; len(fc) != 0 {
		t.Fatalf("fix commits of the thread on line 3 = %+v", fc)
	}
}

// F on the thread screen shows the fix commits' diff, and esc goes back to the thread.
func TestFixCommitsFromThreadScreen(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("ctrl+r")
	r.waitFor("fix fifteen")
	r.key("t")
	r.waitFor("スレッド (2)")
	r.key("j", "enter")
	r.waitFor("F 修正コミット  m 整形/生")
	r.waitFor("修正コミット: " + shortOID(f.fix) + " fix fifteen")
	r.key("F")
	r.waitFor("範囲: [" + short(f.th15) + " の修正コミット]")
	r.waitFor("+ FIFTEEN")
	r.key("esc")
	r.waitFor("F 修正コミット  m 整形/生")
	if strings.Contains(r.screen(), "範囲:") {
		t.Fatalf("esc did not go back to the thread screen:\n%s", r.screen())
	}
	// The diff screen opens on the whole change again.
	r.key("q", "3") // the comments' tab, then the diff's
	r.waitFor("範囲: 全体 (main から)")
}

// The fix commits' diff seen again in the review screen's diff tab (F, then H back, esc,
// 3): esc leaves the range and stays in the tabs, not back to the list.
func TestFixCommitsLeftInTheDiffTab(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("ctrl+r")
	r.waitFor("fix fifteen")
	r.key("t")
	r.waitFor("スレッド (2)")
	r.key("j", "enter")
	r.waitFor("F 修正コミット  m 整形/生")
	r.key("F")
	r.waitFor("範囲: [" + short(f.th15) + " の修正コミット]")
	// H after the fix commits' diff is read (the place F recorded had no file then):
	// it still goes back to the thread, not to the same diff once more.
	r.waitFor("+ FIFTEEN")
	r.key("H")
	r.waitFor("F 修正コミット  m 整形/生")
	r.key("esc")
	r.waitFor("1 概要")
	r.key("3")
	r.waitFor("範囲: [" + short(f.th15) + " の修正コミット]")
	r.key("esc")
	r.waitFor("範囲: 全体 (main から)")
	if s := r.screen(); !strings.Contains(s, "1 概要") {
		t.Fatalf("esc on the fix commits in the diff tab left the review screen:\n%s", s)
	}
}

// When the fix commit was made shows under the file tree of the fix commits' diff also when
// the commits are read after that diff (review L1).
func TestFixTimeAfterCommitsRead(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, Now: func() time.Time { return canvasNow }})
	m.width, m.height = 120, 30
	fix := strings.Repeat("f", 40)
	m.changeID = "chg_1"
	m.ov = &readmodel.Overview{Threads: []readmodel.Thread{{ID: "th_1", State: "open",
		FixCommits: []readmodel.FixCommit{{OID: fix, Source: "trailer"}}}}}
	m.ov.ID, m.ov.BaseOID, m.ov.HeadOID = "chg_1", strings.Repeat("b", 40), fix
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.rng = rangeState{mode: app.RangeThread, thread: "th_1", diff: &readmodel.Diff{Range: app.RangeThread,
		BaseOID: strings.Repeat("b", 40), HeadOID: fix, FixCommits: []string{fix}, Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified"}}}}
	if s := screenOf(m); !strings.Contains(s, " "+shortOID(fix)) || strings.Contains(s, "2 分前") {
		t.Fatalf("before the commits are read:\n%s", s)
	}
	m.Update(readFor(m.ov.BaseOID+".."+m.ov.HeadOID, gitRead{commits: []readmodel.Commit{{OID: fix, Subject: "fix fifteen", At: canvasNow.Add(-2 * time.Minute)}},
		diff: readmodel.Diff{Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified"}}}}))
	if s := screenOf(m); !strings.Contains(s, " "+shortOID(fix)+" 2 分前") {
		t.Fatalf("the time is not shown:\n%s", s)
	}
}

// The overview's commits say how many came since the head last handed off (design.md 3.2:
// コミット (5、前回から 2)); before the first hand-off, or when that head is not in the
// history, only the number.
func TestOverviewCommitsSinceReview(t *testing.T) {
	t.Parallel()
	oid := func(c byte) string { return strings.Repeat(string(c), 40) }
	cs := []readmodel.Commit{{OID: oid('1'), Subject: "one"}, {OID: oid('2'), Subject: "two"}, {OID: oid('3'), Subject: "three"},
		{OID: oid('4'), Subject: "four"}, {OID: oid('5'), Subject: "five"}}
	for _, tc := range []struct {
		reviewed, want string
	}{
		{"", "コミット (5)"},
		{oid('3'), "コミット (5、前回から 2)"},
		{oid('5'), "コミット (5、前回から 0)"},
		{oid('b'), "コミット (5、前回から 5)"}, // the merge-base: all of them
		{oid('9'), "コミット (5)"},        // rewritten
	} {
		m := diffModel(nil)
		m.pop()
		m.ov.BaseOID, m.ov.HeadOID, m.ov.ReviewedOID = oid('b'), oid('5'), tc.reviewed
		m.commits = cs
		s := screenOf(m)
		if !strings.Contains(s, tc.want+" ") {
			t.Errorf("reviewed %q: want %q in\n%s", tc.reviewed, tc.want, s)
		}
	}
}

// With more than one fix commit, the heading of the fix commits' diff says from the first
// one's parent to the last (design.md 3.3). It counts the fix commits the diff has, not the
// thread's (a lost one is not in the diff).
func TestFixDiffOfManyCommits(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	base, fix1, fix2, lost := strings.Repeat("b", 40), strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("9", 40)
	m.changeID = "chg_1"
	m.ov = &readmodel.Overview{Threads: []readmodel.Thread{{ID: "th_1", State: "open",
		FixCommits: []readmodel.FixCommit{{OID: fix1, Source: "trailer"}, {OID: fix2, Source: "trailer"}, {OID: lost, Source: "explicit", Lost: true}}}}}
	m.ov.ID, m.ov.BaseOID, m.ov.HeadOID = "chg_1", base, fix2
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.rng = rangeState{mode: app.RangeThread, thread: "th_1", diff: &readmodel.Diff{Range: app.RangeThread,
		BaseOID: base, HeadOID: fix2, FixCommits: []string{fix1, fix2}, Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified"}}}}
	m.width, m.height = 120, 30
	want := "範囲: [th_1 の修正コミット] " + shortOID(base) + "…" + shortOID(fix2) + " (2 件)"
	if got := m.dview.title(m); !strings.Contains(got, want) {
		t.Fatalf("title = %q, want %q", got, want)
	}
}

// R stays on the whole change before the first hand-off, and a line comment since the
// last hand-off is refused on the removed side (its numbers are the head handed off's).
func TestRangeLimits(t *testing.T) {
	t.Parallel()
	// Before the first hand-off: the fakes (the change's round, no git). After: git's
	// range since the hand-off (newRangeFixture).
	q, _ := fakeFixture()
	r := start(t, q.options())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("d")
	r.waitFor("+ three")
	r.key("R")
	r.waitFor("まだエージェントに渡していないので")
	if !strings.Contains(r.screen(), "範囲: 全体 (main から)") {
		t.Fatalf("R left the whole change:\n%s", r.screen())
	}

	rf := newRangeFixture(t)
	r2 := start(t, rf.options())
	r2.waitFor("feat/x")
	r2.key("enter")
	r2.waitFor("M a.go")
	r2.key("ctrl+r")
	r2.waitFor("fix fifteen")
	// Each key after the screen it is for shows: R on a diff still being read, or j before
	// the range's rows (its outdated thread among them) are drawn, missed on a busy
	// machine (the package under -race).
	r2.key("d")
	r2.waitFor("範囲: 全体 (main から)")
	r2.waitFor("+ three")
	r2.key("R")
	r2.waitFor("範囲: [前回から]")
	r2.waitFor("- fifteen")
	r2.waitFor("古くなったスレッド (1)")
	// The rows: the hunk, the context lines 12 to 14, then "- fifteen" (the outdated group
	// is at the file's end).
	r2.key("j", "j", "j", "j", "c")
	r2.waitFor("消した行にはコメントを付けられません")
}
