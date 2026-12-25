package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// The viewer's pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 2・3 章):
// read with the pull request, read again before each operation stacked on it, made
// without an event (it stays pending), and its body. Only internal/ghsync calls the
// writing functions (archtest). What GitHub gives is not trusted: a pending review is the
// viewer's only when its author is the viewer, and its id is of a node id's form.

// PendingReview is the viewer's pending review as read.
type PendingReview struct {
	ID        string
	Body      string // GitHub's as it is (its end is where a marker is); "(too long)" when too long
	CommitOID string // "" when not of an oid's form
	Comments  int
	// CommentIDs are the node ids of its comments, when all of them were read (at most
	// MaxPendingCommentIDs, each of a node id's form); nil otherwise. A comment stacked
	// from here and not among them is not on this pending review (#43).
	CommentIDs []string
}

// MaxPendingCommentIDs is how many of a pending review's comment ids are read.
const MaxPendingCommentIDs = 100

const pendingReviewFields = `id body commit { oid } comments(first: 100) { totalCount nodes { id } } author { __typename login ... on User { id } }`

type pendingNode struct {
	ID     string `json:"id"`
	Body   string `json:"body"`
	Commit *struct {
		OID string `json:"oid"`
	} `json:"commit"`
	Comments *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []*struct {
			ID string `json:"id"`
		} `json:"nodes"`
	} `json:"comments"`
	Author *Author `json:"author"`
}

var oidForm = regexp.MustCompile(`^[0-9a-f]{40}$`)

// pendingOf is the viewer's pending review among nodes (GitHub returns the viewer's only;
// one by another author is taken as none).
func (c *Client) pendingOf(nodes []*pendingNode, viewerID string) *PendingReview {
	for _, n := range nodes {
		if n == nil || !ValidNodeID(n.ID) || viewerID == "" || n.Author == nil || n.Author.Typename != "User" ||
			n.Author.ID != viewerID {
			continue
		}
		p := &PendingReview{ID: n.ID, Body: n.Body}
		if c.clipBody(n.Body) != n.Body {
			// Too long to keep: still not empty (nothing is put over it), and no marker.
			p.Body = "(too long)"
		}
		if n.Commit != nil && oidForm.MatchString(n.Commit.OID) {
			p.CommitOID = n.Commit.OID
		}
		if n.Comments != nil && n.Comments.TotalCount > 0 {
			p.Comments = n.Comments.TotalCount
		}
		p.CommentIDs = pendingCommentIDs(n)
		return p
	}
	return nil
}

// pendingCommentIDs are n's comment ids when every one was read and is of a node id's
// form (nil otherwise: what is not known is not taken as missing).
func pendingCommentIDs(n *pendingNode) []string {
	if n.Comments == nil || n.Comments.TotalCount < 0 || n.Comments.TotalCount > MaxPendingCommentIDs ||
		len(n.Comments.Nodes) != n.Comments.TotalCount {
		return nil
	}
	out := make([]string, 0, len(n.Comments.Nodes))
	for _, c := range n.Comments.Nodes {
		if c == nil || !ValidNodeID(c.ID) {
			return nil
		}
		out = append(out, c.ID)
	}
	return out
}

// PendingRead is what a look at a pull request's pending review read: the pull request,
// the viewer's pending review and the bodies of the viewer's latest submitted reviews.
type PendingRead struct {
	Found         bool
	PullRequestID string
	State         string
	Locked        bool
	BaseBranch    string // the name of the pull request's base ("" when not of a ref's form; #367)
	ViewerID      string
	HeadOID       string // the pull request's head ("" when not of an oid's form)
	Pending       *PendingReview
	Submitted     []PostedComment // the viewer's, not pending, with their bodies
	Date          time.Time
}

// MaxLookReviews is how many of the latest reviews a look at a review body reads.
const MaxLookReviews = 50

const pendingQuery = `query PendingReview($o: String!, $n: String!, $number: Int!, $k: Int!) {
  viewer { id login }
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) { pullRequest(number: $number) { id state locked headRefOid baseRefName
    viewerPending: reviews(first: 1, states: [PENDING]) { nodes { ` + pendingReviewFields + ` } }
    reviews(last: $k) { nodes { id url body state submittedAt author { __typename login ... on User { id } } } } } }
}`

