package ghsync

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// ReadLinkPR (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 4.1): the reading of the
// link_pr screen, as review.LinkRead.

func TestReadLinkPR(t *testing.T) {
	imp, f, pulls, link := newImporter(t)
	pulls.SetRate(5000, 900)
	pulls.EditReview(link.Number, func(r *fakegithub.ReviewData) { r.Commits, r.BaseOID = 4, goodOID })
	got, rate, err := imp.ReadLinkPR(context.Background(), "octo", "hello", link.Number)
	if err != nil {
		t.Fatal(err)
	}
	want := review.LinkRead{ViewerID: "U_me", ViewerLogin: "me", Repo: "octo/hello", Number: link.Number, NodeID: link.NodeID,
		State: review.PROpen, HeadBranch: "feat/x", BaseBranch: "main", HeadOID: goodOID, ViewerDidAuthor: true,
		AuthorLogin: "me", Commits: 4, BaseOID: goodOID, DefaultBranch: "main"}
	if got != want {
		t.Errorf("read\n%+v\nwant\n%+v", got, want)
	}
	if !rate.Known || rate.Limit != 5000 || rate.Remaining != 900 {
		t.Errorf("rate %+v", rate)
	}
	// The fingerprint is made of what was read.
	if review.LinkFingerprint(got.Seen("chg_x")) == "" {
		t.Error("no fingerprint")
	}
	if q := f.Queries(); len(q) != 1 || q[0].Operation != "LinkPR" {
		t.Errorf("queries %+v", q)
	}
}

// OpenPRsOfHead (#419): the open ones of the repository's own branch, whatever the base,
// and whether they are all.
func TestOpenPRsOfHead(t *testing.T) {
	imp, f, pulls, link := newImporter(t)
	pulls.SetRate(5000, 900)
	add := func(n int, cross bool) {
		pulls.Add(fakegithub.PR{Number: n, Head: "feat/x", Base: "dev", Title: "T", Cross: cross})
		pulls.EditReview(n, func(r *fakegithub.ReviewData) { r.HeadOID = goodOID })
	}
	add(50, false)
	add(51, true)
	got, rate, err := imp.OpenPRsOfHead(context.Background(), "octo", "hello", "feat/x")
	if err != nil || !got.Complete || len(got.PRs) != 2 || got.PRs[0].Number != 50 || got.PRs[0].BaseBranch != "dev" ||
		got.PRs[1].Number != link.Number || got.PRs[1].HeadOID != goodOID || rate.Remaining != 900 {
		t.Errorf("read %+v %+v %v", got, rate, err)
	}
	if got, _, err := imp.OpenPRsOfHead(context.Background(), "octo", "hello", "none"); err != nil || !got.Complete || len(got.PRs) != 0 {
		t.Errorf("no branch: %+v %v", got, err)
	}
	for n := 60; n < 60+20; n++ {
		add(n, false)
	}
	if got, _, err := imp.OpenPRsOfHead(context.Background(), "octo", "hello", "feat/x"); err != nil || got.Complete || len(got.PRs) != 20 {
		t.Errorf("more than a page: %d %v %v", len(got.PRs), got.Complete, err)
	}
	f.Fail("OpenPullsOfHead", http.StatusTooManyRequests, "slow down")
	var rl *review.RateLimitedError
	if got, _, err := imp.OpenPRsOfHead(context.Background(), "octo", "hello", "feat/x"); !errors.As(err, &rl) || got.Complete {
		t.Errorf("rate limited: %+v %v", got, err)
	}
}

func TestReadLinkPRRefuses(t *testing.T) {
	imp, f, _, _ := newImporter(t)
	if _, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 0); !errors.Is(err, review.ErrBadPRNumber) {
		t.Errorf("number 0: %v", err)
	}
	if len(f.Queries()) != 0 {
		t.Error("asked GitHub for number 0")
	}
	if _, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 99); !errors.Is(err, review.ErrNoPR) {
		t.Errorf("a pull request not there: %v", err)
	}
	// GitHub asking to wait is the review's error, as for the other readings.
	f.Fail("LinkPR", http.StatusTooManyRequests, "slow down")
	var rl *review.RateLimitedError
	if _, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 1); !errors.As(err, &rl) {
		t.Errorf("rate limited: %v", err)
	}
}

// A value not of its form never reaches the domain.
func TestReadLinkPRBadValue(t *testing.T) {
	imp, f, _, _ := newImporter(t)
	f.Answer("LinkPR", `{"viewer":{"id":"U_me","login":"me"},"repository":{"nameWithOwner":"octo/hello","pullRequest":{
  "id":"PR_1","number":1,"state":"OPEN","title":"t","headRefName":"--upload-pack=x","baseRefName":"main",
  "headRefOid":"`+goodOID+`","isCrossRepository":false,"viewerDidAuthor":true,"author":{"login":"me"},"commits":{"totalCount":1}}}}`)
	got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 1)
	if err == nil || got != (review.LinkRead{}) {
		t.Errorf("%+v %v", got, err)
	}
}
