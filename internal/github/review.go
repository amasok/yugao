package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Reading a pull request's reviews for the sync (openspec/changes/archive/2026-12-04-review-response design.md
// 2.2): the pull request's state, its review threads with their comments, its reviews and
// its comments, page by page, with every value passed in the variables. Reading only: no
// mutation is sent. The values are returned as GitHub gave them; the caller (ghsync's
// Importer) checks their form before anything is kept (2.3).

// The bounds of one reading (2.2, 2.3).
const (
	// MaxReviewQueries is the most queries one reading sends.
	MaxReviewQueries = 40
	// The first page sizes; halved (down to maxHalvings times) when an answer is too large.
	firstThreadPage  = 50
	firstCommentPage = 100
	maxHalvings      = 5
	// MaxReviewThreads and MaxThreadComments are the most read (the store keeps no more).
	MaxReviewThreads  = 2000
	MaxThreadComments = 500
)

// Author is who wrote something: GitHub's __typename (User, Bot, …), login and node id.
type Author struct {
	Typename string `json:"__typename"`
	Login    string `json:"login"`
	ID       string `json:"id"`
	// Slug is a Team's "<org>/<slug>" (combinedSlug), of a review request only.
	Slug string `json:"combinedSlug,omitempty"`
}

// ThreadComment is one comment of a review thread.
type ThreadComment struct {
	ID                string    `json:"id"`
	URL               string    `json:"url"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"createdAt"`
	LastEditedAt      time.Time `json:"lastEditedAt"`
	AuthorAssociation string    `json:"authorAssociation"`
	Author            *Author   `json:"author"`
	OriginalCommit    *struct {
		OID string `json:"oid"`
	} `json:"originalCommit"`
	PullRequestReview *struct {
		State string `json:"state"`
	} `json:"pullRequestReview"`
}

// OriginalCommitOID is the commit the comment was made on ("" when not given).
func (c ThreadComment) OriginalCommitOID() string {
	if c.OriginalCommit == nil {
		return ""
	}
	return c.OriginalCommit.OID
}

// Pending reports whether the comment belongs to a review its writer has not submitted.
func (c ThreadComment) Pending() bool {
	return c.PullRequestReview != nil && c.PullRequestReview.State == "PENDING"
}

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

// ReviewThread is one review thread with its comments.
type ReviewThread struct {
	ID                string          `json:"id"`
	IsResolved        bool            `json:"isResolved"`
	ResolvedBy        *Author         `json:"resolvedBy"` // who resolved it (its login only)
	IsOutdated        bool            `json:"isOutdated"`
	Path              string          `json:"path"`
	DiffSide          string          `json:"diffSide"`
	StartDiffSide     string          `json:"startDiffSide"`
	Line              *int            `json:"line"`
	StartLine         *int            `json:"startLine"`
	OriginalLine      *int            `json:"originalLine"`
	OriginalStartLine *int            `json:"originalStartLine"`
	SubjectType       string          `json:"subjectType"`
	ViewerCanReply    bool            `json:"viewerCanReply"`
	ViewerCanResolve  bool            `json:"viewerCanResolve"`
	Comments          []ThreadComment `json:"-"`
	// CommentsComplete: every comment of the thread was read.
	CommentsComplete bool `json:"-"`
}

// Review is one submitted review (its body is in the conversation).
type Review struct {
	ID                string    `json:"id"`
	URL               string    `json:"url"`
	Body              string    `json:"body"`
	State             string    `json:"state"`
	SubmittedAt       time.Time `json:"submittedAt"`
	AuthorAssociation string    `json:"authorAssociation"`
	Author            *Author   `json:"author"`
}

// IssueComment is one comment on the pull request.
type IssueComment struct {
	ID                string    `json:"id"`
	URL               string    `json:"url"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"createdAt"`
	LastEditedAt      time.Time `json:"lastEditedAt"`
	AuthorAssociation string    `json:"authorAssociation"`
	Author            *Author   `json:"author"`
}

// LatestReview is a reviewer's latest review.
type LatestReview struct {
	Author            *Author   `json:"author"`
	AuthorAssociation string    `json:"authorAssociation"`
	State             string    `json:"state"`
	SubmittedAt       time.Time `json:"submittedAt"`
}

// Check is one check of the head: a CheckRun's name, status and conclusion, or a
// StatusContext's context and state.
type Check struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Context    string `json:"context"`
	State      string `json:"state"`
}

