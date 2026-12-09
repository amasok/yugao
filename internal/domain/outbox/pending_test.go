package outbox

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// With the viewer's pending review there, sending at once is refused: why a body is held does
// not offer it (#42).
func TestPendingBodyWhyDoesNotOfferSendingAtOnce(t *testing.T) {
	for _, why := range []string{ErrPendingBody.In(i18n.Ja), ErrPendingNoBody.In(i18n.Ja)} {
		if strings.Contains(why, "すぐ送る") {
			t.Errorf("why = %q", why)
		}
	}
}

// The approval stacked on the pending review (openspec/changes/archive/2026-12-06-review-others
// design-pending.md 2・3 章): the pending review after the push, the replies (pending),
// the review body, the resolves, the request.
func TestNewRespondApprovalPendingOrder(t *testing.T) {
	a := respondApproval(
		RespondOp{Kind: KindRequest, ID: "op_q", Reviewers: []Reviewer{{ID: "U_rev", Login: "rev"}}},
		RespondOp{Kind: KindResolve, Target: "thr_2", ID: "op_r", ThreadNodeID: "PRRT_2"},
		RespondOp{Kind: KindReviewBody, Target: "thr_c", ID: "op_b", Token: token, ReplyID: "rpl_c", Body: "c"},
		reply("op_1", "thr_1", "abcdefghijABCDEFGHIJ02", "one"),
	)
	a.Whole.Mode, a.Whole.PendingCommit, a.PendingID = ModePending, strings.Repeat("e", 40), "op_pr"
	ops, err := NewRespondApproval(a)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, o := range ops {
		got = append(got, o.ID+":"+string(o.Kind))
		if o.Seq != i+1 || o.Respond.Mode != ModePending || o.Respond.PendingCommit != strings.Repeat("e", 40) {
			t.Errorf("%s: %+v", o.ID, o.Respond)
		}
		if o.Digest != RespondDigest(o.Kind, *o.Respond, "U_me") {
			t.Errorf("%s: digest", o.ID)
		}
	}
	want := "op_p:push_branch,op_pr:pending_review,op_1:reply_thread,op_b:review_body,op_r:resolve_thread,op_q:request_reviews"
	if s := strings.Join(got, ","); s != want {
		t.Fatalf("order = %s", s)
	}
	if !ops[2].Respond.Pending || ops[3].Respond.Pending || ops[1].Respond.Pending || ops[4].Respond.Pending {
		t.Errorf("pending: %+v / %+v", ops[2].Respond, ops[3].Respond)
	}
	if ops[3].Marker != token || ops[1].Marker != "" || ops[3].Respond.Body != "c" || ops[1].Respond.Body != "" {
		t.Errorf("review body: %+v %q", ops[3].Respond, ops[1].Marker)
	}
}

// Only resolves in the pending mode: no pending review is made (nothing is stacked).
func TestNewRespondApprovalPendingNothingStacked(t *testing.T) {
	a := respondApproval(RespondOp{Kind: KindResolve, Target: "thr_2", ID: "op_r", ThreadNodeID: "PRRT_2"})
	a.Whole.Mode, a.PendingID = ModePending, "op_pr"
	ops, err := NewRespondApproval(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Kind == KindPendingReview {
			t.Fatalf("a pending review made for nothing: %+v", ops)
		}
	}
}

