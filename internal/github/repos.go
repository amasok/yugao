package github

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// The repositories of an owner (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1 章): read
// only, a hundred to a page, at most ten pages.
const (
	OwnerReposFirst    = 100 // repositories of a page
	OwnerReposMaxPages = 10  // pages of a reading
	// OwnerReposLow is the points left under which the next page is not read.
	OwnerReposLow = 100
	maxCursor     = 256
)

var (
	// ErrOwnerNotFound is an owner (or a repository) GitHub does not know, or does not show
	// the token.
	ErrOwnerNotFound = errors.New("github: the owner is not found")
	// ErrSSO is an organization whose SAML SSO has not let the token in.
	ErrSSO = errors.New("github: the organization's SAML SSO refused the token")
	// ErrNotOwner is an owner or a name not of GitHub's form: GitHub is not asked.
	ErrNotOwner = errors.New("github: not an owner's login or a repository's name")
)

const ownerRepoFields = `nameWithOwner isPrivate visibility isArchived isFork isDisabled isLocked diskUsage pushedAt defaultBranchRef { name }`

const ownerReposQuery = `query OwnerRepos($owner: String!, $after: String) {
  repositoryOwner(login: $owner) {
    __typename login
    repositories(first: 100, after: $after, ownerAffiliations: [OWNER], orderBy: {field: PUSHED_AT, direction: DESC}) {
      totalCount
      pageInfo { hasNextPage endCursor }
      nodes { ` + ownerRepoFields + ` }
    }
  }
  rateLimit { limit remaining resetAt cost }
}`

const oneRepoQuery = `query OneRepo($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) { ` + ownerRepoFields + ` }
  rateLimit { limit remaining resetAt cost }
}`

// OwnerRepo is a repository as GitHub answered it. Its texts are GitHub's, not yet checked
// nor made terminal-safe (ghsync does).
type OwnerRepo struct {
	NameWithOwner string
	Private       bool
	Visibility    string
	Archived      bool
	Fork          bool
	Disabled      bool
	Locked        bool
	DiskUsage     int64 // KiB; -1 when GitHub gave no integer
	PushedAt      time.Time
	DefaultBranch string
}

// OwnerRepos is a reading of an owner's repositories.
type OwnerRepos struct {
	Type  string // __typename: Organization or User (as GitHub said)
	Login string // the owner's login as GitHub spells it
	Total int    // totalCount
	Repos []OwnerRepo
	Pages int
	// More is whether GitHub has pages beyond those read (at the ten pages, or stopped for
	// the points).
	More bool
	// Low is whether the reading stopped because fewer than OwnerReposLow points were left.
	Low   bool
	Spent int // the points the queries cost (1 for a query whose cost was not said)
	Rate  RateLimit
}