// PRDetail is the pull request's state.
type PRDetail struct {
	ID               string
	Number           int
	URL              string
	State            string
	IsDraft          bool
	HeadRefName      string
	HeadRefOID       string
	BaseRefName      string
	HeadRepository   string // nameWithOwner ("" when the fork is gone)
	BaseRepository   string
	ReviewDecision   string
	Mergeable        string
	MergeStateStatus string
	// Stack is GitHub's stack the pull request is in (the zero value: none).
	Stack          PullStack
	ReviewRequests []Author // the Users asked to review
	TeamRequests   []Author // the Teams asked to review (ID and Slug; openspec/changes/archive/2026-12-05-request-reviewers 2.2)
	LatestReviews  []LatestReview
	ChecksState    string // the head's rollup state ("" when there are no checks)
	Checks         []Check
	// The values another person's pull request is reviewed with (openspec/changes/archive/2026-12-06-review-others
	// design-theirs.md 2 の 1). Title and Body are its author's: not trusted.
	// BaseRefOID is baseRefOid: the base's oid when the pull request was last pushed to,
	// not the base branch's head now (#191). BaseHeadOID is the base branch's head now
	// (baseRef's target; "" when the branch is gone).
	BaseRefOID        string
	BaseHeadOID       string
	Author            *Author // nil: a deleted account
	AuthorAssociation string
	ViewerDidAuthor   bool
	Title, Body       string
	ChangedFiles      int
	Additions         int
	Deletions         int
	Commits           int
	// MergeCommit is the commit the merge made on the base ("" when not merged).
	MergeCommit string
}

// PRReview is what one reading of a pull request gave.
type PRReview struct {
	Viewer                                                     Viewer
	MergeCommitAllowed, SquashMergeAllowed, RebaseMergeAllowed bool
	// OwnerType is the repository owner's __typename (User, Organization; "" not read).
	OwnerType string
	PR        PRDetail
	Threads   []ReviewThread
	Reviews   []Review
	Comments  []IssueComment
	// Pending is the viewer's pending review (nil: none; openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 2 章).
	Pending *PendingReview
	// Complete: everything was read (no bound was met).
	Complete bool
	// Queries is how many queries were sent.
	Queries int
	// Rate is the last answer's rate limit; Date is its time (GitHub's clock).
	Rate RateLimit
	Date time.Time
}

const pullRequestReviewQuery = `query PullRequestReview($owner: String!, $name: String!, $number: Int!, $threads: String, $comments: String,
  $reviews: String, $nThreads: Int!, $nComments: Int!) {
  viewer { id login databaseId }
  rateLimit { limit remaining resetAt cost }
  repository(owner: $owner, name: $name) {
    owner { __typename }
    mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed
    pullRequest(number: $number) {
      id number url state isDraft headRefName headRefOid baseRefName baseRefOid baseRef { target { oid } }
      author { __typename login } authorAssociation viewerDidAuthor title body
      changedFiles additions deletions commitCount: commits { totalCount }
      headRepository { nameWithOwner } baseRepository { nameWithOwner }
      reviewDecision mergeable mergeStateStatus mergeCommit { oid }
      ` + stackFields + `
      reviewRequests(first: 50) { nodes { requestedReviewer { __typename ... on User { id login } ... on Team { id combinedSlug } } } }
      latestReviews(first: 50) { nodes { author { __typename login ... on User { id } } authorAssociation state submittedAt } }
      commits(last: 1) { nodes { commit { oid statusCheckRollup { state
        contexts(first: 100) { nodes { __typename
          ... on CheckRun { name status conclusion }
          ... on StatusContext { context state } } } } } } }
      reviewThreads(first: $nThreads, after: $threads) { pageInfo { hasNextPage endCursor } nodes {
        id isResolved resolvedBy { login } isOutdated path diffSide startDiffSide line startLine originalLine originalStartLine
        subjectType viewerCanReply viewerCanResolve
        comments(first: $nComments) { pageInfo { hasNextPage endCursor } nodes {
          id url body createdAt lastEditedAt authorAssociation author { __typename login }
          originalCommit { oid } pullRequestReview { state } } } } }
      viewerPending: reviews(first: 1, states: [PENDING]) { nodes { ` + pendingReviewFields + ` } }
      reviews(first: $nComments, after: $reviews) { pageInfo { hasNextPage endCursor } nodes {
        id url body state submittedAt authorAssociation author { __typename login } } }
      comments(first: $nComments, after: $comments) { pageInfo { hasNextPage endCursor } nodes {
        id url body createdAt lastEditedAt authorAssociation author { __typename login } } }
    }
  }
}`

