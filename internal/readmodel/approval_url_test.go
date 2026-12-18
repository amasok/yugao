package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// recorded.ops[].url and pending (openspec/changes/archive/2026-12-18-hub-feed design.md 1.2・1.3).

func placeAcme() RecordedPlace {
	return RecordedPlace{Owner: "acme", Name: "api",
		Comments:  map[string]string{"PRR_sub": "https://github.com/octo/hello/pull/41#pullrequestreview-8", "PRRC_sub": "https://github.com/octo/hello/pull/41#discussion_r9"},
		OnPending: map[string]review.PendingState{"PRRC_gone": review.GonePending, "PRRC_st": review.StackedPending}}
}

func respondOp(kind outbox.Kind, p outbox.RespondPayload, res outbox.Result) outbox.Op {
	return outbox.Op{Kind: kind, ApprovalKind: outbox.ApprovalRespond, State: outbox.Done, Respond: &p, Result: res}
}

func recordedOps(t *testing.T, ops []outbox.Op, visible map[string]bool, place RecordedPlace, version int) []ApprovalRecordedOp {
	t.Helper()
	a := ApprovalOfLinked(approvalAt, mine(), nil, visible, ops, nil, place, version)
	if a.Recorded == nil {
		t.Fatal("no record")
	}
	return a.Recorded.Ops
}

func TestRecordedPlaces(t *testing.T) {
	t.Parallel()
	url := func(frag string) string { return "https://github.com/evil/other/pull/7#" + frag }
	const page = "https://github.com/acme/api/pull/41#"
	for _, tc := range []struct {
		name    string
		op      outbox.Op
		url     string
		pending bool
	}{
		{"reply", respondOp(outbox.KindReply, outbox.RespondPayload{Owner: "evil", Name: "other", Number: 41},
			outbox.Result{NodeID: "PRRC_1", URL: url("discussion_r5")}), page + "discussion_r5", false},
		{"comment", respondOp(outbox.KindComment, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "IC_1", URL: url("issuecomment-6")}), page + "issuecomment-6", false},
		{"payload of no number", respondOp(outbox.KindComment, outbox.RespondPayload{},
			outbox.Result{NodeID: "IC_1", URL: url("issuecomment-6")}), page + "issuecomment-6", false},
		{"another pull request", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 7},
			outbox.Result{NodeID: "PRRC_1", URL: url("discussion_r5")}), "", false},
		{"not done", func() outbox.Op {
			o := respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41}, outbox.Result{NodeID: "PRRC_1", URL: url("discussion_r5")})
			o.State = outbox.Failed
			return o
		}(), "", false},
		{"no mark", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "PRRC_1", URL: "https://github.com/acme/api/pull/41"}), "", false},
		{"resolve", respondOp(outbox.KindResolve, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "PRRT_1", URL: url("discussion_r5")}), "", false},
		{"push", outbox.Op{Kind: outbox.KindPush, State: outbox.Done, Result: outbox.Result{URL: url("discussion_r5")}}, "", false},
		{"create", outbox.Op{Kind: outbox.KindCreatePR, State: outbox.Done, Create: &outbox.CreatePayload{},
			Result: outbox.Result{Number: 41, URL: "https://github.com/acme/api/pull/41"}}, "", false},
		{"merge", outbox.Op{Kind: outbox.KindMerge, State: outbox.Done, Merge: &outbox.MergePayload{},
			Result: outbox.Result{URL: url("issuecomment-1")}}, "", false},
		{"stacked", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41, Pending: true},
			outbox.Result{NodeID: "PRRC_st", URL: url("discussion_r5")}), "", true},
		{"stacked by GitHub", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "PRRC_x", URL: url("discussion_r5"), Pending: true}), "", true},
		{"stacked, no row", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41, Pending: true},
			outbox.Result{NodeID: "PRRC_none", URL: url("discussion_r5")}), "", true},
		{"stacked and gone", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41, Pending: true},
			outbox.Result{NodeID: "PRRC_gone", URL: url("discussion_r5")}), "", false},
		{"stacked and submitted", respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41, Pending: true},
			outbox.Result{NodeID: "PRRC_sub", URL: url("discussion_r5")}), page + "discussion_r5", false},
		{"review body submitted", respondOp(outbox.KindReviewBody, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "PRR_sub"}), page + "pullrequestreview-8", false},
		{"review body stacked", respondOp(outbox.KindReviewBody, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: "PRR_x"}), "", true},
		{"pending review", outbox.Op{Kind: outbox.KindPendingReview, State: outbox.Done, ApprovalKind: outbox.ApprovalReview,
			Review: &outbox.ReviewPayload{Number: 41}, Result: outbox.Result{NodeID: "PRR_x"}}, "", false},
		{"submit review", outbox.Op{Kind: outbox.KindSubmitReview, State: outbox.Done, ApprovalKind: outbox.ApprovalReview,
			Review: &outbox.ReviewPayload{Number: 41}, Result: outbox.Result{NodeID: "PRR_9", URL: url("pullrequestreview-9")}},
			page + "pullrequestreview-9", false},
		{"review line stacked", outbox.Op{Kind: outbox.KindReviewThread, State: outbox.Done, ApprovalKind: outbox.ApprovalReview,
			Review: &outbox.ReviewPayload{Number: 41}, Result: outbox.Result{NodeID: "PRRC_y", URL: url("discussion_r3")}}, "", true},
		{"review line submitted", outbox.Op{Kind: outbox.KindReviewThread, State: outbox.Done, ApprovalKind: outbox.ApprovalReview,
			Review: &outbox.ReviewPayload{Number: 41}, Result: outbox.Result{NodeID: "PRRC_sub", URL: url("discussion_r3")}},
			page + "discussion_r3", false},
	} {
		for _, v := range []int{1, 2} {
			ops := recordedOps(t, []outbox.Op{tc.op}, nil, placeAcme(), v)
			if len(ops) != 1 || ops[0].URL != tc.url || ops[0].Pending != tc.pending {
				t.Errorf("%s (version %d): %+v, want url %q pending %v", tc.name, v, ops, tc.url, tc.pending)
			}
		}
	}
}

