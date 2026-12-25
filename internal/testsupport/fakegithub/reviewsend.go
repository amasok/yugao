package fakegithub

import (
	"fmt"
	"strings"
	"time"
)

// The review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md 3 章): SubmitReview makes and submits a review with its line comments at
// once (refused when the viewer has a pending review, as GitHub does), AddReviewThread adds
// a line comment to the viewer's pending review (a thread whose comment is PENDING), and
// ThreadMarks reads the viewer's comments a look for a line comment searches.

// ReviewThreadWrite is one line comment a write sent.
type ReviewThreadWrite struct {
	Path      string
	Side      string
	StartLine int
	Line      int
	Body      string
}

// ReviewWrite is what SubmitReview or AddReviewThread was asked: the pull request's (or the
// pending review's) id, the commit, the event, the body and the line comments.
type ReviewWrite struct {
	Op      string // SubmitReview or AddReviewThread
	Target  string
	Commit  string
	Event   string
	Body    string
	Threads []ReviewThreadWrite
}

// ReviewWrites are the review writes asked so far, in order.
func (p *Pulls) ReviewWrites() []ReviewWrite {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]ReviewWrite(nil), p.reviewWrites...)
}

func (p *Pulls) serveReviewSend(s *Server) {
	s.funcs["SubmitReview"] = p.submitReview
	s.funcs["AddReviewThread"] = p.addReviewThread
	s.funcs["ThreadMarks"] = p.threadMarks
}

func threadOf(v any) ReviewThreadWrite {
	m, _ := v.(map[string]any)
	t := ReviewThreadWrite{}
	t.Path, _ = m["path"].(string)
	t.Side, _ = m["side"].(string)
	t.Body, _ = m["body"].(string)
	if f, ok := m["line"].(float64); ok {
		t.Line = int(f)
	}
	if f, ok := m["startLine"].(float64); ok {
		t.StartLine = int(f)
	}
	return t
}

func (p *Pulls) reviewData(n int) *ReviewData {
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[n]
	if r == nil {
		r = &ReviewData{}
		p.reviews[n] = r
	}
	return r
}

// newThread is a line comment made on pull request pr as thread t, its comment in a review
// of state st.
func (p *Pulls) newThread(pr *PR, t ReviewThreadWrite, st string) Thread {
	c := p.made(pr.URL+"#discussion_r%d", "PRRC", t.Body)
	c.ReviewState = st
	p.seq++
	side := t.Side
	if side == "" {
		side = "RIGHT"
	}
	return Thread{ID: fmt.Sprintf("PRRT_%d", p.seq), Path: t.Path, Side: side, StartSide: side, Line: t.Line, StartLine: t.StartLine,
		OriginalLine: t.Line, OriginalStartLine: t.StartLine, Subject: "LINE", Comments: []Comment{c}}
}

func eventState(e string) string {
	switch e {
	case "APPROVE":
		return "APPROVED"
	case "REQUEST_CHANGES":
		return "CHANGES_REQUESTED"
	}
	return "COMMENTED"
}

