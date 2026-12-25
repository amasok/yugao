package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// The review of another person's pull request (openspec/changes/archive/2026-12-06-review-others design-review.md
// 3.2・3.3): made and submitted at once with its line comments, or a line comment added to
// the viewer's pending review; and the read a line comment is looked for with before it is
// sent (design.md 3.3). Only internal/ghsync calls the writing functions (archtest).

// DraftThread is one line comment of a review as it is sent.
type DraftThread struct {
	Path      string
	Side      string // LEFT or RIGHT
	StartLine int    // 0: one line
	Line      int
	Body      string
}

// MaxSubmitThreads is the most line comments one review is sent with.
const MaxSubmitThreads = 50

func validThread(t DraftThread) bool {
	return t.Path != "" && len(t.Path) <= 4096 && t.Line >= 1 && (t.Side == "LEFT" || t.Side == "RIGHT") &&
		t.StartLine >= 0 && (t.StartLine == 0 || t.StartLine < t.Line) && t.Body != "" && ValidBody(t.Body)
}

func threadInput(t DraftThread) map[string]any {
	in := map[string]any{"path": t.Path, "line": t.Line, "side": t.Side, "body": t.Body}
	if t.StartLine > 0 {
		in["startLine"], in["startSide"] = t.StartLine, t.Side
	}
	return in
}

// SubmittedReview is a review made by SubmitReview.
type SubmittedReview struct {
	ID    string
	URL   string
	State string
	Date  time.Time
}

const submitReviewMutation = `mutation SubmitReview($p: ID!, $c: GitObjectID!, $e: PullRequestReviewEvent!, $b: String!,
  $t: [DraftPullRequestReviewThread]) {
  addPullRequestReview(input: {pullRequestId: $p, commitOID: $c, event: $e, body: $b, threads: $t}) {
    pullRequestReview { id url state }
  }
}`

// SubmitReview makes and submits a review of pull request prID on commit oid at once
// (ADR 0103): event (COMMENT, APPROVE, REQUEST_CHANGES), body and its line comments.
func (c *Client) SubmitReview(ctx context.Context, prID, oid, event, body string, threads []DraftThread) (SubmittedReview, error) {
	if !ValidNodeID(prID) || !oidForm.MatchString(oid) || (event != "COMMENT" && event != "APPROVE" && event != "REQUEST_CHANGES") ||
		body == "" || !ValidBody(body) || len(threads) > MaxSubmitThreads {
		return SubmittedReview{}, fmt.Errorf("%w: a review", ErrInvalid)
	}
	ts := make([]map[string]any, 0, len(threads))
	for _, t := range threads {
		if !validThread(t) {
			return SubmittedReview{}, fmt.Errorf("%w: a review's line comment", ErrInvalid)
		}
		ts = append(ts, threadInput(t))
	}
	r, err := c.Query(ctx, submitReviewMutation, map[string]any{"p": prID, "c": oid, "e": event, "b": body, "t": ts})
	if err != nil {
		return SubmittedReview{}, createErr(err)
	}
	var d struct {
		Review *struct {
			ID    string `json:"id"`
			URL   string `json:"url"`
			State string `json:"state"`
		} `json:"pullRequestReview"`
	}
	if err := mutationResult(r, "addPullRequestReview", &d); err != nil {
		return SubmittedReview{}, createErr(err)
	}
	if d.Review == nil || !ValidNodeID(d.Review.ID) {
		return SubmittedReview{}, &APIError{Status: http.StatusOK, Message: "the review made is not of its form"}
	}
	return SubmittedReview{ID: d.Review.ID, URL: d.Review.URL, State: d.Review.State, Date: r.Date}, nil
}

const addReviewThreadMutation = `mutation AddReviewThread($r: ID!, $path: String!, $line: Int!, $side: DiffSide!, $b: String!,
  $sl: Int, $ss: DiffSide) {
  addPullRequestReviewThread(input: {pullRequestReviewId: $r, path: $path, line: $line, side: $side, body: $b,
    startLine: $sl, startSide: $ss}) {
    thread { id comments(first: 1) { nodes { id url createdAt } } }
  }
}`

