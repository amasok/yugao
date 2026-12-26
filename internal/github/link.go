package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screen of linking a change to the user's own pull request (#169,
// openspec/changes/archive/2026-12-15-link-own-pr design.md 4.1) reads the pull request in one query: who the
// viewer is, whose and of which repository the pull request is, its branches and head, and
// how many commits it has (the count only).

// LinkPull is a pull request as the link_pr screen reads it, every value checked for its
// form. Title is terminal-safe, on one line, at most MaxTitle characters.
type LinkPull struct {
	ViewerID        string
	ViewerLogin     string
	Repo            string // the repository's nameWithOwner
	Number          int
	NodeID          string
	State           string // OPEN, CLOSED or MERGED
	Title           string
	HeadBranch      string
	BaseBranch      string
	HeadOID         string
	CrossRepository bool
	ViewerDidAuthor bool
	AuthorLogin     string // "" when the author is gone (a deleted account)
	Commits         int
	// BaseOID is the base branch's head now ("" when the branch is gone, or its commit is
	// not of an oid's form).
	BaseOID string
	// DefaultBranch is the repository's default branch now ("" when GitHub gave none, or one
	// not of a branch's form; PullRequestForLink only).
	DefaultBranch string
	// Rate is the answer's rate limit; Date is its time (GitHub's clock; zero when none).
	Rate RateLimit
	Date time.Time
}

const linkPRQuery = `query LinkPR($o: String!, $n: String!, $num: Int!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    nameWithOwner defaultBranchRef { name }
    pullRequest(number: $num) {
      id number state title headRefName baseRefName headRefOid
      isCrossRepository viewerDidAuthor author { login }
      commits { totalCount } baseRef { target { oid } }
    }
  }
}`

