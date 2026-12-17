package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var reviewsAt = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func otherPR(scope string, n int, ask string) readmodel.OtherPR {
	return readmodel.OtherPR{Scope: scope, Repo: scope, Number: n, Title: "t", Author: "bob", Ask: ask}
}

func othersOf(prs []readmodel.OtherPR, mine []readmodel.MinePR, repos ...string) readmodel.Others {
	o := readmodel.Others{PRs: prs, Mine: mine, ReadAt: reviewsAt, ReadRepos: map[string]bool{}}
	for _, r := range repos {
		o.ReadRepos[strings.ToLower(r)] = true
	}
	return o
}

func lineKinds(ls []readmodel.EventLine) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Kind)
	}
	return out
}

func TestDiffReviewsFirstReadingIsTheBase(t *testing.T) {
	t.Parallel()
	cur := othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "direct"), otherPR("acme/api", 2, "none")},
		[]readmodel.MinePR{{Scope: "acme/api", Number: 3, Reviews: 1}}, "acme/api")
	lines, _ := diffReviews(newSeenSet(), cur)
	if len(lines) != 0 {
		t.Fatalf("lines = %v", lineKinds(lines))
	}
}

func TestDiffReviewsNewOnes(t *testing.T) {
	t.Parallel()
	base := othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "none")},
		[]readmodel.MinePR{{Scope: "acme/api", Number: 3, Reviews: 1, Comments: 1}}, "acme/api")
	_, seen := diffReviews(newSeenSet(), base)
	team := otherPR("acme/api", 1, "team")
	team.ViewerTeams = []termsafe.Text{"acme/frontend"}
	cur := othersOf([]readmodel.OtherPR{team, otherPR("acme/api", 5, "none")},
		[]readmodel.MinePR{{Scope: "acme/api", Number: 3, Reviews: 2, Comments: 3}}, "acme/api")
	lines, seen := diffReviews(seen, cur)
	if got := strings.Join(lineKinds(lines), ","); got != "review_requested,pr_opened,my_pr_activity" {
		t.Fatalf("lines = %s", got)
	}
	if lines[0].To != "team" || lines[0].Team != "acme/frontend" {
		t.Errorf("request = %+v", lines[0])
	}
	if *lines[2].Reviews != 1 || *lines[2].Comments != 2 {
		t.Errorf("activity = %+v", lines[2])
	}
	// The same again: nothing; fewer comments: nothing.
	cur.Mine[0].Comments = 1
	if lines, _ = diffReviews(seen, cur); len(lines) != 0 {
		t.Fatalf("again = %v", lineKinds(lines))
	}
}

func TestDiffReviewsPartialReadingsCarry(t *testing.T) {
	t.Parallel()
	base := othersOf([]readmodel.OtherPR{otherPR("acme/api", 7, "direct")}, nil, "acme/api")
	_, seen := diffReviews(newSeenSet(), base)
	partials := map[string]readmodel.Others{
		"owner cut": func() readmodel.Others {
			o := othersOf(nil, nil)
			o.Notes = []readmodel.RepoNote{{Kind: readmodel.NoteOwnerCut, Scope: "acme"}}
			return o
		}(),
		"search failed": func() readmodel.Others {
			o := othersOf(nil, nil, "acme/api")
			o.DirectNote, o.Notes = "x", []readmodel.RepoNote{{Kind: readmodel.NoteUnreadable, Scope: "acme/api"}}
			return o
		}(),
		"beyond 100": func() readmodel.Others {
			o := othersOf(nil, nil, "acme/api")
			o.DirectMore, o.Notes = 3, []readmodel.RepoNote{{Kind: readmodel.NoteMore, Scope: "acme/api"}}
			return o
		}(),
	}
	for name, p := range partials {
		_, s := diffReviews(seen, p)
		lines, _ := diffReviews(s, base)
		if len(lines) != 0 {
			t.Errorf("%s: came back as %v", name, lineKinds(lines))
		}
	}
	// Read in full without it, then back: printed again.
	_, s := diffReviews(seen, othersOf(nil, nil, "acme/api"))
	if lines, _ := diffReviews(s, base); strings.Join(lineKinds(lines), ",") != "review_requested" {
		t.Errorf("after a full reading = %v", lineKinds(lines))
	}
}

