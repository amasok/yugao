package fakegithub

import (
	"fmt"
	"strconv"
	"time"
)

// The reviews of the pull requests (openspec/changes/archive/2026-12-04-review-response design.md 2.2):
// PullRequestReview, ThreadComments and OpenPullRequests answer from them.
//
//	pr := pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
//	pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) {
//		r.HeadOID = oid
//		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 3, Comments: []fakegithub.Comment{{Author: "rev", Body: "fix"}}})
//	})
//
// The connections are paged as asked (first/after, the cursors being positions), so that
// a test can put more than a page in.

// ReviewData is what GitHub has of one pull request besides PR: its head, its checks, its
// review threads, its reviews and its comments.
type ReviewData struct {
	HeadOID string
	// BaseOID is the base branch's head now (baseRef { target { oid } }; baseRef is null
	// when it is ""). BaseRefOID is baseRefOid, the base's oid when the pull request was
	// last pushed to (#191): BaseOID when "".
	BaseOID, BaseRefOID string
	// AuthorType is the PR's author's __typename (User by default), AuthorAssociation its
	// authorAssociation (NONE by default).
	AuthorType, AuthorAssociation string
	// ChangedFiles, Additions, Deletions and Commits are the PR's counts.
	ChangedFiles, Additions, Deletions, Commits int
	// HeadRepo and BaseRepo are owner/name (the repository's by default).
	HeadRepo, BaseRepo string
	// HeadRef overrides the PR's Head as the head branch's name GitHub gives.
	HeadRef, BaseRef string
	ReviewDecision   string
	Mergeable        string
	MergeState       string
	ChecksState      string // the rollup's (none when "")
	Checks           []Check
	Requested        []string // the logins asked to review
	RequestedTeams   []string // the teams asked to review ("<org>/<slug>")
	Latest           []Review // each reviewer's latest review
	Threads          []Thread
	Reviews          []Review
	Comments         []Comment // the pull request's conversation
	// Pending is the viewer's pending review (pending.go): its comments are the threads'
	// comments of ReviewState PENDING.
	Pending *Pending
	// NoMerge, NoSquash, NoRebase turn the merge methods off.
	NoMerge, NoSquash, NoRebase bool
	// MergeRefusal makes GitHub refuse a merge with this message (merge.go).
	MergeRefusal string
	// NoMergeState gives mergeStateStatus as null (a preview GitHub may not answer).
	NoMergeState bool
	// MergeCommit is the commit a merge makes on the base (null when "").
	MergeCommit string
	// Branch is the head branch in the repository (merge.go).
	Branch HeadBranch
}

// Check is one check of the head: a CheckRun (Name, Status, Conclusion) or, with Context
// set, a StatusContext (Context, State).
type Check struct {
	Name, Status, Conclusion string
	Context, State           string
}

// Thread is one review thread. Lines of 0 are null; Subject is LINE by default.
type Thread struct {
	ID                              string
	Resolved, Outdated              bool
	ResolvedBy                      string // the login of who resolved it ("" null)
	Path                            string
	Side, StartSide                 string // RIGHT by default
	Line, StartLine                 int
	OriginalLine, OriginalStartLine int
	Subject                         string
	CannotReply, CannotResolve      bool
	Comments                        []Comment
}

// Comment is one comment of a thread or of the conversation. Author "" is a deleted
// account (null); AuthorType is User by default; Association NONE.
type Comment struct {
	ID, URL, Body string
	Author        string
	AuthorID      string // the author's node id ("U_" + Author by default)
	AuthorType    string
	Association   string
	CreatedAt     time.Time
	EditedAt      time.Time
	Commit        string // the comment's original commit (the head's by default)
	ReviewState   string // the state of the review it belongs to (COMMENTED by default)
}

// Review is one review (its body).
type Review struct {
	ID, URL, Body string
	State         string // COMMENTED by default
	Author        string
	AuthorType    string
	Association   string
	SubmittedAt   time.Time
}

// EditReview changes pull request number's reviews with f, filling in what was left
// empty (ids, URLs, times).
func (p *Pulls) EditReview(number int, f func(r *ReviewData)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[number]
	if r == nil {
		r = &ReviewData{}
		p.reviews[number] = r
	}
	f(r)
	p.fill(number, r)
}

