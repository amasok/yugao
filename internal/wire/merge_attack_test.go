package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on merging the pull request (design.md 5.5, 6.6, 8 章): a sandbox that writes the
// store, answers that are lost or refused, the order of sync and send, and strings GitHub
// sends.

func (f *pubFixture) noMerge(t *testing.T) {
	t.Helper()
	if n := len(f.pulls.Merges()); n != 0 {
		t.Errorf("%d merges were sent: %+v", n, f.pulls.Merges())
	}
}

// A merge GitHub keeps refusing with a server error stops as failed, and is not sent for ever.
func TestAttackMergeServerErrorStops(t *testing.T) {
	t.Parallel()
	for _, status := range []int{500, 502, 429} {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.fake.Fail("MergePullRequest", status, "boom\x1b[31m")
		for i := 0; i < 12; i++ {
			f.send(t)
		}
		if n := len(f.pulls.Merges()); n > 6 {
			t.Errorf("status %d: %d merges tried", status, n)
		}
		s, m := f.held(t)
		if status != 429 && s != "failed" {
			t.Errorf("status %d: ops = %s (%s)", status, s, m)
		}
		if strings.ContainsRune(m, 0x1b) {
			t.Errorf("escape in %q", m)
		}
		if c := f.changeState(t); c.State == "closed" {
			t.Errorf("status %d: change closed", status)
		}
	}
}

// Strings GitHub sends do not carry control characters to the screen's values or messages.
// (GitHub's words refusing the merge: TestMergeRefused.) The screen's reads share one
// fixture: each case starts from the mergeable pull request.
func TestAttackMergeControlCharacters(t *testing.T) {
	t.Parallel()
	const esc = "\x1b]52;c;aGk=\x07\x1b[31m‮"
	bad := func(s string) bool { return strings.ContainsAny(s, "\x1b\x07‮") }
	f := mergeable(t)
	var orig fakegithub.ReviewData
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { orig = *r })
	reset := func() { f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { *r = orig }) }
	t.Run("check names", func(t *testing.T) {
		reset()
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "FAILURE"
			r.Checks = []fakegithub.Check{{Name: "lint" + esc, Conclusion: "FAILURE"}}
		})
		pv := f.prepareMerge(t)
		if len(pv.FailedChecks) == 0 {
			t.Errorf("no failed check: %+v", pv)
		}
		for _, s := range append(append([]string{pv.MergeState, pv.Mergeable}, strs(pv.Warnings)...), strs(append(pv.FailedChecks, pv.Approvers...))...) {
			if bad(s) {
				t.Errorf("control character in %q", s)
			}
		}
	})
	t.Run("merge state", func(t *testing.T) {
		reset()
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeState = "BLOCKED" + esc })
		_, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
		if err != nil && bad(err.Error()) {
			t.Errorf("control character in %q", err)
		}
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeState = "CLEAN" + esc })
		pv, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
		if err != nil {
			if bad(err.Error()) {
				t.Errorf("control character in %q", err)
			}
			return
		}
		if bad(pv.MergeState) {
			t.Errorf("control character in %q", pv.MergeState)
		}
	})
	t.Run("approver login", func(t *testing.T) {
		reset()
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.Latest = []fakegithub.Review{{Author: "rev" + esc, Association: "MEMBER", State: "APPROVED"}}
		})
		pv := f.prepareMerge(t)
		// (A login not of its form is left out: Approvers may be empty.)
		if pv.ReviewDecision != "APPROVED" || pv.MergeState != "CLEAN" {
			t.Errorf("not the mergeable pull request: %+v", pv)
		}
		for _, a := range pv.Approvers {
			if bad(a.String()) {
				t.Errorf("control character in %q", a)
			}
		}
	})
}
