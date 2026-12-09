package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

func reviewApproval(mode, event string, lines int, body bool) ReviewApproval {
	a := ReviewApproval{ChangeID: "chg_1", ApprovalID: "apv_1", By: actor.UserTUI, At: time.Unix(100, 0),
		Viewer: Viewer{ID: "U_v", Login: "me"}, Event: event,
		Whole: ReviewPayload{Owner: "o", Name: "n", Number: 3, PRNodeID: "PR_1", HeadOID: strings.Repeat("a", 40), Mode: mode}}
	for i := range lines {
		a.Lines = append(a.Lines, ReviewLine{ThreadID: "thr_" + string(rune('a'+i%26)) + strings.Repeat("x", i/26), ReplyID: "rpl_" + string(rune('a'+i%26)),
			Path: "a.go", Side: "RIGHT", Line: i + 1, Body: "line"})
	}
	if body {
		a.Body = &ReviewBody{ThreadID: "thr_conv", ReplyID: "rpl_body", Body: "全体"}
	}
	for i := range lines + 2 {
		a.OpIDs = append(a.OpIDs, "op_"+strings.Repeat(string(rune('a'+i%26)), 1+i/26))
		a.Tokens = append(a.Tokens, strings.Repeat(string(rune('A'+i%26)), 22))
	}
	return a
}