const threadCommentsQuery = `query ThreadComments($id: ID!, $after: String, $n: Int!) {
  rateLimit { limit remaining resetAt cost }
  node(id: $id) { ... on PullRequestReviewThread {
    comments(first: $n, after: $after) { pageInfo { hasNextPage endCursor } nodes {
      id url body createdAt lastEditedAt authorAssociation author { __typename login }
      originalCommit { oid } pullRequestReview { state } } } } }
}`

type prPage struct {
	Viewer *struct {
		ID         string `json:"id"`
		Login      string `json:"login"`
		DatabaseID any    `json:"databaseId"`
	} `json:"viewer"`
	Repo *struct {
		Owner *struct {
			Typename string `json:"__typename"`
		} `json:"owner"`
		MergeCommitAllowed bool `json:"mergeCommitAllowed"`
		SquashMergeAllowed bool `json:"squashMergeAllowed"`
		RebaseMergeAllowed bool `json:"rebaseMergeAllowed"`
		PR                 *struct {
			ID          string `json:"id"`
			Number      int    `json:"number"`
			URL         string `json:"url"`
			State       string `json:"state"`
			IsDraft     bool   `json:"isDraft"`
			HeadRefName string `json:"headRefName"`
			HeadRefOID  string `json:"headRefOid"`
			BaseRefName string `json:"baseRefName"`
			BaseRefOID  string `json:"baseRefOid"`
			BaseRef     *struct {
				Target *struct {
					OID string `json:"oid"`
				} `json:"target"`
			} `json:"baseRef"`
			MergeCommit *commitRef `json:"mergeCommit"`
			Author      *Author    `json:"author"`
			AuthorAssoc string     `json:"authorAssociation"`
			ViewerDid   bool       `json:"viewerDidAuthor"`
			Title       string     `json:"title"`
			Body        string     `json:"body"`
			Changed     int        `json:"changedFiles"`
			Additions   int        `json:"additions"`
			Deletions   int        `json:"deletions"`
			CommitCount struct {
				Total int `json:"totalCount"`
			} `json:"commitCount"`
			HeadRepo *struct {
				NameWithOwner string `json:"nameWithOwner"`
			} `json:"headRepository"`
			BaseRepo *struct {
				NameWithOwner string `json:"nameWithOwner"`
			} `json:"baseRepository"`
			ReviewDecision   string `json:"reviewDecision"`
			Mergeable        string `json:"mergeable"`
			MergeStateStatus string `json:"mergeStateStatus"`
			stackJSON
			ReviewRequests struct {
				Nodes []*struct {
					Reviewer *Author `json:"requestedReviewer"`
				} `json:"nodes"`
			} `json:"reviewRequests"`
			LatestReviews struct {
				Nodes []*LatestReview `json:"nodes"`
			} `json:"latestReviews"`
			Commits struct {
				Nodes []*struct {
					Commit *struct {
						OID    string `json:"oid"`
						Rollup *struct {
							State    string `json:"state"`
							Contexts struct {
								Nodes []*Check `json:"nodes"`
							} `json:"contexts"`
						} `json:"statusCheckRollup"`
					} `json:"commit"`
				} `json:"nodes"`
			} `json:"commits"`
			Threads struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []*struct {
					ReviewThread
					Comments struct {
						PageInfo pageInfo        `json:"pageInfo"`
						Nodes    []ThreadComment `json:"nodes"`
					} `json:"comments"`
				} `json:"nodes"`
			} `json:"reviewThreads"`
			Pending struct {
				Nodes []*pendingNode `json:"nodes"`
			} `json:"viewerPending"`
			Reviews struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []Review `json:"nodes"`
			} `json:"reviews"`
			Comments struct {
				PageInfo pageInfo       `json:"pageInfo"`
				Nodes    []IssueComment `json:"nodes"`
			} `json:"comments"`
		} `json:"pullRequest"`
	} `json:"repository"`
}

// ErrNoPullRequest is a pull request GitHub gave nothing for (not there, or not visible).
var ErrNoPullRequest = errors.New("github: the pull request was not found")