// No registration, or a change without a pull request: no url (pending still says where).
func TestRecordedPlacesNeedTheRegistrationAndThePR(t *testing.T) {
	t.Parallel()
	op := respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41}, outbox.Result{NodeID: "PRRC_1",
		URL: "https://github.com/acme/api/pull/41#discussion_r5"})
	if ops := recordedOps(t, []outbox.Op{op}, nil, RecordedPlace{}, 2); ops[0].URL != "" {
		t.Errorf("no registration: %+v", ops)
	}
	c := mine()
	c.PRNumber = 0
	a := ApprovalOfLinked(approvalAt, c, nil, nil, []outbox.Op{op}, nil, placeAcme(), 2)
	if o := a.Recorded.Ops[0]; o.URL != "" || o.Pending {
		t.Errorf("no pull request: %+v", o)
	}
	// ApprovalOf places nothing.
	if o := ApprovalOf(approvalAt, mine(), nil, nil, []outbox.Op{op}, 2).Recorded.Ops[0]; o.URL != "" {
		t.Errorf("ApprovalOf: %+v", o)
	}
}

// An operation of a thread not visible is only counted: no url of it goes out.
func TestRecordedPlacesNotOfHiddenThreads(t *testing.T) {
	t.Parallel()
	op := respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41}, outbox.Result{NodeID: "PRRC_1",
		URL: "https://github.com/acme/api/pull/41#discussion_r5"})
	op.Target = "t_hidden"
	a := ApprovalOfLinked(approvalAt, mine(), nil, map[string]bool{}, []outbox.Op{op}, nil, placeAcme(), 2)
	if a.Recorded.HiddenOps != 1 || len(a.Recorded.Ops) != 0 {
		t.Errorf("recorded = %+v", a.Recorded)
	}
}
