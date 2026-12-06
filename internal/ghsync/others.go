package ghsync

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/termsafe"
)

// The other people's open pull requests of the cross-repo view's registered repositories
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6 章): read only, with queries, checked for
// their form, and kept in memory only.

// The bounds of a reading (6.4).
const (
	maxOthers     = 500 // pull requests in one reading
	maxOtherTitle = 256
)

var teamSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// scopesNote is why the teams' requests could not be told when the token lacks the
// permission.
const scopesNote = "gh のトークンに read:org の権限がないかもしれません (gh auth refresh -s read:org)"

// viewerLogin is the token's account, asked once and kept.
func (i *Importer) viewerLogin(ctx context.Context, c *github.Client) (string, review.GitHubRate, error) {
	i.mu.Lock()
	v := i.viewer
	i.mu.Unlock()
	if v != "" {
		return v, review.GitHubRate{}, nil
	}
	got, rate, err := c.Viewer(ctx)
	if err != nil {
		return "", rateOf(rate), i.failed(err)
	}
	i.mu.Lock()
	i.viewer = got.Login
	i.mu.Unlock()
	return got.Login, rateOf(rate), nil
}

func rateOf(r github.RateLimit) review.GitHubRate {
	return review.GitHubRate{Limit: r.Limit, Remaining: r.Remaining, ResetAt: r.ResetAt, Known: r.Known}
}

// newer is the rate of the later reading: b when it is known.
func newer(a, b review.GitHubRate) review.GitHubRate {
	if b.Known {
		return b
	}
	return a
}

// prKey is a pull request of a registered repository.
type prKey struct {
	repo   string // the registered owner/name
	number int
}

