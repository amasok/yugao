package ghsync

import (
	"context"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// ReadLinkPR reads pull request number of owner/name for the confirmation screen of
// linking a change to the user's own pull request (#169, openspec/changes/archive/2026-12-15-link-own-pr
// design.md 4.1): one query, every value checked for its form by internal/github. Whether
// it is open, the viewer's and of owner/name is the caller's to check. A rate limit or
// GitHub's asking to wait is as for the other readings (failed: *review.RateLimitedError).
func (i *Importer) ReadLinkPR(ctx context.Context, owner, name string, number int) (review.LinkRead, Rate, error) {
	if !review.ValidPRNumber(number) {
		return review.LinkRead{}, Rate{}, review.ErrBadPRNumber
	}
	c, err := i.gh(ctx)
	if err != nil {
		return review.LinkRead{}, Rate{}, err
	}
	got, err := c.PullRequestForLink(ctx, owner, name, number)
	i.saw(got.Date)
	rate := rateOf(got.Rate)
	if err != nil {
		return review.LinkRead{}, rate, i.failed(err)
	}
	read, err := linkReadOf(got)
	return read, rate, err
}

// linkReadOf is got as the review reads it.
func linkReadOf(got github.LinkPull) (review.LinkRead, error) {
	// The domain's rule of a branch is narrower than internal/github's (it keeps no ZWJ, no
	// U+FFFD, …): a reading is not wider than what a proposal and the screen take.
	if !review.ValidRef(got.HeadBranch) || !review.ValidRef(got.BaseBranch) {
		return review.LinkRead{}, i18n.Errorf(tBadPR)
	}
	return review.LinkRead{
		ViewerID: got.ViewerID, ViewerLogin: got.ViewerLogin, Repo: got.Repo, Number: got.Number, NodeID: got.NodeID,
		State: got.State, Title: got.Title, HeadBranch: got.HeadBranch, BaseBranch: got.BaseBranch, HeadOID: got.HeadOID,
		CrossRepository: got.CrossRepository, ViewerDidAuthor: got.ViewerDidAuthor, AuthorLogin: got.AuthorLogin,
		Commits: got.Commits, BaseOID: got.BaseOID, DefaultBranch: got.DefaultBranch,
	}, nil
}

// OpenPRsOfHead reads the open pull requests, into any base, whose head is branch head of
// owner/name itself (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 1 章): one query, each
// value checked for its form, and whether all of them were read. Its errors are
// ReadLinkPR's.
func (i *Importer) OpenPRsOfHead(ctx context.Context, owner, name, head string) (review.HeadPRs, Rate, error) {
	c, err := i.gh(ctx)
	if err != nil {
		return review.HeadPRs{}, Rate{}, err
	}
	got, err := c.OpenPullsOfHead(ctx, owner, name, head)
	i.saw(got.Date)
	rate := rateOf(got.Rate)
	if err != nil {
		return review.HeadPRs{}, rate, i.failed(err)
	}
	out := review.HeadPRs{Complete: got.Complete}
	for _, p := range got.Pulls {
		read, err := linkReadOf(p)
		if err != nil {
			return review.HeadPRs{}, rate, err
		}
		out.PRs = append(out.PRs, read)
	}
	return out, rate, nil
}
