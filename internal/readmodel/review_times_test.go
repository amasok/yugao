package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The times of a review's marks (openspec/changes/archive/2026-12-25-approval-times design.md 2 章): when the
// proposal was put and when a draft counted was last changed, left out when there is none,
// and an agent's never of a draft on a thread not handed to it.
func TestReviewMarksTimes(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	proposed := time.Date(2026, 12, 25, 14, 3, 11, 0, jst)
	seen := time.Date(2026, 12, 25, 14, 10, 42, 0, jst)
	hidden := seen.Add(time.Hour)
	in := ReviewMarksIn{Event: review.EventRequestChanges, ProposedAt: proposed,
		Drafts: review.ReviewDrafts{Waiting: 4, WaitingSeen: 3, Accepted: 1, AcceptedSeen: 1, UpdatedAt: hidden, UpdatedAtSeen: seen}}
	js := func(in ReviewMarksIn) string {
		b, err := json.Marshal(ApprovalItemOf(ApprovalItemIn{ChangeID: "chg_1", Kind: ScreenReview, Review: in}).Review)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// In UTC, in the order of the design; the hidden draft's time is not there.
	if got, want := js(in), `{"proposed_event":"REQUEST_CHANGES","proposal_old":false,"proposed_at":"2026-12-25T05:03:11Z",`+
		`"drafts":{"waiting":3,"accepted":1,"hidden":1},"drafts_updated_at":"2026-12-25T05:10:42Z"}`; got != want {
		t.Errorf("review = %s\nwant %s", got, want)
	}
	// The dashboard's is the user's: every draft's, and the kind's time.
	m := ReviewMarkOf(in, "fix", true, MarkUser, true)
	if !m.ProposedAt.Equal(proposed) || !m.DraftsAt.Equal(hidden) || m.DraftsAt.Location() != time.UTC {
		t.Errorf("mark = %+v", m)
	}

	for name, tc := range map[string]struct {
		in         func(*ReviewMarksIn)
		json       string // what the agent's has of the two
		tui        bool   // the dashboard has the proposal's time
		tuiDrafts  time.Time
		noProposed bool
	}{
		// Only a way of sending: the time is told, and the line says no proposal with none.
		"no kind": {in: func(in *ReviewMarksIn) { in.Event = "" },
			json: `"proposed_event":"","proposal_old":false,"proposed_at":"2026-12-25T05:03:11Z"`, tuiDrafts: hidden},
		"no proposal":         {in: func(in *ReviewMarksIn) { in.Event, in.ProposedAt = "", time.Time{} }, tuiDrafts: hidden, noProposed: true},
		"a kind that is none": {in: func(in *ReviewMarksIn) { in.Event = "BOSS" }, tuiDrafts: hidden, noProposed: true},
		"no draft": {in: func(in *ReviewMarksIn) { in.Drafts = review.ReviewDrafts{} }, tui: true,
			json: `"drafts":{"waiting":0,"accepted":0}}`},
		// A time with no draft counted (a store not of its form) is not told.
		"a time and no draft": {in: func(in *ReviewMarksIn) {
			in.Drafts = review.ReviewDrafts{UpdatedAt: hidden, UpdatedAtSeen: seen}
		}, tui: true, json: `"drafts":{"waiting":0,"accepted":0}}`},
		"only hidden drafts": {in: func(in *ReviewMarksIn) {
			in.Drafts = review.ReviewDrafts{Waiting: 2, UpdatedAt: hidden}
		}, tui: true, json: `"drafts":{"waiting":0,"accepted":0,"hidden":2}}`, tuiDrafts: hidden},
		// (Never from the store's query, which takes both of the rows it counts.)
		"hidden drafts and a seen time": {in: func(in *ReviewMarksIn) {
			in.Drafts = review.ReviewDrafts{Waiting: 2, UpdatedAt: hidden, UpdatedAtSeen: seen}
		}, tui: true, json: `"drafts":{"waiting":0,"accepted":0,"hidden":2}}`, tuiDrafts: hidden},
		"drafts with no time": {in: func(in *ReviewMarksIn) {
			in.Drafts.UpdatedAt, in.Drafts.UpdatedAtSeen = time.Time{}, time.Time{}
		}, tui: true, json: `"drafts":{"waiting":3,"accepted":1,"hidden":1}}`},
	} {
		v := in
		tc.in(&v)
		got := js(v)
		if !strings.Contains(got, tc.json) || tc.noProposed && strings.Contains(got, "proposed_at") ||
			strings.HasSuffix(tc.json, "}}") && strings.Contains(got, "drafts_updated_at") {
			t.Errorf("%s: %s, want %s", name, got, tc.json)
		}
		m := ReviewMarkOf(v, "fix", true, MarkUser, true)
		if m.ProposedAt.IsZero() == tc.tui || !m.DraftsAt.Equal(tc.tuiDrafts) {
			t.Errorf("%s: mark = %+v", name, m)
		}
	}
}
