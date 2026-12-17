package readmodel

import (
	"math/rand"
	"slices"
	"testing"
	"time"
)

// SortDash does not depend on the order the rows come in: any shuffle of the same rows
// (equal times, equal counts, equal turns) comes out the same, for every section and both
// orders; a sort again does not move anything.
func TestSortDashDeterministic(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	var base []DashRow
	for i := 0; i < 30; i++ {
		base = append(base, DashRow{Kind: DashChange, Key: "k", ChangeID: "chg_" + itoaTest(i), Number: i,
			Updated: now.Add(-time.Duration(i%3) * time.Hour), Turn: []string{"user", "agent", "?", ""}[i%4],
			States: ThreadStateCounts{Unreplied: i % 2, New: i % 3}})
	}
	base = append(base, DashRow{Kind: DashOther, Key: "k", Number: 0}, DashRow{Kind: DashPlanned, Key: "k"})
	ids := func(rows []DashRow) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.ID())
		}
		return out
	}
	for _, sec := range DashSections {
		for _, alt := range []bool{false, true} {
			want := slices.Clone(base)
			SortDash(want, sec, alt)
			for seed := int64(0); seed < 20; seed++ {
				got := slices.Clone(base)
				rand.New(rand.NewSource(seed)).Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
				SortDash(got, sec, alt)
				if !slices.Equal(ids(got), ids(want)) {
					t.Fatalf("section %d alt %v seed %d: the order depends on the input's", sec, alt, seed)
				}
			}
			again := slices.Clone(want)
			SortDash(again, sec, alt)
			if !slices.Equal(ids(again), ids(want)) {
				t.Errorf("section %d alt %v: sorting again moved rows", sec, alt)
			}
		}
	}
}

// Nothing at all, a GitHub reading of nobody, a pull request of a repository not
// registered, and the same pull request thrice: no panic, one row of it each.
func TestDashRowsOddInputs(t *testing.T) {
	t.Parallel()
	if got := DashRows(nil, nil, nil, nil); len(got) != 0 {
		t.Errorf("nothing = %v", got)
	}
	if got := DashRows(nil, &Others{}, nil, nil); len(got) != 0 {
		t.Errorf("no PRs = %v", got)
	}
	p := OtherPR{Key: "ghost", Repo: "ghost", Number: 5, Title: "t"}
	got := DashRows(nil, &Others{PRs: []OtherPR{p, p, p}}, nil, nil)
	if len(got[DashReview]) != 1 || got[DashReview][0].Imported() {
		t.Errorf("same PR thrice = %+v", got[DashReview])
	}
	// The same number in two repositories is two rows with two IDs.
	q := p
	q.Key, q.Repo = "other", "other"
	got = DashRows(nil, &Others{PRs: []OtherPR{p, q}}, nil, nil)
	if len(got[DashReview]) != 2 || got[DashReview][0].ID() == got[DashReview][1].ID() {
		t.Errorf("same number in two repositories = %+v", got[DashReview])
	}
}

// A store with two open changes of the same pull request (the unique index dropped) and a
// pull request of the search that is under review in a store whose DashMany is set: the
// rows carry Many and no counts to be read as numbers.
func TestDashRowsDuplicatesAndMany(t *testing.T) {
	t.Parallel()
	cr := CrossRepo{Key: "api", Name: "api", Status: CrossOK, DashMany: true,
		TheirsOpen: []TheirsRow{{Number: 3, ChangeID: "chg_a", Title: "t"}, {Number: 3, ChangeID: "chg_b", Title: "t"}}}
	got := DashRows([]CrossRepo{cr}, &Others{PRs: []OtherPR{{Key: "api", Repo: "api", Number: 3}}}, nil, nil)
	rows := got[DashReview]
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	for _, r := range rows {
		if !r.Many {
			t.Errorf("row %s: Many not set from its repository", r.ID())
		}
	}
	// the search's #3 is listed once; the two stores' rows of #3 are not listed twice again
	if n := len(rows); n != 1 {
		t.Errorf("rows of #3 = %d, want 1 (the search's)", n)
	}
}

func TestDashRowIDsUnique(t *testing.T) {
	t.Parallel()
	rows := []DashRow{
		{Kind: DashChange, Key: "a", ChangeID: "c1"},
		{Kind: DashChange, Key: "a", ChangeID: "c2"},
		{Kind: DashChange, Key: "b", ChangeID: "c1"},
		{Kind: DashTheirs, Key: "a", ChangeID: "c1"},
		{Kind: DashOther, Key: "a", Number: 1},
		{Kind: DashMinePR, Key: "a", Number: 1},
		{Kind: DashPlanned, Key: "a", Plan: &PlannedRow{Open: "x"}},
		{Kind: DashPlanned, Key: "a", Plan: &PlannedRow{Open: "y"}},
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.ID()] {
			t.Errorf("ID %q twice", r.ID())
		}
		seen[r.ID()] = true
	}
}
