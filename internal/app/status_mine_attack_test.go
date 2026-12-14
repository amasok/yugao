package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on own PRs (Mine) in app.Status and app.Cross
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2.2, 2.3, 6).

func TestAttackStatusMineCloneUnionAndMixedStores(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
		{Name: "clone-a", GitHub: "Octo/Hello"},
		{Name: "clone-b", GitHub: "octo/hello"},
		{Name: "other", GitHub: "octo/other"},
	}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"clone-a": {Name: "clone-a", Status: readmodel.CrossNoData},
		"clone-b": {Name: "clone-b", Status: readmodel.CrossOK, Linked: map[int]bool{1: true}},
		"other":   {Name: "other", Status: readmodel.CrossOK},
	})
	rev := &stubReviews{o: readmodel.Others{
		ReadAt: clock.Now(),
		Viewer: "me",
		Mine: []readmodel.MinePR{
			{Repo: "clone-a", Number: 1, Title: "linked in b", Head: "f1", Base: "main"},
			{Repo: "clone-a", Number: 2, Title: "unlinked", Head: "f2", Base: "main"},
			{Repo: "other", Number: 3, Title: "other unlinked", Head: "f3", Base: "main"},
		},
	}}
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(rev)
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reviews.Mine) != 2 || got.Reviews.Mine[0].Number != 2 || got.Reviews.Mine[1].Number != 3 || got.Reviews.Counts.Mine != 2 {
		t.Fatalf("mine = %+v, counts = %+v", got.Reviews.Mine, got.Reviews.Counts)
	}

	// Make clone-b older -> entire clone group becomes unconfirmed, while "other" stays.
	peeker.repos["clone-b"] = readmodel.CrossRepo{Name: "clone-b", Status: readmodel.CrossOlder}
	got2, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got2.Reviews.Mine) != 1 || got2.Reviews.Mine[0].Number != 3 || got2.Reviews.Counts.Mine != 1 {
		t.Fatalf("mixed older: mine = %+v", got2.Reviews.Mine)
	}
	if len(got2.Reviews.MineNotes) != 1 || got2.Reviews.MineNotes[0].Repo != "clone-a" {
		t.Fatalf("mine_notes = %+v", got2.Reviews.MineNotes)
	}
}