// PullRequestForLink reads pull request number of owner/name for the link_pr screen. A
// pull request (or repository) GitHub does not find is ErrNoPullRequest; a value not of its
// form (node id, branch, oid, login, state, repository) is an *APIError too. Whether it is
// open, the viewer's and of owner/name is the caller's to check.
func (c *Client) PullRequestForLink(ctx context.Context, owner, name string, number int) (LinkPull, error) {
	var out LinkPull
	if !ValidRepo(owner, name) || number <= 0 || number > 1_000_000_000 {
		return out, fmt.Errorf("%w: the pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, linkPRQuery, map[string]any{"o": owner, "n": name, "num": number})
	out.Rate, out.Date = r.Rate, r.Date
	if err != nil {
		return out, err
	}
	v, err := viewerOf(r)
	if err != nil {
		return out, err
	}
	var d struct {
		Repo *struct {
			NameWithOwner string    `json:"nameWithOwner"`
			PR            *linkNode `json:"pullRequest"`
			Default       *struct {
				Name string `json:"name"`
			} `json:"defaultBranchRef"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return out, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repo == nil || d.Repo.PR == nil {
		// Not there, or not visible (as PullRequestReview).
		return out, ErrNoPullRequest
	}
	pr := d.Repo.PR
	if pr.Number != number {
		return out, badLinkValue("number")
	}
	got, err := pr.pull(v, d.Repo.NameWithOwner)
	if err != nil {
		return out, err
	}
	got.Rate, got.Date = r.Rate, r.Date
	if b := d.Repo.Default; b != nil && ValidRef(b.Name) {
		got.DefaultBranch = b.Name
	}
	return got, nil
}

// linkNode is a pull request of the two queries of this file.
type linkNode struct {
	ID              string `json:"id"`
	Number          int    `json:"number"`
	State           string `json:"state"`
	Title           string `json:"title"`
	HeadRef         string `json:"headRefName"`
	BaseRef         string `json:"baseRefName"`
	HeadOID         string `json:"headRefOid"`
	Cross           bool   `json:"isCrossRepository"`
	ViewerDidAuthor bool   `json:"viewerDidAuthor"`
	Author          *struct {
		Login string `json:"login"`
	} `json:"author"`
	Commits struct {
		Total int `json:"totalCount"`
	} `json:"commits"`
	BaseHead *struct {
		Target *struct {
			OID string `json:"oid"`
		} `json:"target"`
	} `json:"baseRef"`
}

func badLinkValue(what string) error {
	return &APIError{Status: http.StatusOK, Message: "the pull request's " + what + " is not of its form"}
}

// pull is n of repository repo as viewer v reads it, every value checked for its form.
func (n *linkNode) pull(v Viewer, repo string) (LinkPull, error) {
	repoOwner, repoName, _ := strings.Cut(repo, "/")
	switch {
	case !ValidRepo(repoOwner, repoName):
		return LinkPull{}, badLinkValue("repository")
	case !ValidNodeID(n.ID):
		return LinkPull{}, badLinkValue("id")
	case n.Number <= 0 || n.Number > 1_000_000_000:
		return LinkPull{}, badLinkValue("number")
	case n.State != "OPEN" && n.State != "CLOSED" && n.State != "MERGED":
		return LinkPull{}, badLinkValue("state")
	case !ValidRef(n.HeadRef):
		return LinkPull{}, badLinkValue("head branch")
	case !ValidRef(n.BaseRef):
		return LinkPull{}, badLinkValue("base branch")
	case !validOID(n.HeadOID):
		return LinkPull{}, badLinkValue("head commit")
	case n.Commits.Total < 0:
		return LinkPull{}, badLinkValue("commits")
	}
	author := ""
	if n.Author != nil {
		if !ValidLogin(n.Author.Login) {
			return LinkPull{}, badLinkValue("author")
		}
		author = n.Author.Login
	}
	base := ""
	if b := n.BaseHead; b != nil && b.Target != nil && validOID(b.Target.OID) {
		base = b.Target.OID
	}
	return LinkPull{
		BaseOID: base, ViewerID: v.ID, ViewerLogin: v.Login, Repo: repo, Number: n.Number, NodeID: n.ID,
		State: n.State, Title: linkTitle(n.Title), HeadBranch: n.HeadRef, BaseBranch: n.BaseRef, HeadOID: n.HeadOID,
		CrossRepository: n.Cross, ViewerDidAuthor: n.ViewerDidAuthor, AuthorLogin: author,
		Commits: min(n.Commits.Total, 1_000_000_000),
	}, nil
}

// HeadLinkPulls is what OpenPullsOfHead read: the open pull requests of a branch.
type HeadLinkPulls struct {
	Pulls []LinkPull
	// Complete: GitHub gave every one of them. More than a page, or one it did not show,
	// makes it false.
	Complete bool
	Rate     RateLimit
	Date     time.Time
}

const openPullsOfHeadQuery = `query OpenPullsOfHead($o: String!, $n: String!, $head: String!, $ref: String!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    nameWithOwner
    ref(qualifiedName: $ref) {
      associatedPullRequests(headRefName: $head, states: [OPEN], orderBy: {field: CREATED_AT, direction: DESC}, first: 20) {
        totalCount
        pageInfo { hasNextPage }
        nodes {
          id number state title headRefName baseRefName headRefOid
          isCrossRepository viewerDidAuthor author { login }
          commits { totalCount } baseRef { target { oid } }
        }
      }
    }
  }
}`

// OpenPullsOfHead reads the open pull requests, into any base, whose head is branch head of
// repository owner/name itself (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 1 章). They
// are asked of the repository's own ref, as PullRequestsOfHead's: a fork's branch of the
// same name is not among them. A branch that is not there has none. It reads only.
func (c *Client) OpenPullsOfHead(ctx context.Context, owner, name, head string) (HeadLinkPulls, error) {
	var out HeadLinkPulls
	if !ValidRepo(owner, name) || !ValidRef(head) {
		return out, fmt.Errorf("%w: pull requests to look for", ErrInvalid)
	}
	r, err := c.Query(ctx, openPullsOfHeadQuery, map[string]any{"o": owner, "n": name, "head": head, "ref": "refs/heads/" + head})
	out.Rate, out.Date = r.Rate, r.Date
	if err != nil {
		return out, err
	}
	var d struct {
		Repo *struct {
			NameWithOwner string `json:"nameWithOwner"`
			Ref           *struct {
				PRs *struct {
					Total    int `json:"totalCount"`
					PageInfo struct {
						Next bool `json:"hasNextPage"`
					} `json:"pageInfo"`
					Nodes []*linkNode `json:"nodes"`
				} `json:"associatedPullRequests"`
			} `json:"ref"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Repo == nil || len(r.Errors) > 0 || (d.Repo.Ref != nil && d.Repo.Ref.PRs == nil) {
		msg := "the branch's pull requests are not in the answer"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		return out, &APIError{Status: http.StatusOK, Message: msg}
	}
	if d.Repo.Ref == nil {
		out.Complete = true // (the branch is not there)
		return out, nil
	}
	v, err := viewerOf(r)
	if err != nil {
		return out, err
	}
	prs := d.Repo.Ref.PRs
	if len(prs.Nodes) > FindPage {
		return out, &APIError{Status: http.StatusOK, Message: "more pull requests than asked for"}
	}
	out.Complete = !prs.PageInfo.Next && prs.Total == len(prs.Nodes)
	for _, n := range prs.Nodes {
		if n == nil {
			out.Complete = false // one GitHub does not show
			continue
		}
		if n.Cross || n.HeadRef != head {
			continue
		}
		p, err := n.pull(v, d.Repo.NameWithOwner)
		if err != nil {
			return HeadLinkPulls{Rate: r.Rate, Date: r.Date}, err
		}
		out.Pulls = append(out.Pulls, p)
	}
	return out, nil
}

// linkTitle is a pull request's title as the link_pr screen shows it: valid UTF-8,
// terminal-safe, on one line, at most MaxTitle characters (cut, never inside a character).
func linkTitle(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	s = strings.Join(strings.Fields(termsafe.String(s)), " ")
	if r := []rune(s); len(r) > MaxTitle {
		return string(r[:MaxTitle])
	}
	return s
}