func (p *Pulls) submitReview(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	w := ReviewWrite{Op: "SubmitReview", Target: str(q, "p"), Commit: str(q, "c"), Event: str(q, "e"), Body: str(q, "b")}
	ts, _ := q.Variables["t"].([]any)
	for _, v := range ts {
		w.Threads = append(w.Threads, threadOf(v))
	}
	p.reviewWrites = append(p.reviewWrites, w)
	p.writes = append(p.writes, Write{Op: "SubmitReview", Target: w.Target, Body: w.Body})
	pr := p.prByID(w.Target)
	if pr == nil {
		return p.refuse("addPullRequestReview", "NOT_FOUND", "Could not resolve to a node with the global id of '"+w.Target+"'.")
	}
	r := p.reviewData(pr.Number)
	switch {
	case r.Pending != nil:
		return p.refuse("addPullRequestReview", "UNPROCESSABLE", "User can only have one pending review per pull request")
	case r.HeadOID != "" && w.Commit != r.HeadOID:
		return p.refuse("addPullRequestReview", "UNPROCESSABLE", "commit_id is not part of the pull request")
	case w.Event != "APPROVE" && strings.TrimSpace(w.Body) == "" && len(w.Threads) == 0:
		// A comment or a request for changes needs a body or a line comment (#41).
		return p.refuse("addPullRequestReview", "UNPROCESSABLE", "Review body is required")
	}
	for _, t := range w.Threads {
		r.Threads = append(r.Threads, p.newThread(pr, t, eventState(w.Event)))
	}
	p.seq++
	p.now = p.now.Add(time.Minute)
	v := Review{ID: fmt.Sprintf("PRR_%d", p.seq), URL: fmt.Sprintf("%s#pullrequestreview-%d", pr.URL, p.seq), Body: w.Body,
		State: eventState(w.Event), Author: p.viewerLogin, Association: "OWNER", SubmittedAt: p.now}
	r.Reviews = append(r.Reviews, v)
	return p.data(map[string]any{"addPullRequestReview": map[string]any{"pullRequestReview": map[string]any{
		"id": v.ID, "url": v.URL, "state": v.State}}})
}

func (p *Pulls) addReviewThread(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	t := ReviewThreadWrite{Path: str(q, "path"), Side: str(q, "side"), Body: str(q, "b"), Line: intVar(q, "line", 0),
		StartLine: intVar(q, "sl", 0)}
	id := str(q, "r")
	p.reviewWrites = append(p.reviewWrites, ReviewWrite{Op: "AddReviewThread", Target: id, Threads: []ReviewThreadWrite{t}})
	p.writes = append(p.writes, Write{Op: "AddReviewThread", Target: id, Body: t.Body, Review: id})
	n, r := p.pendingFor(id)
	pr := p.pr(n)
	if r == nil || pr == nil {
		return p.refuse("addPullRequestReviewThread", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	th := p.newThread(pr, t, "PENDING")
	r.Threads = append(r.Threads, th)
	c := th.Comments[0]
	return p.data(map[string]any{"addPullRequestReviewThread": map[string]any{"thread": map[string]any{"id": th.ID,
		"comments": map[string]any{"nodes": []any{map[string]any{"id": c.ID, "url": c.URL,
			"createdAt": c.CreatedAt.UTC().Format(time.RFC3339)}}}}}})
}

func (p *Pulls) threadMarks(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	n := intVar(q, "number", 0)
	pr := p.pr(n)
	if pr == nil {
		return p.data(map[string]any{"repository": map[string]any{"pullRequest": nil}})
	}
	r := p.reviews[n]
	if r == nil {
		r = &ReviewData{}
	}
	comment := func(c Comment) any {
		return map[string]any{"id": c.ID, "url": c.URL, "body": c.Body, "createdAt": c.CreatedAt.UTC().Format(time.RFC3339),
			"author": authorOf(c.Author, c.AuthorType)}
	}
	var pendingComments, threads []any
	for _, t := range r.Threads {
		var first []any
		if len(t.Comments) > 0 {
			first = []any{comment(t.Comments[0])}
		}
		threads = append(threads, map[string]any{"comments": map[string]any{"nodes": nonNil(first)}})
		for _, c := range t.Comments {
			if c.ReviewState == "PENDING" {
				pendingComments = append(pendingComments, comment(c))
			}
		}
	}
	if k := intVar(q, "k", 100); len(threads) > k {
		threads = threads[len(threads)-k:]
	}
	nodes := p.pendingNodes(r)
	if len(nodes) == 1 {
		nodes[0].(map[string]any)["pendingComments"] = map[string]any{"nodes": nonNil(pendingComments)}
	}
	return p.data(map[string]any{"repository": map[string]any{"pullRequest": map[string]any{"id": pr.ID, "state": pr.State,
		"locked": p.locked[n], "headRefOid": r.HeadOID, "baseRefName": p.baseOf(pr), "viewerPending": map[string]any{"nodes": nodes},
		"reviewThreads": map[string]any{"nodes": nonNil(threads)}}}})
}
