package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// The fast-forward's screen (design.md 5.7 の 1) reads a pull request again: whether it is
// open, its head branch and commit, and its last commits.

// MaxHeadCommits is how many of a pull request's last commits PullRequestHead reads.
const MaxHeadCommits = 100

// maxHeadline is the most characters of a commit's headline kept.
const maxHeadline = 200

// PullRequestHead is a pull request's state, head and last commits (oldest first).
type PullRequestHead struct {
	State      string // OPEN, CLOSED, MERGED
	HeadBranch string
	HeadOID    string
	Commits    []HeadCommit
	Total      int // the pull request's commits in all
	// Stack is GitHub's stack it is in, as GitHub gave it (the zero value: none; not
	// checked here).
	Stack PullStack
}

// HeadCommit is one of a pull request's commits: its oid, headline (terminal-safe, at
// most 200 characters) and its author's login ("" when the author is no GitHub user or
// the login is not of its form).
type HeadCommit struct {
	OID      string
	Headline string
	Author   string
}

const pullRequestHeadQuery = `query FastForwardHead($o: String!, $n: String!, $num: Int!) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    pullRequest(number: $num) {
      state headRefName headRefOid
      ` + stackFields + `
      headRepository { nameWithOwner }
      commits(last: 100) { totalCount nodes { commit { oid messageHeadline author { user { login } } } } }
    }
  }
}`

// PullRequestHead reads pull request number of owner/name. A pull request whose head is
// another repository's (a fork) is an *APIError: its branch is not owner/name's branch of
// that name. Every value is checked to be of its form.
func (c *Client) PullRequestHead(ctx context.Context, owner, name string, number int) (PullRequestHead, error) {
	var out PullRequestHead
	if !ValidRepo(owner, name) || number <= 0 || number > 1<<30 {
		return out, fmt.Errorf("%w: the pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, pullRequestHeadQuery, map[string]any{"o": owner, "n": name, "num": number})
	if err != nil {
		return out, err
	}
	bad := func(what string) error {
		return &APIError{Status: http.StatusOK, Message: "the pull request's " + what + " is not of its form"}
	}
	var d struct {
		Repo *struct {
			PR *struct {
				State   string `json:"state"`
				HeadRef string `json:"headRefName"`
				HeadOID string `json:"headRefOid"`
				stackJSON
				HeadRepo *struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"headRepository"`
				Commits struct {
					Total int `json:"totalCount"`
					Nodes []struct {
						Commit struct {
							OID      string `json:"oid"`
							Headline string `json:"messageHeadline"`
							Author   *struct {
								User *struct {
									Login string `json:"login"`
								} `json:"user"`
							} `json:"author"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return out, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repo == nil || d.Repo.PR == nil {
		e := &APIError{Status: http.StatusOK, Message: "the pull request was not found", Type: "NOT_FOUND", Refused: true}
		if len(r.Errors) > 0 && r.Errors[0].Type != "" {
			e.Type, e.Message = r.Errors[0].Type, c.clip(r.Errors[0].Message, maxMessage)
		}
		return out, e
	}
	pr := d.Repo.PR
	switch pr.State {
	case "OPEN", "CLOSED", "MERGED":
	default:
		return out, bad("state")
	}
	if !ValidRef(pr.HeadRef) {
		return out, bad("head branch")
	}
	if !validOID(pr.HeadOID) {
		return out, bad("head commit")
	}
	if pr.HeadRepo == nil || !strings.EqualFold(pr.HeadRepo.NameWithOwner, owner+"/"+name) {
		return out, &APIError{Status: http.StatusOK, Message: "the pull request's head is another repository's branch", Refused: true}
	}
	if len(pr.Commits.Nodes) > MaxHeadCommits || pr.Commits.Total < len(pr.Commits.Nodes) {
		return out, bad("commits")
	}
	out = PullRequestHead{State: pr.State, HeadBranch: pr.HeadRef, HeadOID: pr.HeadOID, Total: pr.Commits.Total, Stack: pr.pullStack(),
		Commits: make([]HeadCommit, 0, len(pr.Commits.Nodes))}
	for _, n := range pr.Commits.Nodes {
		if !validOID(n.Commit.OID) {
			return out, bad("commit")
		}
		h := HeadCommit{OID: n.Commit.OID, Headline: headline(n.Commit.Headline)}
		if a := n.Commit.Author; a != nil && a.User != nil && ValidLogin(a.User.Login) {
			h.Author = a.User.Login
		}
		out.Commits = append(out.Commits, h)
	}
	return out, nil
}

// validOID: a whole commit id, 40 or 64 lowercase hex digits.
func validOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// headline is s on one line, terminal-safe, at most maxHeadline characters.
func headline(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	s = strings.Join(strings.Fields(termsafe.String(s)), " ")
	if r := []rune(s); len(r) > maxHeadline {
		return string(r[:maxHeadline-1]) + "…"
	}
	return s
}