// reader is one reading's state: the queries sent and the page sizes.
type reader struct {
	c         *Client
	queries   int
	nThreads  int
	nComments int
	halvings  int
	rate      RateLimit
	date      time.Time
}

// errBudget is the reading's bound met: stop, keeping what was read.
var errBudget = errors.New("github: the reading's bound was met")

// query sends one query of the reading: a too large answer halves the page sizes and is
// asked again (up to maxHalvings times); vars is made again with the new sizes.
func (r *reader) query(ctx context.Context, q string, vars func() map[string]any) (Response, error) {
	for {
		if r.queries >= MaxReviewQueries {
			return Response{}, errBudget
		}
		r.queries++
		resp, err := r.c.Query(ctx, q, vars())
		if errors.Is(err, ErrTooLarge) {
			if r.halvings >= maxHalvings {
				return Response{}, errBudget
			}
			r.halvings++
			r.nThreads = max(r.nThreads/2, 1)
			r.nComments = max(r.nComments/2, 1)
			continue
		}
		if err != nil {
			return Response{}, err
		}
		if resp.Rate.Known {
			r.rate = resp.Rate
		}
		if !resp.Date.IsZero() {
			r.date = resp.Date
		}
		return resp, nil
	}
}

// PullRequestReview reads pull request number of owner/name for the sync: its state, its
// review threads with their comments, its reviews and its comments (2.2). It sends at most
// MaxReviewQueries queries; a bound met (that many queries, an answer too large even with
// the smallest pages, more threads or comments than the store keeps) ends the reading with
// what was read and Complete false. When the head moved while it read, it reads once more
// from the start.
func (c *Client) PullRequestReview(ctx context.Context, owner, name string, number int) (PRReview, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return PRReview{}, fmt.Errorf("%w: a pull request to read", ErrInvalid)
	}
	out, err := c.readReview(ctx, owner, name, number)
	if err != nil || !out.headMoved {
		return out.PRReview, err
	}
	again, err := c.readReview(ctx, owner, name, number)
	again.Queries += out.Queries
	if again.headMoved {
		again.Complete = false
	}
	return again.PRReview, err
}

type reviewReading struct {
	PRReview
	headMoved bool
}

