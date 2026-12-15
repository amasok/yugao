package webui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// begin's item is the screen's own values only: the proposal's values that are not the
// screen's choice (other kinds, other cases, APPROVE) are not marked, a proposal does not
// move the choice, and the agent's reason and writer are not in the item at all.
func TestBeginItemWithReviewAttack(t *testing.T) {
	t.Parallel()
	pv := readmodel.ReviewPreview{Event: readmodel.ReviewComment, SendMode: readmodel.SendSubmit}
	for _, v := range []readmodel.ReviewProposalView{
		{Event: "comment", SendMode: "SUBMIT", Current: true},
		{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendPending, Current: true},
		{Event: readmodel.ReviewApprove, Current: true},
		{Event: "<img src=x onerror=alert(1)>", SendMode: "x\x00", Current: true},
	} {
		pv.Proposal = &v
		it := beginItem{ID: "s"}.withReview(pv)
		if it.Event != readmodel.ReviewComment || it.SendMode != readmodel.SendSubmit || len(it.Proposed) != 0 {
			t.Errorf("proposal %+v: item %+v", v, it)
		}
	}
	// A proposal with a reason and a writer: neither reaches the item.
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewComment, Reason: "<script>x</script>", By: "agent:evil", Current: true}
	b, _ := json.Marshal(beginItem{ID: "s"}.withReview(pv))
	if strings.Contains(string(b), "script") || strings.Contains(string(b), "evil") {
		t.Errorf("item = %s", b)
	}
	// The same proposal is not marked once the user's screen is made again with another pick.
	pv.Event = readmodel.ReviewRequestChanges
	if it := (beginItem{}).withReview(pv); len(it.Proposed) != 0 || it.Event != readmodel.ReviewRequestChanges {
		t.Errorf("after the user's pick: %+v", it)
	}
}
