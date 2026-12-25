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
	s.funcs["HeadBranch"] = p.headBranch
	s.funcs["StackPulls"] = p.stackPulls
	s.funcs["DeleteBranch"] = p.deleteBranch
}

// HeadBranch is a pull request's head branch in the base's repository, and what of the
// repository keeps it (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4 章). The zero
// value is a branch at the pull request's head that may be deleted.
type HeadBranch struct {
	OID  string // the commit it is at (ReviewData.HeadOID by default)
	Gone bool   // the repository has none
	// Protected: a branch protection rule is of it; NoDeletions: a ruleset forbids deleting
	// it.
	Protected, NoDeletions bool
	// AutoDelete is the repository's deleteBranchOnMerge (a merge deletes the branch then),
	// and Default its default branch (main by default).
	AutoDelete bool
	Default    string
	// Upstream: an open pull request of the branch is in the repository's parent.
	Upstream bool
	// Refusal makes GitHub refuse the deletion with this message.
	Refusal string
}

// Deletion is one deletion of a branch the fake was asked (refused ones too).
type Deletion struct {
	RepoID, Ref, BeforeOID, AfterOID string
}

// Deletions are the deletions of branches received so far, in order.
func (p *Pulls) Deletions() []Deletion {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Deletion(nil), p.deletions...)
}

func (p *Pulls) headBranch(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, branch := str(q, "id"), str(q, "branch")
	pr := p.prByID(id)
	if pr == nil {
		return p.refuse("node", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
	}
	repo := p.owner + "/" + p.name
	b := r.Branch
	var ref map[string]any
	if !b.Gone && str(q, "ref") == "refs/heads/"+branch {
		var rule any
		if b.Protected {
			rule = map[string]any{"id": "BPR_1"}
		}
		rules := []any{map[string]any{"type": "REQUIRED_SIGNATURES"}}
		if b.NoDeletions {
			rules = append(rules, map[string]any{"type": "DELETION"})
		}
		ref = map[string]any{"target": map[string]any{"oid": or(b.OID, r.HeadOID)}, "branchProtectionRule": rule, "refUpdateRule": nil,
			"rules": map[string]any{"totalCount": len(rules), "nodes": rules}}
	}
	based, from, of := 0, []any{}, []any{}
	if b.Upstream {
		of = append(of, map[string]any{"id": "PR_upstream"})
	}
	for i := range p.prs {
		x, o := &p.prs[i], p.reviews[p.prs[i].Number]
		if o == nil {
			o = &ReviewData{}
		}
		if x.State != "OPEN" {
			continue
		}
		if or(o.BaseRef, x.Base) == branch {
			based++
		}
		if or(o.HeadRef, x.Head) == branch {
			from = append(from, map[string]any{"id": x.ID, "isCrossRepository": or(o.HeadRepo, repo) != repo})
			if or(o.HeadRepo, repo) == repo {
				of = append(of, map[string]any{"id": x.ID})
			}
		}
	}
	if ref != nil {
		ref["associatedPullRequests"] = map[string]any{"totalCount": len(of), "nodes": of}
	}
	return p.data(map[string]any{"node": map[string]any{"__typename": "PullRequest", "id": pr.ID, "state": pr.State,
		"merged": pr.State == "MERGED", "headRefOid": r.HeadOID, "headRefName": or(r.HeadRef, pr.Head), "baseRefName": or(r.BaseRef, pr.Base),
		"isCrossRepository": or(r.HeadRepo, repo) != repo,
		"baseRepository": map[string]any{"id": p.repoID, "nameWithOwner": or(r.BaseRepo, repo), "deleteBranchOnMerge": b.AutoDelete,
			"defaultBranchRef": map[string]any{"name": or(b.Default, "main")}, "ref": ref,
			"based": map[string]any{"totalCount": based}, "from": map[string]any{"totalCount": len(from), "nodes": from}}}})
}

func (p *Pulls) deleteBranch(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := Deletion{RepoID: str(q, "r"), Ref: str(q, "ref"), BeforeOID: str(q, "at"), AfterOID: str(q, "zero")}
	p.deletions = append(p.deletions, d)
	if d.RepoID != p.repoID {
		return p.refuse("updateRefs", "NOT_FOUND", "Could not resolve to a node with the global id of '"+d.RepoID+"'.")
	}
	for i := range p.prs {
		pr := &p.prs[i]
		r := p.reviews[pr.Number]
		if r == nil || "refs/heads/"+or(r.HeadRef, pr.Head) != d.Ref {
			continue
		}
		switch {
		case r.Branch.Refusal != "":
			return p.refuse("updateRefs", "UNPROCESSABLE", r.Branch.Refusal)
		case r.Branch.Gone:
			return p.refuse("updateRefs", "UNPROCESSABLE", "Reference does not exist")
		case or(r.Branch.OID, r.HeadOID) != d.BeforeOID:
			return p.refuse("updateRefs", "UNPROCESSABLE", "Reference update failed: the ref is not at the expected oid")
		}
		r.Branch.Gone = true
		return p.data(map[string]any{"updateRefs": map[string]any{"clientMutationId": nil}})
	}
	return p.refuse("updateRefs", "UNPROCESSABLE", "Reference does not exist")
}

// mergeCommit is a merged pull request's mergeCommit (null when the test set none).
func mergeCommit(pr *PR, r *ReviewData) any {
	if pr.State != "MERGED" || r.MergeCommit == "" {
		return nil
	}
	return map[string]any{"oid": r.MergeCommit}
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
		"baseRepository": map[string]any{"nameWithOwner": or(r.BaseRepo, p.owner+"/"+p.name)}, "mergeCommit": mergeCommit(pr, r)}})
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
	case pr.Stack != nil:
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Pull requests in a stack cannot be merged with this mutation")
	case r.HeadOID != head:
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Head branch was modified. Review and try the merge again.")
	case !allowed[method]:
		return p.refuse("mergePullRequest", "UNPROCESSABLE", "Merge method is not allowed on this repository")
	case r.MergeRefusal != "":
		return p.refuse("mergePullRequest", "UNPROCESSABLE", r.MergeRefusal)
	}
	pr.State = "MERGED"
	if r.Branch.AutoDelete {
		r.Branch.Gone = true
	}
	return p.data(map[string]any{"mergePullRequest": map[string]any{"pullRequest": map[string]any{"id": id, "merged": true,
		"mergeCommit": mergeCommit(pr, r)}}})
}
