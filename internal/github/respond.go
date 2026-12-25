package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Responding to a review (openspec/changes/archive/2026-12-04-review-response design.md 6 章): the replies to
// review threads, the comments on the pull request, the resolves and the review requests,
// and the reads a reply is looked for with before it is sent (6.5). Only internal/ghsync
// calls the writing functions (archtest).

// PostedComment is a comment as GitHub gave it: made by a reply or a comment, or read
// by a look. Body is GitHub's as it is (to find a marker at its end; it is not shown) and
// URL is to be checked by the caller.
type PostedComment struct {
	ID        string
	URL       string
	Body      string
	AuthorID  string // "" for an account that is not a User (or is gone)
	CreatedAt time.Time
	Date      time.Time // GitHub's time of the answer that made it
	State     string    // a review's state (a review read by a look); "" for a comment
}

// Recent are the latest comments of a review thread or of a pull request's conversation,
// with what a reply needs to know of where it goes.
type Recent struct {
	// Found: the thread (or pull request) is there.
	Found bool
	// PullRequestID is the pull request the thread is of (the pull request itself for its
	// comments).
	PullRequestID string
	State         string // the pull request's: OPEN, CLOSED, MERGED
	// BaseBranch is the name of the pull request's base ("" when not of a ref's form): what
	// is sent is not sent to a pull request whose base moved (#367).
	BaseBranch string
	Resolved   bool // the thread's
	CanReply   bool // the thread's viewerCanReply (true for a pull request)
	Locked     bool // the pull request's
	Comments   []PostedComment
	Date       time.Time
	// StarterID is the node id of the user who wrote a review thread's first comment (""
	// for an account that is not a User, or for a pull request).
	StarterID string
	// StarterCommentID is the node id of that first comment ("" when not of its form).
	StarterCommentID string
}

// MaxLook is how many of the latest comments a look reads (design.md 6.5).
const MaxLook = 100

const threadRecentQuery = `query ThreadRecent($id: ID!, $n: Int!) {
  rateLimit { limit remaining resetAt cost }
  node(id: $id) { __typename ... on PullRequestReviewThread {
    isResolved viewerCanReply
    pullRequest { id state locked baseRefName }
    starter: comments(first: 1) { nodes { id author { __typename ... on User { id } } } }
    comments(last: $n) { nodes { id url body createdAt author { __typename login ... on User { id } }
      pullRequestReview { state } } } } }
}`

type recentComment struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Author    *Author   `json:"author"`
	// Review is the review a review thread's comment is of (nil for a pull request's).
	Review *struct {
		State string `json:"state"`
	} `json:"pullRequestReview"`
}

func (c *Client) posted(cs []recentComment) []PostedComment {
	out := make([]PostedComment, 0, len(cs))
	for _, x := range cs {
		if !ValidNodeID(x.ID) {
			continue
		}
		p := PostedComment{ID: x.ID, URL: x.URL, Body: c.clipBody(x.Body), CreatedAt: x.CreatedAt}
		if x.Review != nil && x.Review.State == "PENDING" {
			// In the viewer's pending review: not seen by others until it is submitted.
			p.State = "PENDING"
		}
		if x.Author != nil && x.Author.Typename == "User" && ValidNodeID(x.Author.ID) {
			p.AuthorID = x.Author.ID
		}
		out = append(out, p)
	}
	return out
}

// clipBody keeps a body as long as GitHub's longest (its end is where a marker is).
func (c *Client) clipBody(s string) string {
	if len(s) > 4*MaxBody {
		return ""
	}
	return s
}

