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
	// Rate is the answer's rate limit; Date is its time (GitHub's clock; zero when none).
	Rate RateLimit
	Date time.Time
}

const linkPRQuery = `query LinkPR($o: String!, $n: String!, $num: Int!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    nameWithOwner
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
	bad := func(what string) error {
		return &APIError{Status: http.StatusOK, Message: "the pull request's " + what + " is not of its form"}
	}
	v, err := viewerOf(r)
	if err != nil {
		return out, err
	}
	var d struct {
		Repo *struct {
			NameWithOwner string `json:"nameWithOwner"`
			PR            *struct {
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
			} `json:"pullRequest"`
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
	repoOwner, repoName, _ := strings.Cut(d.Repo.NameWithOwner, "/")
	switch {
	case !ValidRepo(repoOwner, repoName):
		return out, bad("repository")
	case !ValidNodeID(pr.ID):
		return out, bad("id")
	case pr.Number != number:
		return out, bad("number")
	case pr.State != "OPEN" && pr.State != "CLOSED" && pr.State != "MERGED":
		return out, bad("state")
	case !ValidRef(pr.HeadRef):
		return out, bad("head branch")
	case !ValidRef(pr.BaseRef):
		return out, bad("base branch")
	case !validOID(pr.HeadOID):
		return out, bad("head commit")
	case pr.Commits.Total < 0:
		return out, bad("commits")
	}
	author := ""
	if pr.Author != nil {
		if !ValidLogin(pr.Author.Login) {
			return out, bad("author")
		}
		author = pr.Author.Login
	}
	base := ""
	if b := pr.BaseHead; b != nil && b.Target != nil && validOID(b.Target.OID) {
		base = b.Target.OID
	}
	return LinkPull{
		BaseOID: base, ViewerID: v.ID, ViewerLogin: v.Login, Repo: d.Repo.NameWithOwner, Number: pr.Number, NodeID: pr.ID,
		State: pr.State, Title: linkTitle(pr.Title), HeadBranch: pr.HeadRef, BaseBranch: pr.BaseRef, HeadOID: pr.HeadOID,
		CrossRepository: pr.Cross, ViewerDidAuthor: pr.ViewerDidAuthor, AuthorLogin: author,
		Commits: min(pr.Commits.Total, 1_000_000_000), Rate: r.Rate, Date: r.Date,
	}, nil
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
