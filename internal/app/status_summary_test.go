package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The status's summaries (openspec/changes/archive/2026-12-15-cross-repo-first design.md 6, tasks 5): screen
// 1's counts, by the same SummarizeRepos, of what was read and passed the filters.

func summaryFixture(t *testing.T) (*fakeFolders, *fakePeeker, *stubReviews, *fakeClock) {
	t.Helper()
	folders, peeker, r, clock := filterFixture(t)
	r.o.Mine = []readmodel.MinePR{{Repo: "web", Number: 7, Title: "mine", Head: "own", Base: "main", UpdatedAt: clock.Now()}}
	return folders, peeker, r, clock
}

func summaryOf(t *testing.T, st readmodel.Status, name string) *readmodel.RepoSummary {
	t.Helper()
	for _, r := range st.Repos {
		if r.Name == name {
			if r.Summary == nil {
				t.Fatalf("%s: no summary", name)
			}
			return r.Summary
		}
	}
	t.Fatalf("%s: not in %+v", name, st.Repos)
	return nil
}

// Without --reviews and --planned the counts of GitHub and of the planned branches have
// no keys; one's own changes are counted.
func TestStatusSummaryWithoutReviews(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := summaryFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).ReadWith(context.Background(), StatusAsk{})
	if err != nil {
		t.Fatal(err)
	}
	api := summaryOf(t, got, "api")
	if api.User != 1 || api.Group != "you" || api.State != readmodel.CrossOK {
		t.Errorf("api = %+v", api)
	}
	if web := summaryOf(t, got, "web"); web.Group != "nothing" {
		t.Errorf("web = %+v", web)
	}
	b, _ := json.Marshal(got)
	for _, k := range []string{`"asks"`, `"asks_you"`, `"mine"`, `"planned"`} {
		if strings.Contains(string(b), k) {
			t.Errorf("%s without --reviews/--planned: %s", k, b)
		}
	}
	if !strings.Contains(string(b), `"attention":"you"`) {
		t.Errorf("no attention: %s", b)
	}
	if r.calls != 0 {
		t.Errorf("GitHub read %d times", r.calls)
	}
}

// With --reviews the asks and one's own pull requests are counted, and the summaries are
// SummarizeRepos's (the TUI's screen 1) of the same reading.
func TestStatusSummaryWithReviewsIsScreenOnes(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := summaryFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil {
		t.Fatal(err)
	}
	web := summaryOf(t, got, "web")
	if web.Asks == nil || *web.Asks != 1 || web.AsksYou == nil || *web.AsksYou != 1 || web.Mine == nil || *web.Mine != 1 || web.Group != "you" {
		t.Errorf("web = %+v", web)
	}
	if web.Planned != nil {
		t.Errorf("planned without --planned: %+v", web)
	}
	api := summaryOf(t, got, "api")
	if api.Asks == nil || *api.Asks != 1 || api.AsksYou == nil || *api.AsksYou != 0 || api.Mine == nil || *api.Mine != 0 {
		t.Errorf("api = %+v", api)
	}

	mine, _ := readmodel.UnlinkedMine(r.o, got.Repos)
	want := readmodel.SummarizeRepos(got.Repos, &r.o, mine, nil)
	for _, w := range want {
		if g := summaryOf(t, got, w.Name); !reflect.DeepEqual(*g, w) {
			t.Errorf("%s: status %+v\nscreen 1 %+v", w.Name, *g, w)
		}
	}
}

// The other people's pull requests under review are counted without filters, and not by
// an author filter (they are not the viewer's).
func TestStatusSummaryTheirsByAuthor(t *testing.T) {
	t.Parallel()
	folders, _, r, clock := summaryFixture(t)
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"api": {Name: "api", Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{{Repo: "api", Head: "fix", Mark: readmodel.MarkAgent}},
			TheirsOpen: []readmodel.TheirsRow{{Number: 5, ChangeID: "c5", Turn: "user"}}, TheirsFetch: map[int]bool{5: true}},
		"web": {Name: "web", Status: readmodel.CrossOK},
	})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	all, err := st.ReadWith(context.Background(), StatusAsk{})
	if err != nil {
		t.Fatal(err)
	}
	if api := summaryOf(t, all, "api"); api.TheirsUser != 1 || api.NewPush != 1 || api.Group != "you" {
		t.Errorf("no filter = %+v", api)
	}
	me, err := st.ReadWith(context.Background(), StatusAsk{Author: "@me"})
	if err != nil {
		t.Fatal(err)
	}
	if api := summaryOf(t, me, "api"); api.TheirsUser != 0 || api.NewPush != 0 || api.Group != "later" {
		t.Errorf("--author @me = %+v", api)
	}
}

// Filtered, the summaries count what passed: --repo only that repository's, --author @me
// none of the other people's pull requests.
func TestStatusSummaryFiltered(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := summaryFixture(t)
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	byRepo, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byRepo.Repos) != 1 {
		t.Fatalf("repos %+v", byRepo.Repos)
	}
	if web := summaryOf(t, byRepo, "web"); web.Asks == nil || *web.Asks != 1 || web.Mine == nil || *web.Mine != 1 {
		t.Errorf("--repo web = %+v", web)
	}

	me, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "@me"})
	if err != nil {
		t.Fatal(err)
	}
	if len(me.Repos) != 1 {
		t.Fatalf("repos %+v", me.Repos)
	}
	if api := summaryOf(t, me, "api"); api.Asks == nil || *api.Asks != 0 || api.User != 1 {
		t.Errorf("--author @me = %+v", api)
	}
}
