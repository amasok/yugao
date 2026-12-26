package outbox

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The order of a change's operations and what each waits for (openspec/changes/archive/2026-12-26-send-all
// design-approve.md 4.1), each operation written "approval:seq kind[@thread]".

var orderAt = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

// orderOp is operation id of approval ap, approved at orderAt with every other of the same y
// ("later-…" approvals: an hour after).
func orderOp(id, ap string, ak ApprovalKind, seq int, k Kind, target string) Op {
	at := orderAt
	if strings.HasPrefix(ap, "later") {
		at = at.Add(time.Hour)
	}
	return Op{ID: id, ChangeID: "chg_1", ApprovalID: ap, ApprovalKind: ak, Seq: seq, Kind: k, Target: target, State: Pending,
		ApprovedAt: at, CreatedAt: at}
}

// everything is one y with a push: an approval to respond, a rewrite and an artifact, given in
// no order.
func everything() []Op {
	return []Op{
		orderOp("artifact", "apv_a", ApprovalArtifact, 1, KindPutArtifact, "plan"),
		orderOp("push", "apv_r", ApprovalRespond, 1, KindPush, ""),
		orderOp("reply1", "apv_r", ApprovalRespond, 2, KindReply, "th_1"),
		orderOp("reply2", "apv_r", ApprovalRespond, 3, KindReply, "th_2"),
		orderOp("comment", "apv_r", ApprovalRespond, 4, KindComment, "th_c"),
		orderOp("resolve1", "apv_r", ApprovalRespond, 5, KindResolve, "th_1"),
		orderOp("resolve3", "apv_r", ApprovalRespond, 6, KindResolve, "th_3"),
		orderOp("request", "apv_r", ApprovalRespond, 7, KindRequest, ""),
		orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, ""),
	}
}

func set(ops []Op, s State, ids ...string) []Op {
	ops = slices.Clone(ops)
	for i := range ops {
		if slices.Contains(ids, ops[i].ID) {
			ops[i].State = s
		}
	}
	return ops
}

// sendAll sends ops as a send does, each in the state fate gives it (Done when none; Pending:
// tried, to be tried again), and gives the ids in the order tried and those held behind.
func sendAll(t *testing.T, ops []Op, fate map[string]State) (tried, held []string) {
	t.Helper()
	ops = slices.Clone(ops)
	skip := map[string]bool{}
	for range len(ops) + 1 {
		next, blocked := NextOf(ops, skip)
		for _, b := range blocked {
			held = append(held, b.Op.ID)
			ops = set(ops, Held, b.Op.ID)
		}
		if next == nil {
			slices.Sort(held)
			return tried, held
		}
		s, ok := fate[next.ID]
		if !ok {
			s = Done
		}
		tried = append(tried, next.ID)
		skip[next.ID] = true
		ops = set(ops, s, next.ID)
	}
	t.Fatalf("the send does not end: %v", tried)
	return nil, nil
}