func TestDiffReviewsBoundsLinesAndTexts(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf(nil, nil, "acme/api"))
	var prs []readmodel.OtherPR
	for i := 1; i <= 130; i++ {
		p := otherPR("acme/api", i, "none")
		p.Title = termsafe.Text("a\nb\x1b[31m" + strings.Repeat("あ", 200))
		prs = append(prs, p)
	}
	lines, _ := diffReviews(seen, othersOf(prs, nil, "acme/api"))
	if len(lines) != 101 || lines[100].Kind != "more" || *lines[100].Count != 30 {
		t.Fatalf("lines = %d, last %+v", len(lines), lines[len(lines)-1])
	}
	title := string(lines[0].Title)
	if len(title) > 200 || strings.ContainsAny(title, "\n\x1b") {
		t.Errorf("title = %q (%d bytes)", title, len(title))
	}
}

func TestReviewsInterval(t *testing.T) {
	t.Parallel()
	if got := reviewsInterval(5*time.Minute, 3); got != 12*time.Minute {
		t.Errorf("3 queries: %v", got)
	}
	if got := reviewsInterval(30*time.Minute, 3); got != 30*time.Minute {
		t.Errorf("30m asked: %v", got)
	}
	// An hour of readings stays within 15 queries.
	for q := 3; q <= 29; q++ {
		iv := reviewsInterval(2*time.Minute, q)
		if per := float64(time.Hour) / float64(iv) * float64(q); per > 15.0001 {
			t.Errorf("%d queries every %v: %.2f an hour", q, iv, per)
		}
	}
}

// fakeReviewsSource answers readings in turn.
type fakeReviewsSource struct {
	queries []int
	reads   []func() (readmodel.Others, error)
	n, qn   int
}

func (f *fakeReviewsSource) Queries(context.Context) (int, error) {
	q := f.queries[min(f.qn, len(f.queries)-1)]
	f.qn++
	return q, nil
}

func (f *fakeReviewsSource) Read(context.Context) (readmodel.Others, error) {
	r := f.reads[min(f.n, len(f.reads)-1)]
	f.n++
	return r()
}

func runWatch(t *testing.T, src *fakeReviewsSource, rounds int) ([]readmodel.EventLine, []time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := NewReviewsWatch(src, ReviewsIntervalDefault, fixedClock{reviewsAt})
	var slept []time.Duration
	w.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		if len(slept) >= rounds {
			cancel()
			return context.Canceled
		}
		return nil
	}
	var lines []readmodel.EventLine
	if err := w.Run(ctx, func(l readmodel.EventLine) error { lines = append(lines, l); return nil }, func(termsafe.Text) {}); err != nil {
		t.Fatal(err)
	}
	return lines, slept
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestReviewsWatchIntervalLine(t *testing.T) {
	t.Parallel()
	ok := func() (readmodel.Others, error) { return othersOf(nil, nil, "acme/api"), nil }
	src := &fakeReviewsSource{queries: []int{3, 3, 3, 4}, reads: []func() (readmodel.Others, error){ok}}
	lines, slept := runWatch(t, src, 4)
	if got := strings.Join(lineKinds(lines), ","); got != "interval,interval" {
		t.Fatalf("lines = %s", got)
	}
	if lines[0].IntervalSec != 720 || lines[0].RequestedSec != 300 || lines[1].IntervalSec != 960 {
		t.Errorf("lines = %+v", lines)
	}
	if slept[0] != 12*time.Minute || slept[3] != 16*time.Minute {
		t.Errorf("slept = %v", slept)
	}
}

func TestReviewsWatchWaitsOnce(t *testing.T) {
	t.Parallel()
	limited := func() (readmodel.Others, error) {
		return readmodel.Others{}, &AgentLimitError{RetryAfter: 30 * time.Minute}
	}
	src := &fakeReviewsSource{queries: []int{3}, reads: []func() (readmodel.Others, error){limited}}
	lines, slept := runWatch(t, src, 3)
	if got := strings.Join(lineKinds(lines), ","); got != "interval,wait" {
		t.Fatalf("lines = %s", got)
	}
	if lines[1].RetryAfterSec != 1800 || slept[0] != 30*time.Minute {
		t.Errorf("wait = %+v, slept %v", lines[1], slept)
	}
}

