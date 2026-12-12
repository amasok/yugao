package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

func sendModel() *Model {
	pv := readmodel.RespondPreview{ChangeID: "c1", Push: true}
	m := &Model{ctx: context.Background(), width: 100, height: 40, stack: []view{legacy(scrOverview), &sendView{pv: pv}}}
	m.opt.Publish = &app.Publish{}
	m.ov = &readmodel.Overview{ID: "c1"}
	m.changeID = "c1"
	return m
}

func reviewModel43() *Model {
	m := reviewModel(reviewPV())
	m.opt.Publish = &app.Publish{}
	m.ov = &readmodel.Overview{ID: "c1"}
	m.changeID = "c1"
	return m
}

// #43 の 4: a read again that fails does not leave y stuck (the screen is gone), and the
// next opening is not loading.
func TestFix43AttackFailedReadAgainLeavesNoLoading(t *testing.T) {
	t.Parallel()
	m := sendModel()
	m.prepareRespond(false, "")
	m.gotRespPrep(respPrepMsg{id: "c1", err: errors.New("offline")})
	if sendOf(m) != nil || m.cur() == scrSend {
		t.Fatalf("screen still there after the failure: snd %v cur %v", sendOf(m), m.cur())
	}
	m.gotRespPrep(respPrepMsg{id: "c1", pv: readmodel.RespondPreview{ChangeID: "c1"}})
	if sendOf(m) == nil || sendOf(m).loading {
		t.Fatal("opened again but still loading")
	}

	r := reviewModel43()
	r.prepareReview(false, "")
	r.gotReviewPrep(reviewPrepMsg{id: "c1", err: errors.New("offline")})
	if reviewSendOf(r) != nil || r.cur() == scrReviewSend {
		t.Fatal("review screen still there after the failure")
	}
	r.gotReviewPrep(reviewPrepMsg{id: "c1", pv: reviewPV()})
	if reviewSendOf(r) == nil || reviewSendOf(r).loading {
		t.Fatal("review opened again but still loading")
	}
}

// Two reads in flight (e twice): y waits until the last answer, not the first.
func TestFix43AttackYWaitsForTheLastOfTwoReads(t *testing.T) {
	t.Parallel()
	m := sendModel()
	m.prepareRespond(false, "")
	m.prepareRespond(false, "")
	m.gotRespPrep(respPrepMsg{id: "c1", pv: readmodel.RespondPreview{ChangeID: "c1", Push: true}})
	if cmd := sendOf(m).key(m, "y"); cmd != nil || sendOf(m).busy {
		t.Error("y approved after the first of two reads (the second is still on its way)")
	}

	r := reviewModel43()
	r.prepareReview(false, "")
	r.prepareReview(false, "")
	r.gotReviewPrep(reviewPrepMsg{id: "c1", pv: reviewPV()})
	if cmd := reviewSendOf(r).key(r, "y"); cmd != nil || reviewSendOf(r).busy {
		t.Error("review: y approved after the first of two reads")
	}
}

// The read again after a refused approval (changed) holds y too, and an answer that is
// for another change does not release it for the screen shown.
func TestFix43AttackLoadingAfterRefusedApproval(t *testing.T) {
	t.Parallel()
	m := sendModel()
	m.gotRespApproved(respApprovedMsg{id: "c1", err: app.ErrChanged})
	if sendOf(m) == nil || !sendOf(m).loading {
		t.Fatal("not loading after the screen was asked again")
	}
	if cmd := sendOf(m).key(m, "y"); cmd != nil || sendOf(m).busy {
		t.Error("y went through while loading")
	}
	m.gotRespPrep(respPrepMsg{id: "other", pv: readmodel.RespondPreview{ChangeID: "other"}})
	if sendOf(m) == nil || !sendOf(m).loading {
		t.Error("an answer for another change released y or replaced the screen")
	}
}
