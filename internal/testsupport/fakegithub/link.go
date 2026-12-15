package fakegithub

// The reading of the link_pr screen (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 4.1):
// LinkPR answers a pull request by its number from the state. Its author is PR.AuthorLogin
// (SetAuthor; viewerDidAuthor is whether it is the viewer's login, SetViewer changes the
// viewer), its state PR.State (SetState), a fork PR.Cross (SetCross), and its head's oid,
// head and base branches, head repository and number of commits the ReviewData's
// (EditReview: HeadOID, HeadRef, BaseRef, HeadRepo, Commits).

func (p *Pulls) serveLink(s *Server) {
	s.funcs["LinkPR"] = p.linkPR
}

// SetAuthor changes pull request number's author ("" : a deleted account).
func (p *Pulls) SetAuthor(number int, login string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pr := p.pr(number); pr != nil {
		pr.AuthorLogin = login
	}
}

// SetCross makes pull request number from a fork's branch (or not).
func (p *Pulls) SetCross(number int, cross bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pr := p.pr(number); pr != nil {
		pr.Cross = cross
	}
}

func (p *Pulls) linkPR(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	repo := map[string]any{"nameWithOwner": p.owner + "/" + p.name}
	pr := p.pr(intVar(q, "num", 0))
	if pr == nil {
		repo["pullRequest"] = nil
		a := p.data(map[string]any{"repository": repo})
		a.errors = `[{"type":"NOT_FOUND","path":["repository","pullRequest"],"message":"Could not resolve to a PullRequest."}]`
		return a
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
	}
	var author any
	if pr.AuthorLogin != "" {
		author = map[string]any{"login": pr.AuthorLogin}
	}
	cross := pr.Cross || (r.HeadRepo != "" && r.HeadRepo != p.owner+"/"+p.name)
	repo["pullRequest"] = map[string]any{
		"id": pr.ID, "number": pr.Number, "state": pr.State, "title": pr.Title,
		"headRefName": or(r.HeadRef, pr.Head), "baseRefName": or(r.BaseRef, pr.Base), "headRefOid": r.HeadOID,
		"isCrossRepository": cross, "viewerDidAuthor": pr.AuthorLogin != "" && pr.AuthorLogin == p.viewerLogin,
		"author": author, "commits": map[string]any{"totalCount": r.Commits},
	}
	return p.data(map[string]any{"repository": repo})
}
