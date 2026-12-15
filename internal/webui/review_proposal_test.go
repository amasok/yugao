package webui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// begin's item of a review (#168 design.md 5.2): the kind and the way of sending of the
// screen made again, and which are the agent's proposal, for the dialog to draw from the
// server's values only. APPROVE proposed is not the first choice, so it is not marked.
func TestBeginItemWithReview(t *testing.T) {
	t.Parallel()
	pv := readmodel.ReviewPreview{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendSubmit,
		Proposal: &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, SendMode: readmodel.SendSubmit, Current: true}}
	it := beginItem{ID: "s1"}.withReview(pv)
	if it.Event != readmodel.ReviewRequestChanges || it.SendMode != readmodel.SendSubmit || !slices.Equal(it.Proposed, []string{"event", "send_mode"}) {
		t.Errorf("item = %+v", it)
	}
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewApprove, Current: true}
	pv.Event = readmodel.ReviewComment
	if it := (beginItem{}).withReview(pv); len(it.Proposed) != 0 || it.Event != readmodel.ReviewComment {
		t.Errorf("APPROVE = %+v", it)
	}
	// Not used: old, or a review approved after it.
	for _, v := range []readmodel.ReviewProposalView{{Event: readmodel.ReviewRequestChanges},
		{Event: readmodel.ReviewRequestChanges, Current: true, SentAfter: true}} {
		pv.Proposal, pv.Event = &v, readmodel.ReviewRequestChanges
		if it := (beginItem{}).withReview(pv); len(it.Proposed) != 0 {
			t.Errorf("%+v marked: %+v", v, it)
		}
	}
	// Pending: the kind is GitHub's to pick, so it is left out.
	pv = readmodel.ReviewPreview{Event: readmodel.ReviewComment, SendMode: readmodel.SendPending,
		Proposal: &readmodel.ReviewProposalView{SendMode: readmodel.SendPending, Current: true}}
	it = beginItem{}.withReview(pv)
	b, _ := json.Marshal(it)
	if it.Event != "" || strings.Contains(string(b), `"event"`) || !slices.Equal(it.Proposed, []string{"send_mode"}) {
		t.Errorf("pending = %s", b)
	}
	// Not a review: nothing is added.
	if b, _ := json.Marshal(beginItem{ID: "x"}.withReview(readmodel.MergePreview{})); strings.Contains(string(b), "send_mode") || strings.Contains(string(b), "proposed") {
		t.Errorf("merge = %s", b)
	}
}
