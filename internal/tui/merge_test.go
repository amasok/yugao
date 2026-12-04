package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The screen to merge (openspec/changes/archive/2026-12-04-review-response design.md 5.5): M opens it from the
// overview of a published change only when GitHub says it may be merged; 1/2/3 choose the
// method, y merges, and the change is closed.

// mergeableOnScreen is a published change, approved on GitHub with its checks passed, its
// overview open and synced.
func mergeableOnScreen(t *testing.T, f *pubFixture, r *run, edit func(*fakegithub.ReviewData)) {
	t.Helper()
	publishOnScreen(r)
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = head
		d.ReviewDecision = "APPROVED"
		d.ChecksState = "SUCCESS"
		d.Latest = []fakegithub.Review{{Author: "octocat", Association: "MEMBER", State: "APPROVED"}}
		if edit != nil {
			edit(d)
		}
	})
	r.waitFor("まだ取り込んでいません (g で取り込む)")
	r.key("g")
	r.waitFor("取り込みました")
	r.waitFor("M merge")
}

func TestMergeOnScreen(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	mergeableOnScreen(t, f, r, nil)
	r.key("M")
	r.waitFor("merge ─ octo/hello PR #1  feat/x → main")
	r.waitFor("@me として merge する")
	r.waitFor("GitHub と手元が同じ。この head のときだけ merge します")
	r.waitFor("承認済み (○ github:octocat)")
	r.waitFor("CI ✓ 成功")
	r.waitFor("merge できる (CLEAN)")
	r.waitFor("( ) merge commit   (●) squash   ( ) rebase")
	r.waitFor("merge したあと、ブランチは消しません")
	r.key("3")
	r.waitFor("( ) merge commit   ( ) squash   (●) rebase")
	r.key("y")
	r.waitFor("merge しました")
	r.waitFor("merge ✓")
	ms := f.pulls.Merges()
	if len(ms) != 1 || ms[0].Method != "REBASE" || ms[0].HeadOID != f.repo.OID("feat/x") {
		t.Fatalf("merges = %+v", ms)
	}
}

// Esc leaves the screen without merging; a method the repository does not allow is not
// chosen.
func TestMergeScreenCancel(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	mergeableOnScreen(t, f, r, func(d *fakegithub.ReviewData) { d.NoRebase = true })
	r.key("M")
	r.waitFor("(●) squash")
	r.key("3")
	r.waitFor("rebase はこのリポジトリで許されていません")
	r.key("esc")
	r.waitFor("やめました")
	if ms := f.pulls.Merges(); len(ms) != 0 {
		t.Fatalf("merges = %+v", ms)
	}
}

// Blocked by a protection rule: the screen does not open, and says why.
func TestMergeScreenBlocked(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	mergeableOnScreen(t, f, r, func(d *fakegithub.ReviewData) { d.MergeState = "BLOCKED" })
	r.key("M")
	r.waitFor("保護のルールで止まっています")
	if strings.Contains(r.screen(), "y 承認して merge する") {
		t.Error("the screen opened")
	}
}