func TestReviewsWatchOtherErrorsWarn(t *testing.T) {
	t.Parallel()
	bad := func() (readmodel.Others, error) { return readmodel.Others{}, errors.New("bad credentials") }
	src := &fakeReviewsSource{queries: []int{1}, reads: []func() (readmodel.Others, error){bad}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := NewReviewsWatch(src, ReviewsIntervalDefault, fixedClock{reviewsAt})
	n := 0
	w.sleep = func(context.Context, time.Duration) error {
		n++
		if n >= 3 {
			return context.Canceled
		}
		return nil
	}
	var warned []termsafe.Text
	var lines []readmodel.EventLine
	_ = w.Run(ctx, func(l readmodel.EventLine) error { lines = append(lines, l); return nil }, func(t termsafe.Text) { warned = append(warned, t) })
	if len(lines) != 0 || len(warned) != 1 {
		t.Fatalf("lines %v, warned %v", lineKinds(lines), warned)
	}
}

// PRs cut at the reading's bound (500) are not taken out: an old one coming back into
// the reading is not "opened" again.
func TestDiffReviewsCutAtTheBoundCarries(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "none"), otherPR("acme/api", 2, "none")}, nil, "acme/api"))
	cut := othersOf([]readmodel.OtherPR{otherPR("acme/api", 2, "none")}, nil, "acme/api")
	cut.PRsCut = true
	_, seen = diffReviews(seen, cut)
	back := othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "none"), otherPR("acme/api", 2, "none")}, nil, "acme/api")
	if lines, _ := diffReviews(seen, back); len(lines) != 0 {
		t.Fatalf("came back as %v", lineKinds(lines))
	}
}

// One owner's searches failing do not stop the requests of another owner's pull requests
// already open; an owner whose searches were never read whole is only taken in.
func TestDiffReviewsSearchesByOwner(t *testing.T) {
	t.Parallel()
	read := func(failing string, prs ...readmodel.OtherPR) readmodel.Others {
		o := othersOf(prs, nil, "acme/api", "octo/web")
		if failing != "" {
			o.DirectNote = "x"
			o.SearchPartial = map[string]bool{failing: true}
		}
		return o
	}
	// octo's searches fail from the start; acme's are read whole.
	_, seen := diffReviews(newSeenSet(), read("octo", otherPR("acme/api", 5, "none"), otherPR("octo/web", 7, "direct")))
	lines, seen := diffReviews(seen, read("octo", otherPR("acme/api", 5, "direct"), otherPR("octo/web", 7, "direct")))
	if got := strings.Join(lineKinds(lines), ","); got != "review_requested" || lines[0].Repo != "acme/api" {
		t.Fatalf("lines = %s %+v", got, lines)
	}
	// octo's searches read whole at last: its request seen before is the base, not new.
	if lines, _ := diffReviews(seen, read("", otherPR("acme/api", 5, "direct"), otherPR("octo/web", 7, "direct"))); len(lines) != 0 {
		t.Fatalf("octo's base printed: %v", lineKinds(lines))
	}
}

// A team asked whose name is not known: to "team" without a team.
func TestDiffReviewsTeamUnknown(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "none")}, nil, "acme/api"))
	p := otherPR("acme/api", 1, "team")
	p.Teams = []termsafe.Text{"acme/someone-elses"}
	lines, _ := diffReviews(seen, othersOf([]readmodel.OtherPR{p}, nil, "acme/api"))
	if len(lines) != 1 || lines[0].To != "team" || lines[0].Team != "" {
		t.Fatalf("lines = %+v", lines)
	}
}

// A repository no longer registered is forgotten.
func TestDiffReviewsForgetsRepositoriesGone(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "direct")},
		[]readmodel.MinePR{{Scope: "acme/api", Number: 2}}, "acme/api", "acme/web"))
	_, seen = diffReviews(seen, othersOf(nil, nil, "acme/web"))
	if len(seen.opened)+len(seen.asked)+len(seen.mine) != 0 || seen.repos["acme/api"] {
		t.Fatalf("seen = %+v", seen)
	}
}
