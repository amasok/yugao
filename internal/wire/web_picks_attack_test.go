package wire

import (
	"errors"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The browser's picks put on a screen (#168 c, design-web.md 2・4・9 章), through the real
// store and the fake GitHub: what the browser picks is what the TUI's keys make.

func pickWith(t *testing.T, ps ...app.WebPick) app.WebPicks {
	t.Helper()
	var w app.WebPicks
	for _, p := range ps {
		var err error
		if w, err = w.With(p); err != nil {
			t.Fatalf("With(%+v): %v", p, err)
		}
	}
	return w
}

func digestOf(t *testing.T, f *pubFixture, pv any) app.ChallengeItem {
	t.Helper()
	it, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
	if err != nil {
		t.Fatalf("approval digests: %v", err)
	}
	return it
}

// review_pr: the kind and the way of sending the browser picked give the fingerprint the
// TUI's p and e (set by hand on the preview) give.
func TestWebPicksReviewDigestIsTheTUIs(t *testing.T) {
	t.Parallel()
	w, thread := drafted(t)
	id := w.reviewID(t)
	for _, tc := range []struct{ name, event, mode string }{
		{"request changes, pending", readmodel.ReviewRequestChanges, readmodel.SendPending},
		{"request changes, submit", readmodel.ReviewRequestChanges, readmodel.SendSubmit},
		{"approve, submit", readmodel.ReviewApprove, readmodel.SendSubmit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picks := pickWith(t, app.WebPick{What: app.PickEvent, Value: tc.event}, app.WebPick{What: app.PickSendMode, Value: tc.mode},
				app.WebPick{What: app.PickItem, Key: "line:" + thread, On: true})
			got, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Screen.Opens || got.Preview == nil {
				t.Fatalf("does not open: %+v", got.Screen)
			}
			hand := w.prepareReview(t, id)
			hand.Event, hand.SendMode = tc.event, tc.mode
			hand.Lines[0].Selected = true
			hand.UnpickBlocked()
			a, b := digestOf(t, w.pubFixture, got.Preview), digestOf(t, w.pubFixture, hand)
			if a != b {
				t.Errorf("web %+v, hand %+v (thread %s)", a, b, thread)
			}
			plainPV := w.prepareReview(t, id)
			plainPV.Lines[0].Selected = true
			if tc.mode == readmodel.SendSubmit && tc.event == readmodel.ReviewRequestChanges && a == digestOf(t, w.pubFixture, plainPV) {
				t.Error("the pick changed nothing in the fingerprint")
			}
		})
	}
}

// publish_pr: a reviewer picked off, and the draft, give the TUI's fingerprint.
func TestWebPicksPublishDigestIsTheTUIs(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddTeam("core")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"@octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	first := f.prepare(t)
	if len(first.Reviewers) != 2 {
		t.Fatalf("reviewers = %+v", first.Reviewers)
	}
	off := first.Reviewers[0]
	picks := pickWith(t, app.WebPick{What: app.PickReviewer, Key: "rv:" + off.ID}, app.WebPick{What: app.PickDraft, On: true})
	got, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenPublish, picks)
	if err != nil {
		t.Fatal(err)
	}
	if got.Preview == nil {
		t.Fatalf("does not open: %+v", got.Screen)
	}
	hand := f.prepare(t)
	hand.Reviewers[0].Selected = false
	hand.Draft = true
	a, b := digestOf(t, f, got.Preview), digestOf(t, f, hand)
	if a != b {
		t.Errorf("web %+v, hand %+v", a, b)
	}
	if a == digestOf(t, f, first) {
		t.Error("the picks changed nothing in the fingerprint")
	}
	pv := got.Preview.(readmodel.PublishPreview)
	if pv.Reviewers[0].Selected || !pv.Reviewers[1].Selected || !pv.Draft {
		t.Errorf("preview = %+v", pv)
	}
}