// ReviewOf is a copy of pull request number's reviews.
func (p *Pulls) ReviewOf(number int) ReviewData {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.reviews[number]; r != nil {
		return *r
	}
	return ReviewData{}
}

// SetRate makes the answers say limit and remaining points.
func (p *Pulls) SetRate(limit, remaining int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rateLimit, p.rateRemaining = limit, remaining
}

func (p *Pulls) fill(number int, r *ReviewData) {
	pr := p.pr(number)
	url := fmt.Sprintf("https://github.com/%s/%s/pull/%d", p.owner, p.name, number)
	if pr != nil {
		url = pr.URL
	}
	next := func() time.Time { p.now = p.now.Add(time.Minute); return p.now }
	for i := range r.Threads {
		t := &r.Threads[i]
		p.seq++
		if t.ID == "" {
			t.ID = fmt.Sprintf("PRRT_%d", p.seq)
		}
		for j := range t.Comments {
			c := &t.Comments[j]
			p.seq++
			if c.ID == "" {
				c.ID = fmt.Sprintf("PRRC_%d", p.seq)
			}
			if c.URL == "" {
				c.URL = fmt.Sprintf("%s#discussion_r%d", url, p.seq)
			}
			if c.CreatedAt.IsZero() {
				c.CreatedAt = next()
			}
		}
	}
	for i := range r.Reviews {
		v := &r.Reviews[i]
		p.seq++
		if v.ID == "" {
			v.ID = fmt.Sprintf("PRR_%d", p.seq)
		}
		if v.URL == "" {
			v.URL = fmt.Sprintf("%s#pullrequestreview-%d", url, p.seq)
		}
		if v.SubmittedAt.IsZero() {
			v.SubmittedAt = next()
		}
	}
	for i := range r.Comments {
		c := &r.Comments[i]
		p.seq++
		if c.ID == "" {
			c.ID = fmt.Sprintf("IC_%d", p.seq)
		}
		if c.URL == "" {
			c.URL = fmt.Sprintf("%s#issuecomment-%d", url, p.seq)
		}
		if c.CreatedAt.IsZero() {
			c.CreatedAt = next()
		}
	}
}

