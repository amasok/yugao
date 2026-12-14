package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the status's filters (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章).

func TestStatusFilterAuthorBoundaries(t *testing.T) {
	t.Parallel()
	ok := []string{strings.Repeat("a", 39), "a-", "a--b", "A1", "x", "@me", "@ME", "@Me", "me", "ALICE"}
	bad := []string{strings.Repeat("a", 40), "a\n", "alice ", " alice", "@", "@me2", "@@me", "-a", "a_b", "a.b",
		"ａlice", "x[bot]", "a/b", "alice\x00", "‮alice", "@alice", "me@"}
	for _, a := range ok {
		folders, peeker, r, clock := filterFixture(t)
		_, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Author: a})
		if err != nil {
			t.Errorf("author %q refused: %v", a, err)
		}
	}
	for _, a := range bad {
		folders, peeker, r, clock := filterFixture(t)
		_, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Author: a})
		if !errors.Is(err, ErrStatusBadAuthor) {
			t.Errorf("author %q: err = %v", a, err)
		}
		if r.calls != 0 || len(peeker.calls) != 0 {
			t.Errorf("author %q read: reviews %d, stores %v", a, r.calls, peeker.calls)
		}
	}
}

func TestStatusFilterAuthorNormalised(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "@ME"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Filter == nil || got.Filter.Author != readmodel.AuthorMe {
		t.Fatalf("filter %+v", got.Filter)
	}
}

func TestStatusFilterRepoBoundaries(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あ", 100)
	for _, c := range []struct {
		name string
		ok   bool
	}{{long, true}, {long + "あ", false}, {"api ", false}, {"API", false}, {"api\n", false}, {"api‮", false}, {"", true}} {
		folders, peeker, r, clock := filterFixture(t)
		folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: long}, RegisteredRepo{Name: long + "あ"})
		peeker.repos[long] = readmodel.CrossRepo{Name: long, Status: readmodel.CrossOK}
		peeker.repos[long+"あ"] = readmodel.CrossRepo{Name: long + "あ", Status: readmodel.CrossOK}
		_, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: c.name})
		// 101 characters are refused even when registered.
		if c.ok != (err == nil) {
			t.Errorf("repo %q (%d runes): err = %v", c.name, len([]rune(c.name)), err)
		}
		if err != nil && (r.calls != 0 || len(peeker.calls) != 0) {
			t.Errorf("repo %q read: reviews %d, stores %v", c.name, r.calls, peeker.calls)
		}
	}
}

func TestStatusFilterRepoRefusedRegistrationReadsNothing(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	folders.reg.Refused = "folder refused"
	_, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: "api"})
	if !errors.Is(err, ErrStatusRepoUnknown) || r.calls != 0 || len(peeker.calls) != 0 {
		t.Fatalf("err %v, reviews %d, stores %v", err, r.calls, peeker.calls)
	}
}

// The viewer's own login typed as the author is "@me" (the reviews' viewer).
func TestStatusFilterAuthorIsViewerLogin(t *testing.T) {
	t.Parallel()
	for _, a := range []string{"me", "ME", "Me"} {
		folders, peeker, r, clock := filterFixture(t)
		got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
			ReadWith(context.Background(), StatusAsk{Reviews: true, Author: a})
		if err != nil {
			t.Fatal(err)
		}
		if got.Filter.Author != a {
			t.Errorf("%s: filter %+v", a, got.Filter)
		}
		if len(got.Repos) != 1 || got.Totals.Changes != 1 || len(got.Reviews.PRs) != 0 {
			t.Errorf("%s: repos %d reviews %d", a, len(got.Repos), len(got.Reviews.PRs))
		}
		if b := got.Filter.Before; b == nil || b.Direct != 1 || b.Team != 1 {
			t.Errorf("%s: before %+v", a, b)
		}
	}
}