func TestNextOfOrder(t *testing.T) {
	t.Parallel()
	review := []Op{
		orderOp("submit", "apv_v", ApprovalReview, 1, KindSubmitReview, ""),
		orderOp("reply", "apv_v", ApprovalReview, 2, KindReply, "th_1"),
		orderOp("resolve", "apv_v", ApprovalReview, 3, KindResolve, "th_2"),
	}
	publish := []Op{
		orderOp("push", "apv_p", ApprovalPublish, 1, KindPush, ""),
		orderOp("create", "apv_p", ApprovalPublish, 2, KindCreatePR, ""),
		orderOp("request", "apv_p", ApprovalPublish, 3, KindRequest, ""),
	}
	stacked := []Op{
		orderOp("pending", "apv_s", ApprovalRespond, 1, KindPendingReview, ""),
		orderOp("reply", "apv_s", ApprovalRespond, 2, KindReply, "th_1"),
		orderOp("body", "apv_s", ApprovalRespond, 3, KindReviewBody, "th_c"),
		orderOp("resolve1", "apv_s", ApprovalRespond, 4, KindResolve, "th_1"),
		orderOp("resolve2", "apv_s", ApprovalRespond, 5, KindResolve, "th_2"),
	}
	const all = "push edit reply1 reply2 comment resolve1 resolve3 request artifact"
	for name, tt := range map[string]struct {
		ops   []Op
		fate  map[string]State
		tried string
		held  string
	}{
		"all go": {everything(), nil, all, ""},
		"the push refused": {everything(), map[string]State{"push": Failed}, "push",
			"artifact comment edit reply1 reply2 request resolve1 resolve3"},
		"the push held":  {everything(), map[string]State{"push": Held}, "push", "artifact comment edit reply1 reply2 request resolve1 resolve3"},
		"the push waits": {everything(), map[string]State{"push": Pending}, "push", ""},
		"a reply refused": {everything(), map[string]State{"reply1": Failed},
			"push edit reply1 reply2 comment resolve3 artifact", "request resolve1"},
		"a reply looked for": {everything(), map[string]State{"reply1": Pending},
			"push edit reply1 reply2 comment resolve3 artifact", ""},
		"the comment refused": {everything(), map[string]State{"comment": Failed},
			"push edit reply1 reply2 comment resolve1 resolve3 artifact", "request"},
		"a resolve refused":     {everything(), map[string]State{"resolve1": Failed}, all, ""},
		"the rewrite held":      {everything(), map[string]State{"edit": Held}, all, ""},
		"the request refused":   {everything(), map[string]State{"request": Failed}, all, ""},
		"no push":               {everything()[2:], map[string]State{"reply1": Failed}, "edit reply1 reply2 comment resolve3", "request resolve1"},
		"publish":               {publish, nil, "push create request", ""},
		"publish, push refused": {publish, map[string]State{"push": Failed}, "push", "create request"},
		"publish, create lost":  {publish, map[string]State{"create": Pending}, "push create", ""},
		"review":                {review, nil, "submit reply resolve", ""},
		"review refused":        {review, map[string]State{"submit": Failed}, "submit", "reply resolve"},
		"review, reply refused": {review, map[string]State{"reply": Failed}, "submit reply", "resolve"},
		"stacked":               {stacked, nil, "pending reply body resolve1 resolve2", ""},
		"no pending review":     {stacked, map[string]State{"pending": Failed}, "pending resolve2", "body reply resolve1"},
	} {
		tried, held := sendAll(t, tt.ops, tt.fate)
		if got := strings.Join(tried, " "); got != tt.tried {
			t.Errorf("%s: tried %q, want %q", name, got, tt.tried)
		}
		if got := strings.Join(held, " "); got != tt.held {
			t.Errorf("%s: held %q, want %q", name, got, tt.held)
		}
	}
}

// Only the push of the same y is waited for, and one thrown away never comes.
func TestNextOfAcrossApprovals(t *testing.T) {
	t.Parallel()
	push := orderOp("push", "apv_r", ApprovalRespond, 1, KindPush, "")
	for name, tt := range map[string]struct {
		x       Op
		push    State
		next    string
		blocked bool
	}{
		"the same y":            {orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, ""), Failed, "", true},
		"another y":             {orderOp("edit", "later_e", ApprovalEdit, 1, KindUpdatePR, ""), Failed, "edit", false},
		"thrown away":           {orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, ""), Discarded, "", true},
		"being sent":            {orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, ""), Sending, "", false},
		"done":                  {orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, ""), Done, "edit", false},
		"a merge, not in order": {orderOp("merge", "apv_m", ApprovalMerge, 1, KindMerge, ""), Failed, "merge", false},
		"layers, not in order":  {orderOp("layers", "apv_m", ApprovalPublishStack, 1, KindPublishStack, ""), Failed, "layers", false},
	} {
		p := push
		p.State = tt.push
		n, blocked := NextOf([]Op{tt.x, p}, nil)
		got := ""
		if n != nil {
			got = n.ID
		}
		if got != tt.next || (len(blocked) == 1) != tt.blocked {
			t.Errorf("%s: next %q, blocked %+v", name, got, blocked)
		}
	}
	other := orderOp("edit", "apv_e", ApprovalEdit, 1, KindUpdatePR, "")
	other.ChangeID = "chg_2"
	if WaitsFor(other, push) {
		t.Error("another change waits for the push")
	}
}