func (p *Pulls) pr(number int) *PR {
	for i := range p.prs {
		if p.prs[i].Number == number {
			return &p.prs[i]
		}
	}
	return nil
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func line(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func timeOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func authorOf(login, typ string) any {
	if login == "" {
		return nil
	}
	return map[string]any{"__typename": or(typ, "User"), "login": login, "id": "U_" + login}
}

func intVar(q Query, k string, def int) int {
	switch v := q.Variables[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

// page is the part of n items after the cursor after, at most first of them.
func page(n, first int, after string) (from, to int, info map[string]any) {
	if after != "" {
		from, _ = strconv.Atoi(after)
	}
	from = min(max(from, 0), n)
	to = min(from+max(first, 0), n)
	end := any(nil)
	if to > 0 {
		end = strconv.Itoa(to)
	}
	return from, to, map[string]any{"hasNextPage": to < n, "endCursor": end}
}

func (p *Pulls) comment(c Comment, head string) map[string]any {
	return map[string]any{"id": c.ID, "url": c.URL, "body": c.Body, "createdAt": c.CreatedAt.UTC().Format(time.RFC3339),
		"lastEditedAt": timeOrNil(c.EditedAt), "authorAssociation": or(c.Association, "NONE"),
		"author":            authorOf(c.Author, c.AuthorType),
		"originalCommit":    map[string]any{"oid": or(c.Commit, head)},
		"pullRequestReview": map[string]any{"state": or(c.ReviewState, "COMMENTED")}}
}

func (p *Pulls) pullRequestReview(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "owner") != p.owner || str(q, "name") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	number := intVar(q, "number", 0)
	pr := p.pr(number)
	if pr == nil {
		return p.data(map[string]any{"repository": map[string]any{"mergeCommitAllowed": true, "squashMergeAllowed": true,
			"rebaseMergeAllowed": true, "pullRequest": nil}})
	}
	r := p.reviews[number]
	if r == nil {
		r = &ReviewData{}
	}
	repo := p.owner + "/" + p.name
	nThreads, nComments := intVar(q, "nThreads", 50), intVar(q, "nComments", 100)
	var threads []any
	from, to, tinfo := page(len(r.Threads), nThreads, str(q, "threads"))
	for _, t := range r.Threads[from:to] {
		_, cto, cinfo := page(len(t.Comments), nComments, "")
		var cs []any
		for _, c := range t.Comments[:cto] {
			cs = append(cs, p.comment(c, r.HeadOID))
		}
		if cs == nil {
			cs = []any{}
		}
		var by any
		if t.ResolvedBy != "" {
			by = map[string]any{"login": t.ResolvedBy}
		}
		threads = append(threads, map[string]any{"id": t.ID, "isResolved": t.Resolved, "resolvedBy": by, "isOutdated": t.Outdated,
			"path": t.Path, "diffSide": or(t.Side, "RIGHT"), "startDiffSide": startSide(t), "line": line(t.Line),
			"startLine": line(t.StartLine), "originalLine": line(or0(t.OriginalLine, t.Line)),
			"originalStartLine": line(or0(t.OriginalStartLine, t.StartLine)), "subjectType": or(t.Subject, "LINE"),
			"viewerCanReply": !t.CannotReply, "viewerCanResolve": !t.CannotResolve,
			"comments": map[string]any{"pageInfo": cinfo, "nodes": cs}})
	}
	var reviews []any
	rfrom, rto, rinfo := page(len(r.Reviews), nComments, str(q, "reviews"))
	for _, v := range r.Reviews[rfrom:rto] {
		reviews = append(reviews, map[string]any{"id": v.ID, "url": v.URL, "body": v.Body, "state": or(v.State, "COMMENTED"),
			"submittedAt": timeOrNil(v.SubmittedAt), "authorAssociation": or(v.Association, "NONE"),
			"author": authorOf(v.Author, v.AuthorType)})
	}
	var comments []any
	cfrom, cto, cinfo := page(len(r.Comments), nComments, str(q, "comments"))
	for _, c := range r.Comments[cfrom:cto] {
		comments = append(comments, map[string]any{"id": c.ID, "url": c.URL, "body": c.Body,
			"createdAt": c.CreatedAt.UTC().Format(time.RFC3339), "lastEditedAt": timeOrNil(c.EditedAt),
			"authorAssociation": or(c.Association, "NONE"), "author": authorOf(c.Author, c.AuthorType)})
	}
	var requested []any
	for _, l := range r.Requested {
		requested = append(requested, map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "id": "U_" + l, "login": l}})
	}
	for _, slug := range r.RequestedTeams {
		requested = append(requested, map[string]any{"requestedReviewer": map[string]any{"__typename": "Team",
			"id": p.teamID(slug), "combinedSlug": slug}})
	}
	var latest []any
	for _, v := range r.Latest {
		latest = append(latest, map[string]any{"author": authorOf(v.Author, v.AuthorType), "authorAssociation": or(v.Association, "NONE"),
			"state": or(v.State, "COMMENTED"), "submittedAt": timeOrNil(v.SubmittedAt)})
	}
	var rollup any
	if r.ChecksState != "" {
		var cs []any
		for _, c := range r.Checks {
			if c.Context != "" {
				cs = append(cs, map[string]any{"__typename": "StatusContext", "context": c.Context, "state": c.State})
			} else {
				cs = append(cs, map[string]any{"__typename": "CheckRun", "name": c.Name, "status": or(c.Status, "COMPLETED"),
					"conclusion": c.Conclusion})
			}
		}
		rollup = map[string]any{"state": r.ChecksState, "contexts": map[string]any{"nodes": nonNil(cs)}}
	}
	prData := map[string]any{"id": pr.ID, "number": pr.Number, "url": pr.URL, "state": pr.State, "isDraft": pr.Draft,
		"headRefName": or(r.HeadRef, pr.Head), "headRefOid": r.HeadOID, "baseRefName": or(r.BaseRef, pr.Base),
		"headRepository": map[string]any{"nameWithOwner": or(r.HeadRepo, repo)},
		"baseRepository": map[string]any{"nameWithOwner": or(r.BaseRepo, repo)},
		"reviewDecision": nilIfEmpty(r.ReviewDecision), "mergeable": or(r.Mergeable, "MERGEABLE"),
		"mergeStateStatus": or(r.MergeState, "CLEAN"),
		"mergeCommit":      mergeCommit(pr, r),
		"reviewRequests":   map[string]any{"nodes": nonNil(requested)},
		"latestReviews":    map[string]any{"nodes": nonNil(latest)},
		"commits":          map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"oid": r.HeadOID, "statusCheckRollup": rollup}}}},
		"reviewThreads":    map[string]any{"pageInfo": tinfo, "nodes": nonNil(threads)},
		"reviews":          map[string]any{"pageInfo": rinfo, "nodes": nonNil(reviews)},
		"viewerPending":    map[string]any{"nodes": p.pendingNodes(r)},
		"comments":         map[string]any{"pageInfo": cinfo, "nodes": nonNil(comments)},
	}
	if r.NoMergeState {
		prData["mergeStateStatus"] = nil
	}
	stackInto(prData, pr.Stack)
	// What another person's pull request is read with (openspec/changes/archive/2026-12-06-review-others
	// design-theirs.md 2 の 1).
	prData["baseRefOid"] = or(r.BaseRefOID, r.BaseOID)
	prData["baseRef"] = nil
	if r.BaseOID != "" {
		prData["baseRef"] = map[string]any{"target": map[string]any{"oid": r.BaseOID}}
	}
	prData["author"] = authorOf(pr.AuthorLogin, r.AuthorType)
	prData["authorAssociation"] = or(r.AuthorAssociation, "NONE")
	prData["viewerDidAuthor"] = pr.AuthorLogin != "" && pr.AuthorLogin == p.viewerLogin
	prData["title"], prData["body"] = pr.Title, pr.Body
	prData["changedFiles"], prData["additions"], prData["deletions"] = r.ChangedFiles, r.Additions, r.Deletions
	prData["commitCount"] = map[string]any{"totalCount": r.Commits}
	return p.data(map[string]any{"repository": map[string]any{"owner": map[string]any{"__typename": p.ownerType()},
		"mergeCommitAllowed": !r.NoMerge, "squashMergeAllowed": !r.NoSquash,
		"rebaseMergeAllowed": !r.NoRebase, "pullRequest": prData}})
}