// The results are named so that the deferred function fills in the answer returned.
func (c *Client) readReview(ctx context.Context, owner, name string, number int) (out reviewReading, err error) {
	r := &reader{c: c, nThreads: firstThreadPage, nComments: firstCommentPage}
	out.Complete = true
	var threads, comments, reviews *string
	first := true
	var headOID string
	defer func() { out.Queries, out.Rate, out.Date = r.queries, r.rate, r.date }()
	for {
		resp, err := r.query(ctx, pullRequestReviewQuery, func() map[string]any {
			return map[string]any{"owner": owner, "name": name, "number": number, "threads": threads, "comments": comments,
				"reviews": reviews, "nThreads": r.nThreads, "nComments": r.nComments}
		})
		if errors.Is(err, errBudget) && !first {
			out.Complete = false
			return out, nil
		}
		if err != nil {
			if errors.Is(err, errBudget) {
				return out, &APIError{Status: http.StatusOK, Message: "the pull request is too large to read"}
			}
			return out, err
		}
		var d prPage
		if err := json.Unmarshal(resp.Data, &d); err != nil {
			return out, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
		}
		if d.Repo == nil || d.Repo.PR == nil {
			if first {
				return out, ErrNoPullRequest
			}
			out.Complete = false
			return out, nil
		}
		pr := d.Repo.PR
		if first {
			first = false
			if d.Viewer != nil {
				out.Viewer = Viewer{ID: d.Viewer.ID, Login: d.Viewer.Login, DatabaseID: databaseID(d.Viewer.DatabaseID)}
			}
			out.MergeCommitAllowed, out.SquashMergeAllowed, out.RebaseMergeAllowed =
				d.Repo.MergeCommitAllowed, d.Repo.SquashMergeAllowed, d.Repo.RebaseMergeAllowed
			if d.Repo.Owner != nil {
				out.OwnerType = clip(d.Repo.Owner.Typename, 64)
			}
			out.PR = PRDetail{ID: pr.ID, Number: pr.Number, URL: pr.URL, State: pr.State, IsDraft: pr.IsDraft,
				HeadRefName: pr.HeadRefName, HeadRefOID: pr.HeadRefOID, BaseRefName: pr.BaseRefName,
				ReviewDecision: pr.ReviewDecision, Mergeable: pr.Mergeable, MergeStateStatus: pr.MergeStateStatus,
				BaseRefOID: pr.BaseRefOID, AuthorAssociation: pr.AuthorAssoc, ViewerDidAuthor: pr.ViewerDid,
				Title: pr.Title, Body: pr.Body, ChangedFiles: pr.Changed, Additions: pr.Additions, Deletions: pr.Deletions,
				Commits: pr.CommitCount.Total, MergeCommit: pr.MergeCommit.oid(), Stack: pr.pullStack()}
			if pr.BaseRef != nil && pr.BaseRef.Target != nil {
				out.PR.BaseHeadOID = pr.BaseRef.Target.OID
			}
			if pr.Author != nil {
				out.PR.Author = &Author{Typename: pr.Author.Typename, Login: pr.Author.Login}
			}
			if pr.HeadRepo != nil {
				out.PR.HeadRepository = pr.HeadRepo.NameWithOwner
			}
			if pr.BaseRepo != nil {
				out.PR.BaseRepository = pr.BaseRepo.NameWithOwner
			}
			for _, n := range pr.ReviewRequests.Nodes {
				switch {
				case n == nil || n.Reviewer == nil:
				case n.Reviewer.Typename == "User":
					out.PR.ReviewRequests = append(out.PR.ReviewRequests, *n.Reviewer)
				case n.Reviewer.Typename == "Team":
					out.PR.TeamRequests = append(out.PR.TeamRequests, *n.Reviewer)
				}
			}
			for _, n := range pr.LatestReviews.Nodes {
				if n != nil {
					out.PR.LatestReviews = append(out.PR.LatestReviews, *n)
				}
			}
			for _, n := range pr.Commits.Nodes {
				if n == nil || n.Commit == nil || n.Commit.Rollup == nil {
					continue
				}
				out.PR.ChecksState = n.Commit.Rollup.State
				for _, ch := range n.Commit.Rollup.Contexts.Nodes {
					if ch != nil {
						out.PR.Checks = append(out.PR.Checks, *ch)
					}
				}
			}
			headOID = pr.HeadRefOID
			out.Pending = c.pendingOf(pr.Pending.Nodes, out.Viewer.ID)
		} else if pr.HeadRefOID != headOID {
			out.headMoved = true
		}
		for _, n := range pr.Threads.Nodes {
			if n == nil {
				continue
			}
			if len(out.Threads) >= MaxReviewThreads {
				out.Complete = false
				break
			}
			th := n.ReviewThread
			th.Comments = n.Comments.Nodes
			th.CommentsComplete = !n.Comments.PageInfo.HasNextPage
			after := n.Comments.PageInfo.EndCursor
			for !th.CommentsComplete && len(th.Comments) < MaxThreadComments {
				more, info, err := r.threadComments(ctx, th.ID, after)
				if errors.Is(err, errBudget) {
					break
				}
				if err != nil {
					return out, err
				}
				th.Comments = append(th.Comments, more...)
				th.CommentsComplete, after = !info.HasNextPage, info.EndCursor
			}
			if len(th.Comments) > MaxThreadComments {
				th.Comments, th.CommentsComplete = th.Comments[:MaxThreadComments], false
			}
			if !th.CommentsComplete {
				out.Complete = false
			}
			out.Threads = append(out.Threads, th)
		}
		out.Reviews = append(out.Reviews, pr.Reviews.Nodes...)
		out.Comments = append(out.Comments, pr.Comments.Nodes...)
		more := false
		if info := pr.Threads.PageInfo; info.HasNextPage && len(out.Threads) < MaxReviewThreads {
			threads, more = new(info.EndCursor), true
		} else if info.HasNextPage {
			out.Complete = false
		}
		if info := pr.Reviews.PageInfo; info.HasNextPage {
			reviews, more = new(info.EndCursor), true
		}
		if info := pr.Comments.PageInfo; info.HasNextPage {
			comments, more = new(info.EndCursor), true
		}
		if !more {
			return out, nil
		}
		// A connection read to its end is asked from its end again: GitHub gives nothing
		// after it, so nothing is read twice.
		if !pr.Threads.PageInfo.HasNextPage && pr.Threads.PageInfo.EndCursor != "" {
			threads = new(pr.Threads.PageInfo.EndCursor)
		}
		if !pr.Reviews.PageInfo.HasNextPage && pr.Reviews.PageInfo.EndCursor != "" {
			reviews = new(pr.Reviews.PageInfo.EndCursor)
		}
		if !pr.Comments.PageInfo.HasNextPage && pr.Comments.PageInfo.EndCursor != "" {
			comments = new(pr.Comments.PageInfo.EndCursor)
		}
	}
}