// ThreadComments reads review thread id: its pull request, whether it is resolved and may
// be replied to, and its latest MaxLook comments. A thread GitHub has no more is Found
// false.
func (c *Client) ThreadComments(ctx context.Context, id string) (Recent, error) {
	if !ValidNodeID(id) {
		return Recent{}, fmt.Errorf("%w: a thread's id", ErrInvalid)
	}
	r, err := c.Query(ctx, threadRecentQuery, map[string]any{"id": id, "n": MaxLook})
	if err != nil {
		return Recent{}, err
	}
	var d struct {
		Node *struct {
			Typename       string `json:"__typename"`
			IsResolved     bool   `json:"isResolved"`
			ViewerCanReply bool   `json:"viewerCanReply"`
			PullRequest    *struct {
				ID     string `json:"id"`
				State  string `json:"state"`
				Locked bool   `json:"locked"`
				Base   string `json:"baseRefName"`
			} `json:"pullRequest"`
			Comments *struct {
				Nodes []recentComment `json:"nodes"`
			} `json:"comments"`
			Starter *struct {
				Nodes []struct {
					ID     string  `json:"id"`
					Author *Author `json:"author"`
				} `json:"nodes"`
			} `json:"starter"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return Recent{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := Recent{Date: r.Date}
	if d.Node == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return Recent{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil // gone
	}
	if d.Node.Typename != "PullRequestReviewThread" || d.Node.PullRequest == nil || d.Node.Comments == nil {
		return out, nil // not a review thread: there is no such thread
	}
	out.Found = true
	out.PullRequestID, out.State, out.Locked = d.Node.PullRequest.ID, d.Node.PullRequest.State, d.Node.PullRequest.Locked
	out.BaseBranch = baseName(d.Node.PullRequest.Base)
	out.Resolved, out.CanReply = d.Node.IsResolved, d.Node.ViewerCanReply
	out.Comments = c.posted(d.Node.Comments.Nodes)
	if s := d.Node.Starter; s != nil && len(s.Nodes) > 0 {
		if a := s.Nodes[0].Author; a != nil && a.Typename == "User" && ValidNodeID(a.ID) {
			out.StarterID = a.ID
		}
		if ValidNodeID(s.Nodes[0].ID) {
			out.StarterCommentID = s.Nodes[0].ID
		}
	}
	return out, nil
}

// baseName is a pull request's baseRefName as a look hands it on: "" when it is not of a
// ref's form (never shown nor given to git: only compared with the link's base, #367).
func baseName(s string) string {
	if !ValidRef(s) {
		return ""
	}
	return s
}

func notFound(errs []GraphQLError) bool {
	for _, e := range errs {
		if e.Type != "NOT_FOUND" {
			return false
		}
	}
	return true
}

const prRecentQuery = `query PRRecent($o: String!, $n: String!, $number: Int!, $k: Int!) {
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) { pullRequest(number: $number) { id state locked baseRefName
    comments(last: $k) { nodes { id url body createdAt author { __typename login ... on User { id } } } } } }
}`

// PRComments reads pull request number of owner/name: its id, state, and its latest
// MaxLook comments (of the conversation).
func (c *Client) PRComments(ctx context.Context, owner, name string, number int) (Recent, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return Recent{}, fmt.Errorf("%w: a pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, prRecentQuery, map[string]any{"o": owner, "n": name, "number": number, "k": MaxLook})
	if err != nil {
		return Recent{}, err
	}
	var d struct {
		Repo *struct {
			PR *struct {
				ID       string `json:"id"`
				State    string `json:"state"`
				Locked   bool   `json:"locked"`
				Base     string `json:"baseRefName"`
				Comments *struct {
					Nodes []recentComment `json:"nodes"`
				} `json:"comments"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return Recent{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := Recent{Date: r.Date}
	if d.Repo == nil || d.Repo.PR == nil || d.Repo.PR.Comments == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return Recent{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil
	}
	out.Found, out.CanReply = true, true
	out.PullRequestID, out.State, out.Locked = d.Repo.PR.ID, d.Repo.PR.State, d.Repo.PR.Locked
	out.BaseBranch = baseName(d.Repo.PR.Base)
	out.Comments = c.posted(d.Repo.PR.Comments.Nodes)
	return out, nil
}

const addThreadReplyMutation = `mutation AddThreadReply($t: ID!, $b: String!) {
  addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $t, body: $b}) {
    comment { id url createdAt pullRequestReview { state } }
  }
}`

const addPendingThreadReplyMutation = `mutation AddThreadReply($t: ID!, $b: String!, $r: ID!) {
  addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $t, body: $b, pullRequestReviewId: $r}) {
    comment { id url createdAt pullRequestReview { state } }
  }
}`

// AddThreadReply replies body to review thread id: at once, or, with reviewID (the viewer's
// pending review, openspec/changes/archive/2026-12-06-review-others design-pending.md 3 章), added to that
// review and not seen by others until it is submitted. Without reviewID, GitHub adds the
// reply to the viewer's pending review when there is one: State is then "PENDING" (the
// state of the review the reply went to, "" when GitHub did not give it).
func (c *Client) AddThreadReply(ctx context.Context, threadID, body, reviewID string) (PostedComment, error) {
	if !ValidNodeID(threadID) || body == "" || !ValidBody(body) || (reviewID != "" && !ValidNodeID(reviewID)) {
		return PostedComment{}, fmt.Errorf("%w: a reply", ErrInvalid)
	}
	q, vars := addThreadReplyMutation, map[string]any{"t": threadID, "b": body}
	if reviewID != "" {
		q, vars["r"] = addPendingThreadReplyMutation, reviewID
	}
	r, err := c.Query(ctx, q, vars)
	if err != nil {
		return PostedComment{}, createErr(err)
	}
	var d struct {
		Comment *recentComment `json:"comment"`
	}
	if err := mutationResult(r, "addPullRequestReviewThreadReply", &d); err != nil {
		return PostedComment{}, createErr(err)
	}
	if d.Comment == nil || !ValidNodeID(d.Comment.ID) {
		return PostedComment{}, &APIError{Status: http.StatusOK, Message: "the reply made is not of its form"}
	}
	state := ""
	if d.Comment.Review != nil && d.Comment.Review.State == "PENDING" {
		state = "PENDING"
	}
	return PostedComment{ID: d.Comment.ID, URL: d.Comment.URL, CreatedAt: d.Comment.CreatedAt, Body: body, Date: r.Date,
		State: state}, nil
}

const addCommentMutation = `mutation AddPRComment($s: ID!, $b: String!) {
  addComment(input: {subjectId: $s, body: $b}) {
    commentEdge { node { id url createdAt } }
  }
}`

// AddPRComment comments body on pull request prID.
func (c *Client) AddPRComment(ctx context.Context, prID, body string) (PostedComment, error) {
	if !ValidNodeID(prID) || body == "" || !ValidBody(body) {
		return PostedComment{}, fmt.Errorf("%w: a comment", ErrInvalid)
	}
	r, err := c.Query(ctx, addCommentMutation, map[string]any{"s": prID, "b": body})
	if err != nil {
		return PostedComment{}, createErr(err)
	}
	var d struct {
		Edge *struct {
			Node *recentComment `json:"node"`
		} `json:"commentEdge"`
	}
	if err := mutationResult(r, "addComment", &d); err != nil {
		return PostedComment{}, createErr(err)
	}
	if d.Edge == nil || d.Edge.Node == nil || !ValidNodeID(d.Edge.Node.ID) {
		return PostedComment{}, &APIError{Status: http.StatusOK, Message: "the comment made is not of its form"}
	}
	n := d.Edge.Node
	return PostedComment{ID: n.ID, URL: n.URL, CreatedAt: n.CreatedAt, Body: body, Date: r.Date}, nil
}

const resolveThreadMutation = `mutation ResolveThread($t: ID!) {
  resolveReviewThread(input: {threadId: $t}) { thread { id isResolved } }
}`

// ResolveThread resolves review thread id. Date is GitHub's time of the answer.
func (c *Client) ResolveThread(ctx context.Context, threadID string) (time.Time, error) {
	if !ValidNodeID(threadID) {
		return time.Time{}, fmt.Errorf("%w: a thread's id", ErrInvalid)
	}
	r, err := c.Query(ctx, resolveThreadMutation, map[string]any{"t": threadID})
	if err != nil {
		return time.Time{}, err
	}
	var d struct {
		Thread *struct {
			ID         string `json:"id"`
			IsResolved bool   `json:"isResolved"`
		} `json:"thread"`
	}
	if err := mutationResult(r, "resolveReviewThread", &d); err != nil {
		return time.Time{}, err
	}
	if d.Thread == nil || d.Thread.ID != threadID || !d.Thread.IsResolved {
		return time.Time{}, &APIError{Status: http.StatusOK, Message: "GitHub did not say it was resolved"}
	}
	return r.Date, nil
}

const requestReviewsMutation = `mutation RequestReviews($p: ID!, $u: [ID!]!, $t: [ID!]!) {
  requestReviews(input: {pullRequestId: $p, userIds: $u, teamIds: $t, union: true}) {
    pullRequest { id reviewRequests(first: 100) { totalCount nodes { requestedReviewer { __typename ... on User { id } ... on Team { id } } } } }
  }
}`

// MaxReviewers is how many users and teams one request asks.
const MaxReviewers = 50

// RequestResult is what GitHub answered a review request with.
type RequestResult struct {
	At time.Time
	// Missing are the node ids asked (users first, then teams, in the order given) that the
	// pull request's review requests in the answer do not list: GitHub took the request
	// without an error but dropped them (a user who is not a collaborator, or the pull
	// request's author). Nil when the answer lists every request (or lists only part of
	// them, so it cannot tell).
	Missing []string
}

// RequestReviews asks users and teams (node ids) to review pull request prID, keeping those
// asked already (union): 1 to MaxReviewers together.
func (c *Client) RequestReviews(ctx context.Context, prID string, users, teams []string) (RequestResult, error) {
	if !ValidNodeID(prID) || len(users)+len(teams) == 0 || len(users)+len(teams) > MaxReviewers {
		return RequestResult{}, fmt.Errorf("%w: a review request", ErrInvalid)
	}
	for _, id := range append(append([]string(nil), users...), teams...) {
		if !ValidNodeID(id) {
			return RequestResult{}, fmt.Errorf("%w: a reviewer's id", ErrInvalid)
		}
	}
	if users == nil {
		users = []string{}
	}
	if teams == nil {
		teams = []string{}
	}
	r, err := c.Query(ctx, requestReviewsMutation, map[string]any{"p": prID, "u": users, "t": teams})
	if err != nil {
		return RequestResult{}, err
	}
	var d struct {
		PR *struct {
			ID       string `json:"id"`
			Requests *struct {
				TotalCount int `json:"totalCount"`
				Nodes      []struct {
					Reviewer *struct {
						ID string `json:"id"`
					} `json:"requestedReviewer"`
				} `json:"nodes"`
			} `json:"reviewRequests"`
		} `json:"pullRequest"`
	}
	if err := mutationResult(r, "requestReviews", &d); err != nil {
		return RequestResult{}, err
	}
	if d.PR == nil || d.PR.ID != prID {
		return RequestResult{}, &APIError{Status: http.StatusOK, Message: "GitHub did not say it asked"}
	}
	res := RequestResult{At: r.Date}
	rq := d.PR.Requests
	if rq == nil {
		return RequestResult{}, &APIError{Status: http.StatusOK, Message: "GitHub did not say whom it asked"}
	}
	if rq.TotalCount > len(rq.Nodes) {
		return res, nil // only part of the list: it cannot tell who was dropped
	}
	listed := map[string]bool{}
	for _, n := range rq.Nodes {
		if n.Reviewer != nil && n.Reviewer.ID != "" {
			listed[n.Reviewer.ID] = true
		}
	}
	for _, id := range append(append([]string(nil), users...), teams...) {
		if !listed[id] {
			res.Missing = append(res.Missing, id)
		}
	}
	return res, nil
}

// IsAlreadyResolved reports whether err is GitHub refusing a resolve of a thread resolved
// already.
func IsAlreadyResolved(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status < 500 && strings.Contains(strings.ToLower(e.Message), "already resolved")
}