func TestAttackStatusMineFilterPlannedCombinations(t *testing.T) {
	t.Parallel()
	t.Run("author matching viewer in different case keeps mine with worktree and removes planned overlap", func(t *testing.T) {
		folders, peeker, r, clock := filterFixture(t)
		r.o.Mine = []readmodel.MinePR{
			{Repo: "api", Number: 10, Title: "My PR", Head: "add-cache", Base: "develop", UpdatedAt: clock.Now()},
			{Repo: "web", Number: 20, Title: "Web PR", Head: "fix-ui", Base: "main", UpdatedAt: clock.Now()},
		}
		r.o.MineFork = map[string]int{"api": 2, "web": 1}
		r.o.MinePartial = true
		r.o.MineNote = "partial err"
		p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
			{Name: "api", Rows: []readmodel.PlannedRow{
				{Branch: "add-cache", Worktree: ".worktrees/add-cache"},
				{Branch: "develop", Worktree: ".worktrees/develop"}, // PR base, NOT head
			}},
			{Name: "web", Rows: []readmodel.PlannedRow{
				{Branch: "fix-ui", Worktree: ".worktrees/fix-ui"},
			}},
		})
		st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))

		got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Author: "ME", Repo: "api"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Reviews.Mine) != 1 || got.Reviews.Mine[0].Number != 10 || got.Reviews.Mine[0].Worktree != ".worktrees/add-cache" {
			t.Fatalf("mine = %+v", got.Reviews.Mine)
		}
		if len(got.Reviews.PRs) != 0 {
			t.Errorf("other PRs leaked: %+v", got.Reviews.PRs)
		}
		// Planned should keep only api's "develop" (not add-cache, not web's fix-ui).
		if len(got.Planned.Rows) != 1 || got.Planned.Rows[0].Repo != "api" || got.Planned.Rows[0].Branch != "develop" {
			t.Errorf("planned = %+v", got.Planned.Rows)
		}
		if got.Filter.Before == nil || got.Filter.Before.Mine != 2 {
			t.Errorf("before = %+v", got.Filter.Before)
		}
		// MineNotes: api fork note + MinePartial + MineNote (web fork note filtered out).
		if len(got.Reviews.MineNotes) != 3 {
			t.Errorf("mine_notes = %+v", got.Reviews.MineNotes)
		}
	})

	t.Run("author alice clears mine, mine_notes, and planned while keeping Filter.Before.Mine", func(t *testing.T) {
		folders, peeker, r, clock := filterFixture(t)
		r.o.Mine = []readmodel.MinePR{
			{Repo: "api", Number: 10, Title: "My PR", Head: "add-cache", Base: "main", UpdatedAt: clock.Now()},
		}
		r.o.MineFork = map[string]int{"api": 1}
		r.o.MinePartial = true
		p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
			{Name: "api", Rows: []readmodel.PlannedRow{{Branch: "add-cache", Worktree: ".worktrees/add-cache"}}},
		})
		st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))

		got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Author: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Reviews.Mine) != 0 || len(got.Reviews.MineNotes) != 0 || got.Reviews.Counts.Mine != 0 {
			t.Errorf("mine not cleared: %+v", got.Reviews)
		}
		if len(got.Planned.Rows) != 0 {
			t.Errorf("planned not cleared: %+v", got.Planned.Rows)
		}
		if got.Filter.Before == nil || got.Filter.Before.Mine != 1 || got.Filter.Before.Direct != 1 {
			t.Errorf("before = %+v", got.Filter.Before)
		}
	})

	t.Run("refused registration does not panic when Reviews is requested", func(t *testing.T) {
		folders, peeker, r, clock := filterFixture(t)
		folders.reg.Refused = "refused"
		got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true})
		if err != nil {
			t.Fatal(err)
		}
		if got.Note != "refused" || len(got.Repos) != 0 {
			t.Fatalf("got = %+v", got)
		}
	})
}

func TestAttackCrossOthersMineMappingAndSanitization(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(1)
	c.reg = &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
		{Name: "api", GitHub: "Acme/API"},
	}}}
	evil := "\x1b[31m\u202e\x07" + strings.Repeat("あ", 300)
	c.others = funcOthers(func() (review.OthersRead, review.GitHubRate, error) {
		return review.OthersRead{
			Mine: []review.MinePR{
				{Repo: "acme/api", Number: 11, Title: evil, Head: "feat\x1b[2J", Base: "main", Draft: true},
				{Repo: "other/unreg", Number: 12, Title: "skip", Head: "h", Base: "main"},
			},
			MineFork:    map[string]int{"Acme/API": 3, "other/unreg": 5},
			MinePartial: true,
			MineErr:     evil,
		}, review.GitHubRate{}, nil
	})
	got, err := c.Others(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Mine) != 1 || got.Mine[0].Repo != "api" || got.Mine[0].Number != 11 {
		t.Fatalf("mine = %+v", got.Mine)
	}
	if strings.ContainsAny(string(got.Mine[0].Title), "\x1b\x07\u202e") || utf8.RuneCountInString(string(got.Mine[0].Title)) > 256 {
		t.Errorf("unsafe/long title = %q", got.Mine[0].Title)
	}
	if strings.ContainsRune(string(got.Mine[0].Head), 0x1b) {
		t.Errorf("unsafe head = %q", got.Mine[0].Head)
	}
	if got.MineFork["api"] != 3 || len(got.MineFork) != 1 {
		t.Errorf("MineFork = %+v", got.MineFork)
	}
	if !got.MinePartial || got.MineNote == "" || strings.ContainsAny(got.MineNote, "\x1b\x07\u202e") {
		t.Errorf("MinePartial=%v MineNote=%q", got.MinePartial, got.MineNote)
	}
	rows, _, err := c.Rows(context.Background())
	if err != nil || len(rows) != 1 || rows[0].GitHub != "Acme/API" {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
}