// Another's login that merely starts like the viewer's is not the viewer.
func TestStatusFilterAuthorNotViewerPrefix(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.o.PRs = append(r.o.PRs, readmodel.OtherPR{Repo: "api", Number: 950, Author: "me2", Ask: "none"})
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "me2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 0 || len(got.Reviews.PRs) != 1 || got.Reviews.PRs[0].Number != 950 {
		t.Fatalf("repos %d reviews %+v", len(got.Repos), got.Reviews.PRs)
	}
}

// Reviews not read (wait, failed, no reviewer): the filter is there, Before is not, and
// the changes are still filtered.
func TestStatusFilterReviewsNotRead(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(*stubReviews){
		"error": func(r *stubReviews) { r.err = errors.New("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			folders, peeker, r, clock := filterFixture(t)
			mk(r)
			got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
				ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "@me", Repo: "api"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Filter == nil || got.Filter.Before != nil || got.Filter.Repo != "api" || got.Filter.Author != "@me" {
				t.Fatalf("filter %+v", got.Filter)
			}
			if got.Reviews == nil || got.Reviews.State == readmodel.ReviewsOK || len(got.Reviews.PRs) != 0 {
				t.Fatalf("reviews %+v", got.Reviews)
			}
			if len(got.Repos) != 1 || got.Totals.Changes != 1 {
				t.Errorf("repos %+v", got.Repos)
			}
			b, _ := json.Marshal(got)
			if strings.Contains(string(b), `"before"`) {
				t.Errorf("before in %s", b)
			}
		})
	}
}

func TestStatusFilterNoReviewerRegistered(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Filter == nil || got.Filter.Before != nil || got.Reviews == nil || got.Reviews.State == readmodel.ReviewsOK {
		t.Fatalf("filter %+v reviews %+v", got.Filter, got.Reviews)
	}
}

// The reading is cancelled while the reviews wait: the filter's shape holds.
func TestStatusFilterReviewsTimeout(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.wait = make(chan struct{})
	defer close(r.wait)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(ctx, StatusAsk{Reviews: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Filter == nil || got.Filter.Before != nil || got.Reviews == nil || got.Reviews.State == readmodel.ReviewsOK {
		t.Fatalf("filter %+v reviews %+v", got.Filter, got.Reviews)
	}
}

// More than the bound pass: the rows are cut after the filter, counts are of the rows
// kept, before is of all that were read, more is what was cut.
func TestStatusFilterCountsAfterBoundOfPassing(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.o.PRs = nil
	for i := range 250 {
		ask := []string{"direct", "team", "none"}[i%3]
		r.o.PRs = append(r.o.PRs, readmodel.OtherPR{Repo: "api", Number: i + 1, Author: "alice", Ask: ask})
	}
	for i := range 30 {
		r.o.PRs = append(r.o.PRs, readmodel.OtherPR{Repo: "api", Number: 1000 + i, Author: "bob", Ask: "direct"})
	}
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	rv := got.Reviews
	if len(rv.PRs) != readmodel.MaxReviewPRs || rv.More != 50 {
		t.Fatalf("prs %d more %d", len(rv.PRs), rv.More)
	}
	if n := rv.Counts.Direct + rv.Counts.Team + rv.Counts.None; n != readmodel.MaxReviewPRs {
		t.Errorf("counts %+v", rv.Counts)
	}
	b := got.Filter.Before
	if b.Direct != 84+30 || b.Team != 83 || b.None != 83 {
		t.Errorf("before %+v", *b)
	}
	for _, p := range rv.PRs {
		if p.Author != "alice" {
			t.Fatalf("pr of %s passed", p.Author)
		}
	}
}

func TestStatusFilterUnknownAndGoneAuthors(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.o.PRs = []readmodel.OtherPR{
		{Repo: "api", Number: 1, Author: "?", Ask: "none"},
		{Repo: "api", Number: 2, Author: "", Ask: "none"},
		{Repo: "api", Number: 3, Author: "alice", Ask: "none"},
	}
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reviews.PRs) != 1 || got.Reviews.PRs[0].Number != 3 || got.Filter.Before.None != 3 {
		t.Fatalf("reviews %+v before %+v", got.Reviews.PRs, got.Filter.Before)
	}
}

// Notes of the repositories filtered away are not kept; nothing becomes JSON null.
func TestStatusFilterNotesAndNoNulls(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := filterFixture(t)
	r.o.Notes = []readmodel.RepoNote{{Repo: "api", Text: "a"}, {Repo: "web", Text: "w"}}
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: []readmodel.PlannedRow{{Branch: "b", Worktree: "w"}}}})
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Reviews.Notes) != 1 || got.Reviews.Notes[0].Repo != "web" {
		t.Errorf("notes %+v", got.Reviews.Notes)
	}
	got, err = st.ReadWith(context.Background(), StatusAsk{Reviews: true, Planned: true, Author: "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "null") {
		t.Errorf("null in %s", b)
	}
}