// Made and submitted at once: one submit_review with the event, the body and every line.
func TestReviewSubmitIsOneOperation(t *testing.T) {
	ops, err := NewReviewApproval(reviewApproval(ModeSubmit, EventApprove, 2, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Kind != KindSubmitReview || ops[0].ApprovalKind != ApprovalReview {
		t.Fatalf("ops = %+v", ops)
	}
	p := ops[0].Review
	if p.Event != EventApprove || len(p.Lines) != 2 || p.Body != "全体" || ops[0].Marker == "" {
		t.Errorf("payload = %+v", p)
	}
	if !KindOf(ApprovalReview, KindSubmitReview) || KindOf(ApprovalReview, KindPush) || KindOf(ApprovalRespond, KindSubmitReview) {
		t.Error("KindOf")
	}
}

// Stacked on the pending review: pending_review, a review_thread for each line, the body last.
func TestReviewPendingOrder(t *testing.T) {
	ops, err := NewReviewApproval(reviewApproval(ModePending, "", 2, true))
	if err != nil {
		t.Fatal(err)
	}
	want := []Kind{KindPendingReview, KindReviewThread, KindReviewThread, KindReviewBody}
	if len(ops) != len(want) {
		t.Fatalf("ops = %d", len(ops))
	}
	for i, k := range want {
		if ops[i].Kind != k || ops[i].Seq != i+1 {
			t.Errorf("op %d = %s seq %d", i, ops[i].Kind, ops[i].Seq)
		}
	}
	if ops[1].Target == "" || ops[1].Review.Line == nil || ops[3].Target != "thr_conv" {
		t.Errorf("targets: %+v %+v", ops[1], ops[3])
	}
}

// Only the user picks the kind: an agent may not approve, a pending one has no kind, a
// submitted one must have one, and a comment needs something to say.
func TestReviewEventIsTheUsers(t *testing.T) {
	a := reviewApproval(ModeSubmit, EventComment, 1, false)
	a.By = actor.AgentMCP("claude-code")
	if _, err := NewReviewApproval(a); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("agent: %v", err)
	}
	if _, err := NewReviewApproval(reviewApproval(ModePending, EventApprove, 1, false)); !errors.Is(err, ErrBadEvent) {
		t.Errorf("pending with an event: %v", err)
	}
	if _, err := NewReviewApproval(reviewApproval(ModeSubmit, "MERGE", 1, false)); !errors.Is(err, ErrBadEvent) {
		t.Errorf("bad event: %v", err)
	}
	for _, e := range []string{EventComment, EventRequestChanges} {
		if _, err := NewReviewApproval(reviewApproval(ModeSubmit, e, 0, false)); !errors.Is(err, ErrReviewEmpty) {
			t.Errorf("%s empty: %v", e, err)
		}
	}
	if _, err := NewReviewApproval(reviewApproval(ModeSubmit, EventApprove, 0, false)); err != nil {
		t.Errorf("approve alone: %v", err)
	}
	if _, err := NewReviewApproval(reviewApproval(ModeSubmit, EventApprove, MaxReviewLines+1, false)); !errors.Is(err, ErrTooManyLines) {
		t.Errorf("too many: %v", err)
	}
}

// The fingerprint covers the kind, the body, each line's place and body, and the mode.
func TestReviewDigestCoversWhatIsSent(t *testing.T) {
	ops, _ := NewReviewApproval(reviewApproval(ModeSubmit, EventComment, 1, true))
	p := *ops[0].Review
	d := ReviewDigest(KindSubmitReview, p, "U_v")
	if d != ops[0].Digest {
		t.Fatal("digest")
	}
	change := []func(*ReviewPayload){
		func(x *ReviewPayload) { x.Event = EventApprove },
		func(x *ReviewPayload) { x.Body += "!" },
		func(x *ReviewPayload) { x.HeadOID = strings.Repeat("b", 40) },
		func(x *ReviewPayload) { x.Mode = ModePending },
		func(x *ReviewPayload) { x.Lines = []ReviewLine{x.Lines[0]}; x.Lines[0].Line++ },
		func(x *ReviewPayload) { x.Lines = []ReviewLine{x.Lines[0]}; x.Lines[0].Side = "LEFT" },
		func(x *ReviewPayload) { x.Lines = []ReviewLine{x.Lines[0]}; x.Lines[0].Body = "other" },
	}
	for i, f := range change {
		q := p
		q.Lines = append([]ReviewLine(nil), p.Lines...)
		f(&q)
		if ReviewDigest(KindSubmitReview, q, "U_v") == d {
			t.Errorf("change %d is not in the digest", i)
		}
		if len(ReviewChanges(KindSubmitReview, p, q)) == 0 {
			t.Errorf("change %d is not told", i)
		}
	}
	if ReviewDigest(KindSubmitReview, p, "U_other") == d {
		t.Error("viewer")
	}
	// Signed with its payload.
	if !strings.Contains(string(SignedMessage(ops[0])), `"event":"COMMENT"`) {
		t.Error("the signed message has no payload")
	}
}

// A submitted review found by its marker is done; found pending, held.
func TestCollateSubmit(t *testing.T) {
	ops, _ := NewReviewApproval(reviewApproval(ModeSubmit, EventComment, 1, false))
	o := ops[0]
	now := time.Unix(1000, 0)
	found := []Posted{{NodeID: "PRR_1", AuthorID: "U_v", Body: "x\n\n" + Marker(o.Marker), State: "COMMENTED"}}
	if c := CollateSubmit(o, nil, found, nil, now); c.Verdict != FoundIt || c.Result.NodeID != "PRR_1" {
		t.Errorf("found: %+v", c)
	}
	pend := &PendingReview{ID: "PRR_2", Body: Marker(o.Marker)}
	if c := CollateSubmit(o, nil, nil, pend, now); c.Verdict != HoldIt || c.Why != ErrSubmitPending.In(i18n.Ja) {
		t.Errorf("pending: %+v", c)
	}
	other := []Posted{{NodeID: "PRR_3", AuthorID: "U_x", Body: Marker(o.Marker), State: "COMMENTED"}}
	if c := CollateSubmit(o, nil, other, nil, now); c.Verdict != SendNow {
		t.Errorf("another's: %+v", c)
	}
	o.FirstSentAt = now.Add(-10 * time.Second)
	if c := CollateSubmit(o, nil, nil, nil, now); c.Verdict != WaitMore {
		t.Errorf("wait: %+v", c)
	}
	if !InFlight(o) || len(o.Drafts()) != 1 {
		t.Errorf("in flight / drafts: %v", o.Drafts())
	}
}

// A submit_review whose line was left in the pending review (its answer lost), then approved
// again stacked: the review_thread of the same draft finds the earlier marker and is held,
// and the earlier submit_review is not recorded done (it was not submitted).
func TestCollateThreadFindsAnEarlierSubmit(t *testing.T) {
	sub, _ := NewReviewApproval(reviewApproval(ModeSubmit, EventComment, 1, false))
	a := sub[0]
	again := reviewApproval(ModePending, "", 1, false)
	again.ApprovalID = "apv_2"
	for i := range again.OpIDs {
		again.OpIDs[i] += "2"
	}
	for i := range again.Tokens {
		again.Tokens[i] = strings.Repeat(string(rune('a'+i)), 22)
	}
	ops, err := NewReviewApproval(again)
	if err != nil {
		t.Fatal(err)
	}
	o := ops[1]
	if o.Kind != KindReviewThread || o.Target == a.Target {
		t.Fatalf("ops = %+v", ops)
	}
	if !ShareDrafts(a, o) {
		t.Fatal("the same draft is not shared")
	}
	now := time.Unix(1000, 0)
	seen := []Posted{{NodeID: "PRRC_1", AuthorID: "U_v", Body: "line\n\n" + Marker(a.Marker), State: "PENDING"}}
	c := Collate(o, []Op{a}, seen, now)
	if c.Verdict != HoldIt || c.Why != ErrSubmitPending.In(i18n.Ja) {
		t.Errorf("collation = %+v", c)
	}
	if len(c.Recordable()) != 0 {
		t.Errorf("the pending submit is recorded: %+v", c.Recordable())
	}
	// Submitted (no more pending): recorded, and the thread held as sent before.
	seen[0].State = ""
	c = Collate(o, []Op{a}, seen, now)
	if c.Verdict != HoldIt || len(c.Recordable()) != 1 {
		t.Errorf("submitted: %+v", c)
	}
}
