package readmodel

import "testing"

// A row beyond the bound is not known to pass: More is not kept once a row is dropped.
func TestFilterStatusReposDropsMoreWhenRowsDropped(t *testing.T) {
	repos := []CrossRepo{{Name: "api", Status: CrossOK, More: 3, Rows: []CrossRow{
		{Repo: "api", Head: "fix-1"}, {Repo: "api", Head: "other"}}}}
	got := FilterStatusRepos(repos, FilterCross(CrossFilter{Text: "fix"}, ""))
	if len(got) != 1 || len(got[0].Rows) != 1 || got[0].More != 0 {
		t.Fatalf("got %+v", got)
	}
	if repos[0].More != 3 || len(repos[0].Rows) != 2 {
		t.Errorf("input changed: %+v", repos[0])
	}
	// Nothing dropped: More stays.
	got = FilterStatusRepos(repos, FilterCross(CrossFilter{Repo: "api"}, ""))
	if len(got) != 1 || got[0].More != 3 {
		t.Errorf("got %+v", got)
	}
}

func TestFilterPlannedWithoutSourceDropsMore(t *testing.T) {
	p := StatusPlanned{State: PlannedOK, Rows: []PlannedRow{{Repo: "api", Branch: "a"}, {Repo: "web", Branch: "w"}},
		More: 5, Notes: []PlannedNote{{Repo: "api"}, {Repo: "web"}}}
	got := FilterPlanned(p, FilterCross(CrossFilter{Repo: "web"}, ""))
	if len(got.Rows) != 1 || got.Rows[0].Repo != "web" || got.More != 0 || len(got.Notes) != 1 || got.Notes[0].Repo != "web" {
		t.Fatalf("got %+v", got)
	}
	got = FilterPlanned(p, FilterCross(CrossFilter{}, ""))
	if len(got.Rows) != 2 || got.More != 5 {
		t.Errorf("no filter: %+v", got)
	}
}