func TestStatusFilterPlannedBoundAfterFilter(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	var api, web []readmodel.PlannedRow
	for i := range readmodel.MaxPlannedRows + 10 {
		api = append(api, readmodel.PlannedRow{Branch: termsafe.Text(fmt.Sprintf("b%d", i)), Worktree: "w"})
		web = append(web, readmodel.PlannedRow{Branch: termsafe.Text(fmt.Sprintf("c%d", i)), Worktree: "w"})
	}
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: api}, {Name: "web", Rows: web}})
	if p.More == 0 {
		t.Fatal("fixture is not over the bound")
	}
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
		WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { return p }))
	// web's rows are all beyond the bound unfiltered, but pass once api is filtered away.
	got, err := st.ReadWith(context.Background(), StatusAsk{Planned: true, Repo: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got.Planned.Rows); n != readmodel.MaxPlannedRows || got.Planned.More != 10 {
		t.Fatalf("rows %d more %d", n, got.Planned.More)
	}
	for _, r := range got.Planned.Rows {
		if r.Repo != "web" {
			t.Fatalf("row of %s", r.Repo)
		}
	}
	// @me keeps all of them, then the bound cuts as without a filter.
	got, err = st.ReadWith(context.Background(), StatusAsk{Planned: true, Author: "@me"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Planned.Rows) != readmodel.MaxPlannedRows || got.Planned.More != p.More {
		t.Errorf("rows %d more %d (want %d)", len(got.Planned.Rows), got.Planned.More, p.More)
	}
}

// Planned unavailable stays unavailable under a filter.
func TestStatusFilterPlannedUnavailable(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
		ReadWith(context.Background(), StatusAsk{Planned: true, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Planned == nil || got.Planned.State == readmodel.PlannedOK {
		t.Fatalf("planned %+v", got.Planned)
	}
}

// The filter does not change what GitHub is asked: the same single reading, with or
// without it.
func TestStatusFilterDoesNotChangeTheReading(t *testing.T) {
	t.Parallel()
	for _, ask := range []StatusAsk{{Reviews: true}, {Reviews: true, Author: "alice"}, {Reviews: true, Repo: "api"}, {Reviews: true, Author: "@me", Repo: "web"}} {
		folders, peeker, r, clock := filterFixture(t)
		if _, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).ReadWith(context.Background(), ask); err != nil {
			t.Fatal(err)
		}
		if r.calls != 1 {
			t.Errorf("%+v: read %d times", ask, r.calls)
		}
	}
}

// A filter that nothing passes: the repository of a status row (no author) goes with an
// author filter, and stays with a repo filter.
func TestStatusFilterRepoStatusRows(t *testing.T) {
	t.Parallel()
	folders, peeker, _, clock := filterFixture(t)
	peeker.repos["web"] = readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNewer, Reason: "x"}
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock)
	got, err := st.ReadWith(context.Background(), StatusAsk{Repo: "web"})
	if err != nil || len(got.Repos) != 1 || got.Repos[0].Name != "web" {
		t.Fatalf("repo: %+v %v", got.Repos, err)
	}
	got, err = st.ReadWith(context.Background(), StatusAsk{Author: "@me"})
	if err != nil || len(got.Repos) != 1 || got.Repos[0].Name != "api" {
		t.Fatalf("@me: %+v %v", got.Repos, err)
	}
}
