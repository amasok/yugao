package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// readyRange opens the overview of the range fixture after ctrl+r.
func readyRange(t *testing.T, f *rangeFixture) *run {
	t.Helper()
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("ctrl+r")
	r.waitFor("読み直しました")
	r.waitFor("fix fifteen")
	return r
}

// toThread15 opens the whole diff from the overview and puts the cursor on the outdated
// thread of line 15, once the new head's diff is read (the thread outdated, the fix's
// line): until then the screen may show the diff read before ctrl+r, where the thread
// is still at line 15 below the one of line 3, and "]" "[" would end on line 3's.
func toThread15(r *run) {
	r.key("d")
	r.waitFor("範囲: 全体 (main から)")
	r.waitFor("古くなったスレッド")
	r.waitFor("+ FIFTEEN")
	// The outdated thread is folded at the file's end (review-layout): the second thread.
	r.key("}", "}")
}

// Two fix commits of one thread change the same file: they show as one diff, from the
// first one's parent to the last (design.md 3.3), and a second fix commit that arrives
// while F is open is read (no stale diff).
func TestFixCommitsSameFileTwice(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := readyRange(t, f)
	toThread15(r)
	r.key("F")
	r.waitFor("範囲: [" + short(f.th15) + " の修正コミット]")
	r.waitFor("a.go (1/1) ・ " + shortOID(f.fix) + " fix fifteen")
	r.waitFor("+ FIFTEEN")

	f.repo.Write("a.go", lines20(map[int]string{3: "three", 15: "FIFTEEN2"}))
	second := f.repo.Commit("fix again\n\nYugao-Thread: " + f.th15)
	r.key("ctrl+r")
	r.waitFor("の修正コミット] " + shortOID(f.repo.OID(f.fix+"^")) + "…" + shortOID(second))
	r.waitFor("a.go (1/1) ・ " + shortOID(second) + " fix again")
	r.waitFor("+ FIFTEEN2")
	r.waitFor("(1/1)")
	if strings.Contains(r.screen(), "+ FIFTEEN\n") || strings.Contains(r.screen(), "- FIFTEEN") {
		t.Fatalf("the first fix commit's line shows on its own:\n%s", r.screen())
	}
	// At this width the file tree is beside the diff, so f moves the keys to it (#205).
	// Its title "ファイル (1)" shows before f too: wait for the focus mark. q on the tree
	// is the diff's q, which leaves the fix commits (and a second key would leave the
	// diff): esc gives the keys back to the diff, and the next esc leaves the fix commits.
	r.key("f")
	r.waitFor("▸ ファイル (1)")
	r.key("esc", "esc")
	r.waitFor("範囲: 全体 (main から)")
	// Wait until the diff is read again after leaving, and check that it stays: a
	// screen that showed the whole range only on its way out to the list (#208) does not pass.
	r.waitFor("古くなったスレッド")
	time.Sleep(200 * time.Millisecond)
	if s := r.screen(); !strings.Contains(s, "範囲: 全体 (main から)") {
		t.Fatalf("esc on the fix commits did not stay on the diff:\n%s", s)
	}
}

// c and V are refused on the fix commits' diff.
func TestFixCommitsRefuseComments(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := readyRange(t, f)
	toThread15(r)
	r.key("F")
	r.waitFor("a.go (1/1) ・ " + shortOID(f.fix))
	r.key("j", "j", "j", "j", "c")
	r.waitFor("修正コミットの差分にはコメントを付けられません")
	if strings.Contains(r.screen(), "に付けます") {
		t.Fatalf("the input opened:\n%s", r.screen())
	}
	r.key("V")
	time.Sleep(100 * time.Millisecond)
	r.key("c")
	time.Sleep(100 * time.Millisecond)
	if strings.Contains(r.screen(), "に付けます") {
		t.Fatalf("the input opened after V:\n%s", r.screen())
	}
}

// Since the last hand-off, a line the change's whole diff does not have (a line a later
// commit put back) is refused on the RIGHT side too.
func TestSinceReviewRefusesLineOutsideWholeDiff(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	f.repo.Write("a.go", lines20(map[int]string{3: "three"}))
	f.repo.Commit("put back")
	r := readyRange(t, f)
	r.key("d", "R")
	r.waitFor("範囲: [前回から]")
	r.waitFor("+ l15")
	refused := false
	for i := 0; i < 25 && !refused; i++ {
		r.key("j", "c")
		time.Sleep(120 * time.Millisecond)
		s := r.screen()
		if strings.Contains(s, "a.go の 15 行 (RIGHT) に付けます") {
			t.Fatalf("a comment input opened on a line outside the whole diff:\n%s", s)
		}
		if strings.Contains(s, "に付けます") {
			r.key("esc")
			time.Sleep(50 * time.Millisecond)
		}
		refused = strings.Contains(s, "変更全体の差分の中にない")
	}
	if !refused {
		t.Fatalf("never refused:\n%s", r.screen())
	}
}

// The head moves (another process commits and asks for a review) while the since-last
// range is on the screen: the new diff shows.
func TestSinceReviewHeadMoves(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	ctx := context.Background()
	r := readyRange(t, f)
	r.key("d", "R")
	r.waitFor("範囲: [前回から]")
	r.waitFor("+ FIFTEEN")
	f.repo.Write("a.go", lines20(map[int]string{3: "three", 15: "FIFTEEN", 8: "eight"}))
	f.repo.Commit("touch eight")
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "もう一つ"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("+ eight")
	if !strings.Contains(r.screen(), "範囲: [前回から]") {
		t.Fatalf("the range changed:\n%s", r.screen())
	}
}