type ownerRepoJSON struct {
	NameWithOwner    string          `json:"nameWithOwner"`
	IsPrivate        bool            `json:"isPrivate"`
	Visibility       string          `json:"visibility"`
	IsArchived       bool            `json:"isArchived"`
	IsFork           bool            `json:"isFork"`
	IsDisabled       bool            `json:"isDisabled"`
	IsLocked         bool            `json:"isLocked"`
	DiskUsage        json.RawMessage `json:"diskUsage"`
	PushedAt         *time.Time      `json:"pushedAt"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
}

func (n ownerRepoJSON) repo() OwnerRepo {
	r := OwnerRepo{NameWithOwner: n.NameWithOwner, Private: n.IsPrivate, Visibility: n.Visibility,
		Archived: n.IsArchived, Fork: n.IsFork, Disabled: n.IsDisabled, Locked: n.IsLocked, DiskUsage: -1}
	if d, err := strconv.ParseInt(string(n.DiskUsage), 10, 64); err == nil && d >= 0 {
		r.DiskUsage = d
	}
	if n.PushedAt != nil {
		r.PushedAt = *n.PushedAt
	}
	if n.DefaultBranchRef != nil {
		r.DefaultBranch = n.DefaultBranchRef.Name
	}
	return r
}

// ValidOwner reports whether s is the login of a user or an organization: 1-39 ASCII
// letters, digits and '-', not starting with '-' (no "[bot]").
func ValidOwner(s string) bool { return !strings.HasSuffix(s, "]") && ValidLogin(s) }

// ValidRepoName reports whether s is a repository's name: 1-100 ASCII letters, digits,
// '.', '_' and '-', not "." nor "..".
func ValidRepoName(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// validCursor is an endCursor that may be sent back: short, of visible ASCII.
func validCursor(s string) bool {
	if s == "" || len(s) > maxCursor {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// costOf is the points a query cost: what GitHub said, at least 1.
func costOf(r RateLimit) int {
	if r.Known && r.Cost > 0 {
		return min(r.Cost, 1_000_000)
	}
	return 1
}

// ownerErr is the error of a reading: an owner not found, an SSO not passed, or err.
func ownerErr(err error, errs []GraphQLError) error {
	var ae *APIError
	if errors.As(err, &ae) {
		errs = append(errs, GraphQLError{Type: ae.Type, Message: ae.Message})
	}
	for _, e := range errs {
		switch {
		case e.Type == "FORBIDDEN" && strings.Contains(strings.ToUpper(e.Message), "SAML"):
			return ErrSSO
		case e.Type == "NOT_FOUND":
			return ErrOwnerNotFound
		}
	}
	if err == nil {
		for _, e := range errs {
			if e.Type == "FORBIDDEN" || e.Type == "INSUFFICIENT_SCOPES" {
				return &APIError{Status: 200, Message: e.Message, Type: e.Type, Path: e.Path, Refused: true}
			}
		}
	}
	return err
}

// OwnerRepos reads the repositories owner owns (design-github.md 1 章): a hundred to a
// page, at most OwnerReposMaxPages pages, and no next page once fewer than OwnerReposLow
// points are left. before, when not nil, is called before each query and stops the reading
// when it fails. What was read before an error is returned with it.
func (c *Client) OwnerRepos(ctx context.Context, owner string, before func(context.Context) error) (OwnerRepos, error) {
	if !ValidOwner(owner) {
		return OwnerRepos{}, ErrNotOwner
	}
	var out OwnerRepos
	after := ""
	for page := 0; page < OwnerReposMaxPages; page++ {
		if before != nil {
			if err := before(ctx); err != nil {
				return out, err
			}
		}
		vars := map[string]any{"owner": owner, "after": nil}
		if after != "" {
			vars["after"] = after
		}
		resp, err := c.Query(ctx, ownerReposQuery, vars)
		if err != nil {
			return out, ownerErr(err, nil)
		}
		out.Spent += costOf(resp.Rate)
		if resp.Rate.Known {
			out.Rate = resp.Rate
		}
		var d struct {
			Owner *struct {
				Type         string `json:"__typename"`
				Login        string `json:"login"`
				Repositories *struct {
					TotalCount int `json:"totalCount"`
					PageInfo   struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []*ownerRepoJSON `json:"nodes"`
				} `json:"repositories"`
			} `json:"repositoryOwner"`
		}
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return out, &APIError{Status: 200, Message: "the answer is not of its form"}
		}
		if d.Owner == nil {
			if err := ownerErr(nil, resp.Errors); err != nil {
				return out, err
			}
			return out, ErrOwnerNotFound
		}
		if d.Owner.Repositories == nil {
			if err := ownerErr(nil, resp.Errors); err != nil {
				return out, err
			}
			return out, &APIError{Status: 200, Message: "the answer is not of its form", Refused: true}
		}
		if page == 0 {
			out.Type, out.Login, out.Total = d.Owner.Type, d.Owner.Login, max(d.Owner.Repositories.TotalCount, 0)
		} else if !strings.EqualFold(d.Owner.Login, out.Login) {
			return out, &APIError{Status: 200, Message: "the answer is not of its form"}
		}
		for i, n := range d.Owner.Repositories.Nodes {
			if i >= OwnerReposFirst {
				break
			}
			if n != nil {
				out.Repos = append(out.Repos, n.repo())
			}
		}
		out.Pages++
		info := d.Owner.Repositories.PageInfo
		out.More = info.HasNextPage
		if !info.HasNextPage || !validCursor(info.EndCursor) || info.EndCursor == after {
			return out, nil
		}
		if resp.Rate.Known && resp.Rate.Remaining < OwnerReposLow {
			out.Low = true
			return out, nil
		}
		after = info.EndCursor
	}
	return out, nil
}

// OneRepo reads one repository with the fields of OwnerRepos (owner/name typed in).
func (c *Client) OneRepo(ctx context.Context, owner, name string) (OwnerRepo, RateLimit, error) {
	if !ValidOwner(owner) || !ValidRepoName(name) {
		return OwnerRepo{}, RateLimit{}, ErrNotOwner
	}
	resp, err := c.Query(ctx, oneRepoQuery, map[string]any{"owner": owner, "name": name})
	if err != nil {
		return OwnerRepo{}, RateLimit{}, ownerErr(err, nil)
	}
	var d struct {
		Repo *ownerRepoJSON `json:"repository"`
	}
	if err := json.Unmarshal(resp.Data, &d); err != nil {
		return OwnerRepo{}, resp.Rate, &APIError{Status: 200, Message: "the answer is not of its form"}
	}
	if d.Repo == nil {
		if err := ownerErr(nil, resp.Errors); err != nil {
			return OwnerRepo{}, resp.Rate, err
		}
		return OwnerRepo{}, resp.Rate, ErrOwnerNotFound
	}
	return d.Repo.repo(), resp.Rate, nil
}

// Cost is the points a query's answer said it cost, at least 1.
func Cost(r RateLimit) int { return costOf(r) }