func TestAttackStatusMineConcurrentRace(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	folders.reg.Repos[0].GitHub = "octo/api"
	folders.reg.Repos[1].GitHub = "octo/web"
	peeker.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, Linked: map[int]bool{1: true}}
	others := readmodel.Others{
		ReadAt: clock.Now(),
		Viewer: "me",
		Mine: []readmodel.MinePR{
			{Repo: "api", Number: 1, Title: "linked", Head: "b1", Base: "main"},
			{Repo: "api", Number: 2, Title: "unlinked", Head: "add-cache", Base: "main"},
		},
		MineFork: map[string]int{"api": 1},
		PRs:      []readmodel.OtherPR{{Repo: "api", Number: 10, Author: "alice", Ask: "direct"}},
	}
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
		{Name: "api", Rows: []readmodel.PlannedRow{{Branch: "add-cache", Worktree: ".worktrees/add-cache"}}},
	})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
		WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { return others, nil })).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ask := StatusAsk{Reviews: true, Planned: true}
			if idx%2 == 0 {
				ask.Author = "@me"
			}
			got, err := st.ReadWith(context.Background(), ask)
			if err != nil {
				errs <- err
				return
			}
			if len(got.Reviews.Mine) != 1 || got.Reviews.Mine[0].Worktree != ".worktrees/add-cache" || len(got.Planned.Rows) != 0 {
				errs <- fmt.Errorf("goroutine %d: mine=%+v planned=%+v", idx, got.Reviews.Mine, got.Planned.Rows)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// A clone of the same owner/name whose links are not all read (more than the store gives,
// an older store, one that cannot be read): the group's own pull requests are not rows
// but one note, of the repository the pull request was found in (#139, from wire's
// TestAttackStatusMineMixedCloneStatesAndLinkedFull).
func TestAttackStatusMineUnconfirmedClone(t *testing.T) {
	t.Parallel()
	for name, repo := range map[string]readmodel.CrossRepo{
		"control":    {Name: "repo", Status: readmodel.CrossOK, Linked: map[int]bool{1: true}},
		"linkedfull": {Name: "repo", Status: readmodel.CrossOK, Linked: map[int]bool{1: true}, LinkedFull: true},
		"older":      {Name: "repo", Status: readmodel.CrossOlder},
		"unreadable": {Name: "repo", Status: readmodel.CrossUnreadable, Reason: "読めません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clock := newClock(time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC))
			folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
				{Name: "clone-a", GitHub: "octo/hello"},
				{Name: "repo", GitHub: "octo/hello"},
			}}}
			peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
				"clone-a": {Name: "clone-a", Status: readmodel.CrossNoData},
				"repo":    repo,
			})
			rev := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), Viewer: "me", Mine: []readmodel.MinePR{
				{Repo: "clone-a", Number: 2000, Title: "unlinked", Head: "docs-2000", Base: "main"},
			}}}
			got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(rev).ReadWith(context.Background(), StatusAsk{Reviews: true})
			if err != nil {
				t.Fatal(err)
			}
			rv := got.Reviews
			if name == "control" {
				if len(rv.Mine) != 1 || rv.Counts.Mine != 1 || len(rv.MineNotes) != 0 {
					t.Errorf("control: %+v", rv)
				}
				return
			}
			if len(rv.Mine) != 0 || rv.Counts.Mine != 0 || len(rv.MineNotes) != 1 || rv.MineNotes[0].Repo != "clone-a" {
				t.Errorf("reviews = %+v", rv)
			}
		})
	}
}