// merge_pr: a method that is allowed is the TUI's; one that is not is not put.
func TestWebPicksMergeMethod(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	hand := f.prepareMerge(t)
	var other string
	for _, m := range hand.Methods {
		if m != hand.Method {
			other = m
		}
	}
	if other == "" {
		t.Skip("one method only") // the fake allows all three; guards the premise
	}
	got, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenMerge, pickWith(t, app.WebPick{What: app.PickMethod, Value: other}))
	if err != nil {
		t.Fatal(err)
	}
	hand.Method = other
	if a, b := digestOf(t, f, got.Preview), digestOf(t, f, hand); a != b {
		t.Errorf("web %+v, hand %+v", a, b)
	}
	// A method GitHub does not allow here closes the screen.
	for _, m := range []string{"MERGE", "SQUASH", "REBASE"} {
		allowed := false
		for _, x := range hand.Methods {
			allowed = allowed || x == m
		}
		if allowed {
			continue
		}
		again, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenMerge, pickWith(t, app.WebPick{What: app.PickMethod, Value: m}))
		if err != nil || again.Screen.Opens || again.Preview != nil || again.Base != nil {
			t.Errorf("%s not allowed but: %+v %v", m, again.Screen, err)
		}
	}
}

// A thread no agent may read is not on the screen's choices: picking it is ErrBadPick and
// nothing is put (WebScreenPicked), and made again from the server it is a screen that
// does not open (WebScreenAgain).
func TestWebPicksHiddenThread(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.viewerStarts()
	f.sync(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, "hidden draft"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatal(err)
	}
	hand := f.prepareRespond(t)
	if len(hand.Replies) != 1 {
		t.Fatalf("setup: %+v", hand.Replies)
	}
	set, err := f.s.Publish.WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	var base app.WebScreenIn
	for _, s := range set.Screens {
		if s.Change == f.change && s.Kind == readmodel.ScreenRespond {
			base = s
		}
	}
	if base.Base == nil {
		t.Fatalf("no respond screen: %+v", set)
	}
	if c := base.Screen.Choices; c != nil {
		for _, it := range c.Items {
			if it.Key == "reply:"+line.ID || it.Key == "resolve:"+line.ID {
				t.Fatalf("the hidden thread is among the choices: %+v", c)
			}
		}
	}
	for _, p := range []app.WebPick{
		{What: app.PickItem, Key: "reply:" + line.ID},
		{What: app.PickItem, Key: "reply:" + line.ID, On: true},
		{What: app.PickItem, Key: "resolve:" + line.ID},
		{What: app.PickResolve, Key: "reply:" + line.ID, On: true},
	} {
		picks := pickWith(t, p)
		if _, err := f.s.Publish.WebScreenPicked(ctx, web, base, picks); !errors.Is(err, app.ErrBadPick) {
			t.Errorf("picked %+v: %v", p, err)
		}
		again, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenRespond, picks)
		if err != nil || again.Screen.Opens || again.Preview != nil || again.Base != nil {
			t.Errorf("again %+v: opens=%v %v", p, again.Screen.Opens, err)
		}
	}
	// Nothing of the base was put on.
	if !reflect.DeepEqual(base.Base, any(hand)) && !reflect.DeepEqual(base.Preview, base.Base) {
		t.Error("the base changed")
	}
}