// threadComments reads the comments of thread id after cursor after.
func (r *reader) threadComments(ctx context.Context, id, after string) ([]ThreadComment, pageInfo, error) {
	resp, err := r.query(ctx, threadCommentsQuery, func() map[string]any {
		return map[string]any{"id": id, "after": after, "n": r.nComments}
	})
	if err != nil {
		return nil, pageInfo{}, err
	}
	var d struct {
		Node *struct {
			Comments *struct {
				PageInfo pageInfo        `json:"pageInfo"`
				Nodes    []ThreadComment `json:"nodes"`
			} `json:"comments"`
		} `json:"node"`
	}
	if err := json.Unmarshal(resp.Data, &d); err != nil || d.Node == nil || d.Node.Comments == nil {
		return nil, pageInfo{}, errBudget // the thread is gone meanwhile: what was read stays, incomplete
	}
	return d.Node.Comments.Nodes, d.Node.Comments.PageInfo, nil
}

// OpenPullRequest is one open pull request of a repository (the TUI's N, design.md 2.5).
type OpenPullRequest struct {
	ID          string
	Number      int
	URL         string
	Title       string
	Head, Base  string
	Cross       bool // from a fork's branch
	AuthorID    string
	AuthorLogin string
	Stack       PullStack // GitHub's stack it is in (the zero value: none)
}

// OpenPullRequests are the open pull requests of a repository and the viewer.
type OpenPullRequests struct {
	Viewer Viewer
	Pulls  []OpenPullRequest
	Date   time.Time
}

const openPullRequestsQuery = `query OpenPullRequests($o: String!, $n: String!) {
  viewer { id login }
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) {
    pullRequests(states: [OPEN], first: 50, orderBy: {field: CREATED_AT, direction: DESC}) {
      nodes { id number url title headRefName baseRefName isCrossRepository author { login ... on User { id } } ` + stackFields + ` }
    }
  }
}`

// OpenPullRequests reads the newest 50 open pull requests of owner/name, with the viewer.
// The values are as GitHub gave them, the title terminal-safe; their form is the caller's
// to check.
func (c *Client) OpenPullRequests(ctx context.Context, owner, name string) (OpenPullRequests, error) {
	if !ValidRepo(owner, name) {
		return OpenPullRequests{}, fmt.Errorf("%w: a repository to read", ErrInvalid)
	}
	r, err := c.Query(ctx, openPullRequestsQuery, map[string]any{"o": owner, "n": name})
	if err != nil {
		return OpenPullRequests{}, err
	}
	v, err := viewerOf(r)
	if err != nil {
		return OpenPullRequests{}, err
	}
	var d struct {
		Repo *struct {
			PRs *struct {
				Nodes []*struct {
					ID     string `json:"id"`
					Number int    `json:"number"`
					URL    string `json:"url"`
					Title  string `json:"title"`
					Head   string `json:"headRefName"`
					Base   string `json:"baseRefName"`
					Cross  bool   `json:"isCrossRepository"`
					Author *struct {
						ID    string `json:"id"`
						Login string `json:"login"`
					} `json:"author"`
					stackJSON
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || d.Repo == nil || d.Repo.PRs == nil {
		return OpenPullRequests{}, &APIError{Status: http.StatusOK, Message: "the repository's pull requests are not in the answer"}
	}
	out := OpenPullRequests{Viewer: v, Date: r.Date}
	for _, n := range d.Repo.PRs.Nodes {
		if n == nil {
			continue
		}
		p := OpenPullRequest{ID: n.ID, Number: n.Number, URL: n.URL, Title: n.Title, Head: n.Head, Base: n.Base, Cross: n.Cross,
			Stack: n.pullStack()}
		if n.Author != nil {
			p.AuthorID, p.AuthorLogin = n.Author.ID, n.Author.Login
		}
		out.Pulls = append(out.Pulls, p)
	}
	return out, nil
}
