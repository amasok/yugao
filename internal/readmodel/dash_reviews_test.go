package readmodel

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Section 4 has the reviews of other people's changes with something prepared, or held or
// failed, that approval list has (openspec/changes/archive/2026-12-23-approval-marks design.md 1 章): not one
// only imported, one that waits in a group (unless stuck), nor one of whose change or marks
// there is only the other half.
func TestDashRowsReviews(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	id := func(s string) string { return "chg_01J000000000000000000000" + s }
	user := func(m ReviewMark) ReviewMark {
		if m.Mark == "" {
			m.Mark = MarkUser
		}
		m.Listed = true
		return m
	}
	marks := map[string]ReviewMark{
		id("0A"): user(ReviewMark{Event: review.EventApprove}),
		id("0B"): user(ReviewMark{Event: review.EventComment, Old: true}),
		id("0C"): user(ReviewMark{Waiting: 1}),
		id("0D"): user(ReviewMark{Accepted: 1}),
		id("0E"): user(ReviewMark{Mark: MarkHeld}),
		id("0F"): user(ReviewMark{Mark: MarkFailed}),
		id("0G"): user(ReviewMark{}),                              // only imported
		id("0H"): {Event: review.EventApprove, Mark: MarkAgent},   // not on approval list
		id("0J"): user(ReviewMark{Event: review.EventApprove}),    // waits in the group
		id("0K"): user(ReviewMark{Accepted: 1, Mark: MarkFailed}), // the same, failed
		id("0L"): user(ReviewMark{Event: review.EventApprove}),    // excluded from the group
		id("0Z"): user(ReviewMark{Event: review.EventApprove}),    // no change read
	}
	var theirs []TheirsRow
	for i, s := range []string{"0A", "0B", "0C", "0D", "0E", "0F", "0G", "0H", "0J", "0K", "0L", "0Y"} {
		theirs = append(theirs, TheirsRow{Number: 10 + i, ChangeID: id(s), Turn: "user", Lane: "prj-a", Updated: now.Add(-time.Duration(i) * time.Minute)})
	}
	item := func(n int, s string, st review.GroupItemState) GroupItemIn {
		return GroupItemIn{N: n, ChangeID: id(s), Kind: ScreenReview, State: st}
	}
	states := []review.GroupItemState{review.GroupWaiting, review.GroupBlocked, review.GroupExcluded}
	g, ok := ListedGroupOf(ApprovalGroupIn{ID: "grp_abcdefghijklmnopqrst", CreatedBy: "agent:cli", CreatedAt: now, States: states},
		[]GroupItemIn{item(1, "0J", states[0]), item(2, "0K", states[1]), item(3, "0L", states[2])})
	if !ok {
		t.Fatal("no group")
	}
	repo := CrossRepo{Key: "api", Name: "api", Status: CrossOK, TheirsOpen: theirs, Reviews: marks, Groups: []ListedGroup{g}}
	others := &Others{PRs: []OtherPR{{Key: "api", Repo: "api", Number: 10, Author: "alice"}, {Key: "web", Repo: "web", Number: 11, Author: "bob"}}}
	all := DashRows([]CrossRepo{repo}, others, nil, nil)

	var got []int
	for _, r := range all[DashApprovals] {
		if r.Kind == DashGroup {
			if r.Review != nil || len(r.GroupItems) != 3 {
				t.Fatalf("band %+v", r)
			}
			for i, want := range []bool{true, true, false} {
				if it := r.GroupItems[i]; it.Theirs == nil || (it.Review != nil) != want {
					t.Errorf("item %d: theirs %v, review %v", i, it.Theirs, it.Review)
				}
			}
			continue
		}
		got = append(got, r.Number)
		if r.Kind != DashTheirs || r.Section != DashApprovals || r.Theirs == nil || r.Theirs.ChangeID != r.ChangeID ||
			r.Updated.IsZero() || r.Review == nil || *r.Review != marks[r.ChangeID] || r.Lane != "prj-a" {
			t.Errorf("row %+v", r)
		}
		if want := map[int]string{10: "alice"}[r.Number]; r.Author.String() != want {
			t.Errorf("#%d by %q, want %q", r.Number, r.Author, want)
		}
	}
	slices.Sort(got)
	if want := []int{10, 11, 12, 13, 14, 15, 19, 20}; !slices.Equal(got, want) {
		t.Errorf("section 4 = %v, want %v", got, want)
	}
	// Section 1's rows have the marks too, the search's by the change's id; none without marks.
	for _, r := range all[DashReview] {
		m, ok := marks[r.ChangeID]
		if (r.Review != nil) != ok || (ok && *r.Review != m) {
			t.Errorf("section 1 #%d (%s): %+v", r.Number, r.Kind, r.Review)
		}
	}
}
