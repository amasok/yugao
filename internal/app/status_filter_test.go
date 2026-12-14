package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The status's filters (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章, design-read.md 6
// 章): checked before anything is read, applied before the bounds.

func filterFixture(t *testing.T) (*fakeFolders, *fakePeeker, *stubReviews, *fakeClock) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api"}, {Name: "web"}}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"api": {Name: "api", Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{{Repo: "api", Head: "fix", Mark: readmodel.MarkUser}}},
		"web": {Name: "web", Status: readmodel.CrossOK},
	})
	var prs []readmodel.OtherPR
	// More than MaxReviewPRs, the ones of web and of alice last.
	for i := range readmodel.MaxReviewPRs + 50 {
		prs = append(prs, readmodel.OtherPR{Repo: "api", Number: i + 1, Author: "bob", Ask: "none"})
	}
	prs = append(prs, readmodel.OtherPR{Repo: "web", Number: 900, Author: "Alice", Ask: "direct"},
		readmodel.OtherPR{Repo: "api", Number: 901, Author: "alice", Ask: "team"})
	r := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), PRs: prs, Viewer: "me"}}
	return folders, peeker, r, clock
}

func TestStatusFilterByAuthorBeyondTheBounds(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "ALICE"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Filter == nil || got.Filter.Author != "ALICE" || got.Filter.Before == nil {
		t.Fatalf("filter %+v", got.Filter)
	}
	if b := *got.Filter.Before; b.Direct != 1 || b.Team != 1 || b.None != readmodel.MaxReviewPRs+50 {
		t.Errorf("before %+v", b)
	}
	rv := got.Reviews
	if len(rv.PRs) != 2 || rv.More != 0 || rv.Counts.Direct != 1 || rv.Counts.Team != 1 || rv.Counts.None != 0 {
		t.Fatalf("reviews %+v", rv.Counts)
	}
	// Another's author: no change of the viewer's, no repository's line.
	if len(got.Repos) != 0 || got.Totals.Changes != 0 {
		t.Errorf("repos %+v", got.Repos)
	}
	if r.calls != 1 {
		t.Errorf("reviews read %d times", r.calls)
	}
}

func TestStatusFilterMeAndViewerLogin(t *testing.T) {
	t.Parallel()
	for _, author := range []string{"@me", "@ME", "Me"} {
		folders, peeker, r, clock := filterFixture(t)
		got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Author: author})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Repos) != 1 || got.Repos[0].Name != "api" || got.Totals.Changes != 1 || len(got.Reviews.PRs) != 0 {
			t.Errorf("%s: repos %+v reviews %d", author, got.Repos, len(got.Reviews.PRs))
		}
	}
}

func TestStatusFilterByRepo(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 1 || got.Repos[0].Name != "web" || got.Filter.Repo != "web" {
		t.Fatalf("repos %+v", got.Repos)
	}
	if len(got.Reviews.PRs) != 1 || got.Reviews.PRs[0].Number != 900 {
		t.Errorf("reviews %+v", got.Reviews.PRs)
	}
}

func TestStatusFilterRefusedReadsNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		mode string
		ask  StatusAsk
		want error
	}{
		{readmodel.StatusRepo, StatusAsk{Repo: "api"}, ErrStatusRepoInRepo},
		{readmodel.StatusFolder, StatusAsk{Repo: "nope"}, ErrStatusRepoUnknown},
		{readmodel.StatusFolder, StatusAsk{Repo: "api\x1b"}, ErrStatusRepoUnknown},
		{readmodel.StatusFolder, StatusAsk{Repo: strings.Repeat("a", 101)}, ErrStatusRepoUnknown},
		{readmodel.StatusFolder, StatusAsk{Author: "-bad"}, ErrStatusBadAuthor},
		{readmodel.StatusFolder, StatusAsk{Author: "x[bot]"}, ErrStatusBadAuthor},
		{readmodel.StatusFolder, StatusAsk{Author: strings.Repeat("a", 40)}, ErrStatusBadAuthor},
		{readmodel.StatusFolder, StatusAsk{Author: "@alice"}, ErrStatusBadAuthor},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s %q %q", c.mode, c.ask.Repo, c.ask.Author), func(t *testing.T) {
			folders, peeker, r, clock := filterFixture(t)
			c.ask.Reviews = true
			_, err := NewStatus(c.mode, folders, peeker, clock).WithReviews(r).ReadWith(context.Background(), c.ask)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v", err)
			}
			if r.calls != 0 || len(peeker.calls) != 0 {
				t.Errorf("read: reviews %d, stores %v", r.calls, peeker.calls)
			}
		})
	}
}

