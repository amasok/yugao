package fakegithub

import (
	"fmt"
	"time"
)

// Responding to a review (openspec/changes/archive/2026-12-04-review-response design.md 6 章): the replies,
// the comments on the pull request, the resolves and the review requests change the
// reviews' state, and ThreadRecent and PRRecent read it. Locked makes a pull request
// refuse replies and comments; CannotReply a thread.

// Write is one of the writes the fake took (a reply, a comment, a resolve, a request).
type Write struct {
	Op     string // AddThreadReply, AddPRComment, ResolveThread, RequestReviews
	Target string // the thread's or the pull request's node id
	Body   string
	Users  []string
}

// Writes are the writes received so far (refused ones too), in order.
func (p *Pulls) Writes() []Write {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Write(nil), p.writes...)
}

// Lock locks pull request number (no reply or comment may be made) or opens it again.
func (p *Pulls) Lock(number int, locked bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.locked == nil {
		p.locked = map[int]bool{}
	}
	p.locked[number] = locked
}

func (p *Pulls) serveRespond(s *Server) {
	s.funcs["ThreadRecent"] = p.threadRecent
	s.funcs["PRRecent"] = p.prRecent
	s.funcs["AddThreadReply"] = p.addThreadReply
	s.funcs["AddPRComment"] = p.addPRComment
	s.funcs["ResolveThread"] = p.resolveThread
	s.funcs["RequestReviews"] = p.requestReviews
}

// thread finds review thread id: its pull request's number and the thread.
func (p *Pulls) thread(id string) (int, *Thread) {
	for n, r := range p.reviews {
		for i := range r.Threads {
			if r.Threads[i].ID == id {
				return n, &r.Threads[i]
			}
		}
	}
	return 0, nil
}

func (p *Pulls) recent(cs []Comment) []any {
	from := max(len(cs)-100, 0)
	out := []any{}
	for _, c := range cs[from:] {
		author := authorOf(c.Author, c.AuthorType)
		if m, ok := author.(map[string]any); ok && c.AuthorID != "" {
			m["id"] = c.AuthorID
		}
		out = append(out, map[string]any{"id": c.ID, "url": c.URL, "body": c.Body,
			"createdAt": c.CreatedAt.UTC().Format(time.RFC3339), "author": author})
	}
	return out
}

func (p *Pulls) threadRecent(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, t := p.thread(str(q, "id"))
	pr := p.pr(n)
	if t == nil || pr == nil {
		return p.data(map[string]any{"node": nil})
	}
	return p.data(map[string]any{"node": map[string]any{"__typename": "PullRequestReviewThread",
		"isResolved": t.Resolved, "viewerCanReply": !t.CannotReply,
		"pullRequest": map[string]any{"id": pr.ID, "state": pr.State, "locked": p.locked[n]},
		"comments":    map[string]any{"nodes": p.recent(t.Comments)}}})
}

func (p *Pulls) prRecent(q Query) answer {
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
	var cs []Comment
	if r := p.reviews[n]; r != nil {
		cs = r.Comments
	}
	return p.data(map[string]any{"repository": map[string]any{"pullRequest": map[string]any{"id": pr.ID, "state": pr.State,
		"locked": p.locked[n], "comments": map[string]any{"nodes": p.recent(cs)}}}})
}

// made is a comment the viewer makes now.
func (p *Pulls) made(url, prefix, body string) Comment {
	p.seq++
	p.now = p.now.Add(time.Minute)
	return Comment{ID: fmt.Sprintf("%s_%d", prefix, p.seq), URL: fmt.Sprintf(url, p.seq), Body: body, Author: p.viewerLogin,
		AuthorID: p.viewerID, Association: "OWNER", CreatedAt: p.now}
}

func (p *Pulls) addThreadReply(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, body := str(q, "t"), str(q, "b")
	p.writes = append(p.writes, Write{Op: "AddThreadReply", Target: id, Body: body})
	n, t := p.thread(id)
	pr := p.pr(n)
	switch {
	case t == nil || pr == nil:
		return p.refuse("addPullRequestReviewThreadReply", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case t.CannotReply || p.locked[n]:
		return p.refuse("addPullRequestReviewThreadReply", "FORBIDDEN", "Unable to reply to this thread.")
	}
	c := p.made(pr.URL+"#discussion_r%d", "PRRC", body)
	t.Comments = append(t.Comments, c)
	return p.data(map[string]any{"addPullRequestReviewThreadReply": map[string]any{"comment": map[string]any{
		"id": c.ID, "url": c.URL, "createdAt": c.CreatedAt.UTC().Format(time.RFC3339)}}})
}

func (p *Pulls) addPRComment(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, body := str(q, "s"), str(q, "b")
	p.writes = append(p.writes, Write{Op: "AddPRComment", Target: id, Body: body})
	var pr *PR
	for i := range p.prs {
		if p.prs[i].ID == id {
			pr = &p.prs[i]
		}
	}
	switch {
	case pr == nil:
		return p.refuse("addComment", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case p.locked[pr.Number]:
		return p.refuse("addComment", "FORBIDDEN", "The conversation is locked.")
	}
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
		p.reviews[pr.Number] = r
	}
	c := p.made(pr.URL+"#issuecomment-%d", "IC", body)
	r.Comments = append(r.Comments, c)
	return p.data(map[string]any{"addComment": map[string]any{"commentEdge": map[string]any{"node": map[string]any{
		"id": c.ID, "url": c.URL, "createdAt": c.CreatedAt.UTC().Format(time.RFC3339)}}}})
}

func (p *Pulls) resolveThread(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := str(q, "t")
	p.writes = append(p.writes, Write{Op: "ResolveThread", Target: id})
	_, t := p.thread(id)
	switch {
	case t == nil:
		return p.refuse("resolveReviewThread", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case t.CannotResolve:
		return p.refuse("resolveReviewThread", "FORBIDDEN", "Unable to resolve this thread.")
	}
	t.Resolved = true
	return p.data(map[string]any{"resolveReviewThread": map[string]any{"thread": map[string]any{"id": id, "isResolved": true}}})
}

func (p *Pulls) requestReviews(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := str(q, "p")
	var users []string
	if us, ok := q.Variables["u"].([]any); ok {
		for _, u := range us {
			if s, ok := u.(string); ok {
				users = append(users, s)
			}
		}
	}
	p.writes = append(p.writes, Write{Op: "RequestReviews", Target: id, Users: users})
	var pr *PR
	for i := range p.prs {
		if p.prs[i].ID == id {
			pr = &p.prs[i]
		}
	}
	if pr == nil {
		return p.refuse("requestReviews", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
		p.reviews[pr.Number] = r
	}
	for _, u := range users {
		login := u
		if len(u) > 2 && u[:2] == "U_" {
			login = u[2:]
		}
		have := false
		for _, l := range r.Requested {
			have = have || l == login
		}
		if !have {
			r.Requested = append(r.Requested, login)
		}
	}
	return p.data(map[string]any{"requestReviews": map[string]any{"pullRequest": map[string]any{"id": id}}})
}
