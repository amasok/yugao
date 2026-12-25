package fakegithub

// Rewriting a pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 6 章):
// PullRequestText reads a pull request's title and body by its number, and
// UpdatePullRequest sets the fields given. SetText changes them as if on GitHub's screen;
// OnUpdate changes what an update leaves (GitHub, or someone at the same time, rewriting
// it); Updates are what the updates asked. CutAfter("UpdatePullRequest", n) loses the
// answer of an update that was made.

// Update is one rewrite the fake took (refused ones too). A field not sent is nil.
type Update struct {
	PRID        string
	Title, Body *string
}

// Updates are the rewrites received so far (refused ones too), in order.
func (p *Pulls) Updates() []Update {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Update(nil), p.updates...)
}

// SetText changes pull request number's title and body, as if edited on GitHub.
func (p *Pulls) SetText(number int, title, body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pr := p.pr(number); pr != nil {
		pr.Title, pr.Body = title, body
	}
}

// OnUpdate runs f on the pull request after each update is made, before it is answered
// (nil: none): what f leaves is what the answer says.
func (p *Pulls) OnUpdate(f func(pr *PR)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onUpdate = f
}

func (p *Pulls) serveEdit(s *Server) {
	s.funcs["PullRequestText"] = p.prText
	s.funcs["UpdatePullRequest"] = p.updatePR
}

func (p *Pulls) prText(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	pr := p.pr(intVar(q, "number", 0))
	if pr == nil {
		return p.data(map[string]any{"repository": map[string]any{"pullRequest": nil}})
	}
	return p.data(map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"id": pr.ID, "state": pr.State, "merged": pr.State == "MERGED", "title": pr.Title, "body": pr.Body,
		"baseRefName": p.baseOf(pr)}}})
}

func (p *Pulls) updatePR(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := str(q, "p")
	u := Update{PRID: id}
	if t, ok := q.Variables["t"].(string); ok {
		u.Title = &t
	}
	if b, ok := q.Variables["b"].(string); ok {
		u.Body = &b
	}
	p.updates = append(p.updates, u)
	pr := p.prByID(id)
	switch {
	case pr == nil:
		return p.refuse("updatePullRequest", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case u.Title != nil && *u.Title == "":
		return p.refuse("updatePullRequest", "UNPROCESSABLE", "Title can't be blank")
	}
	if u.Title != nil {
		pr.Title = *u.Title
	}
	if u.Body != nil {
		pr.Body = *u.Body
	}
	if p.onUpdate != nil {
		p.onUpdate(pr)
	}
	return p.data(map[string]any{"updatePullRequest": map[string]any{"pullRequest": map[string]any{
		"id": pr.ID, "title": pr.Title, "body": pr.Body}}})
}
