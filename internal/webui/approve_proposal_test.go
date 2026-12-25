package webui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// An APPROVE as an agent proposed it in the browser (#303, openspec/changes/archive/2026-12-23-approve-proposal
// design.md 4 章): begin's item, what the dialog counts and draws, says so.
func TestBeginItemAsProposed(t *testing.T) {
	t.Parallel()
	pv := func(event string, from, pending bool) readmodel.ReviewPreview {
		p := readmodel.ReviewPreview{Event: event, FromProposal: from, SendMode: readmodel.SendSubmit,
			Proposal: &readmodel.ReviewProposalView{Event: event, Current: true, By: "agent:mcp:claude",
				Reason: termsafe.Text("一行目\n" + strings.Repeat("長", 500))}}
		if pending {
			p.SendMode = readmodel.SendPending
		}
		return p
	}
	for _, tc := range []struct {
		name           string
		pv             readmodel.ReviewPreview
		event          string
		marked, asProp bool
	}{
		{"as proposed", pv(readmodel.ReviewApprove, true, false), readmodel.ReviewApprove, true, true},
		{"picked by the user", pv(readmodel.ReviewApprove, false, false), readmodel.ReviewApprove, false, false},
		{"stacked", pv(readmodel.ReviewApprove, true, true), "", false, false},
		{"another kind", pv(readmodel.ReviewRequestChanges, false, false), readmodel.ReviewRequestChanges, true, false},
	} {
		it := beginItem{}.withReview(tc.pv)
		if it.Event != tc.event || slices.Contains(it.Proposed, "event") != tc.marked || it.AsProposed != tc.asProp {
			t.Errorf("%s: %+v", tc.name, it)
		}
		if tc.asProp != (it.Reason != "") || tc.asProp != (it.ReasonBy != "") {
			t.Errorf("%s: reason %q by %q", tc.name, it.Reason, it.ReasonBy)
		}
		if strings.Contains(it.Reason, "\n") || len([]rune(it.Reason)) > maxPointChars+1 {
			t.Errorf("%s: the reason is not one short line: %d", tc.name, len([]rune(it.Reason)))
		}
	}
}

// Why the setting is not used is in the page's screens only, not in what an agent reads.
func TestSettingUnusedOnlyOnThePage(t *testing.T) {
	t.Parallel()
	pv := readmodel.ReviewPreview{Event: readmodel.ReviewApprove, FromProposal: true, SendMode: readmodel.SendSubmit}
	if sj := screenJSONOf(&bound{in: app.WebScreenIn{Preview: pv}}, &screenSet{}); !sj.AsProposed || sj.SettingUnused != "" {
		t.Errorf("as proposed: %+v", sj)
	}
	pv.Event, pv.FromProposal, pv.ApproveProposalRefused = readmodel.ReviewComment, false, "わけ"
	if sj := screenJSONOf(&bound{in: app.WebScreenIn{Preview: pv}}, &screenSet{}); sj.AsProposed || sj.SettingUnused != "わけ" {
		t.Errorf("not used: %+v", sj)
	}
	b, err := json.Marshal(readmodel.WebScreen{})
	if err != nil || strings.Contains(string(b), "setting_unused") || strings.Contains(string(b), "as_proposed") {
		t.Errorf("%s, %v", b, err)
	}
}
