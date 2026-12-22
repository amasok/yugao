package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The screen to merge (openspec/changes/archive/2026-12-04-review-response design.md 5.5): M opens it from the
// overview of a published change only when GitHub says it may be merged; 1/2/3 choose the
// method, y merges, and the change is closed.
//
// The tests run on the fakes (fakeHub, #153 段 l): TestFakeGitHubMatchesWire keeps the
// fakes' sync, merge screen and merge to wire's for every pull request here.

// mergeableOnScreen is a published change, approved on GitHub with its checks passed, its
// overview open and synced; it returns the hub and the change.
func mergeableOnScreen(t *testing.T, edit func(*fakegithub.ReviewData)) (*run, *fakeHub, string) {
	t.Helper()
	q, c := fakeFixture()
	h := q.hub()
	id := c.ov.ID
	r := start(t, h.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	// The pull request made (P, y: TestPublishFlow on wire), read through data_version.
	h.publish(id)
	r.waitFor("S 返信を送る") // (M is in ?: openspec key-hints design-screens.md 2.4)
	h.editReview(id, func(d *fakegithub.ReviewData) {
		d.HeadOID = fakeHeadOID
		d.ReviewDecision = "APPROVED"
		d.ChecksState = "SUCCESS"
		d.Latest = []fakegithub.Review{{Author: "octocat", Association: "MEMBER", State: "APPROVED"}}
		if edit != nil {
			edit(d)
		}
	})
	r.waitFor("まだ取り込んでいません (ctrl+r で取り込む)")
	r.key("ctrl+r")
	r.waitFor("取り込みました")
	r.waitFor("S 返信を送る") // (M is in ?: openspec key-hints design-screens.md 2.4)
	return r, h, id
}

func TestMergeOnScreen(t *testing.T) {
	t.Parallel()
	r, h, _ := mergeableOnScreen(t, nil)
	r.key("M")
	r.waitFor("merge ─ octo/hello PR #1  feat/x → main")
	r.waitFor("@me として merge する")
	r.waitFor("GitHub と手元が同じ。この head のときだけ merge します")
	r.waitFor("承認済み (○ github:octocat)")
	r.waitFor("CI ✓ 成功")
	r.waitFor("merge できる (CLEAN)")
	r.waitFor("( ) merge commit   (●) squash   ( ) rebase")
	r.waitFor("merge したあと、GitHub のブランチは消しません")
	r.key("3")
	r.waitFor("( ) merge commit   ( ) squash   (●) rebase")
	r.key("y")
	r.waitFor("merge しました")
	r.waitFor("merge ✓")
	ms := h.Merges()
	if len(ms) != 1 || ms[0].Method != "REBASE" || ms[0].HeadOID != fakeHeadOID {
		t.Fatalf("merges = %+v", ms)
	}
}

// Esc leaves the screen without merging; a method the repository does not allow is not
// chosen.
func TestMergeScreenCancel(t *testing.T) {
	t.Parallel()
	r, h, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) { d.NoRebase = true })
	r.key("M")
	r.waitFor("(●) squash")
	r.key("3")
	r.waitFor("rebase はこのリポジトリで許されていません")
	r.key("esc")
	r.waitFor("やめました")
	if ms := h.Merges(); len(ms) != 0 {
		t.Fatalf("merges = %+v", ms)
	}
}

// Blocked by a protection rule: the screen does not open, and says why.
func TestMergeScreenBlocked(t *testing.T) {
	t.Parallel()
	r, _, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) { d.MergeState = "BLOCKED" })
	r.key("M")
	r.waitFor("保護のルールで止まっています")
	if strings.Contains(r.screen(), "y 承認して merge") {
		t.Error("the screen opened")
	}
}