// An agent's proposal (pending) is only a first value: the user's submit and COMMENT make
// the screen so, and a proposal changed after the screen opened does not move them.
func TestWebPicksOverTheProposalAgain(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	if _, err := w.s.Review.ProposeReview(ctx, agent, "", id, app.ProposeReviewInput{Event: readmodel.ReviewRequestChanges,
		SendMode: readmodel.SendPending, Reason: "x"}); err != nil {
		t.Fatal(err)
	}
	opened, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, app.WebPicks{})
	if err != nil || opened.Preview == nil {
		t.Fatalf("open: %+v %v", opened.Screen, err)
	}
	if pv := opened.Preview.(readmodel.ReviewPreview); pv.SendMode != readmodel.SendPending || pv.Event != readmodel.ReviewRequestChanges {
		t.Fatalf("the proposal is not the first value: %s %s", pv.SendMode, pv.Event)
	}
	picks := pickWith(t, app.WebPick{What: app.PickSendMode, Value: readmodel.SendSubmit}, app.WebPick{What: app.PickEvent, Value: readmodel.ReviewComment})
	check := func(name string, in app.WebScreenIn) {
		t.Helper()
		pv, ok := in.Preview.(readmodel.ReviewPreview)
		if !ok || pv.SendMode != readmodel.SendSubmit || pv.Event != readmodel.ReviewComment {
			t.Errorf("%s: %+v", name, in.Preview)
			return
		}
	}
	picked, err := w.s.Publish.WebScreenPicked(ctx, web, opened, picks)
	if err != nil {
		t.Fatal(err)
	}
	check("picked", picked)
	// The agent changes its mind after the screen opened.
	for _, in := range []app.ProposeReviewInput{
		{Event: readmodel.ReviewApprove, SendMode: readmodel.SendPending, Reason: "y"},
		{Event: readmodel.ReviewApprove},
		{SendMode: readmodel.SendPending},
	} {
		if _, err := w.s.Review.ProposeReview(ctx, agent, "", id, in); err != nil {
			t.Fatal(err)
		}
		again, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
		if err != nil {
			t.Fatal(err)
		}
		check("again after "+in.Event+in.SendMode, again)
	}
	if _, err := w.s.Review.DiscardReviewProposal(ctx, agent, id); err != nil {
		t.Fatal(err)
	}
	again, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, picks)
	if err != nil {
		t.Fatal(err)
	}
	check("again after discard", again)
}

// Only user:web picks: an agent's is refused, whatever is picked, and so is a base made
// by another change's kind.
func TestWebPicksAgentRefused(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	opened, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, app.WebPicks{})
	if err != nil || opened.Preview == nil {
		t.Fatalf("open: %+v %v", opened.Screen, err)
	}
	for _, picks := range []app.WebPicks{{}, pickWith(t, app.WebPick{What: app.PickEvent, Value: readmodel.ReviewApprove})} {
		if got, err := w.s.Publish.WebScreenPicked(ctx, agent, opened, picks); err == nil || got.Preview != nil || got.Base != nil {
			t.Errorf("agent picked: %+v %v", got, err)
		}
		if got, err := w.s.Publish.WebScreenAgain(ctx, agent, id, readmodel.ScreenReview, picks); err == nil || got.Preview != nil {
			t.Errorf("agent made again: %+v %v", got, err)
		}
	}
	// A screen that does not open has nothing to pick on.
	closed := opened
	closed.Base, closed.Preview = nil, nil
	if _, err := w.s.Publish.WebScreenPicked(ctx, web, closed, app.WebPicks{}); !errors.Is(err, app.ErrBadPick) {
		t.Errorf("closed base: %v", err)
	}
	// A base of one kind with another's preview.
	mixed := opened
	mixed.Kind = readmodel.ScreenMerge
	if _, err := w.s.Publish.WebScreenPicked(ctx, web, mixed, app.WebPicks{}); !errors.Is(err, app.ErrBadPick) {
		t.Errorf("mixed kind: %v", err)
	}
}

// Empty picks make the screen as it opened.
func TestWebPicksEmptyIsTheOpenedScreen(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	opened, err := w.s.Publish.WebScreenAgain(ctx, web, id, readmodel.ScreenReview, app.WebPicks{})
	if err != nil {
		t.Fatal(err)
	}
	picked, err := w.s.Publish.WebScreenPicked(ctx, web, opened, app.WebPicks{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(picked.Screen, opened.Screen) || !reflect.DeepEqual(picked.Preview, opened.Preview) {
		t.Errorf("empty picks changed the screen:\n%+v\n%+v", opened.Screen, picked.Screen)
	}
}