// ReadPending reads pull request number of owner/name's viewer's pending review, and the
// viewer's latest MaxLookReviews reviews (a look for a review body's marker).
func (c *Client) ReadPending(ctx context.Context, owner, name string, number int) (PendingRead, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return PendingRead{}, fmt.Errorf("%w: a pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, pendingQuery, map[string]any{"o": owner, "n": name, "number": number, "k": MaxLookReviews})
	if err != nil {
		return PendingRead{}, err
	}
	var d struct {
		Viewer *struct {
			ID string `json:"id"`
		} `json:"viewer"`
		Repo *struct {
			PR *struct {
				ID      string `json:"id"`
				State   string `json:"state"`
				Locked  bool   `json:"locked"`
				Head    string `json:"headRefOid"`
				Base    string `json:"baseRefName"`
				Pending *struct {
					Nodes []*pendingNode `json:"nodes"`
				} `json:"viewerPending"`
				Reviews *struct {
					Nodes []*struct {
						ID          string    `json:"id"`
						URL         string    `json:"url"`
						Body        string    `json:"body"`
						State       string    `json:"state"`
						SubmittedAt time.Time `json:"submittedAt"`
						Author      *Author   `json:"author"`
					} `json:"nodes"`
				} `json:"reviews"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return PendingRead{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := PendingRead{Date: r.Date}
	if d.Viewer == nil || !ValidNodeID(d.Viewer.ID) {
		return PendingRead{}, &APIError{Status: http.StatusOK, Message: "the viewer is not of its form"}
	}
	out.ViewerID = d.Viewer.ID
	if d.Repo == nil || d.Repo.PR == nil || d.Repo.PR.Pending == nil || d.Repo.PR.Reviews == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return PendingRead{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil
	}
	pr := d.Repo.PR
	out.Found, out.PullRequestID, out.State, out.Locked = true, pr.ID, pr.State, pr.Locked
	out.BaseBranch = baseName(pr.Base)
	if oidForm.MatchString(pr.Head) {
		out.HeadOID = pr.Head
	}
	out.Pending = c.pendingOf(pr.Pending.Nodes, out.ViewerID)
	for _, n := range pr.Reviews.Nodes {
		if n == nil || n.State == "PENDING" || !ValidNodeID(n.ID) || n.Author == nil || n.Author.Typename != "User" ||
			n.Author.ID != out.ViewerID {
			continue
		}
		out.Submitted = append(out.Submitted, PostedComment{ID: n.ID, URL: n.URL, Body: c.clipBody(n.Body), AuthorID: n.Author.ID,
			CreatedAt: n.SubmittedAt, State: n.State})
	}
	return out, nil
}

const addPendingReviewMutation = `mutation AddPendingReview($p: ID!, $c: GitObjectID!) {
  addPullRequestReview(input: {pullRequestId: $p, commitOID: $c}) { pullRequestReview { id state } }
}`

const addPendingReviewBodyMutation = `mutation AddPendingReview($p: ID!, $c: GitObjectID!, $b: String!) {
  addPullRequestReview(input: {pullRequestId: $p, commitOID: $c, body: $b}) { pullRequestReview { id state } }
}`

// AddPendingReview makes a review of pull request prID on commit oid without an event or
// threads, with body ("" none): it stays pending, the viewer's. It returns its id and
// GitHub's time. GitHub refuses to put a body on a pending review made without one ("Could
// not edit a review with a missing body."), so a body goes only as the review is made.
func (c *Client) AddPendingReview(ctx context.Context, prID, oid, body string) (string, time.Time, error) {
	if !ValidNodeID(prID) || !oidForm.MatchString(oid) || (body != "" && !ValidBody(body)) {
		return "", time.Time{}, fmt.Errorf("%w: a pending review", ErrInvalid)
	}
	q, vars := addPendingReviewMutation, map[string]any{"p": prID, "c": oid}
	if body != "" {
		q, vars["b"] = addPendingReviewBodyMutation, body
	}
	r, err := c.Query(ctx, q, vars)
	if err != nil {
		return "", time.Time{}, createErr(err)
	}
	var d struct {
		Review *struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"pullRequestReview"`
	}
	if err := mutationResult(r, "addPullRequestReview", &d); err != nil {
		return "", time.Time{}, createErr(err)
	}
	if d.Review == nil || !ValidNodeID(d.Review.ID) || d.Review.State != "PENDING" {
		return "", time.Time{}, &APIError{Status: http.StatusOK, Message: "the review made is not a pending one"}
	}
	return d.Review.ID, r.Date, nil
}

// IsPendingExists reports whether err is GitHub refusing a review because the viewer has a
// pending one already ("can only have one pending review per pull request").
func IsPendingExists(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status < 500 && strings.Contains(strings.ToLower(e.Message), "one pending review")
}