// AddReviewThread adds line comment t to review reviewID (the viewer's pending review): it
// stays unseen by others until the review is submitted.
func (c *Client) AddReviewThread(ctx context.Context, reviewID string, t DraftThread) (PostedComment, error) {
	if !ValidNodeID(reviewID) || !validThread(t) {
		return PostedComment{}, fmt.Errorf("%w: a line comment", ErrInvalid)
	}
	vars := map[string]any{"r": reviewID, "path": t.Path, "line": t.Line, "side": t.Side, "b": t.Body}
	if t.StartLine > 0 {
		vars["sl"], vars["ss"] = t.StartLine, t.Side
	}
	r, err := c.Query(ctx, addReviewThreadMutation, vars)
	if err != nil {
		return PostedComment{}, createErr(err)
	}
	var d struct {
		Thread *struct {
			ID       string `json:"id"`
			Comments *struct {
				Nodes []recentComment `json:"nodes"`
			} `json:"comments"`
		} `json:"thread"`
	}
	if err := mutationResult(r, "addPullRequestReviewThread", &d); err != nil {
		return PostedComment{}, createErr(err)
	}
	if d.Thread == nil || !ValidNodeID(d.Thread.ID) || d.Thread.Comments == nil || len(d.Thread.Comments.Nodes) == 0 ||
		!ValidNodeID(d.Thread.Comments.Nodes[0].ID) {
		return PostedComment{}, &APIError{Status: http.StatusOK, Message: "the line comment made is not of its form"}
	}
	n := d.Thread.Comments.Nodes[0]
	return PostedComment{ID: n.ID, URL: n.URL, CreatedAt: n.CreatedAt, Body: t.Body, Date: r.Date}, nil
}

// ThreadMarks is what a look for a line comment read: the pull request and the viewer's
// pending review (as ReadPending), and the first comments of the pull request's latest
// review threads and the comments of the viewer's pending review.
type ThreadMarks struct {
	PendingRead
	Comments []PostedComment // the viewer's only
}

// MaxLookThreads is how many of the latest review threads a look for a line comment reads.
const MaxLookThreads = 100

const threadMarksQuery = `query ThreadMarks($o: String!, $n: String!, $number: Int!, $k: Int!) {
  viewer { id login }
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) { pullRequest(number: $number) { id state locked headRefOid baseRefName
    viewerPending: reviews(first: 1, states: [PENDING]) { nodes { ` + pendingReviewFields + `
      pendingComments: comments(last: $k) { nodes { id url body createdAt author { __typename login ... on User { id } } } } } }
    reviewThreads(last: $k) { nodes { comments(first: 1) { nodes { id url body createdAt author { __typename login ... on User { id } } } } } } } }
}`

// ReadThreadMarks reads pull request number of owner/name for a look for a line comment
// (design.md 3.3): the viewer's comments that began its latest MaxLookThreads review
// threads, and those of the viewer's pending review (submitted or not).
func (c *Client) ReadThreadMarks(ctx context.Context, owner, name string, number int) (ThreadMarks, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return ThreadMarks{}, fmt.Errorf("%w: a pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, threadMarksQuery, map[string]any{"o": owner, "n": name, "number": number, "k": MaxLookThreads})
	if err != nil {
		return ThreadMarks{}, err
	}
	type pendingWith struct {
		pendingNode
		PendingComments *struct {
			Nodes []recentComment `json:"nodes"`
		} `json:"pendingComments"`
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
					Nodes []*pendingWith `json:"nodes"`
				} `json:"viewerPending"`
				Threads *struct {
					Nodes []*struct {
						Comments *struct {
							Nodes []recentComment `json:"nodes"`
						} `json:"comments"`
					} `json:"nodes"`
				} `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return ThreadMarks{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	var out ThreadMarks
	out.Date = r.Date
	if d.Viewer == nil || !ValidNodeID(d.Viewer.ID) {
		return ThreadMarks{}, &APIError{Status: http.StatusOK, Message: "the viewer is not of its form"}
	}
	out.ViewerID = d.Viewer.ID
	if d.Repo == nil || d.Repo.PR == nil || d.Repo.PR.Pending == nil || d.Repo.PR.Threads == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return ThreadMarks{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil
	}
	pr := d.Repo.PR
	out.Found, out.PullRequestID, out.State, out.Locked = true, pr.ID, pr.State, pr.Locked
	out.BaseBranch = baseName(pr.Base)
	if oidForm.MatchString(pr.Head) {
		out.HeadOID = pr.Head
	}
	var nodes []*pendingNode
	for _, n := range pr.Pending.Nodes {
		if n != nil {
			nodes = append(nodes, &n.pendingNode)
		}
	}
	out.Pending = c.pendingOf(nodes, out.ViewerID)
	var cs []recentComment
	pendingIDs := map[string]bool{}
	for _, n := range pr.Pending.Nodes {
		if n != nil && out.Pending != nil && n.ID == out.Pending.ID && n.PendingComments != nil {
			cs = append(cs, n.PendingComments.Nodes...)
			for _, x := range n.PendingComments.Nodes {
				pendingIDs[x.ID] = true
			}
		}
	}
	for _, t := range pr.Threads.Nodes {
		if t != nil && t.Comments != nil {
			cs = append(cs, t.Comments.Nodes...)
		}
	}
	for _, p := range c.posted(cs) {
		// The pending review's comments are not submitted: marked so (design.md 3.3).
		if pendingIDs[p.ID] {
			p.State = "PENDING"
		}
		if p.AuthorID == out.ViewerID {
			out.Comments = append(out.Comments, p)
		}
	}
	return out, nil
}
