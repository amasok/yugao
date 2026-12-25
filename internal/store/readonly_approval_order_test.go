//go:build !windows

package store

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Whether a change's operations block is the same as outbox.NextOf says, over many changes
// whose operations are of any kind, state and approval (opWaits).
func TestApprovalCandidatesBlockAsNextOf(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rng := rand.New(rand.NewPCG(4, 19))
	kindsOf := map[outbox.ApprovalKind][]outbox.Kind{ // the outbox table's CHECK
		outbox.ApprovalPublish: {outbox.KindPush, outbox.KindCreatePR, outbox.KindRequest},
		outbox.ApprovalRespond: {outbox.KindPush, outbox.KindReply, outbox.KindComment, outbox.KindResolve, outbox.KindRequest,
			outbox.KindPendingReview, outbox.KindReviewBody},
		outbox.ApprovalMerge:        {outbox.KindMerge, outbox.KindDeleteBranch, outbox.KindDeleteBranch},
		outbox.ApprovalReview:       {outbox.KindReply, outbox.KindResolve, outbox.KindSubmitReview},
		outbox.ApprovalEdit:         {outbox.KindUpdatePR},
		outbox.ApprovalArtifact:     {outbox.KindPutArtifact},
		outbox.ApprovalPublishStack: {outbox.KindPublishStack},
	}
	approvals := []outbox.ApprovalKind{outbox.ApprovalRespond, outbox.ApprovalRespond, outbox.ApprovalPublish, outbox.ApprovalReview,
		outbox.ApprovalEdit, outbox.ApprovalArtifact, outbox.ApprovalMerge, outbox.ApprovalPublishStack}
	states := []outbox.State{outbox.Pending, outbox.Pending, outbox.Held, outbox.Failed, outbox.Done, outbox.Discarded}
	base := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	const n = 180
	now := fmtTime(base)
	want := map[string]bool{}
	var changes, rows []string
	for i := range n {
		id := fmt.Sprintf("chg_01J%023d", i)
		changes = append(changes, `('`+id+`','mine','main','feat/`+fmt.Sprint(i)+`','o','o','h','user',1,'published','A','agent:cli','`+now+`','`+now+`')`)
		var ops []outbox.Op
		for a := range 1 + rng.IntN(3) {
			ak := approvals[rng.IntN(len(approvals))]
			kinds := kindsOf[ak]
			at := base.Add(time.Duration(rng.IntN(2)) * time.Hour)
			for seq := range 1 + rng.IntN(4) {
				o := outbox.Op{ID: fmt.Sprintf("op_%d_%d_%d", i, a, seq), ChangeID: id, ApprovalID: fmt.Sprintf("apv_%d_%d", i, a), ApprovalKind: ak,
					Seq: seq + 1, Kind: kinds[rng.IntN(len(kinds))], State: states[rng.IntN(len(states))], ApprovedAt: at, CreatedAt: at,
					Target: []string{"", "th_1", "th_2"}[rng.IntN(3)]}
				ops = append(ops, o)
				rows = append(rows, fmt.Sprintf(`('%s','%s','%s',nullif('%s',''),%d,'%s',nullif('%s',''),'{}','d','user:tui','%s','U','me','%s','%s','1')`,
					o.ID, id, o.ApprovalID, ak, o.Seq, o.Kind, o.Target, fmtTime(at), o.State, fmtTime(at)))
			}
		}
		next, _ := outbox.NextOf(ops, nil)
		want[id] = next != nil
	}
	rawExec(t, c, change+strings.Join(changes, ","), `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, created_at, updated_at) VALUES `+strings.Join(rows, ","))
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil || len(got.Changes) != n {
		t.Fatalf("%d changes, %v", len(got.Changes), err)
	}
	yes := 0
	for _, x := range got.Changes {
		if x.Blocking != want[x.ID] {
			t.Errorf("%s blocks: %v, NextOf says %v", x.ID, x.Blocking, want[x.ID])
		}
		if x.Blocking {
			yes++
		}
	}
	if yes < n/5 || yes > n*4/5 {
		t.Errorf("%d of %d block: the cases are one-sided", yes, n)
	}
}