func TestNewRespondApprovalPendingRefuses(t *testing.T) {
	pend := func(ops ...RespondOp) RespondApproval {
		a := respondApproval(ops...)
		a.Whole.Mode, a.PendingID = ModePending, "op_pr"
		return a
	}
	comment := RespondOp{Kind: KindComment, Target: "thr_c", ID: "op_c", Token: token, ReplyID: "rpl_c", Body: "c"}
	body := RespondOp{Kind: KindReviewBody, Target: "thr_c", ID: "op_b", Token: token, ReplyID: "rpl_c", Body: "c"}
	noID := pend(reply("op_1", "thr_1", token, "x"))
	noID.PendingID = ""
	bad := respondApproval(reply("op_1", "thr_1", token, "x"))
	bad.Whole.Mode = "draft"
	twoBodies := pend(body, RespondOp{Kind: KindReviewBody, Target: "thr_c", ID: "op_b2", Token: "abcdefghijABCDEFGHIJ09", Body: "d"})
	for name, a := range map[string]RespondApproval{
		"comment while pending": pend(comment), "body at once": respondApproval(body), "no pending id": noID,
		"unknown mode": bad, "pending review given": pend(RespondOp{Kind: KindPendingReview, ID: "x"}),
		"two bodies": twoBodies, "body bad token": pend(RespondOp{Kind: KindReviewBody, ID: "b", Token: "x", Body: "c"}),
	} {
		if _, err := NewRespondApproval(a); err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	if _, err := NewRespondApproval(pend(comment)); !errors.Is(err, ErrCommentPending) {
		t.Errorf("comment while pending: %v", err)
	}
}

// send_mode is in the whole approval's digest and pending in a reply's own; an approval
// sent at once is the bytes (and the digest) it was before there was a send mode.
func TestRespondDigestSendMode(t *testing.T) {
	base := whole()
	base.ThreadNodeID, base.ReplyID, base.Body = "PRRT_1", "rpl_1", "本文"
	at := RespondDigest(KindReply, base, "U_me")
	p := base
	p.Mode = ModePending
	if RespondDigest(KindReply, p, "U_me") == at || RespondDigest(KindResolve, p, "U_me") == RespondDigest(KindResolve, base, "U_me") {
		t.Error("send_mode is not in the digest")
	}
	if len(RespondChanges(KindResolve, base, p)) == 0 {
		t.Error("no change named for send_mode")
	}
	q := p
	q.Pending = true
	if RespondDigest(KindReply, q, "U_me") == RespondDigest(KindReply, p, "U_me") {
		t.Error("pending is not in the reply's digest")
	}
	c := p
	c.PendingCommit = strings.Repeat("f", 40)
	if RespondDigest(KindResolve, c, "U_me") == RespondDigest(KindResolve, p, "U_me") {
		t.Error("the pending review's commit is not in the digest")
	}
	if RespondDigest(KindReviewBody, p, "U_me") == RespondDigest(KindComment, p, "U_me") {
		t.Error("a review body's digest is a comment's")
	}
	b, _ := json.Marshal(base)
	if strings.Contains(string(b), "send_mode") || strings.Contains(string(b), "pending") {
		t.Errorf("an approval at once has the new fields: %s", b)
	}
}

// A review body is looked for in the pending review and the submitted reviews; not found,
// it is never sent: GitHub puts a body only on a pending review made with it, so an empty
// pending review holds it too (ErrPendingNoBody).
func TestCollateBody(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	o := Op{ID: "op_b", ChangeID: "chg_1", Kind: KindReviewBody, Target: "thr_c", Marker: token, Viewer: Viewer{ID: "U_me"},
		Respond: &RespondPayload{ReplyID: "rpl_c", Body: "c"}}
	older := Op{ID: "op_old", ChangeID: "chg_1", Kind: KindReviewBody, Target: "thr_c", Marker: "abcdefghijABCDEFGHIJ09",
		State: Discarded, Respond: &RespondPayload{ReplyID: "rpl_c", Body: "old"}}
	empty := &PendingReview{ID: "PRR_1"}
	for name, tc := range map[string]struct {
		pending   *PendingReview
		submitted []Posted
		others    []Op
		want      Verdict
		why       i18n.Text
	}{
		"empty":        {pending: empty, want: HoldIt, why: ErrPendingNoBody},
		"gone":         {want: HoldIt, why: ErrPendingGone},
		"someone's":    {pending: &PendingReview{ID: "PRR_1", Body: "my notes"}, want: HoldIt, why: ErrPendingBody},
		"done before":  {pending: &PendingReview{ID: "PRR_1", Body: "x " + Marker("zzzzzzzzzzABCDEFGHIJ09")}, want: HoldIt, why: ErrPendingBody},
		"mine":         {pending: &PendingReview{ID: "PRR_1", Body: "c " + Marker(token)}, want: FoundIt},
		"submitted":    {submitted: []Posted{{NodeID: "PRR_0", AuthorID: "U_me", Body: "c " + Marker(token)}}, want: FoundIt},
		"other's mark": {submitted: []Posted{{NodeID: "PRR_0", AuthorID: "U_x", Body: "c " + Marker(token)}}, want: HoldIt, why: ErrPendingGone},
		"older":        {pending: &PendingReview{ID: "PRR_1", Body: "old " + Marker(older.Marker)}, others: []Op{older}, want: HoldIt},
	} {
		t.Run(name, func(t *testing.T) {
			col := CollateBody(o, tc.others, tc.pending, tc.submitted, now)
			if col.Verdict != tc.want || col.Why != tc.why.In(i18n.Default()) {
				t.Fatalf("collation = %+v", col)
			}
			if name == "mine" && col.Result.NodeID != "PRR_1" {
				t.Errorf("result = %+v", col.Result)
			}
			if name == "older" && (len(col.Others) != 1 || col.Others[0].Op.ID != "op_old") {
				t.Errorf("others = %+v", col.Others)
			}
		})
	}
}

// A review body being sent keeps its draft from changing, as a comment does.
func TestInFlightReviewBody(t *testing.T) {
	if !InFlight(Op{Kind: KindReviewBody, State: Pending}) || InFlight(Op{Kind: KindPendingReview, State: Pending}) {
		t.Error("in flight")
	}
	if !KindOf(ApprovalRespond, KindPendingReview) || !KindOf(ApprovalRespond, KindReviewBody) ||
		KindOf(ApprovalMerge, KindReviewBody) || KindOf(ApprovalPublish, KindPendingReview) {
		t.Error("KindOf")
	}
}