// OthersPRs reads the other people's open pull requests of repos (registered owner/name,
// of their form) and sorts them by how the viewer was asked to review them (6.1): the
// repositories ten to a query, the searches of the review requests one query per owner.
// A repository whose answer is null, or whose name is not the registered one, fails
// alone; a search that fails leaves the requests to the repositories' lists, marked as
// not told. A rate limit stops the reading (*review.RateLimitedError).
func (i *Importer) OthersPRs(ctx context.Context, repos []string) (review.OthersRead, review.GitHubRate, error) {
	out := review.OthersRead{RepoErrs: map[string]string{}, RepoMore: map[string]int{}}
	var rate review.GitHubRate
	c, err := i.gh(ctx)
	if err != nil {
		return out, rate, err
	}
	viewer, r, err := i.viewerLogin(ctx, c)
	rate = newer(rate, r)
	if err != nil {
		return out, rate, err
	}

	registered := map[string]string{} // lower case → as registered
	var names []github.RepoName
	owners := map[string]string{} // lower case → as registered first
	var ownerList []string
	for _, repo := range repos {
		owner, name, ok := strings.Cut(repo, "/")
		k := strings.ToLower(repo)
		if !ok || registered[k] != "" {
			continue
		}
		registered[k] = repo
		names = append(names, github.RepoName{Owner: owner, Name: name})
		if owners[strings.ToLower(owner)] == "" {
			owners[strings.ToLower(owner)] = owner
			ownerList = append(ownerList, owner)
		}
	}

	// The repositories' lists.
	listed := map[prKey]review.OtherPR{}
	var order []prKey
	userAsked := map[prKey]bool{} // the viewer among the requests of the lists
	teamAsked := map[prKey]bool{}
	for start := 0; start < len(names); start += github.MaxRepoBatch {
		batch := names[start:min(start+github.MaxRepoBatch, len(names))]
		got, err := c.OpenPullsOf(ctx, batch)
		rate = newer(rate, rateOf(got.Rate))
		if err != nil {
			err = i.failed(err)
			var rl *review.RateLimitedError
			if errors.As(err, &rl) || ctx.Err() != nil {
				return out, rate, err
			}
			for _, n := range batch {
				out.RepoErrs[n.Owner+"/"+n.Name] = "PR を読めません (" + clipRunes(termsafe.String(err.Error()), 200) + ")"
			}
			continue
		}
		for j, n := range batch {
			repo := n.Owner + "/" + n.Name
			rp := got.Repos[j]
			if rp == nil {
				out.RepoErrs[repo] = "PR を読めません (" + clipRunes(termsafe.String(got.Errs[j]), 200) + ")"
				continue
			}
			if !strings.EqualFold(rp.NameWithOwner, repo) {
				out.RepoErrs[repo] = "GitHub の名前が登録と違います。名前が変わったなら、x で外して a で登録し直してください"
				continue
			}
			if rp.Total > len(rp.Pulls) {
				out.RepoMore[repo] = rp.Total - len(rp.Pulls)
			}
			for _, p := range rp.Pulls {
				pr, ok := otherOf(repo, p)
				if !ok || strings.EqualFold(pr.Author, viewer) {
					continue
				}
				k := prKey{repo, pr.Number}
				if _, dup := listed[k]; dup {
					continue
				}
				for _, rq := range p.Requests {
					switch rq.Typename {
					case "User":
						if strings.EqualFold(rq.Login, viewer) {
							userAsked[k] = true
						}
					case "Team":
						teamAsked[k] = true
					}
				}
				listed[k] = pr
				order = append(order, k)
			}
		}
	}

	// The searches of the review requests, per owner.
	direct := map[prKey]review.OtherPR{}
	anyAsked := map[prKey]review.OtherPR{}
	directOK, anyOK := true, true
	for _, owner := range ownerList {
		d, a, r, err := c.ReviewSearch(ctx, owner)
		rate = newer(rate, rateOf(r))
		if err != nil {
			err = i.failed(err)
			var rl *review.RateLimitedError
			if errors.As(err, &rl) || ctx.Err() != nil {
				return out, rate, err
			}
			why := clipRunes(termsafe.String(err.Error()), 200)
			d, a = github.SearchResult{Err: why}, github.SearchResult{Err: why}
		}
		take := func(s github.SearchResult, into map[prKey]review.OtherPR, ok *bool, errText *string, more *int) {
			if s.Err != "" {
				*ok = false
				if *errText == "" {
					*errText = clipRunes(termsafe.String(s.Err), 200)
					if s.Scopes {
						*errText = scopesNote
					}
				}
				return
			}
			for _, p := range s.Pulls {
				repo := registered[strings.ToLower(p.Repo)]
				if repo == "" {
					continue // not a registered repository
				}
				pr, ok := otherOf(repo, p)
				if !ok || strings.EqualFold(pr.Author, viewer) {
					continue
				}
				into[prKey{repo, pr.Number}] = pr
			}
			if s.Count > len(s.Pulls) {
				*more += s.Count - len(s.Pulls)
			}
		}
		take(d, direct, &directOK, &out.DirectErr, &out.DirectMore)
		take(a, anyAsked, &anyOK, &out.TeamErr, &out.TeamMore)
	}
	if !anyOK && out.TeamErr == "" {
		out.TeamErr = "検索に失敗しました"
	}
	teamUnsure := !anyOK || out.TeamMore > 0

	// Sorted (6.1): asked of the viewer, of a team, of neither.
	fill := func(k prKey, pr review.OtherPR) review.OtherPR {
		if l, ok := listed[k]; ok {
			pr.Teams = l.Teams // the lists know the teams, the searches do not
		}
		return pr
	}
	var first, second, third []review.OtherPR
	seen := map[prKey]bool{}
	if directOK {
		for k, pr := range direct {
			pr = fill(k, pr)
			pr.Ask = review.AskDirect
			first = append(first, pr)
			seen[k] = true
		}
	} else {
		for _, k := range order {
			if userAsked[k] {
				pr := listed[k]
				pr.Ask = review.AskDirect
				first = append(first, pr)
				seen[k] = true
			}
		}
	}
	if anyOK {
		for k, pr := range anyAsked {
			if seen[k] {
				continue
			}
			pr = fill(k, pr)
			pr.Ask = review.AskTeam
			second = append(second, pr)
			seen[k] = true
		}
	}
	for _, k := range order {
		if seen[k] {
			continue
		}
		pr := listed[k]
		pr.Ask = review.AskNone
		pr.TeamUnsure = teamUnsure && teamAsked[k]
		third = append(third, pr)
	}
	for _, part := range [][]review.OtherPR{first, second, third} {
		sort.SliceStable(part, func(a, b int) bool {
			if !part[a].UpdatedAt.Equal(part[b].UpdatedAt) {
				return part[a].UpdatedAt.After(part[b].UpdatedAt)
			}
			if part[a].Repo != part[b].Repo {
				return part[a].Repo < part[b].Repo
			}
			return part[a].Number > part[b].Number
		})
		for _, pr := range part {
			if len(out.PRs) >= maxOthers {
				break
			}
			out.PRs = append(out.PRs, pr)
		}
	}
	return out, rate, nil
}

// otherOf is p of the registered repository repo, checked (6.4): false when its number
// is not one; a login or team not of its form is "?"; the title made safe and cut.
func otherOf(repo string, p github.OtherPull) (review.OtherPR, bool) {
	if p.Number < 1 || p.Number > 1<<31-1 {
		return review.OtherPR{}, false
	}
	pr := review.OtherPR{Repo: repo, Number: p.Number, Draft: p.IsDraft, UpdatedAt: p.UpdatedAt,
		Title: clipRunes(strings.Join(strings.Fields(termsafe.Visible(termsafe.String(p.Title))), " "), maxOtherTitle), Author: "?"}
	if p.Author != nil && github.ValidLogin(p.Author.Login) {
		pr.Author = p.Author.Login
	}
	for _, rq := range p.Requests {
		if rq.Typename != "Team" {
			continue
		}
		slug := "?"
		if teamSlug.MatchString(rq.Slug) {
			slug = rq.Slug
		}
		pr.Teams = append(pr.Teams, slug)
	}
	return pr, true
}