// The user's last hand-off head is not in the history any more: the diff screen says so
// and shows the whole change.
func TestSinceReviewRewrittenHistory(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	f.repo.Git("reset", "-q", "--hard", "main")
	f.repo.Write("a.go", lines20(map[int]string{3: "THREE", 15: "fifteen"}))
	f.repo.Commit("rewritten")
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	r.key("ctrl+r")
	r.waitFor("読み直しました")
	r.key("d", "R")
	r.waitFor("範囲: [前回から]")
	r.waitFor("履歴にない")
	r.waitFor("+ THREE")
}

// A fix commit's subject and a trailer can carry terminal controls: none reaches the
// terminal.
func TestFixSubjectControlChars(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	f.repo.Write("a.go", lines20(map[int]string{3: "three", 15: "FIFTEEN", 9: "nine"}))
	f.repo.Commit("evil \x1b[2J\x1b]0;pwn\x07 \u202e subject\n\nYugao-Thread: " + f.th15 + "\nYugao-Thread: th_\x1b[2Jnope")
	r := readyRange(t, f)
	check := func(where string) {
		t.Helper()
		raw := r.raw()
		for _, bad := range []string{"\x1b[2J", "\x1b]", "\x07", "\u202e"} {
			if strings.Contains(raw, bad) {
				t.Fatalf("%s: %q reached the terminal:\n%q", where, bad, raw)
			}
		}
	}
	check("overview")
	// The trailer that is not a thread id is a warning on the status line (quoted).
	r.waitFor("⚠")
	toThread15(r)
	r.key("F")
	r.waitFor("の修正コミット]")
	r.key("n")
	time.Sleep(200 * time.Millisecond)
	check("fix diff")
	r.key("esc", "q", "t", "j", "enter")
	time.Sleep(200 * time.Millisecond)
	check("thread screen")
}

// Refresh fails (the branch was deleted): the TUI keeps working.
func TestRefreshError(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.key("enter")
	r.waitFor("M a.go")
	f.repo.Switch("main")
	f.repo.Git("branch", "-q", "-D", "feat/x")
	r.key("ctrl+r")
	// The refresh fails (git: no feat/x) and says so: the status leaves "読み直しています"
	// for the error. Waited for (screenWait) instead of a fixed 500 ms, which a busy machine
	// did not read git in: a refresh stuck reading never shows the error and fails.
	r.waitUntil("the refresh's error", screenWait, func(s string) bool {
		return strings.Contains(s, "ブランチ feat/x がありません") && !strings.Contains(s, "読み直しています")
	})
	r.key("d")
	time.Sleep(200 * time.Millisecond)
	r.key("R", "q") // q on the diff's tab leaves the review screen
	r.waitFor("yugao ─ レビュー")
}

func cursorLines(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		// The diff's rows are right of the file tree's │ (diff_tree.go).
		if i := strings.Index(l, "▌"); i == 0 || (i > 0 && strings.HasSuffix(l[:i], "│")) {
			out = append(out, strings.TrimSpace(l[i:]))
		}
	}
	return strings.Join(out, "\n")
}

// esc on the fix commits' diff goes back to the range, the file and the line F was
// pressed on.
func TestFixCommitsEscRestoresPlace(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	r := readyRange(t, f)
	toThread15(r)
	time.Sleep(200 * time.Millisecond)
	before := cursorLines(r.screen())
	if !strings.Contains(before, short(f.th15)) {
		t.Fatalf("the cursor is not on the thread:\n%s", r.screen())
	}
	r.key("F")
	r.waitFor("a.go (1/1) ・ " + shortOID(f.fix))
	r.key("esc")
	r.waitFor("範囲: 全体 (main から)")
	time.Sleep(200 * time.Millisecond)
	if after := cursorLines(r.screen()); after != before {
		t.Fatalf("the cursor moved: %q -> %q\n%s", before, after, r.screen())
	}
}

// Opening another change starts on the whole change again.
func TestRangeNotKeptAcrossChanges(t *testing.T) {
	t.Parallel()
	f := newRangeFixture(t)
	ctx := context.Background()
	f.repo.Switch("main")
	f.repo.Feature("feat/y", "b.go", "y\n")
	if _, err := f.other.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/y", Title: "y", Body: "y"}); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x")
	r.waitFor("feat/y")
	r.key("j", "enter") // the list puts feat/y (the user's turn) first: open feat/x, the one handed off
	r.waitFor("コミット (")
	r.key("d")
	var first, other string
	r.waitUntil("a diff screen", screenWait, func(s string) bool {
		switch {
		case strings.Contains(s, "feat/x → "):
			first, other = "feat/x", "feat/y"
		case strings.Contains(s, "feat/y → "):
			first, other = "feat/y", "feat/x"
		default:
			return false
		}
		return true
	})
	r.waitFor("範囲: 全体 (main から)")
	r.key("R")
	if first == "feat/x" { // the fixture hands feat/x off; feat/y has no hand-off yet
		r.waitFor("範囲: [前回から]")
	} else {
		r.waitFor("まだエージェントに渡していない")
	}
	r.key("q") // q on the diff's tab leaves the review screen
	r.waitFor("yugao ─ レビュー")
	move := "k"
	if first == "feat/y" {
		move = "j"
	}
	r.key(move, "enter")
	r.waitFor(other + " → ")
	r.waitFor("コミット (")
	r.key("d")
	r.waitFor(other + " → ")
	r.waitFor("範囲: 全体 (main から)")
}
