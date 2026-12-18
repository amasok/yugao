package readmodel

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Operations with a url or pending, past the bound: the whole is cut within it, what stays
// keeps its url, and the cut ones are counted (hub-feed design.md 1.4, 4 章).
func TestAttackRecordedPlacesFitTheBound(t *testing.T) {
	t.Parallel()
	lt := strings.Repeat("<", 2000)
	var ops []outbox.Op
	for i := range 300 {
		o := respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41},
			outbox.Result{NodeID: fmt.Sprintf("PRRC_%d", i), URL: fmt.Sprintf("https://github.com/x/y/pull/41#discussion_r%d", i+1), Message: lt, Warning: lt})
		o.Seq = i + 1
		if i%3 == 0 {
			o.Respond.Pending = true
		}
		ops = append(ops, o)
	}
	for _, v := range []int{1, 2} {
		a := ApprovalOfLinked(approvalAt, mine(), nil, nil, ops, nil, placeAcme(), v)
		if n := ApprovalSize(a); n > MaxApprovalOutput {
			t.Fatalf("version %d: size = %d", v, n)
		}
		r := a.Recorded
		if r == nil || len(r.Ops)+r.MoreOps != 300 || len(r.Ops) > MaxApprovalItems {
			t.Fatalf("version %d: recorded = %d ops, %d more", v, len(r.Ops), r.MoreOps)
		}
		for _, o := range r.Ops {
			if o.URL != "" && o.Pending {
				t.Errorf("both: %+v", o)
			}
			if o.URL == "" && !o.Pending {
				t.Errorf("neither: %+v", o)
			}
			if o.URL != "" && !strings.HasPrefix(o.URL, "https://github.com/acme/api/pull/0#") && !strings.Contains(o.URL, "/acme/api/pull/") {
				t.Errorf("url = %q", o.URL)
			}
		}
	}
}

// One url or pending per operation, whatever the version; a push or a merge never has one.
func TestAttackRecordedPlacesOneOrTheOther(t *testing.T) {
	t.Parallel()
	ops := []outbox.Op{
		respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41, Pending: true}, outbox.Result{NodeID: "PRRC_a", URL: "https://github.com/a/b/pull/41#discussion_r1"}),
		respondOp(outbox.KindReply, outbox.RespondPayload{Number: 41}, outbox.Result{NodeID: "PRRC_b", URL: "https://github.com/a/b/pull/41#discussion_r2"}),
		{Kind: outbox.KindPush, State: outbox.Done, Result: outbox.Result{URL: "https://github.com/a/b/pull/41#discussion_r3"}},
	}
	for _, v := range []int{1, 2} {
		got := recordedOps(t, ops, nil, placeAcme(), v)
		if len(got) != 3 || !got[0].Pending || got[0].URL != "" || got[1].URL != "https://github.com/acme/api/pull/41#discussion_r2" ||
			got[2].URL != "" || got[2].Pending {
			t.Errorf("version %d: %+v", v, got)
		}
	}
}
