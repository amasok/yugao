package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The other people's open pull requests of the repositories the cross-repo view
// registered (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6.2): queries only. The values
// are handed on as GitHub gave them; ghsync checks their form.

// The bounds of the queries.
const (
	MaxRepoBatch   = 10  // repositories in one query
	OthersPerRepo  = 30  // open pull requests read of a repository
	OthersRequests = 10  // review requests read of a pull request
	SearchFirst    = 100 // pull requests read of a search
)

// RepoName is a repository on GitHub.
type RepoName struct{ Owner, Name string }

// ReviewRequest is one review request of a pull request: a user's login or a team's
// combined slug (owner/slug), by __typename; nil reviewers (deleted) are left out.
type ReviewRequest struct {
	Typename string
	Login    string
	Slug     string
}

// OtherPull is an open pull request as a repository's list or a search gave it.
type OtherPull struct {
	Number            int
	Title             string
	IsDraft           bool
	HeadRefName       string
	BaseRefName       string
	IsCrossRepository bool
	UpdatedAt         time.Time
	Author            *Author // nil: no author (a deleted account)
	Repo              string  // the search's repository.nameWithOwner ("" in a repository's list)
	Requests          []ReviewRequest
	// Reviews and Comments are how many reviews and comments the pull request has: of the
	// search of the viewer's own pull requests only (0 elsewhere).
	Reviews, Comments int
	// HeadRefOID is the head's commit, Stack GitHub's stack the pull request is in (the
	// zero value: none; openspec/changes/archive/2026-12-25-stacked-prs design-github.md 1.1).
	HeadRefOID string
	Stack      PullStack
}

// RepoPulls is a repository's open pull requests, the newest first.
type RepoPulls struct {
	NameWithOwner string
	Total         int
	Pulls         []OtherPull
}

// RepoBatch is one query of up to MaxRepoBatch repositories: Repos[i] is nil when
// repository i could not be read, Errs[i] saying why (no permission, SSO, not found).
type RepoBatch struct {
	Repos []*RepoPulls
	Errs  []string
	Rate  RateLimit
}

const pullFields = `number title isDraft updatedAt headRefName headRefOid baseRefName isCrossRepository author { login __typename } ` + stackFields

const repoPullsFragment = `fragment repoPulls on Repository {
  nameWithOwner
  pullRequests(states: OPEN, first: 30, orderBy: {field: UPDATED_AT, direction: DESC}) {
    totalCount
    nodes {
      ` + pullFields + `
      reviewRequests(first: 10) { nodes { requestedReviewer { __typename ... on User { login } ... on Team { combinedSlug } } } }
    }
  }
}`

// othersQuery is the query of n repositories, aliased r0 … r<n-1>, with the variables
// $o<i> and $n<i>: only the number of aliases changes, never what is asked.
func othersQuery(n int) string {
	var vars, fields strings.Builder
	for i := range n {
		if i > 0 {
			vars.WriteString(", ")
		}
		fmt.Fprintf(&vars, "$o%d: String!, $n%d: String!", i, i)
		fmt.Fprintf(&fields, "  r%d: repository(owner: $o%d, name: $n%d) { ...repoPulls }\n", i, i, i)
	}
	return "query OthersPRs(" + vars.String() + ") {\n" + fields.String() + "  rateLimit { remaining limit resetAt cost }\n}\n" + repoPullsFragment
}

