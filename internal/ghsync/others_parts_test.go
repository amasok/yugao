package ghsync

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The parts of OthersPRs checked without GitHub (#145): the query, the copying of the
// pages, and the sorting of the result.

func TestOthersQueryOf(t *testing.T) {
	q := othersQueryOf([]string{"Acme/one", "bad", "acme/ONE", "other/two", "ACME/three"})
	if got := q.names; !slices.Equal(got, []github.RepoName{{Owner: "Acme", Name: "one"}, {Owner: "other", Name: "two"}, {Owner: "ACME", Name: "three"}}) {
		t.Fatalf("names = %v", got)
	}
	if !slices.Equal(q.owners, []string{"Acme", "other"}) {
		t.Fatalf("owners = %v, want the first spelling of each, in order", q.owners)
	}
	if q.registered["acme/one"] != "Acme/one" || q.registered["bad"] != "" {
		t.Fatalf("registered = %v", q.registered)
	}
}

func TestOthersReadingPages(t *testing.T) {
	at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	pull := func(n int, author string, mins int, reqs ...github.ReviewRequest) github.OtherPull {
		return github.OtherPull{Number: n, Title: "t", Author: &github.Author{Login: author}, HeadRefName: "f", BaseRefName: "main",
			UpdatedAt: at.Add(time.Duration(mins) * time.Minute), Requests: reqs}
	}
	rd := newOthersReading(othersQueryOf([]string{"acme/a", "acme/b", "acme/c"}))
	rd.viewer = "me"
	batch := rd.q.names
	rd.takeLists(batch, github.RepoBatch{
		Repos: []*github.RepoPulls{
			{NameWithOwner: "acme/a", Total: 5, Pulls: []github.OtherPull{
				pull(1, "bob", 1),
				pull(2, "carol", 3, github.ReviewRequest{Typename: "User", Login: "ME"}),
				pull(3, "me", 2),
				pull(2, "carol", 9), // the same again: the first kept
			}},
			nil,
			{NameWithOwner: "acme/renamed"},
		},
		Errs: []string{"", "no access", ""},
	})
	if rd.out.RepoMore["acme/a"] != 1 || rd.out.RepoErrs["acme/b"] == "" || rd.out.RepoErrs["acme/c"] == "" {
		t.Fatalf("more %v, errs %v", rd.out.RepoMore, rd.out.RepoErrs)
	}
	// The direct search failed: who was asked comes from the lists.
	rd.takeSearch(github.SearchResult{Err: "boom"}, rd.direct, &rd.directOK, &rd.out.DirectErr, &rd.out.DirectScopes, &rd.out.DirectMore)
	rd.takeSearch(github.SearchResult{}, rd.anyAsked, &rd.anyOK, &rd.out.TeamErr, &rd.out.TeamScopes, &rd.out.TeamMore)
	rd.finish()
	var got []string
	for _, pr := range rd.out.PRs {
		got = append(got, pr.Repo+"#"+string(rune('0'+pr.Number))+":"+string(pr.Ask))
	}
	want := []string{"acme/a#2:" + string(review.AskDirect), "acme/a#1:" + string(review.AskNone)}
	if !slices.Equal(got, want) {
		t.Fatalf("PRs = %v, want %v", got, want)
	}
	if rd.out.DirectErr != "boom" {
		t.Fatalf("DirectErr = %q", rd.out.DirectErr)
	}
	if len(rd.out.Mine) != 1 || rd.out.Mine[0].Number != 3 {
		t.Fatalf("Mine = %+v, want #3", rd.out.Mine)
	}
}
