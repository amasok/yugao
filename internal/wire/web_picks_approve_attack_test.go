package wire

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The browser's picks, approved with the passkey and sent through the fake GitHub (#168 d,
// design-web.md 9 章): what GitHub gets is what the browser picked, and the fingerprint the
// approval keeps is the picked screen's.

// review_pr: the kind REQUEST_CHANGES and the way "pending" picked in the browser, then the
// passkey's approval: the fake GitHub's pending review is the picked one, the recorded
// fingerprint is the picked screen's (not the opened screen's).
func TestWebPickedReviewIsApprovedAndSent(t *testing.T) {
	t.Parallel()
	w, thread := drafted(t)
	id := w.reviewID(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	picks := pickWith(t,
		app.WebPick{What: app.PickItem, Key: "line:" + thread, On: true},
		app.WebPick{What: app.PickEvent, Value: readmodel.ReviewRequestChanges},
		app.WebPick{What: app.PickSendMode, Value: readmodel.SendPending})
	opened, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, pickWith(t, app.WebPick{What: app.PickItem, Key: "line:" + thread, On: true}))
	if err != nil || opened.Preview == nil {
		t.Fatalf("open: %+v %v", opened.Screen, err)
	}
	picked, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
	if err != nil || picked.Preview == nil {
		t.Fatalf("picked: %+v %v", picked.Screen, err)
	}
	pv := picked.Preview.(readmodel.ReviewPreview)
	if pv.Event != readmodel.ReviewRequestChanges || pv.SendMode != readmodel.SendPending {
		t.Fatalf("picked preview = %s %s", pv.Event, pv.SendMode)
	}
	before := digestOf(t, w.pubFixture, opened.Preview)
	key := newSoftKey(t)
	proof, items := webApprove(t, w.pubFixture, key, pv.Repo, picked.Preview)
	if items[0].Fingerprint == before.Fingerprint {
		t.Fatal("the picks did not change the fingerprint")
	}
	ops, err := w.s.Publish.ApproveVerified(ctx, web, picked.Preview, proof)
	if err != nil {
		t.Fatalf("approve verified: %v", err)
	}
	if readmodel.ApprovalFingerprint(ops) != items[0].Fingerprint {
		t.Errorf("fingerprint of the ops differs from the picked screen's")
	}
	if row, ok := webApprovalRow(t, w.pubFixture, ops[0].ApprovalID); !ok || row.ChallengeInput == "" {
		t.Fatalf("web_approvals = %+v %v", row, ok)
	} else if _, part := webRecord(t, row.ChallengeInput); !strings.Contains(string(part), items[0].Fingerprint) || strings.Contains(string(part), before.Fingerprint) {
		t.Errorf("the recorded part %s is not of the picked fingerprint %s (opened %s)", part, items[0].Fingerprint, before.Fingerprint)
	}
	w.send(t)
	// Pending: stacked (made, not submitted), never submitted as REQUEST_CHANGES at once.
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Errorf("pending reviews made = %d", n)
	}
	if ws := w.pulls.ReviewWrites(); len(ws) != 0 && reviewWrites(ws) == "SubmitReview" {
		t.Errorf("submitted at once: %+v", ws)
	}
	if w.pulls.PendingOf(2) == nil {
		t.Error("no pending review on GitHub")
	}
}

// The same, submitted: the event on GitHub is the picked one.
func TestWebPickedReviewEventReachesGitHub(t *testing.T) {
	t.Parallel()
	w, thread := drafted(t)
	id := w.reviewID(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	picked, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, pickWith(t,
		app.WebPick{What: app.PickItem, Key: "line:" + thread, On: true},
		app.WebPick{What: app.PickEvent, Value: readmodel.ReviewRequestChanges},
		app.WebPick{What: app.PickSendMode, Value: readmodel.SendSubmit}))
	if err != nil || picked.Preview == nil {
		t.Fatalf("picked: %+v %v", picked.Screen, err)
	}
	pv := picked.Preview.(readmodel.ReviewPreview)
	proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, picked.Preview)
	if _, err := w.s.Publish.ApproveVerified(ctx, web, picked.Preview, proof); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	ws := w.pulls.ReviewWrites()
	if reviewWrites(ws) != "SubmitReview" || ws[0].Event != "REQUEST_CHANGES" || len(ws[0].Threads) != 1 {
		t.Fatalf("review writes = %+v", ws)
	}
}

// publish_pr: a reviewer the browser picked off is not in GitHub's requestReviews.
func TestWebPickedOffReviewerIsNotRequested(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	f.pulls.AddUser("octocat")
	f.pulls.AddUser("hubot")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"@octocat", "@hubot"}); err != nil {
		t.Fatal(err)
	}
	first := f.prepare(t)
	if len(first.Reviewers) != 2 {
		t.Fatalf("reviewers = %+v", first.Reviewers)
	}
	off, kept := first.Reviewers[0], first.Reviewers[1]
	picked, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenPublish,
		pickWith(t, app.WebPick{What: app.PickReviewer, Key: "rv:" + off.ID}))
	if err != nil || picked.Preview == nil {
		t.Fatalf("picked: %+v %v", picked.Screen, err)
	}
	pv := picked.Preview.(readmodel.PublishPreview)
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, picked.Preview)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, picked.Preview, proof); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	var users []string
	for _, wr := range f.pulls.Writes() {
		if wr.Op == "RequestReviews" {
			users = append(users, wr.Users...)
		}
	}
	if slices.Contains(users, off.ID) {
		t.Errorf("requested the reviewer picked off (%s): %v", off.ID, users)
	}
	if !slices.Contains(users, kept.ID) {
		t.Errorf("did not request the kept reviewer %+v: %v", kept, users)
	}
}
