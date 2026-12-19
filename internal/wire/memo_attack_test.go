package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The drafts an approval settles through the browser's ApproveVerified (openspec/changes/
// tui-redesign design-send.md 2.1, tasks 6.2), and what a refused approval leaves.

func (w *theirsFixture) replyOf(t *testing.T, thread string) *readmodel.ReplyDraft {
	t.Helper()
	th, err := w.s.Query.Thread(ctx, user, thread)
	if err != nil {
		t.Fatal(err)
	}
	return th.ReplyDraft
}

// threeLines is another person's pull request with a file of three lines, given to the agent.
func threeLines(t *testing.T) (*theirsFixture, string) {
	t.Helper()
	w := newTheirs(t)
	w.answer(t, w.commit(t, "b.go", "l1\nl2\nl3\n", "Fix parser 2"))
	c := w.start(t)
	giveTheirs(t, w, string(c.ID))
	return w, string(c.ID)
}

func userDrafts(t *testing.T, w *theirsFixture, id string) (string, string) {
	t.Helper()
	var ths []string
	for i, b := range []string{"one", "two"} {
		th, _, err := w.s.Review.DraftReplyAt(ctx, user, app.DraftAtInput{Change: id, Path: "b.go", Line: i + 1, Body: b})
		if err != nil {
			t.Fatal(err)
		}
		ths = append(ths, string(th.ID))
	}
	return ths[0], ths[1]
}

// A draft the browser picked off is a memo after the approval, one picked in stays in; the
// memo put in again in the browser is a draft to send (picked, no memo).
func TestWebApproveSettlesDraftsToMemos(t *testing.T) {
	t.Parallel()
	w, id := threeLines(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	one, two := userDrafts(t, w, id)
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", id, "もう一度"); err != nil {
		t.Fatal(err)
	}
	for _, th := range []string{one, two} {
		if d := w.replyOf(t, th); d == nil || !d.Picked || d.Memo {
			t.Fatalf("at first %s: %+v", th, d)
		}
	}
	picked, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview,
		pickWith(t, app.WebPick{What: app.PickItem, Key: "line:" + two, On: false}))
	if err != nil || picked.Preview == nil {
		t.Fatalf("picked: %+v %v", picked.Screen, err)
	}
	pv := picked.Preview.(readmodel.ReviewPreview)
	proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, picked.Preview)
	if _, err := w.s.Publish.ApproveVerified(ctx, web, picked.Preview, proof); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if d := w.replyOf(t, one); d == nil || !d.Picked || d.Memo {
		t.Errorf("kept in: %+v", d)
	}
	if d := w.replyOf(t, two); d == nil || d.Picked || !d.Memo {
		t.Errorf("picked off: %+v", d)
	}
	w.send(t)

	again, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview,
		pickWith(t, app.WebPick{What: app.PickItem, Key: "line:" + two, On: true}))
	if err != nil || again.Preview == nil {
		t.Fatalf("again: %+v %v", again.Screen, err)
	}
	pv = again.Preview.(readmodel.ReviewPreview)
	proof, _ = webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, again.Preview)
	if _, err := w.s.Publish.ApproveVerified(ctx, web, again.Preview, proof); err != nil {
		t.Fatalf("approve again: %v", err)
	}
	if d := w.replyOf(t, two); d == nil || !d.Picked || d.Memo {
		t.Errorf("memo put in again: %+v", d)
	}
}

// An approval refused (what changed after the proof) leaves the drafts as they were: the
// settling is in the approval's transaction.
func TestWebApproveRefusedLeavesDrafts(t *testing.T) {
	t.Parallel()
	w, id := threeLines(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	one, two := userDrafts(t, w, id)
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", id, "もう一度"); err != nil {
		t.Fatal(err)
	}
	picks := pickWith(t, app.WebPick{What: app.PickItem, Key: "line:" + two, On: false})
	picked, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
	if err != nil || picked.Preview == nil {
		t.Fatalf("picked: %+v %v", picked.Screen, err)
	}
	pv := picked.Preview.(readmodel.ReviewPreview)
	proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, picked.Preview)
	// The user rewrites the draft kept in after the proof; the screen comes again.
	if _, err := w.s.Review.DraftReply(ctx, user, one, "one, rewritten"); err != nil {
		t.Fatal(err)
	}
	again, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
	if err != nil || again.Preview == nil {
		t.Fatalf("again: %+v %v", again.Screen, err)
	}
	if _, err := w.s.Publish.ApproveVerified(ctx, web, again.Preview, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Fatalf("approve = %v, want ErrChangedSinceProof", err)
	}
	for _, th := range []string{one, two} {
		if d := w.replyOf(t, th); d == nil || !d.Picked || d.Memo {
			t.Errorf("%s after the refusal: %+v", th, d)
		}
	}
}