func TestStatusFilterPlannedBeyondTheBounds(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	var api []readmodel.PlannedRow
	for i := range readmodel.MaxPlannedRows + 10 {
		api = append(api, readmodel.PlannedRow{Branch: termsafe.Text(fmt.Sprintf("b%d", i)), Worktree: "w"})
	}
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: api},
		{Name: "web", Rows: []readmodel.PlannedRow{{Branch: "w1", Worktree: "w"}}, Excluded: 2}})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))
	got, err := st.ReadWith(context.Background(), StatusAsk{Planned: true, Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if pl := got.Planned; len(pl.Rows) != 1 || pl.Rows[0].Branch != "w1" || pl.More != 0 || len(pl.Notes) != 1 {
		t.Fatalf("planned %+v", pl)
	}
	got, err = st.ReadWith(context.Background(), StatusAsk{Planned: true, Author: "alice"})
	if err != nil || len(got.Planned.Rows) != 0 || len(got.Planned.Notes) != 0 {
		t.Fatalf("another's author: %+v %v", got.Planned, err)
	}
}

func TestStatusFilterMineAndPlannedOverlap(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.o.Mine = []readmodel.MinePR{
		{Repo: "api", Number: 10, Title: "My PR", Head: "add-cache", Base: "main", UpdatedAt: clock.Now()},
	}
	r.o.MineFork = map[string]int{"api": 1}
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
		{Name: "api", Rows: []readmodel.PlannedRow{
			{Branch: "add-cache", Worktree: ".worktrees/add-cache"},
			{Branch: "other", Worktree: ".worktrees/other"},
		}},
	})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))

	// Without filter: add-cache moves into mine[0].Worktree and leaves planned.
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reviews.Mine) != 1 || got.Reviews.Mine[0].Worktree != ".worktrees/add-cache" {
		t.Fatalf("mine = %+v", got.Reviews.Mine)
	}
	if len(got.Planned.Rows) != 1 || got.Planned.Rows[0].Branch != "other" {
		t.Fatalf("planned = %+v", got.Planned.Rows)
	}

	// --author alice: mine and mine_notes are empty; filter.before.mine keeps 1.
	alice, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if alice.Filter.Before.Mine != 1 || len(alice.Reviews.Mine) != 0 || len(alice.Reviews.MineNotes) != 0 || alice.Reviews.Counts.Mine != 0 {
		t.Fatalf("alice = filter:%+v reviews:%+v", alice.Filter, alice.Reviews)
	}

	// --author @me: mine stays with its worktree; other PRs are empty.
	me, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Author: "@me"})
	if err != nil {
		t.Fatal(err)
	}
	if len(me.Reviews.Mine) != 1 || me.Reviews.Mine[0].Worktree != ".worktrees/add-cache" || len(me.Reviews.PRs) != 0 {
		t.Fatalf("@me = %+v", me.Reviews)
	}

	// When a mine PR is dropped by MaxReviewMine / MaxReviewsJSON, its matching planned
	// branch stays in planned.rows instead of disappearing from both.
	var manyMine []readmodel.MinePR
	for i := range readmodel.MaxReviewMine + 5 {
		manyMine = append(manyMine, readmodel.MinePR{
			Repo: "api", Number: 100 + i, Title: "PR", Head: termsafe.Text(fmt.Sprintf("b%d", i)), Base: "main", UpdatedAt: clock.Now(),
		})
	}
	r.o.Mine = manyMine
	pMany := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
		{Name: "api", Rows: []readmodel.PlannedRow{
			{Branch: "b0", Worktree: ".worktrees/b0"},
			{Branch: termsafe.Text(fmt.Sprintf("b%d", readmodel.MaxReviewMine+2)), Worktree: ".worktrees/dropped"},
		}},
	})
	st2 := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return pMany }))
	got2, err := st2.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	// filterFixture has MaxReviewPRs+52 PRs in r.o.PRs; with 100 mine rows, only 100 PRs fit
	// in MaxReviewPRs (200), leaving (252-100) PRs + 5 mine = 157 in More.
	if wantMore := 5 + len(r.o.PRs) - (readmodel.MaxReviewPRs - readmodel.MaxReviewMine); len(got2.Reviews.Mine) != readmodel.MaxReviewMine || got2.Reviews.More != wantMore {
		t.Fatalf("mine=%d more=%d (want %d)", len(got2.Reviews.Mine), got2.Reviews.More, wantMore)
	}
	if len(got2.Planned.Rows) != 1 || string(got2.Planned.Rows[0].Branch) != fmt.Sprintf("b%d", readmodel.MaxReviewMine+2) {
		t.Fatalf("dropped mine branch missing from planned: %+v", got2.Planned.Rows)
	}

	// Same when mine is cut by MaxReviewsJSON rather than MaxReviewMine.
	mbTitle := strings.Repeat("あ", 256)
	mbHead := strings.Repeat("あ", 200)
	var hugeMine []readmodel.MinePR
	for i := range 90 {
		hugeMine = append(hugeMine, readmodel.MinePR{
			Repo: "api", Number: 500 + i, Title: termsafe.Text(mbTitle), Head: termsafe.Text(fmt.Sprintf("h%d-%s", i, mbHead)), Base: termsafe.Text(mbTitle), UpdatedAt: clock.Now(),
		})
	}
	r.o.Mine = hugeMine
	r.o.PRs = nil
	lastHead := hugeMine[len(hugeMine)-1].Head
	pHuge := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
		{Name: "api", Rows: []readmodel.PlannedRow{
			{Branch: hugeMine[0].Head, Worktree: ".worktrees/h0"},
			{Branch: lastHead, Worktree: ".worktrees/h89"},
		}},
	})
	st3 := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return pHuge }))
	got3, err := st3.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got3.Reviews.Mine) == 0 || len(got3.Reviews.Mine) >= len(hugeMine) || got3.Reviews.More != len(hugeMine)-len(got3.Reviews.Mine) {
		t.Fatalf("json cut: mine=%d more=%d", len(got3.Reviews.Mine), got3.Reviews.More)
	}
	if len(got3.Planned.Rows) != 1 || got3.Planned.Rows[0].Head != lastHead {
		t.Fatalf("json-dropped mine branch missing from planned: %+v", got3.Planned.Rows)
	}
}

