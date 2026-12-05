package outbox

import (
	"errors"
	"strings"
	"testing"
)

// The replies and the resolves of an approval to review (openspec/changes/archive/2026-12-06-review-others
// design-review.md 3.1, 4.3).

func withThreads(a ReviewApproval, replies, resolves int) ReviewApproval {
	for i := range replies {
		a.Replies = append(a.Replies, ReviewReply{ThreadID: "thr_r" + string(rune('a'+i)), ThreadNodeID: "PRRT_r" + string(rune('a'+i)),
			ReplyID: "rpl_r" + string(rune('a'+i)), Body: "確認しました", ID: "op_r" + string(rune('a'+i)),
			Token: strings.Repeat(string(rune('a'+i)), 22)})
	}
	for i := range resolves {
		a.Resolves = append(a.Resolves, ReviewResolve{ThreadID: "thr_x" + string(rune('a'+i)), ThreadNodeID: "PRRT_x" + string(rune('a'+i)),
			ID: "op_x" + string(rune('a'+i))})
	}
	return a
}

func kinds(ops []Op) string {
	var s []string
	for i, o := range ops {
		if o.Seq != i+1 {
			return "bad seq"
		}
		s = append(s, string(o.Kind))
	}
	return strings.Join(s, ",")
}

// Made and submitted: the review, then the replies sent at once, then the resolves.
func TestReviewSubmitThenRepliesAndResolves(t *testing.T) {
	ops, err := NewReviewApproval(withThreads(reviewApproval(ModeSubmit, EventComment, 1, false), 1, 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(ops); got != "submit_review,reply_thread,resolve_thread" {
		t.Fatalf("ops = %s", got)
	}
	r := ops[1].Review
	if r.ThreadNodeID != "PRRT_ra" || r.Body != "確認しました" || r.Pending || ops[1].Marker == "" || ops[1].Target != "thr_ra" {
		t.Errorf("reply = %+v (%+v)", r, ops[1])
	}
	if x := ops[2].Review; x.ThreadNodeID != "PRRT_xa" || x.Body != "" || ops[2].Marker != "" {
		t.Errorf("resolve = %+v", x)
	}
}

// Only replies and resolves, as a comment: no review is made. Asking for changes, or nothing
// at all, is refused.
func TestReviewRepliesOnly(t *testing.T) {
	ops, err := NewReviewApproval(withThreads(reviewApproval(ModeSubmit, EventComment, 0, false), 1, 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(ops); got != "reply_thread,resolve_thread" {
		t.Fatalf("ops = %s", got)
	}
	if _, err := NewReviewApproval(withThreads(reviewApproval(ModeSubmit, EventRequestChanges, 0, false), 1, 0)); !errors.Is(err, ErrReviewEmpty) {
		t.Errorf("request changes with replies only: %v", err)
	}
	if _, err := NewReviewApproval(reviewApproval(ModeSubmit, EventComment, 0, false)); !errors.Is(err, ErrReviewEmpty) {
		t.Errorf("nothing: %v", err)
	}
}

// Stacked: the replies on the pending review after the line comments and before the body;
// the resolves last (they reach at once). Resolves alone make no pending review.
func TestReviewPendingWithThreads(t *testing.T) {
	ops, err := NewReviewApproval(withThreads(reviewApproval(ModePending, "", 1, true), 2, 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(ops); got != "pending_review,review_thread,reply_thread,reply_thread,review_body,resolve_thread" {
		t.Fatalf("ops = %s", got)
	}
	if !ops[2].Review.Pending || !ops[3].Review.Pending {
		t.Error("a reply is not stacked")
	}
	ops, err = NewReviewApproval(withThreads(reviewApproval(ModePending, "", 0, false), 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(ops); got != "resolve_thread,resolve_thread" {
		t.Fatalf("resolves only = %s", got)
	}
}

// The fingerprint of a reply holds its thread, draft and how it goes; a resolve its thread.
func TestReviewThreadDigests(t *testing.T) {
	ops, err := NewReviewApproval(withThreads(reviewApproval(ModeSubmit, EventComment, 0, false), 1, 1))
	if err != nil {
		t.Fatal(err)
	}
	reply, resolve := *ops[0].Review, *ops[1].Review
	for name, change := range map[string]func(p *ReviewPayload){
		"thread":  func(p *ReviewPayload) { p.ThreadNodeID = "PRRT_other" },
		"body":    func(p *ReviewPayload) { p.Body = "別の文" },
		"pending": func(p *ReviewPayload) { p.Pending = true },
		"head":    func(p *ReviewPayload) { p.HeadOID = strings.Repeat("b", 40) },
	} {
		p := reply
		change(&p)
		if ReviewDigest(KindReply, p, "U_v") == ops[0].Digest {
			t.Errorf("reply's %s is not in its fingerprint", name)
		}
	}
	p := resolve
	p.ThreadNodeID = "PRRT_other"
	if ReviewDigest(KindResolve, p, "U_v") == ops[1].Digest {
		t.Error("resolve's thread is not in its fingerprint")
	}
	if got := ReviewChanges(KindReply, reply, func() ReviewPayload { q := reply; q.ThreadNodeID = "x"; return q }()); len(got) == 0 {
		t.Error("no words for the changed thread")
	}
}

// A thread twice, a reply without its node id or marker, or too many operations, is refused.
func TestReviewThreadOpsChecked(t *testing.T) {
	a := withThreads(reviewApproval(ModeSubmit, EventComment, 0, false), 1, 0)
	a.Replies = append(a.Replies, a.Replies[0])
	a.Replies[1].ID = "op_other"
	if _, err := NewReviewApproval(a); err == nil {
		t.Error("two replies to a thread")
	}
	a = withThreads(reviewApproval(ModeSubmit, EventComment, 0, false), 1, 0)
	a.Replies[0].ThreadNodeID = ""
	if _, err := NewReviewApproval(a); err == nil {
		t.Error("a reply without its node id")
	}
	a = withThreads(reviewApproval(ModeSubmit, EventComment, 0, false), 1, 0)
	a.Replies[0].Token = "short"
	if _, err := NewReviewApproval(a); !errors.Is(err, ErrBadToken) {
		t.Errorf("bad token: %v", err)
	}
	a = reviewApproval(ModePending, "", 50, false)
	for i := range 9 { // pending_review, 50 lines and 9: 60
		a.Resolves = append(a.Resolves, ReviewResolve{ThreadID: "thr_z" + strings.Repeat("z", i), ThreadNodeID: "PRRT_z",
			ID: "op_res" + strings.Repeat("z", i)})
	}
	if _, err := NewReviewApproval(a); err != nil {
		t.Errorf("60: %v", err)
	}
	for i := range 1 {
		a.Resolves = append(a.Resolves, ReviewResolve{ThreadID: "thr_y" + strings.Repeat("y", i), ThreadNodeID: "PRRT_y",
			ID: "op_resy" + strings.Repeat("y", i)})
	}
	if _, err := NewReviewApproval(a); !errors.Is(err, ErrTooManyReviewOps) {
		t.Errorf("too many: %v", err)
	}
}
