package ghsync

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The repositories of an owner (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1 章):
// read only, checked for their form and their owner, and kept in memory only.

const maxDefaultBranch = 128

var (
	tNotOwner = i18n.New("owner か owner/name を打ってください", "type an owner or an owner/name")
	tBadOwner = i18n.New("GitHub の owner が読めません", "cannot read the owner on GitHub")
)

// OwnerRepos reads the repositories owner owns. A repository whose nameWithOwner is not
// of the registration's github form, or not of owner (case aside), is dropped and
// counted; a disabled or locked one is hidden and counted. An owner GitHub does not show
// is a *review.OwnerReadError, a rate limit a *review.RateLimitedError (what was read is
// then not given, but its points are).
func (i *Importer) OwnerRepos(ctx context.Context, owner string) (review.OwnerRepos, review.GitHubRate, error) {
	if !github.ValidOwner(owner) {
		return review.OwnerRepos{}, review.GitHubRate{}, i18n.Errorf(tNotOwner)
	}
	c, err := i.gh(ctx)
	if err != nil {
		return review.OwnerRepos{}, review.GitHubRate{}, err
	}
	got, err := c.OwnerRepos(ctx, owner, i.queryOK)
	rate := rateOf(got.Rate)
	if err != nil {
		return review.OwnerRepos{Spent: got.Spent}, rate, i.ownerFailed(err, owner)
	}
	if !github.ValidOwner(got.Login) || !strings.EqualFold(got.Login, owner) ||
		(got.Type != "Organization" && got.Type != "User") {
		return review.OwnerRepos{Spent: got.Spent}, rate, i18n.Errorf(tBadOwner)
	}
	out := review.OwnerRepos{Owner: got.Login, Total: bound(got.Total), Read: len(got.Repos), Low: got.Low, Spent: got.Spent}
	seen := map[string]bool{}
	for _, r := range got.Repos {
		o, ok := ownerRepoOf(owner, r)
		switch {
		case !ok || seen[strings.ToLower(o.GitHub)]:
			out.Dropped++
		case r.Disabled || r.Locked:
			out.Hidden++
			seen[strings.ToLower(o.GitHub)] = true
		default:
			out.Repos = append(out.Repos, o)
			seen[strings.ToLower(o.GitHub)] = true
		}
	}
	if got.More {
		out.More = max(out.Total-out.Read, 0)
	}
	return out, rate, nil
}

// OneRepo reads owner/name (typed in) as OwnerRepos does, as a reading of one.
func (i *Importer) OneRepo(ctx context.Context, owner, name string) (review.OwnerRepos, review.GitHubRate, error) {
	if !github.ValidOwner(owner) || !github.ValidRepoName(name) || strings.HasSuffix(strings.ToLower(name), ".git") {
		return review.OwnerRepos{}, review.GitHubRate{}, i18n.Errorf(tNotOwner)
	}
	c, err := i.gh(ctx)
	if err != nil {
		return review.OwnerRepos{}, review.GitHubRate{}, err
	}
	if err := i.queryOK(ctx); err != nil {
		return review.OwnerRepos{}, review.GitHubRate{}, err
	}
	r, gr, err := c.OneRepo(ctx, owner, name)
	rate := rateOf(gr)
	spent := github.Cost(gr)
	if err != nil {
		return review.OwnerRepos{Spent: spent}, rate, i.ownerFailed(err, owner+"/"+name)
	}
	out := review.OwnerRepos{Owner: owner, Total: 1, Read: 1, Spent: spent}
	o, ok := ownerRepoOf(owner, r)
	switch {
	case !ok:
		out.Dropped = 1
	case r.Disabled || r.Locked:
		out.Hidden = 1
	default:
		out.Owner = o.GitHub[:strings.IndexByte(o.GitHub, '/')]
		out.Repos = []review.OwnerRepo{o}
	}
	return out, rate, nil
}

// ownerFailed is the error of a reading of name (checked of its form).
func (i *Importer) ownerFailed(err error, name string) error {
	switch {
	case errors.Is(err, github.ErrOwnerNotFound):
		return &review.OwnerReadError{Name: name}
	case errors.Is(err, github.ErrSSO):
		return &review.OwnerReadError{Name: name, SSO: true}
	case errors.Is(err, github.ErrNotOwner):
		return i18n.Errorf(tNotOwner)
	}
	return i.failed(err)
}

// ownerRepoOf checks r as a repository of owner: its name of the registration's github
// form (not ending in .git), its owner owner (case aside); its texts made safe and cut.
func ownerRepoOf(owner string, r github.OwnerRepo) (review.OwnerRepo, bool) {
	o, n, ok := strings.Cut(r.NameWithOwner, "/")
	if !ok || !github.ValidOwner(o) || !github.ValidRepoName(n) || !strings.EqualFold(o, owner) ||
		strings.HasSuffix(strings.ToLower(n), ".git") {
		return review.OwnerRepo{}, false
	}
	out := review.OwnerRepo{GitHub: r.NameWithOwner, Private: r.Private, Archived: r.Archived, Fork: r.Fork,
		DiskKiB: max(r.DiskUsage, 0), PushedAt: r.PushedAt,
		DefaultBranch: termsafe.Clip(r.DefaultBranch, maxDefaultBranch)}
	switch r.Visibility {
	case "PUBLIC", "PRIVATE", "INTERNAL":
		out.Visibility = r.Visibility
	}
	return out, true
}
