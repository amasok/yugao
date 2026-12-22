package readmodel

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The dashboard's sections (tui-redesign design-dashboard.md 2 章) are made of the stores
// and GitHub's search: a pull request asked of you and of a team is one row, one under
// review that the search has not is in section 1 too, the published changes and your PRs
// yugao has no change of in 2, the open changes and the planned branches in 3.
func TestDashRowsSections(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	api := CrossRepo{Key: "api", Name: "api", Status: CrossOK,
		Rows: []CrossRow{
			{Repo: "api", ChangeID: "chg_pub", State: "published", PRNumber: 7, Title: "pub", Updated: now, Drafts: 2},
			{Repo: "api", ChangeID: "chg_open", State: "open", Title: "open", Turn: "agent", Updated: now},
			{Repo: "api", ChangeID: "chg_mine", State: "open", Title: "mine", Turn: "user", Updated: now.Add(-time.Hour)},
		},
		TheirsOpen: []TheirsRow{
			{Number: 52, ChangeID: "chg_52", Title: "listed", ThreadStates: ThreadStateCounts{New: 3}, Proposals: 1},
			{Number: 41, ChangeID: "chg_41", Title: "not listed", Updated: now},
		},
		DashMany: false,
	}
	others := &Others{Viewer: "me", PRs: []OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "listed", Author: "alice", Ask: "direct", UpdatedAt: now},
		{Key: "api", Repo: "api", Number: 52, Title: "listed", Author: "alice", Ask: "team", UpdatedAt: now},
		{Key: "web", Repo: "web", Number: 9, Title: "web", Author: "bob", Ask: "direct", UpdatedAt: now.Add(-time.Hour)},
	}}
	mine := []MinePR{{Key: "web", Repo: "web", Number: 3, Title: "mine pr", UpdatedAt: now}}
	planned := []PlannedRow{{Key: "web", Repo: "web", Branch: "feat/p", Worktree: "wt/p"}}
	got := DashRows([]CrossRepo{api}, others, mine, planned)

	ids := func(sec DashSection) string {
		rows := got[sec]
		SortDash(rows, sec, false)
		var out []string
		for _, r := range rows {
			out = append(out, string(r.Kind)+":"+r.ChangeID+":"+itoaTest(r.Number))
		}
		return strings.Join(out, ",")
	}
	if s := ids(DashReview); s != "other:chg_52:52,theirs:chg_41:41,other::9" {
		t.Errorf("section 1 = %s", s)
	}
	if s := ids(DashMine); s != "change:chg_pub:7,mine::3" {
		t.Errorf("section 2 = %s", s)
	}
	if s := ids(DashLocal); s != "change:chg_open:0,change:chg_mine:0,planned::0" {
		t.Errorf("section 3 = %s (the newest update first)", s)
	}
	SortDash(got[DashLocal], DashLocal, true)
	if first := got[DashLocal][0]; first.ChangeID != "chg_mine" {
		t.Errorf("section 3 by s = %s first (your turn first)", first.ChangeID)
	}
	r := got[DashReview][0]
	if r.States.New != 3 || r.Proposals != 1 || r.Author != "alice" || !r.Imported() {
		t.Errorf("#52 = %+v", r)
	}
	if got[DashReview][2].Imported() {
		t.Errorf("#9 is not in a store: %+v", got[DashReview][2])
	}
	if a := got[DashMine][0].Author; a != "me" {
		t.Errorf("my PR's author = %q", a)
	}
	// Without GitHub's search, the stores' rows are there all the same.
	none := DashRows([]CrossRepo{api}, nil, nil, nil)
	if len(none[DashReview]) != 2 || len(none[DashMine]) != 1 || len(none[DashLocal]) != 2 {
		t.Errorf("without GitHub = %d %d %d", len(none[DashReview]), len(none[DashMine]), len(none[DashLocal]))
	}
}

// A published change whose pull request is closed or merged, and a closed change, are
// marked Closed (shown with is:closed only): one with a pull request in section 2.
func TestDashRowsMarkClosed(t *testing.T) {
	t.Parallel()
	api := CrossRepo{Key: "api", Name: "api", Status: CrossOK, Rows: []CrossRow{
		{Repo: "api", ChangeID: "chg_open", State: "published", PRNumber: 1, PRState: review.PROpen},
		{Repo: "api", ChangeID: "chg_unsynced", State: "published", PRNumber: 2},
		{Repo: "api", ChangeID: "chg_closed", State: "published", PRNumber: 3, PRState: review.PRClosed},
		{Repo: "api", ChangeID: "chg_merged", State: "published", PRNumber: 4, PRState: review.PRMerged},
	}}
	api.Closed = []CrossRow{
		{Repo: "api", ChangeID: "chg_gone", State: "closed"},
		{Repo: "api", ChangeID: "chg_gone_pr", State: "closed", PRNumber: 5},
	}
	got := DashRows([]CrossRepo{api}, nil, nil, nil)
	var ids []string
	for _, sec := range DashSections {
		for _, r := range got[sec] {
			ids = append(ids, itoaTest(int(sec))+":"+r.ChangeID+map[bool]string{true: "(closed)"}[r.Closed])
		}
	}
	slices.Sort(ids)
	want := "2:chg_closed(closed),2:chg_gone_pr(closed),2:chg_merged(closed),2:chg_open,2:chg_unsynced,3:chg_gone(closed)"
	if s := strings.Join(ids, ","); s != want {
		t.Errorf("rows = %s", s)
	}
}

// Section 2 is the most threads awaiting your reply first; s (alt) the newest update.
func TestSortDashMine(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	rows := []DashRow{
		{Kind: DashChange, ChangeID: "a", Updated: now, States: ThreadStateCounts{Unreplied: 1}},
		{Kind: DashChange, ChangeID: "b", Updated: now.Add(-time.Hour), States: ThreadStateCounts{Unreplied: 3}},
	}
	SortDash(rows, DashMine, false)
	if rows[0].ChangeID != "b" {
		t.Errorf("by replies: %s first", rows[0].ChangeID)
	}
	SortDash(rows, DashMine, true)
	if rows[0].ChangeID != "a" {
		t.Errorf("by update: %s first", rows[0].ChangeID)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