// The approvals that do not go by the order go by when they were approved, as before.
func TestNextOfOldOrder(t *testing.T) {
	t.Parallel()
	merge := func(ap string) Op { return orderOp("merge", ap, ApprovalMerge, 1, KindMerge, "") }
	art := func(ap string) Op { return orderOp("artifact", ap, ApprovalArtifact, 1, KindPutArtifact, "plan") }
	if n, _ := NextOf([]Op{art("later_a"), merge("apv_m")}, nil); n == nil || n.ID != "merge" {
		t.Errorf("the merge approved first: %+v", n)
	}
	if n, _ := NextOf([]Op{merge("later_m"), art("apv_a")}, nil); n == nil || n.ID != "artifact" {
		t.Errorf("the artifact approved first: %+v", n)
	}
	if n, _ := NextOf([]Op{merge("apv_m"), art("later_a")}, map[string]bool{"merge": true}); n == nil || n.ID != "artifact" {
		t.Errorf("the merge tried: %+v", n)
	}
}

// Rows written to the store from elsewhere, whatever they say, do not make NextOf run on.
func TestNextOfAnyRows(t *testing.T) {
	t.Parallel()
	kinds := []Kind{KindPush, KindReply, KindResolve, KindRequest, KindPendingReview, KindUpdatePR, KindDeleteBranch}
	approvals := []ApprovalKind{ApprovalRespond, ApprovalReview, ApprovalPublish, ApprovalMerge, ""}
	var ops []Op
	for i := range 60 {
		o := orderOp(string(rune('A'+i)), []string{"apv_1", "apv_2", "apv_3"}[i%3], approvals[i%5], i*7%11, kinds[i*3%7], "th_1")
		ops = append(ops, o)
	}
	for _, a := range ops {
		for _, b := range ops {
			if WaitsFor(a, b) && WaitsFor(b, a) {
				t.Fatalf("%+v and %+v wait for each other", a, b)
			}
		}
	}
	sendAll(t, ops, map[string]State{"B": Failed, "C": Held, "D": Pending})
}

// What a push refused held goes on once the push is sent again; what was held for itself does
// not, nor what still waits for another.
func TestRelease(t *testing.T) {
	t.Parallel()
	ids := func(ops []Op) string {
		var out []string
		for _, o := range ops {
			if o.State != Pending || o.Result.Message != "" || !o.UpdatedAt.Equal(orderAt) {
				t.Errorf("released %+v", o)
			}
			out = append(out, o.ID)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	ops := set(everything(), Held, "artifact", "reply1", "reply2", "comment", "resolve1", "resolve3", "request", "edit")
	ops[2].Result.Message = "behind"
	if got := ids(Release(ops, orderAt)); got != "artifact comment edit reply1 reply2 request resolve1 resolve3" {
		t.Errorf("the push sent again: %s", got)
	}
	ops = set(set(set(everything(), Done, "push", "reply2", "comment"), Held, "resolve1", "request", "edit"), Failed, "resolve3")
	if got := ids(Release(ops, orderAt)); got != "request resolve1" {
		t.Errorf("a reply sent again: %s", got)
	}
	ops = set(set(set(everything(), Done, "push", "comment"), Held, "resolve1", "request"), Failed, "reply2")
	if got := ids(Release(ops, orderAt)); got != "resolve1" {
		t.Errorf("one of two replies sent again: %s", got)
	}
}

func TestNeedsPush(t *testing.T) {
	t.Parallel()
	ops := set(everything(), Done, "push")
	for _, o := range ops {
		if !NeedsPush(o, ops) {
			t.Errorf("%s does not need the push of its y", o.ID)
		}
		if without := ops[2:]; o.Kind != KindPush && NeedsPush(o, without) {
			t.Errorf("%s needs a push there is none of", o.ID)
		}
	}
}