func TestStatusRepoKeyAndAmbiguousFilter(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
		{Key: "/work/a/dup", Name: "dup", GitHub: "octo/dup", Path: "/work/a/dup"},
		{Key: "/work/b/dup", Name: "dup", GitHub: "octo/dup", Path: "/work/b/dup"},
		{Key: "octo/solo", Name: "solo", GitHub: "octo/solo", Form: FormMissing},
	}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"/work/a/dup": {Key: "/work/a/dup", Name: "dup", Status: readmodel.CrossOK},
		"/work/b/dup": {Key: "/work/b/dup", Name: "dup", Status: readmodel.CrossOK},
		"octo/solo":   {Key: "octo/solo", Name: "solo", Status: readmodel.CrossMissing},
	})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock)

	if _, err := st.ReadWith(context.Background(), StatusAsk{Repo: "dup"}); !errors.Is(err, ErrStatusRepoAmbiguous) {
		t.Errorf("ambiguous repo err = %v, want %v", err, ErrStatusRepoAmbiguous)
	}
	gotKey, err := st.ReadWith(context.Background(), StatusAsk{Repo: "/work/b/dup"})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotKey.Repos) != 1 || gotKey.Repos[0].Key != "/work/b/dup" {
		t.Errorf("filtered by key = %+v", gotKey.Repos)
	}
	gotMissing, err := st.ReadWith(context.Background(), StatusAsk{Repo: "solo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotMissing.Repos) != 1 || gotMissing.Repos[0].Key != "octo/solo" {
		t.Errorf("filtered by unique name = %+v", gotMissing.Repos)
	}
}

// One owner/name registered at two paths is read once, its rows keyed by the first entry:
// --repo with the second path still shows them.
func TestStatusFilterRepoSameGitHubTwoPaths(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
		{Name: "a", Path: "/p/a", GitHub: "octo/api"},
		{Name: "b", Path: "/p/b", GitHub: "OCTO/API"},
		{Name: "c", Path: "/p/c", GitHub: "octo/other"},
	}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"a": {Name: "a", Status: readmodel.CrossOK},
		"b": {Name: "b", Status: readmodel.CrossOK},
		"c": {Name: "c", Status: readmodel.CrossOK},
	})
	r := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), Viewer: "me", PRs: []readmodel.OtherPR{
		{Repo: "a", Key: "/p/a", Number: 1, Author: "bob", Ask: "direct"},
		{Repo: "c", Key: "/p/c", Number: 2, Author: "bob", Ask: "direct"},
	}}}
	for _, repo := range []string{"/p/a", "/p/b"} {
		got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: repo})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Reviews.PRs) != 1 || got.Reviews.PRs[0].Number != 1 {
			t.Errorf("--repo %s: reviews %+v", repo, got.Reviews.PRs)
		}
		if len(got.Repos) != 1 || got.Repos[0].Key != repo {
			t.Errorf("--repo %s: repos %+v", repo, got.Repos)
		}
	}
}
