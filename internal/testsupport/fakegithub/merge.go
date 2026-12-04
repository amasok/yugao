package fakegithub

// Merging a pull request (openspec/changes/archive/2026-12-04-review-response design.md 6.6): PullRequestState
// reads a pull request by its node id, and MergePullRequest merges it while its head is the
// expected one, by a method the repository allows. ReviewData.MergeRefusal makes GitHub
// refuse the merge (a protection rule, say); Merges are what the merges asked.

// Merge is one merge the fake took (refused ones too).
type Merge struct {
	PRID, HeadOID, Method string
}

// Merges are the merges received so far (refused ones too), in order.
func (p *Pulls) Merges() []Merge {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Merge(nil), p.merges...)
}

func (p *Pulls) serveMerge(s *Server) {
	s.funcs["PullRequestState"] = p.prState
	s.funcs["MergePullRequest"] = p.mergePR
}

func (p *Pulls) prByID(id string) *PR {
	for i := range p.prs {
		if p.prs[i].ID == id {
			return &p.prs[i]
		}
	}
	return nil
}

func (p *Pulls) prState(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr := p.prByID(str(q, "id"))
	if pr == nil {
		return p.refuse("node", "NOT_FOUND", "Could not resolve to a node with the global id of '"+str(q, "id")+"'.")
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
	}
	return p.data(map[string]any{"node": map[string]any{"__typename": "PullRequest", "id": pr.ID, "state": pr.State,
		"merged": pr.State == "MERGED", "headRefOid": r.HeadOID, "baseRefName": or(r.BaseRef, pr.Base),
		"baseRepository": map[string]any{"nameWithOwner": or(r.BaseRepo, p.owner+"/"+p.name)}}})
}

func (p *Pulls) mergePR(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, head, method := str(q, "p"), str(q, "h"), str(q, "m")
	p.merges = append(p.merges, Merge{PRID: id, HeadOID: head, Method: method})
	pr := p.prByID(id)
	if pr == nil {
		return p.refuse("mergePullRequest", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
	}
	allowed := map[string]bool{"MERGE": !r.NoMerge, "SQUASH": !r.NoSquash, "REBASE": !r.NoRebase}
	switch {
	case pr.State != "OPEN":
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Pull request is not open")
	case r.HeadOID != head:
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Head branch was modified. Review and try the merge again.")
	case !allowed[method]:
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Merge method is not allowed on this repository")
	case r.MergeRefusal != "":
		return p.refuse("mergePullRequest", "UNPROCESSABLE", r.MergeRefusal)
	}
	pr.State = "MERGED"
	return p.data(map[string]any{"mergePullRequest": map[string]any{"pullRequest": map[string]any{"id": id, "merged": true}}})
}
