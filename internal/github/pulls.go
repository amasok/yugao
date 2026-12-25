package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// Making a pull request (design.md 7 章) and looking for the ones a create whose answer
// was lost may have made. As everywhere, the documents are fixed and every value goes in
// the variables.

// The bounds of what is sent (checked again here: nothing longer leaves).
const (
	MaxTitle = 256   // characters
	MaxBody  = 65536 // bytes: GitHub's bound of a pull request's body
	maxRef   = 255   // bytes of a branch's name
	// FindPage is how many pull requests one look reads (the newest).
	FindPage = 20
)

// ViewerAt is Viewer with GitHub's time of the answer (its Date header; zero when it gave
// none): what the time a create was first sent is counted from (first_sent_at).
func (c *Client) ViewerAt(ctx context.Context) (Viewer, time.Time, error) {
	r, err := c.Query(ctx, viewerQuery, nil)
	if err != nil {
		return Viewer{}, time.Time{}, err
	}
	v, err := viewerOf(r)
	return v, r.Date, err
}

const repositoryIDQuery = `query RepositoryID($o: String!, $n: String!) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) { id }
}`

// RepositoryID reads the node id of repository owner/name (what a create is sent to). A
// repository GitHub gives nothing for is an *APIError of type NOT_FOUND, Refused.
func (c *Client) RepositoryID(ctx context.Context, owner, name string) (string, error) {
	if !ValidRepo(owner, name) {
		return "", fmt.Errorf("%w: the repository %q", ErrInvalid, clip(owner+"/"+name, maxMessage))
	}
	r, err := c.Query(ctx, repositoryIDQuery, map[string]any{"o": owner, "n": name})
	if err != nil {
		return "", err
	}
	var d struct {
		Repo *struct {
			ID string `json:"id"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return "", &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repo == nil {
		e := &APIError{Status: http.StatusOK, Message: "the repository was not found", Type: "NOT_FOUND", Refused: true}
		if len(r.Errors) > 0 && r.Errors[0].Type != "" {
			e.Type, e.Message = r.Errors[0].Type, r.Errors[0].Message
		}
		return "", e
	}
	if !ValidNodeID(d.Repo.ID) {
		return "", &APIError{Status: http.StatusOK, Message: "the repository's id is not of its form"}
	}
	return d.Repo.ID, nil
}

// NewPullRequest is a pull request to make: from branch Head into branch Base of
// repository Owner/Name (whose node id is RepositoryID), both branches of that
// repository.
type NewPullRequest struct {
	Owner, Name  string
	RepositoryID string
	Base, Head   string
	Title, Body  string
	Draft        bool
}

// CreatedPullRequest is the pull request a create made, and GitHub's time of the answer.
type CreatedPullRequest struct {
	ID     string
	Number int
	URL    string
	Date   time.Time
}

const createPullRequestMutation = `mutation CreatePullRequest($r: ID!, $base: String!, $head: String!, $t: String!, $b: String!, $draft: Boolean!) {
  createPullRequest(input: {repositoryId: $r, baseRefName: $base, headRefName: $head, title: $t, body: $b, draft: $draft}) {
    pullRequest { id number url }
  }
}`

// CreatePullRequest makes p. Its error says, through DeliveryOf, whether the pull request
// may have been made: an error without an answer (a transport's after the request was
// written, a 5xx, an answer not of its form) or an error of no GraphQL type in an answer
// of 200 may have made it. IsPullRequestExists and IsDraftUnsupported tell two refusals
// apart.
func (c *Client) CreatePullRequest(ctx context.Context, p NewPullRequest) (CreatedPullRequest, error) {
	if !ValidRepo(p.Owner, p.Name) || !ValidNodeID(p.RepositoryID) || !ValidRef(p.Base) || !ValidRef(p.Head) || p.Base == p.Head ||
		!ValidTitle(p.Title) || !ValidBody(p.Body) {
		return CreatedPullRequest{}, fmt.Errorf("%w: a pull request to make", ErrInvalid)
	}
	r, err := c.Query(ctx, createPullRequestMutation, map[string]any{
		"r": p.RepositoryID, "base": p.Base, "head": p.Head, "t": p.Title, "b": p.Body, "draft": p.Draft,
	})
	if err != nil {
		return CreatedPullRequest{}, createErr(err)
	}
	var d struct {
		PR *struct {
			ID     string `json:"id"`
			Number int    `json:"number"`
			URL    string `json:"url"`
		} `json:"pullRequest"`
	}
	if err := mutationResult(r, "createPullRequest", &d); err != nil {
		return CreatedPullRequest{}, createErr(err)
	}
	if d.PR == nil || !ValidNodeID(d.PR.ID) || d.PR.Number <= 0 || !pullURLForm(d.PR.URL, d.PR.Number) {
		return CreatedPullRequest{}, &APIError{Status: http.StatusOK, Message: "the pull request made is not of its form"}
	}
	return CreatedPullRequest{ID: d.PR.ID, Number: d.PR.Number, URL: d.PR.URL, Date: r.Date}, nil
}

// createErr is err of a create as the sender is to read it: an error of no GraphQL type in
// an answer of 200 (GitHub's timeout while executing: "Something went wrong …") is not a
// refusal, for the pull request may have been made; a 4xx, an error of a type, or one of
// the refusals GitHub words (IsPullRequestExists, IsDraftUnsupported) still is.
func createErr(err error) error {
	var e *APIError
	if errors.As(err, &e) && e.Refused && e.Type == "" && e.Status < 400 && !pullExists(e.Message) && !draftUnsupported(e.Message) {
		c := *e
		c.Refused = false
		return &c
	}
	return err
}

// mutationResult reads the result of mutation name in r: what GitHub answered for it, or
// GitHub's refusal (an *APIError, Refused) when it gave an error for it and no result.
func mutationResult(r Response, name string, v any) error {
	var d map[string]json.RawMessage
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	raw, ok := d[name]
	if !ok || string(raw) == "null" {
		for _, e := range r.Errors {
			if len(e.Path) == 0 || e.Path[0] == name {
				return &APIError{Status: http.StatusOK, Message: e.Message, Type: e.Type, Path: e.Path, Refused: true}
			}
		}
		return &APIError{Status: http.StatusOK, Message: "GitHub did not say it was made"}
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	return nil
}

// IsPullRequestExists reports whether err is GitHub refusing a create because a pull
// request from that branch already exists.
func IsPullRequestExists(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status < 500 && pullExists(e.Message)
}

// IsDraftUnsupported reports whether err is GitHub refusing a draft pull request in a
// repository that cannot have them.
func IsDraftUnsupported(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status < 500 && draftUnsupported(e.Message)
}

func pullExists(msg string) bool {
	return strings.Contains(strings.ToLower(msg), "pull request already exists")
}

func draftUnsupported(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "draft") && (strings.Contains(m, "not supported") || strings.Contains(m, "not enabled") || strings.Contains(m, "not available"))
}

// PullRequest is one pull request a look found. Title and Body are terminal-safe.
type PullRequest struct {
	ID          string
	Number      int
	URL         string
	State       string // OPEN, CLOSED or MERGED
	Base, Head  string
	Title, Body string
	AuthorID    string // "" when the author's account is gone
	AuthorLogin string
	CreatedAt   time.Time
	Stack       PullStack // GitHub's stack it is in (the zero value: none; not checked here)
}

// FoundPullRequests is what a look found, with the viewer of the token (to compare the
// authors with) and GitHub's time of the answer.
type FoundPullRequests struct {
	Viewer Viewer
	Pulls  []PullRequest // oldest first
	// Complete: every pull request from head into base was read (none older than these).
	Complete bool
	Date     time.Time
	// RepositoryID is the node id of the repository looked in (the same after a rename).
	RepositoryID string
	// Oldest is when the oldest pull request read was made, of those left out (from a
	// fork, of another base) too: every one made since then was read.
	Oldest time.Time
}

const findPullRequestsQuery = `query FindPullRequests($o: String!, $n: String!, $head: String!, $base: String!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    id
    pullRequests(headRefName: $head, baseRefName: $base, states: [OPEN, CLOSED, MERGED], orderBy: {field: CREATED_AT, direction: ASC}, last: 20) {
      pageInfo { hasPreviousPage }
      nodes {
        id number url state title body createdAt baseRefName headRefName isCrossRepository
        ` + stackFields + `
        author { login ... on User { id } ... on Bot { id } }
      }
    }
  }
}`

// FindPullRequests reads the newest FindPage pull requests (open, closed or merged) from
// branch head into branch base of repository owner/name. Pull requests from a fork's
// branch of the same name are left out: yugao makes them from the repository's own
// branch. Which of them a create made is for the caller to tell (the author, the marker at
// the end of the body).
func (c *Client) FindPullRequests(ctx context.Context, owner, name, head, base string) (FoundPullRequests, error) {
	if !ValidRepo(owner, name) || !ValidRef(head) || !ValidRef(base) {
		return FoundPullRequests{}, fmt.Errorf("%w: pull requests to look for", ErrInvalid)
	}
	r, err := c.Query(ctx, findPullRequestsQuery, map[string]any{"o": owner, "n": name, "head": head, "base": base})
	if err != nil {
		return FoundPullRequests{}, err
	}
	v, err := viewerOf(r)
	if err != nil {
		return FoundPullRequests{}, err
	}
	var d struct {
		Repo *struct {
			ID  string `json:"id"`
			PRs *struct {
				PageInfo struct {
					HasPrevious bool `json:"hasPreviousPage"`
				} `json:"pageInfo"`
				Nodes []*struct {
					ID        string    `json:"id"`
					Number    int       `json:"number"`
					URL       string    `json:"url"`
					State     string    `json:"state"`
					Title     string    `json:"title"`
					Body      string    `json:"body"`
					CreatedAt time.Time `json:"createdAt"`
					Base      string    `json:"baseRefName"`
					Head      string    `json:"headRefName"`
					Cross     bool      `json:"isCrossRepository"`
					stackJSON
					Author *struct {
						ID    string `json:"id"`
						Login string `json:"login"`
					} `json:"author"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Repo == nil || d.Repo.PRs == nil {
		msg := "the repository's pull requests are not in the answer"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		return FoundPullRequests{}, &APIError{Status: http.StatusOK, Message: msg}
	}
	if len(d.Repo.PRs.Nodes) > FindPage {
		return FoundPullRequests{}, &APIError{Status: http.StatusOK, Message: "more pull requests than asked for"}
	}
	if !ValidNodeID(d.Repo.ID) {
		return FoundPullRequests{}, &APIError{Status: http.StatusOK, Message: "the repository's id is not of its form"}
	}
	out := FoundPullRequests{Viewer: v, Complete: !d.Repo.PRs.PageInfo.HasPrevious, Date: r.Date, RepositoryID: d.Repo.ID}
	for _, n := range d.Repo.PRs.Nodes {
		if n != nil && !n.CreatedAt.IsZero() && (out.Oldest.IsZero() || n.CreatedAt.Before(out.Oldest)) {
			out.Oldest = n.CreatedAt
		}
		if n == nil || n.Cross || n.Head != head || n.Base != base {
			continue
		}
		if !ValidNodeID(n.ID) || n.Number <= 0 || !pullURLForm(n.URL, n.Number) ||
			(n.State != "OPEN" && n.State != "CLOSED" && n.State != "MERGED") {
			return FoundPullRequests{}, &APIError{Status: http.StatusOK, Message: "a pull request found is not of its form"}
		}
		pr := PullRequest{ID: n.ID, Number: n.Number, URL: n.URL, State: n.State, Base: n.Base, Head: n.Head,
			Title: termsafe.String(n.Title), Body: termsafe.String(n.Body), CreatedAt: n.CreatedAt,
			Stack: n.pullStack()}
		if n.Author != nil {
			if ValidNodeID(n.Author.ID) {
				pr.AuthorID = n.Author.ID
			}
			if ValidLogin(n.Author.Login) {
				pr.AuthorLogin = n.Author.Login
			}
		}
		out.Pulls = append(out.Pulls, pr)
	}
	return out, nil
}

// HeadPull is a pull request whose head is a branch asked of (PullRequestsOfHead).
type HeadPull struct {
	Number  int
	State   string // OPEN or MERGED
	Base    string
	HeadOID string // the pull request's head ("" when not of an object id's form)
}

// HeadPulls is what PullRequestsOfHead read: the pull requests, the newest first, and the
// commit the branch is at on GitHub now ("" when it has none).
type HeadPulls struct {
	Pulls     []HeadPull
	BranchOID string
}

const pullRequestsOfHeadQuery = `query PullRequestsOfHead($o: String!, $n: String!, $head: String!, $ref: String!) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    ref(qualifiedName: $ref) {
      target { oid }
      associatedPullRequests(headRefName: $head, states: [OPEN, MERGED], orderBy: {field: CREATED_AT, direction: DESC}, first: 20) {
        nodes { number state baseRefName headRefName headRefOid isCrossRepository }
      }
    }
  }
}`

// PullRequestsOfHead reads the newest FindPage pull requests, open or merged, whose head
// is branch head of repository owner/name itself, the newest first, and where the branch
// is now. They are asked of the repository's own ref, so pull requests from a fork's
// branch of the same name, which anyone may open, are not among them and cannot crowd
// the repository's own out of the page. A branch that is gone has none (an open pull
// request always has its branch). It is what a merge asks before it
// goes into a branch that is itself a pull request's head (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 2 章). It reads only.
func (c *Client) PullRequestsOfHead(ctx context.Context, owner, name, head string) (HeadPulls, error) {
	if !ValidRepo(owner, name) || !ValidRef(head) {
		return HeadPulls{}, fmt.Errorf("%w: pull requests to look for", ErrInvalid)
	}
	r, err := c.Query(ctx, pullRequestsOfHeadQuery, map[string]any{"o": owner, "n": name, "head": head, "ref": "refs/heads/" + head})
	if err != nil {
		return HeadPulls{}, err
	}
	var d struct {
		Repo *struct {
			Ref *struct {
				Target *struct {
					OID string `json:"oid"`
				} `json:"target"`
				PRs *struct {
					Nodes []*struct {
						Number  int    `json:"number"`
						State   string `json:"state"`
						Base    string `json:"baseRefName"`
						Head    string `json:"headRefName"`
						HeadOID string `json:"headRefOid"`
						Cross   bool   `json:"isCrossRepository"`
					} `json:"nodes"`
				} `json:"associatedPullRequests"`
			} `json:"ref"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Repo == nil || len(r.Errors) > 0 || (d.Repo.Ref != nil && d.Repo.Ref.PRs == nil) {
		msg := "the repository's pull requests are not in the answer"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		return HeadPulls{}, &APIError{Status: http.StatusOK, Message: msg}
	}
	var out HeadPulls
	ref := d.Repo.Ref
	if ref == nil {
		return out, nil // (the branch is not there)
	}
	if len(ref.PRs.Nodes) > FindPage {
		return HeadPulls{}, &APIError{Status: http.StatusOK, Message: "more pull requests than asked for"}
	}
	if ref.Target != nil && ValidOID(ref.Target.OID) {
		out.BranchOID = ref.Target.OID
	}
	for _, n := range ref.PRs.Nodes {
		if n == nil || n.Cross || n.Head != head {
			continue
		}
		if n.Number <= 0 || (n.State != "OPEN" && n.State != "MERGED") || !ValidRef(n.Base) {
			return HeadPulls{}, &APIError{Status: http.StatusOK, Message: "a pull request found is not of its form"}
		}
		p := HeadPull{Number: n.Number, State: n.State, Base: n.Base}
		if ValidOID(n.HeadOID) {
			p.HeadOID = n.HeadOID
		}
		out.Pulls = append(out.Pulls, p)
	}
	return out, nil
}

// ValidRepo reports whether owner/name is a GitHub repository's name: owner a login (not
// an app's), name 1-100 ASCII letters, digits, '.', '_' and '-', neither "." nor "..".
func ValidRepo(owner, name string) bool {
	if strings.HasSuffix(owner, "[bot]") || !ValidLogin(owner) || name == "" || len(name) > 100 || name == "." || name == ".." {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// ValidRef reports whether s is a branch's name yugao sends: 1-255 bytes of printable
// characters, not starting with '-', of git's form (no "..", "@{", "//", no part starting
// with '.' or ending with ".lock", none of space ~ ^ : ? * [ \, not ending with '/' or '.',
// not "@").
func ValidRef(s string) bool {
	if s == "" || len(s) > maxRef || s[0] == '-' || s == "@" || !utf8.ValidString(s) || !termsafe.Safe(s) ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.Contains(s, "//") ||
		strings.HasSuffix(s, "/") || strings.HasSuffix(s, ".") || strings.HasPrefix(s, "/") {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return false
		}
	}
	for _, part := range strings.Split(s, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// ValidTitle reports whether s is a title yugao sends: 1-256 characters on one line,
// without control characters.
func ValidTitle(s string) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxTitle || !termsafe.Safe(s) {
		return false
	}
	return !strings.ContainsAny(s, "\n\r\t")
}

// ValidBody reports whether s is a body yugao sends: valid UTF-8 of at most MaxBody bytes.
func ValidBody(s string) bool { return len(s) <= MaxBody && utf8.ValidString(s) }

// pullURLForm reports whether u is pull request number's page in a repository of
// github.com: https://github.com/<owner>/<name>/pull/<number>. The repository's name is
// not compared: after a rename GitHub answers with the new one (whether it is the same
// repository is told by its node id, FoundPullRequests.RepositoryID).
func pullURLForm(u string, number int) bool {
	const prefix = "https://github.com/"
	if len(u) < len(prefix) || u[:len(prefix)] != prefix {
		return false
	}
	parts := strings.Split(u[len(prefix):], "/")
	return len(parts) == 4 && ValidRepo(parts[0], parts[1]) && ValidPullURL(u, parts[0], parts[1], number)
}

// ValidPullURL reports whether u is pull request number's page in owner/name:
// https://github.com/<owner>/<name>/pull/<number> (GitHub's names are compared without
// case).
func ValidPullURL(u, owner, name string, number int) bool {
	const prefix = "https://github.com/"
	if len(u) < len(prefix) || u[:len(prefix)] != prefix {
		return false
	}
	parts := strings.Split(u[len(prefix):], "/")
	return len(parts) == 4 && strings.EqualFold(parts[0], owner) && strings.EqualFold(parts[1], name) &&
		parts[2] == "pull" && parts[3] == strconv.Itoa(number)
}

// Rewriting a pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 6 章):
// the read again before a rewrite is sent, and the rewrite. Only internal/ghsync calls
// UpdatePullRequest (archtest). The title and the body are GitHub's as they are: the caller
// compares them and never shows them.

// PRText is a pull request's title and body as PullRequestText read them.
type PRText struct {
	Found bool   // the pull request is there
	ID    string // its node id
	State string // OPEN, CLOSED or MERGED
	Title string
	Body  string
	Date  time.Time
	// BaseBranch is the name of its base ("" when not of a ref's form; #367).
	BaseBranch string
}

const prTextQuery = `query PullRequestText($o: String!, $n: String!, $number: Int!) {
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) { pullRequest(number: $number) { id state merged title body baseRefName } }
}`

// PullRequestText reads pull request number of owner/name: its node id, state, title and
// body. One that is not there is Found false.
func (c *Client) PullRequestText(ctx context.Context, owner, name string, number int) (PRText, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return PRText{}, fmt.Errorf("%w: a pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, prTextQuery, map[string]any{"o": owner, "n": name, "number": number})
	if err != nil {
		return PRText{}, err
	}
	var d struct {
		Repo *struct {
			PR *struct {
				ID     string  `json:"id"`
				State  string  `json:"state"`
				Merged bool    `json:"merged"`
				Title  *string `json:"title"`
				Body   *string `json:"body"`
				Base   string  `json:"baseRefName"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return PRText{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := PRText{Date: r.Date}
	if d.Repo == nil || d.Repo.PR == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return PRText{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil
	}
	pr := d.Repo.PR
	if !ValidNodeID(pr.ID) || pr.Title == nil || pr.Body == nil {
		// A title or a body not given is not "": it would read as a body emptied.
		return PRText{}, &APIError{Status: http.StatusOK, Message: "the pull request read is not of its form"}
	}
	out.Found, out.ID, out.Title, out.Body = true, pr.ID, *pr.Title, *pr.Body
	out.BaseBranch = baseName(pr.Base)
	switch {
	case pr.Merged:
		out.State = "MERGED"
	case pr.State == "OPEN" || pr.State == "CLOSED" || pr.State == "MERGED":
		out.State = pr.State
	default:
		out.State = "UNKNOWN"
	}
	return out, nil
}

// UpdatedPullRequest is what GitHub answered a rewrite with: the pull request's title and
// body after it, as GitHub has them (it may have changed them, or someone else may have).
type UpdatedPullRequest struct {
	ID    string
	Title string
	Body  string
	Date  time.Time
}

// The documents of a rewrite: only the fields that change are in the input (a null would
// be GitHub's to read).
const (
	updatePRTitleBodyMutation = `mutation UpdatePullRequest($p: ID!, $t: String!, $b: String!) {
  updatePullRequest(input: {pullRequestId: $p, title: $t, body: $b}) { pullRequest { id title body } }
}`
	updatePRTitleMutation = `mutation UpdatePullRequest($p: ID!, $t: String!) {
  updatePullRequest(input: {pullRequestId: $p, title: $t}) { pullRequest { id title body } }
}`
	updatePRBodyMutation = `mutation UpdatePullRequest($p: ID!, $b: String!) {
  updatePullRequest(input: {pullRequestId: $p, body: $b}) { pullRequest { id title body } }
}`
)

// UpdatePullRequest sets pull request id's title and body, each only when given (at least
// one). Its error says, through DeliveryOf, whether the rewrite may have been made (as
// CreatePullRequest's: an error of no GraphQL type in an answer of 200 may have made it).
func (c *Client) UpdatePullRequest(ctx context.Context, id string, title, body *string) (UpdatedPullRequest, error) {
	if !ValidNodeID(id) || (title == nil && body == nil) || (title != nil && !ValidTitle(*title)) || (body != nil && !ValidBody(*body)) {
		return UpdatedPullRequest{}, fmt.Errorf("%w: a rewrite of a pull request", ErrInvalid)
	}
	vars := map[string]any{"p": id}
	q := updatePRTitleBodyMutation
	switch {
	case title == nil:
		q = updatePRBodyMutation
	case body == nil:
		q = updatePRTitleMutation
	}
	if title != nil {
		vars["t"] = *title
	}
	if body != nil {
		vars["b"] = *body
	}
	r, err := c.Query(ctx, q, vars)
	if err != nil {
		return UpdatedPullRequest{}, createErr(err)
	}
	var d struct {
		PR *struct {
			ID    string  `json:"id"`
			Title *string `json:"title"`
			Body  *string `json:"body"`
		} `json:"pullRequest"`
	}
	if err := mutationResult(r, "updatePullRequest", &d); err != nil {
		return UpdatedPullRequest{}, createErr(err)
	}
	if d.PR == nil || d.PR.ID != id || d.PR.Title == nil || d.PR.Body == nil {
		return UpdatedPullRequest{}, &APIError{Status: http.StatusOK, Message: "GitHub did not say it was rewritten"}
	}
	return UpdatedPullRequest{ID: d.PR.ID, Title: *d.PR.Title, Body: *d.PR.Body, Date: r.Date}, nil
}
