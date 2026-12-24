package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the screen to merge (design.md 5.5): the reasons it does not open, strings
// GitHub sends, a merge refused and approved again, the keys of the methods. On the
// fakes (merge_test.go).

// Changes requested: the screen does not open, and says why.
func TestAttackMergeScreenChangesRequested(t *testing.T) {
	t.Parallel()
	r, h, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) { d.ReviewDecision = "CHANGES_REQUESTED" })
	r.key("M")
	r.waitFor("変更の依頼が残っています")
	if strings.Contains(r.screen(), "y 承認して merge") {
		t.Error("the screen opened")
	}
	if ms := h.Merges(); len(ms) != 0 {
		t.Fatalf("merges = %+v", ms)
	}
}

// A pull request that is a draft, or whose merge state GitHub does not give and whose
// checks are pending, does not open the screen either.
func TestAttackMergeScreenNotGivenPending(t *testing.T) {
	t.Parallel()
	r, _, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) { d.NoMergeState, d.ChecksState = true, "PENDING" })
	r.key("M")
	r.waitFor("CI が成功していません")
	if strings.Contains(r.screen(), "y 承認して merge") {
		t.Error("the screen opened")
	}
}

// A check's name, the merge state and a login with control characters do not reach the
// terminal.
func TestAttackMergeScreenControlCharacters(t *testing.T) {
	t.Parallel()
	r, _, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) {
		d.MergeState, d.ChecksState = "UNSTABLE", "FAILURE"
		d.Checks = []fakegithub.Check{{Name: "lint\x1b]52;c;aGk=\x07‮", Conclusion: "FAILURE"}}
		d.Latest = []fakegithub.Review{{Author: "oct\x1b]0;x\x07ocat", Association: "MEMBER", State: "APPROVED"}}
	})
	r.key("M")
	r.waitFor("必須でない check が失敗しています")
	raw := r.raw()
	for _, bad := range []string{"\x1b]", "\a", "‮"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the output has %q", bad)
		}
	}
}

// A merge GitHub refuses fails; M approves it again, the screen says so, and the merge goes.
func TestAttackMergeRefusedThenApprovedAgain(t *testing.T) {
	t.Parallel()
	r, h, id := mergeableOnScreen(t, func(d *fakegithub.ReviewData) {
		d.MergeRefusal = "Required status check is expected.\x1b]52;c;aGk=\x07"
	})
	r.key("M")
	r.waitFor("merge ─ octo/hello PR #1")
	r.key("y")
	r.waitFor("M 承認し直す")
	if strings.Contains(r.raw(), "\x1b]") || strings.Contains(r.raw(), "\a") {
		t.Error("an escape reached the output")
	}
	h.editReview(id, func(d *fakegithub.ReviewData) { d.MergeRefusal = "" })
	r.key("M")
	r.waitFor("merge (承認し直す)")
	r.waitFor("保留・失敗した merge の操作は、承認し直すと捨てます")
	r.key("1")
	r.waitFor("(●) merge commit")
	r.key("y")
	r.waitFor("merge しました")
	ms := h.Merges()
	if len(ms) != 2 || ms[1].Method != "MERGE" {
		t.Fatalf("merges = %+v", ms)
	}
}

// Keys that do not belong to the screen change nothing; y twice approves once.
func TestAttackMergeScreenKeys(t *testing.T) {
	t.Parallel()
	r, h, _ := mergeableOnScreen(t, nil)
	r.key("M")
	r.waitFor("(●) squash")
	r.key("4", "0", "x", "S", "P")
	r.settle() // (squash was chosen before the keys too)
	r.waitFor("(●) squash")
	r.key("1")
	r.waitFor("(●) merge commit")
	r.key("2")
	r.waitFor("(●) squash")
	r.key("y", "y")
	r.waitFor("merge しました")
	if ms := h.Merges(); len(ms) != 1 || ms[0].Method != "SQUASH" {
		t.Fatalf("merges = %+v", ms)
	}
}

// The repository allows only one method: the other keys do not choose another.
func TestAttackMergeScreenOnlyRebase(t *testing.T) {
	t.Parallel()
	r, h, _ := mergeableOnScreen(t, func(d *fakegithub.ReviewData) { d.NoMerge, d.NoSquash = true, true })
	r.key("M")
	r.waitFor("(●) rebase")
	r.key("1")
	r.waitFor("merge commit はこのリポジトリで許されていません")
	r.key("2")
	r.waitFor("squash はこのリポジトリで許されていません")
	r.key("y")
	r.waitFor("merge しました")
	if ms := h.Merges(); len(ms) != 1 || ms[0].Method != "REBASE" {
		t.Fatalf("merges = %+v", ms)
	}
}
