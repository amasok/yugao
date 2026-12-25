package fakegithub

import (
	"fmt"
	"slices"
	"time"
)

// The viewer's pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 2・3 章):
// PullRequestReview and PendingReview read it, AddPendingReview makes it, with a body or
// none (refused when there is one already, as GitHub does: one per user and pull request),
// AddThreadReply with its id (or without one, while the viewer has it, as GitHub does) adds
// a comment to it (ReviewState PENDING, seen by the viewer only), and UpdateReviewBody
// writes its body (refused, as GitHub does, when it was made without one). SubmitPending
// and DeletePending do what the user does in the browser.

// Pending is a pending review. Author is the viewer's login by default (a test may give
// another's, which GitHub would not).
type Pending struct {
	ID     string
	Body   string
	Commit string // the head's by default
	Author string
}

// SetPending gives pull request number the pending review pr (nil: none).
func (p *Pulls) SetPending(number int, pr *Pending) {
	p.EditReview(number, func(r *ReviewData) {
		if pr != nil {
			c := *pr
			if c.ID == "" {
				p.seq++
				c.ID = fmt.Sprintf("PRR_%d", p.seq)
			}
			r.Pending = &c
			return
		}
		r.Pending = nil
	})
}

// PendingOf is a copy of pull request number's pending review (nil: none).
func (p *Pulls) PendingOf(number int) *Pending {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.reviews[number]; r != nil && r.Pending != nil {
		c := *r.Pending
		return &c
	}
	return nil
}

// SubmitPending submits pull request number's pending review as a comment: its comments
// are seen by everyone, its body (if any) is a review.
func (p *Pulls) SubmitPending(number int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.reviews[number]
	if r == nil || r.Pending == nil {
		return
	}
	for i := range r.Threads {
		for j := range r.Threads[i].Comments {
			if c := &r.Threads[i].Comments[j]; c.ReviewState == "PENDING" {
				c.ReviewState = "COMMENTED"
			}
		}
	}
	p.now = p.now.Add(time.Minute)
	if r.Pending.Body != "" {
		r.Reviews = append(r.Reviews, Review{ID: r.Pending.ID, URL: fmt.Sprintf("https://github.com/%s/%s/pull/%d#pullrequestreview-1",
			p.owner, p.name, number), Body: r.Pending.Body, State: "COMMENTED", Author: or(r.Pending.Author, p.viewerLogin),
			Association: "OWNER", SubmittedAt: p.now})
	}
	r.Pending = nil
}

// DeletePending deletes pull request number's pending review and its comments.
func (p *Pulls) DeletePending(number int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.reviews[number]
	if r == nil {
		return
	}
	for i := range r.Threads {
		r.Threads[i].Comments = slices.DeleteFunc(r.Threads[i].Comments, func(c Comment) bool { return c.ReviewState == "PENDING" })
	}
	r.Pending = nil
}

func (p *Pulls) pendingCount(r *ReviewData) int {
	n := 0
	for _, t := range r.Threads {
		for _, c := range t.Comments {
			if c.ReviewState == "PENDING" {
				n++
			}
		}
	}
	return n
}

func (p *Pulls) pendingNodes(r *ReviewData) []any {
	if r.Pending == nil {
		return []any{}
	}
	ids := []any{}
	for _, t := range r.Threads {
		for _, c := range t.Comments {
			if c.ReviewState == "PENDING" && len(ids) < 100 {
				ids = append(ids, map[string]any{"id": c.ID})
			}
		}
	}
	return []any{map[string]any{"id": r.Pending.ID, "body": r.Pending.Body,
		"commit":   map[string]any{"oid": or(r.Pending.Commit, r.HeadOID)},
		"comments": map[string]any{"totalCount": p.pendingCount(r), "nodes": ids},
		"author":   authorOf(or(r.Pending.Author, p.viewerLogin), "User")}}
}

// pendingFor finds the pending review id: its pull request's number and data.
func (p *Pulls) pendingFor(id string) (int, *ReviewData) {
	for n, r := range p.reviews {
		if r.Pending != nil && r.Pending.ID == id {
			return n, r
		}
	}
	return 0, nil
}

func (p *Pulls) servePending(s *Server) {
	s.funcs["PendingReview"] = p.pendingReview
	s.funcs["AddPendingReview"] = p.addPendingReview
	s.funcs["UpdateReviewBody"] = p.updateReviewBody
}

func (p *Pulls) pendingReview(q Query) answer {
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
	var reviews []any
	for _, v := range r.Reviews {
		reviews = append(reviews, map[string]any{"id": v.ID, "url": v.URL, "body": v.Body, "state": or(v.State, "COMMENTED"),
			"submittedAt": timeOrNil(v.SubmittedAt), "author": authorOf(v.Author, v.AuthorType)})
	}
	if r.Pending != nil { // GitHub lists the viewer's pending review among the reviews too
		reviews = append(reviews, map[string]any{"id": r.Pending.ID, "url": pr.URL, "body": r.Pending.Body, "state": "PENDING",
			"submittedAt": nil, "author": authorOf(or(r.Pending.Author, p.viewerLogin), "User")})
	}
	if k := intVar(q, "k", 50); len(reviews) > k {
		reviews = reviews[len(reviews)-k:]
	}
	return p.data(map[string]any{"repository": map[string]any{"pullRequest": map[string]any{"id": pr.ID, "state": pr.State,
		"locked": p.locked[n], "headRefOid": r.HeadOID, "baseRefName": p.baseOf(pr), "viewerPending": map[string]any{"nodes": p.pendingNodes(r)},
		"reviews": map[string]any{"nodes": nonNil(reviews)}}}})
}

func (p *Pulls) addPendingReview(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, oid, body := str(q, "p"), str(q, "c"), str(q, "b")
	p.writes = append(p.writes, Write{Op: "AddPendingReview", Target: id, Body: oid})
	var pr *PR
	for i := range p.prs {
		if p.prs[i].ID == id {
			pr = &p.prs[i]
		}
	}
	if pr == nil {
		return p.refuse("addPullRequestReview", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
		p.reviews[pr.Number] = r
	}
	if r.Pending != nil {
		return p.refuse("addPullRequestReview", "UNPROCESSABLE", "User can only have one pending review per pull request")
	}
	p.seq++
	r.Pending = &Pending{ID: fmt.Sprintf("PRR_%d", p.seq), Commit: oid, Body: body}
	return p.data(map[string]any{"addPullRequestReview": map[string]any{"pullRequestReview": map[string]any{
		"id": r.Pending.ID, "state": "PENDING"}}})
}

func (p *Pulls) updateReviewBody(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, body := str(q, "r"), str(q, "b")
	p.writes = append(p.writes, Write{Op: "UpdateReviewBody", Target: id, Body: body})
	_, r := p.pendingFor(id)
	switch {
	case r == nil:
		return p.refuse("updatePullRequestReview", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case r.Pending.Body == "":
		// As GitHub: a pending review made without a body takes none afterwards.
		return p.refuse("updatePullRequestReview", "VALIDATION", "Could not edit a review with a missing body.")
	}
	r.Pending.Body = body
	return p.data(map[string]any{"updatePullRequestReview": map[string]any{"pullRequestReview": map[string]any{"id": id}}})
}
