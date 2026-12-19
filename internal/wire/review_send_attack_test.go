package wire

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on sending the review of another person's pull request (review-others stage 3).

// bigTheirs is newTheirs whose head has a.go changed at line 2 and b.go of n lines, started
// and handed to the agent.
func bigTheirs(t *testing.T, n int) (*theirsFixture, string) {
	t.Helper()
	w := newTheirs(t)
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "line%d\n", i)
	}
	w.commit(t, "a.go", "1\ntwo\n3\n", "a")
	w.head = w.commit(t, "b.go", sb.String(), "b")
	w.answer(t, w.head)
	c := w.start(t)
	giveTheirs(t, w, string(c.ID))
	return w, string(c.ID)
}

func (w *theirsFixture) draftAt(t *testing.T, id string, in app.DraftAtInput) (review.Thread, error) {
	t.Helper()
	in.Change = id
	if in.Body == "" {
		in.Body = "指摘"
	}
	th, _, err := w.s.Review.DraftReplyAt(ctx, agent, in)
	return th, err
}

// preparedLines drafts n line comments on b.go lines 1..n and opens the screen with all of
// them selected.
func preparedLines(t *testing.T, w *theirsFixture, id string, n int) readmodel.ReviewPreview {
	t.Helper()
	for i := 1; i <= n; i++ {
		if _, err := w.draftAt(t, id, app.DraftAtInput{Path: "b.go", Line: i, Body: fmt.Sprintf("c%d", i)}); err != nil {
			t.Fatalf("draft %d: %v", i, err)
		}
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != n {
		t.Fatalf("%d lines on the screen, want %d", len(pv.Lines), n)
	}
	for i := range pv.Lines {
		pv.Lines[i].Selected = true
	}
	return pv
}

// The submit is cut before GitHub saw it (nothing reached): it is sent again once, not
// lost.
func TestAttackSubmitNeverReached(t *testing.T) {
	t.Parallel()
	w, id := bigTheirs(t, 5)
	pv := preparedLines(t, w, id, 1)
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.Fail("SubmitReview", 502, "bad gateway")
	w.send(t)
	w.fake.Clear("SubmitReview")
	w.send(t)
	w.send(t)
	n := 0
	for _, x := range w.pulls.ReviewWrites() {
		if x.Op == "SubmitReview" {
			n++
		}
	}
	if n > 2 {
		t.Errorf("asked %d times", n)
	}
}

// The pending review turns out to be of an older commit after the approval: held. ghsync
// compares the pending review's commit before it adds the line (app leaves it to Remote).
func TestAttackPendingGoesOldAfterApproval(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	// The pending review (of the viewer) already stands, of the head, at the screen.
	w.pulls.SetPending(2, &fakegithub.Pending{Body: ""})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{Body: "", Commit: strings.Repeat("d", 40)})
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Errorf("stacked on another commit's pending review: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
}