func startSide(t Thread) any {
	if t.StartLine == 0 {
		return nil
	}
	return or(t.StartSide, or(t.Side, "RIGHT"))
}

func or0(a, b int) int {
	if a == 0 {
		return b
	}
	return a
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nonNil(xs []any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}

func prAuthor(pr PR) any {
	if pr.AuthorLogin == "" && pr.AuthorID == "" {
		return nil
	}
	return map[string]any{"__typename": "User", "login": pr.AuthorLogin, "id": pr.AuthorID}
}

func (p *Pulls) threadComments(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := str(q, "id")
	for _, r := range p.reviews {
		for _, t := range r.Threads {
			if t.ID != id {
				continue
			}
			from, to, info := page(len(t.Comments), intVar(q, "n", 100), str(q, "after"))
			var cs []any
			for _, c := range t.Comments[from:to] {
				cs = append(cs, p.comment(c, r.HeadOID))
			}
			return p.data(map[string]any{"node": map[string]any{"comments": map[string]any{"pageInfo": info, "nodes": nonNil(cs)}}})
		}
	}
	return p.data(map[string]any{"node": nil})
}

func (p *Pulls) openPullRequests(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	var nodes []any
	for i := len(p.prs) - 1; i >= 0 && len(nodes) < 50; i-- {
		pr := p.prs[i]
		if pr.State != "OPEN" {
			continue
		}
		node := map[string]any{"id": pr.ID, "number": pr.Number, "url": pr.URL, "title": pr.Title,
			"headRefName": pr.Head, "baseRefName": pr.Base, "isCrossRepository": pr.Cross,
			"author": prAuthor(pr)}
		stackInto(node, pr.Stack)
		nodes = append(nodes, node)
	}
	return p.data(map[string]any{"repository": map[string]any{"pullRequests": map[string]any{"nodes": nonNil(nodes)}}})
}
