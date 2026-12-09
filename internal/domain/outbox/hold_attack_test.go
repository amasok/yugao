package outbox

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 6 of #46: Collation.Hold is the kind of Why in every branch and in every
// language, so callers compare the value and never the words.
func TestCollateBodyHoldKinds(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	o := Op{ID: "op_b", ChangeID: "chg_1", Kind: KindReviewBody, Target: "thr_c", Marker: token, Viewer: Viewer{ID: "U_me"},
		Respond: &RespondPayload{ReplyID: "rpl_c", Body: "c"}}
	older := Op{ID: "op_old", ChangeID: "chg_1", Kind: KindReviewBody, Target: "thr_c", Marker: "abcdefghijABCDEFGHIJ09",
		State: Discarded, Respond: &RespondPayload{ReplyID: "rpl_c", Body: "old"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefault(l)
		for name, tc := range map[string]struct {
			pending   *PendingReview
			submitted []Posted
			others    []Op
			verdict   Verdict
			hold      HoldWhy
			why       i18n.Text
		}{
			"empty":        {pending: &PendingReview{ID: "PRR_1"}, verdict: HoldIt, hold: HoldPendingNoBody, why: ErrPendingNoBody},
			"blank body":   {pending: &PendingReview{ID: "PRR_1", Body: " \n\t"}, verdict: HoldIt, hold: HoldPendingNoBody, why: ErrPendingNoBody},
			"gone":         {verdict: HoldIt, hold: HoldPendingGone, why: ErrPendingGone},
			"someone's":    {pending: &PendingReview{ID: "PRR_1", Body: "my notes"}, verdict: HoldIt, hold: HoldPendingBody, why: ErrPendingBody},
			"other's mark": {submitted: []Posted{{NodeID: "PRR_0", AuthorID: "U_x", Body: "c " + Marker(token)}}, verdict: HoldIt, hold: HoldPendingGone, why: ErrPendingGone},
			"mine":         {pending: &PendingReview{ID: "PRR_1", Body: "c " + Marker(token)}, verdict: FoundIt},
			"submitted":    {submitted: []Posted{{NodeID: "PRR_0", AuthorID: "U_me", Body: "c " + Marker(token)}}, verdict: FoundIt},
			// Collate's own verdicts are returned as they are: no kind of ours.
			"older": {pending: &PendingReview{ID: "PRR_1", Body: "old " + Marker(older.Marker)}, others: []Op{older}, verdict: HoldIt, hold: HoldOther},
		} {
			col := CollateBody(o, tc.others, tc.pending, tc.submitted, now)
			if col.Verdict != tc.verdict || col.Hold != tc.hold {
				t.Errorf("%v %s: verdict %v hold %v, want %v %v", l, name, col.Verdict, col.Hold, tc.verdict, tc.hold)
			}
			if tc.why.In(l) != "" && tc.hold != HoldOther && col.Why != tc.why.In(l) {
				t.Errorf("%v %s: why %q", l, name, col.Why)
			}
			if col.Verdict == FoundIt && (col.Hold != HoldOther || col.Why != "") {
				t.Errorf("%v %s: found with hold %v why %q", l, name, col.Hold, col.Why)
			}
		}
	}
	i18n.SetDefault(i18n.Ja)
}

// A sent-before reply collated by Collate is a HoldOther with no words.
func TestCollateOtherHoldsHaveNoKind(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	o := Op{ID: "op_r", ChangeID: "chg_1", Kind: KindReply, Target: "thr_c", Marker: token, Viewer: Viewer{ID: "U_me"},
		Respond: &RespondPayload{ReplyID: "rpl_c", Body: "c"}}
	col := Collate(o, nil, nil, now)
	if col.Hold != HoldOther {
		t.Errorf("Collate set a hold kind: %+v", col)
	}
}