type pullJSON struct {
	Number            int                             `json:"number"`
	Title             string                          `json:"title"`
	IsDraft           bool                            `json:"isDraft"`
	HeadRefName       string                          `json:"headRefName"`
	BaseRefName       string                          `json:"baseRefName"`
	IsCrossRepository bool                            `json:"isCrossRepository"`
	UpdatedAt         time.Time                       `json:"updatedAt"`
	Author            *Author                         `json:"author"`
	Repository        *struct{ NameWithOwner string } `json:"repository"`
	ReviewRequests    *struct {
		Nodes []struct {
			RequestedReviewer *struct {
				Typename     string `json:"__typename"`
				Login        string `json:"login"`
				CombinedSlug string `json:"combinedSlug"`
			} `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"reviewRequests"`
	Reviews    *totalCount `json:"reviews"`
	Comments   *totalCount `json:"comments"`
	HeadRefOID string      `json:"headRefOid"`
	stackJSON
}

type totalCount struct {
	TotalCount int `json:"totalCount"`
}

// count is c's total, 0 when it is not there or not of a count's form.
func (c *totalCount) count() int {
	if c == nil || c.TotalCount < 0 {
		return 0
	}
	return c.TotalCount
}

func (p pullJSON) pull() OtherPull {
	out := OtherPull{
		Number:            p.Number,
		Title:             p.Title,
		IsDraft:           p.IsDraft,
		HeadRefName:       p.HeadRefName,
		BaseRefName:       p.BaseRefName,
		IsCrossRepository: p.IsCrossRepository,
		UpdatedAt:         p.UpdatedAt,
		Author:            p.Author,
		Reviews:           p.Reviews.count(),
		Comments:          p.Comments.count(),
		HeadRefOID:        p.HeadRefOID,
		Stack:             p.pullStack(),
	}
	if p.Repository != nil {
		out.Repo = p.Repository.NameWithOwner
	}
	if p.ReviewRequests != nil {
		for i, n := range p.ReviewRequests.Nodes {
			if i >= OthersRequests {
				break
			}
			if r := n.RequestedReviewer; r != nil {
				out.Requests = append(out.Requests, ReviewRequest{Typename: r.Typename, Login: r.Login, Slug: r.CombinedSlug})
			}
		}
	}
	return out
}

// OpenPullsOf reads the open pull requests of up to MaxRepoBatch repositories in one
// query. A repository GitHub answers null for (an error whose path is its alias) fails
// alone; an error of the whole query fails all.
func (c *Client) OpenPullsOf(ctx context.Context, repos []RepoName) (RepoBatch, error) {
	if len(repos) == 0 || len(repos) > MaxRepoBatch {
		return RepoBatch{}, fmt.Errorf("github: %d repositories in one query", len(repos))
	}
	vars := map[string]any{}
	for i, r := range repos {
		vars["o"+strconv.Itoa(i)], vars["n"+strconv.Itoa(i)] = r.Owner, r.Name
	}
	resp, err := c.Query(ctx, othersQuery(len(repos)), vars)
	if err != nil {
		return RepoBatch{}, err
	}
	out := RepoBatch{Repos: make([]*RepoPulls, len(repos)), Errs: make([]string, len(repos)), Rate: resp.Rate}
	byAlias := map[string]string{}
	for _, e := range resp.Errors {
		if len(e.Path) == 0 {
			return RepoBatch{}, &APIError{Status: 200, Message: e.Message, Type: e.Type, Refused: true}
		}
		if _, ok := byAlias[e.Path[0]]; !ok {
			byAlias[e.Path[0]] = errText(e)
		}
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		return RepoBatch{}, &APIError{Status: 200, Message: "the answer is not of its form"}
	}
	for i := range repos {
		alias := "r" + strconv.Itoa(i)
		raw, ok := data[alias]
		var r *struct {
			NameWithOwner string `json:"nameWithOwner"`
			PullRequests  *struct {
				TotalCount int        `json:"totalCount"`
				Nodes      []pullJSON `json:"nodes"`
			} `json:"pullRequests"`
		}
		if ok && string(raw) != "null" {
			if json.Unmarshal(raw, &r) != nil {
				r = nil
			}
		}
		if r == nil || r.PullRequests == nil {
			why := byAlias[alias]
			if why == "" {
				why = tNotFound.In(i18n.Default())
			}
			out.Errs[i] = why
			continue
		}
		rp := &RepoPulls{NameWithOwner: r.NameWithOwner, Total: r.PullRequests.TotalCount}
		for j, n := range r.PullRequests.Nodes {
			if j >= OthersPerRepo {
				break
			}
			rp.Pulls = append(rp.Pulls, n.pull())
		}
		out.Repos[i] = rp
	}
	return out, nil
}

// errText is a GraphQL error as the view says it.
func errText(e GraphQLError) string {
	switch e.Type {
	case "FORBIDDEN", "INSUFFICIENT_SCOPES":
		return tForbidden.F(i18n.Default(), e.Message)
	case "NOT_FOUND":
		return tNotFound.In(i18n.Default())
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Type
}

// SearchResult is one search of review requests: Count is GitHub's count of them (Pulls
// has at most SearchFirst); Err says why it failed ("" when it did not), Scopes that it
// failed for the token's permission.
type SearchResult struct {
	Count  int
	Pulls  []OtherPull
	Err    string
	Scopes bool
}

// OrgResult is the viewer's teams in an organization as OthersSearch gave them: Found when
// org was read (Teams has at most SearchFirst combined slugs), ErrType the GraphQL error
// type when org was null (NOT_FOUND, INSUFFICIENT_SCOPES, FORBIDDEN, ...).
type OrgResult struct {
	Found   bool
	Teams   []string
	ErrType string
}

const (
	searchPullFragment = `fragment pr on PullRequest { ` + pullFields + ` repository { nameWithOwner } }`
	searchAnyFragment  = `fragment prRequests on PullRequest { ` + pullFields + ` repository { nameWithOwner } reviewRequests(first: 10) { nodes { requestedReviewer { __typename ... on Team { combinedSlug } } } } }`
	// searchMineFragment is the viewer's own pull requests: with how many reviews and
	// comments they have (#197 events --reviews), the counts only, never their bodies.
	searchMineFragment = `fragment prMine on PullRequest { ` + pullFields + ` repository { nameWithOwner } reviews { totalCount } comments { totalCount } }`
)

const othersSearchQuery = `query OthersSearch($direct: String!, $any: String!, $mine: String!) {
  direct: search(type: ISSUE, first: 100, query: $direct) { issueCount nodes { ...pr } }
  any: search(type: ISSUE, first: 100, query: $any) { issueCount nodes { ...prRequests } }
  mine: search(type: ISSUE, first: 100, query: $mine) { issueCount nodes { ...prMine } }
  rateLimit { remaining limit resetAt cost }
}
` + searchPullFragment + "\n" + searchAnyFragment + "\n" + searchMineFragment

const othersSearchOrgQuery = `query OthersSearch($direct: String!, $any: String!, $mine: String!, $owner: String!, $viewer: String!) {
  direct: search(type: ISSUE, first: 100, query: $direct) { issueCount nodes { ...pr } }
  any: search(type: ISSUE, first: 100, query: $any) { issueCount nodes { ...prRequests } }
  mine: search(type: ISSUE, first: 100, query: $mine) { issueCount nodes { ...prMine } }
  org: organization(login: $owner) { teams(first: 100, userLogins: [$viewer]) { nodes { combinedSlug } } }
  rateLimit { remaining limit resetAt cost }
}
` + searchPullFragment + "\n" + searchAnyFragment + "\n" + searchMineFragment

// ReviewSearch searches owner's open pull requests: direct, of the viewer itself
// (user-review-requested:@me); any, of the viewer or a team the viewer is in
// (review-requested:@me); mine, authored by the viewer (author:@me sort:updated-desc).
// When withOrg is true, it also asks for the viewer's teams in owner. owner (and viewer
// when withOrg) must be of a login's form: they are variable values, never put in the
// query.
func (c *Client) ReviewSearch(ctx context.Context, owner, viewer string, withOrg bool) (direct, anyTeam, mine SearchResult, org OrgResult, rate RateLimit, err error) {
	if !ValidLogin(owner) || strings.HasSuffix(owner, "[bot]") {
		return direct, anyTeam, mine, org, rate, fmt.Errorf("github: not an owner: %q", c.clip(owner, 50))
	}
	if withOrg && (!ValidLogin(viewer) || strings.HasSuffix(viewer, "[bot]")) {
		return direct, anyTeam, mine, org, rate, fmt.Errorf("github: not a viewer: %q", c.clip(viewer, 50))
	}
	vars := map[string]any{
		"direct": "is:pr is:open -author:@me user-review-requested:@me user:" + owner,
		"any":    "is:pr is:open -author:@me review-requested:@me user:" + owner,
		"mine":   "is:pr is:open author:@me user:" + owner + " sort:updated-desc",
	}
	query := othersSearchQuery
	if withOrg {
		vars["owner"] = owner
		vars["viewer"] = viewer
		query = othersSearchOrgQuery
	}
	resp, err := c.Query(ctx, query, vars)
	if err != nil {
		return direct, anyTeam, mine, org, rate, err
	}
	errs := map[string]GraphQLError{}
	for _, e := range resp.Errors {
		if len(e.Path) == 0 {
			return direct, anyTeam, mine, org, resp.Rate, &APIError{Status: 200, Message: e.Message, Type: e.Type, Refused: true}
		}
		if _, ok := errs[e.Path[0]]; !ok {
			errs[e.Path[0]] = e
		}
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		return direct, anyTeam, mine, org, resp.Rate, &APIError{Status: 200, Message: "the answer is not of its form"}
	}
	read := func(alias string) SearchResult {
		var s *struct {
			IssueCount int        `json:"issueCount"`
			Nodes      []pullJSON `json:"nodes"`
		}
		if raw, ok := data[alias]; ok && string(raw) != "null" {
			if json.Unmarshal(raw, &s) != nil {
				s = nil
			}
		}
		if s == nil {
			e, ok := errs[alias]
			out := SearchResult{Err: tUnread.In(i18n.Default())}
			if ok {
				out.Err = errText(e)
				out.Scopes = e.Type == "INSUFFICIENT_SCOPES" || e.Type == "FORBIDDEN"
			}
			return out
		}
		out := SearchResult{Count: s.IssueCount}
		for i, n := range s.Nodes {
			if i >= SearchFirst {
				break
			}
			if n.Number == 0 && n.Repository == nil {
				continue // not a pull request
			}
			out.Pulls = append(out.Pulls, n.pull())
		}
		return out
	}
	if withOrg {
		var o *struct {
			Teams *struct {
				Nodes []*struct {
					CombinedSlug string `json:"combinedSlug"`
				} `json:"nodes"`
			} `json:"teams"`
		}
		if raw, ok := data["org"]; ok && string(raw) != "null" {
			if json.Unmarshal(raw, &o) != nil {
				o = nil
			}
		}
		if o == nil || o.Teams == nil {
			org.ErrType = errs["org"].Type
		} else {
			org.Found = true
			for i, n := range o.Teams.Nodes {
				if i >= SearchFirst {
					break
				}
				if n != nil && n.CombinedSlug != "" {
					org.Teams = append(org.Teams, n.CombinedSlug)
				}
			}
		}
	}
	return read("direct"), read("any"), read("mine"), org, resp.Rate, nil
}
