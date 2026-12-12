package ghsync

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What OthersPRs returns when the reading stops midway (a rate limit, a done context) is
// what it returned before it was split into parts (#145): the viewer and what was learnt
// of the lists' errors, nothing sorted, the rate of the answers got.

func manyRepos(o *fakegithub.Others, n int) []string {
	var repos []string
	for i := range n {
		name := fmt.Sprintf("r%02d", i)
		o.Repo("acme", name, fakegithub.OtherPR{Number: 1, Title: "t", Author: "bob", Users: []string{"me"}, UpdatedAt: ago(i)})
		repos = append(repos, "acme/"+name)
	}
	return repos
}

func TestOthersPartsRateLimitedInTheSearchesKeepsWhatWasRead(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.Remaining(4321)
	repos := manyRepos(o, 12) // two queries of lists
	fake.Fail("OthersSearch", 429, "rate limited")
	out, rate, err := imp.OthersPRs(context.Background(), repos, true)
	var rl *review.RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v", err)
	}
	if out.Viewer != "me" {
		t.Errorf("Viewer = %q", out.Viewer)
	}
	if len(out.PRs) != 0 || len(out.Mine) != 0 || out.TeamsKnown {
		t.Errorf("a stopped reading was sorted: %+v", out)
	}
	if len(out.RepoErrs) != 0 || out.RepoErrs == nil || out.RepoMore == nil {
		t.Errorf("RepoErrs = %v, RepoMore = %v", out.RepoErrs, out.RepoMore)
	}
	if !rate.Known || rate.Remaining != 4321 {
		t.Errorf("rate = %+v, want the one of the answers", rate)
	}
	noMutation(t, fake)
}

func TestOthersPartsRateLimitedInTheListsStopsAtOnce(t *testing.T) {
	imp, fake, o := othersImporter(t)
	repos := manyRepos(o, 12)
	fake.Fail("OthersPRs", 429, "rate limited")
	out, _, err := imp.OthersPRs(context.Background(), repos, true)
	var rl *review.RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v", err)
	}
	if out.Viewer != "me" || len(out.RepoErrs) != 0 || len(out.PRs) != 0 {
		t.Errorf("out = %+v", out)
	}
	n := 0
	for _, q := range fake.Queries() {
		if q.Operation == "OthersPRs" {
			n++
		}
		if q.Operation == "OthersSearch" {
			t.Error("a search was sent after the limit")
		}
	}
	if n != 1 {
		t.Errorf("%d list queries after a limit, want 1", n)
	}
}

func TestOthersPartsContextDoneBeforeAnything(t *testing.T) {
	imp, fake, o := othersImporter(t)
	manyRepos(o, 3)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, rate, err := imp.OthersPRs(ctx, []string{"acme/r00"}, true)
	if err == nil {
		t.Fatal("no error")
	}
	if out.Viewer != "" || len(out.PRs) != 0 || out.RepoErrs == nil || out.RepoMore == nil || rate.Known {
		t.Errorf("out = %+v, rate = %+v", out, rate)
	}
	_ = fake
}

// A failing search keeps the lists' sorting, with the error told and the viewer's asking
// taken from the lists; a failing list is only that batch's.
func TestOthersPartsSearchFailsListsSort(t *testing.T) {
	imp, fake, o := othersImporter(t)
	repos := manyRepos(o, 12)
	fake.Fail("OthersSearch", 502, "bad gateway")
	out, _, err := imp.OthersPRs(context.Background(), repos, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.PRs) != 12 || out.DirectErr == "" || out.TeamErr == "" || out.MineErr == "" {
		t.Fatalf("PRs %d, errs %q %q %q", len(out.PRs), out.DirectErr, out.TeamErr, out.MineErr)
	}
	for _, pr := range out.PRs {
		if pr.Ask != review.AskDirect {
			t.Errorf("%s#%d: ask = %q, want the lists' own", pr.Repo, pr.Number, pr.Ask)
		}
	}
}

// The batches are of MaxRepoBatch repositories, in the order registered.
func TestOthersPartsBatchesOfTheRegisteredOrder(t *testing.T) {
	imp, fake, o := othersImporter(t)
	n := github.MaxRepoBatch*2 + 1
	repos := manyRepos(o, n)
	if _, _, err := imp.OthersPRs(context.Background(), repos, false); err != nil {
		t.Fatal(err)
	}
	lists := 0
	for _, q := range fake.Queries() {
		if q.Operation == "OthersPRs" {
			lists++
		}
	}
	if lists != 3 {
		t.Errorf("%d list queries for %d repositories, want 3", lists, n)
	}
}
