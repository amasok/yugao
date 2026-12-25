package fakegithub

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Pulls is GitHub's state of one repository's pull requests: Viewer, RepositoryID,
// CreatePullRequest and FindPullRequests answer from it.
//
//	pulls := fake.ServePulls("octo", "hello")
//	pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "made in the browser"})
//	// ... yugao makes a pull request ...
//	pulls.List()    // every pull request, oldest first
//	pulls.Creates() // what the creates asked, refused ones too
//
// GitHub refuses a create into a repository of another id (NOT_FOUND), from a branch into
// itself, from a branch that is not on GitHub (Branches), from a branch that already has
// an open pull request into the same base, and a draft when NoDrafts.
// Answer or Fail for one of these operations wins over Pulls (to put a failure in); Clear
// takes it away. CutAfter loses the answer of a create that was made.
type Pulls struct {
	mu                    sync.Mutex
	owner, name, repoID   string
	viewerID, viewerLogin string
	noDrafts              bool
	branch                func(head string) bool
	headAt                func(head string) string // HeadsAt
	commit                func(oid string) bool    // CommitExists (Commits; nil: none)
	prs                   []PR
	creates               []PR
	now                   time.Time
	onViewer              func()
	reviews               map[int]*ReviewData // reviews.go
	seq                   int
	rateLimit             int
	rateRemaining         int
	writes                []Write       // respond.go
	reviewWrites          []ReviewWrite // reviewsend.go
	locked                map[int]bool  // respond.go
	merges                []Merge       // merge.go
	deletions             []Deletion    // merge.go
	updates               []Update      // edit.go
	onUpdate              func(pr *PR)  // edit.go
	// The reviewers' lookups and requests (respond.go, openspec/changes/archive/2026-12-05-request-reviewers).
	users          map[string]Person // by login in lower case
	teams          map[string]Person // by slug (without the organization) in lower case
	ownerIsUser    bool
	teamsError     string // the type of the error every team lookup gets ("" none)
	requestRefusal string // GitHub refuses every review request with this message ("" none)
	// The repository's collaborators (logins in lower case; nil: everyone): a review
	// request drops anyone else without an error.
	collaborators    map[string]bool
	requestsUnlisted bool              // a review request's answer leaves out reviewRequests
	teamsDropped     bool              // a review request leaves the teams out
	arts             *artifacts        // artifacts.go
	defaultBranch    string            // SetDefaultBranch
	heads            map[string]string // where a branch is (SetBranchHead)
}

// PR is one pull request. Draft and the fields of its author are those of the create
// that made it (the viewer's) unless a test sets them.
type PR struct {
	ID, URL     string
	Number      int
	State       string // OPEN (by default), CLOSED or MERGED
	Base, Head  string
	Title, Body string
	Draft       bool
	AuthorID    string
	AuthorLogin string
	CreatedAt   time.Time
	// Cross: from a fork's branch of the same name.
	Cross bool
	// Stack is GitHub's stack it is in (stacks.go; nil: none).
	Stack *Stack
}

// ServePulls answers Viewer, RepositoryID, CreatePullRequest and FindPullRequests for
// repository owner/name (node id "R_1"), asked by viewer "U_me" ("me"); SetViewer changes
// the viewer, who then makes the pull requests, comments and reviews.
func (s *Server) ServePulls(owner, name string) *Pulls {
	p := &Pulls{owner: owner, name: name, repoID: "R_1", viewerID: "U_me", viewerLogin: "me",
		now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), rateLimit: 5000, rateRemaining: 4999, arts: newArtifacts()}
	s.servePulls(p)
	return p
}

// servePulls answers the operations of pull requests from p.
func (s *Server) servePulls(p *Pulls) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pulls = p
	s.funcs["Viewer"] = p.viewer
	s.funcs["RepositoryID"] = p.repositoryID
	s.funcs["CommitExists"] = p.commitExists
	s.funcs["CreatePullRequest"] = p.create
	s.funcs["FindPullRequests"] = p.find
	s.funcs["PullRequestsOfHead"] = p.ofHead
	s.funcs["PullRequestReview"] = p.pullRequestReview
	s.funcs["ThreadComments"] = p.threadComments
	s.funcs["OpenPullRequests"] = p.openPullRequests
	s.funcs["ReviewerUsers"] = p.reviewerUsers
	s.funcs["ReviewerTeams"] = p.reviewerTeams
	s.funcs["ArtifactPull"] = p.artifactPull
	p.serveRespond(s)
	p.serveMerge(s)
	p.serveEdit(s)
	p.serveLink(s)
}

// RepoID is the repository's node id.
func (p *Pulls) RepoID() string { return p.repoID }

// SetViewer changes the account the token is of (another login with gh, say).
func (p *Pulls) SetViewer(id, login string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.viewerID, p.viewerLogin = id, login
}

// Branches makes a create from a head branch that exists(head) says is not on GitHub be
// refused, as GitHub does (a test reads the bare repository pushed to). Without it every
// head branch is there.
func (p *Pulls) Branches(exists func(head string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.branch = exists
}

// Commits makes CommitExists answer from has (a test reads the bare repository pushed
// to). Without it GitHub has no commit.
func (p *Pulls) Commits(has func(oid string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.commit = has
}

// HeadsAt gives a pull request created its head's commit, at(head), as GitHub does (a test
// reads the bare repository pushed to). Without it the head is only what a test says
// (EditReview), and one created cannot be read until then.
func (p *Pulls) HeadsAt(at func(head string) string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.headAt = at
}

// NoDrafts makes the repository refuse draft pull requests (or take them again).
func (p *Pulls) NoDrafts(no bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noDrafts = no
}

// Add puts pr in the repository, as if made on GitHub (in the browser), and returns it
// with what was left empty filled in: its number, id, URL, state OPEN, the viewer as its
// author.
func (p *Pulls) Add(pr PR) PR {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.add(pr)
}

func (p *Pulls) add(pr PR) PR {
	p.now = p.now.Add(time.Minute)
	if pr.Number == 0 {
		pr.Number = len(p.prs) + 1
	}
	if pr.ID == "" {
		pr.ID = fmt.Sprintf("PR_%d", pr.Number)
	}
	if pr.URL == "" {
		pr.URL = fmt.Sprintf("https://github.com/%s/%s/pull/%d", p.owner, p.name, pr.Number)
	}
	if pr.State == "" {
		pr.State = "OPEN"
	}
	if pr.AuthorID == "" && pr.AuthorLogin == "" {
		pr.AuthorID, pr.AuthorLogin = p.viewerID, p.viewerLogin
	}
	if pr.CreatedAt.IsZero() {
		pr.CreatedAt = p.now
	}
	p.prs = append(p.prs, pr)
	return pr
}

// SetState changes pull request number's state (CLOSED, MERGED, OPEN).
func (p *Pulls) SetState(number int, state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.prs {
		if p.prs[i].Number == number {
			p.prs[i].State = state
			return
		}
	}
	panic(fmt.Sprintf("fakegithub: no pull request #%d", number))
}

// List is every pull request, oldest first.
func (p *Pulls) List() []PR {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.prs)
}

// Creates are what the CreatePullRequest mutations asked, in order (refused ones too):
// Base, Head, Title, Body and Draft.
func (p *Pulls) Creates() []PR {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.creates)
}

func (p *Pulls) viewer(Query) answer {
	p.mu.Lock()
	hook := p.onViewer
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data(map[string]any{})
}

// OnViewer runs f (outside the lock) each time Viewer is asked, before it is answered:
// for a test to write the store while yugao waits for GitHub. nil takes it away.
func (p *Pulls) OnViewer(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onViewer = f
}

func (p *Pulls) repositoryID(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", fmt.Sprintf("Could not resolve to a Repository with the name '%s/%s'.", str(q, "o"), str(q, "n")))
	}
	return p.data(map[string]any{"repository": map[string]any{"id": p.repoID}})
}

func (p *Pulls) commitExists(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", fmt.Sprintf("Could not resolve to a Repository with the name '%s/%s'.", str(q, "o"), str(q, "n")))
	}
	oid := str(q, "oid")
	var obj any // null: GitHub has no such object
	if p.commit != nil && p.commit(oid) {
		obj = map[string]any{"__typename": "Commit", "oid": oid}
	}
	return p.data(map[string]any{"repository": map[string]any{"object": obj}})
}

func (p *Pulls) create(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	draft, _ := q.Variables["draft"].(bool)
	asked := PR{Base: str(q, "base"), Head: str(q, "head"), Title: str(q, "t"), Body: str(q, "b"), Draft: draft}
	p.creates = append(p.creates, asked)
	const m = "createPullRequest"
	switch {
	case str(q, "r") != p.repoID:
		return p.refuse(m, "NOT_FOUND", fmt.Sprintf("Could not resolve to a node with the global id of '%s'", str(q, "r")))
	case asked.Head == asked.Base:
		return p.refuse(m, "UNPROCESSABLE", "No commits between "+asked.Base+" and "+asked.Head)
	case p.branch != nil && !p.branch(asked.Head):
		return p.refuse(m, "UNPROCESSABLE", "Head sha can't be blank, Base sha can't be blank, No commits between "+asked.Base+" and "+asked.Head+", Head ref must be a branch")
	case draft && p.noDrafts:
		return p.refuse(m, "UNPROCESSABLE", "Draft pull requests are not supported in this repository.")
	}
	for _, pr := range p.prs {
		if pr.State == "OPEN" && !pr.Cross && pr.Head == asked.Head && pr.Base == asked.Base {
			return p.refuse(m, "UNPROCESSABLE", fmt.Sprintf("A pull request already exists for %s:%s.", p.owner, asked.Head))
		}
	}
	pr := p.add(asked)
	if p.headAt != nil {
		if p.reviews == nil {
			p.reviews = map[int]*ReviewData{}
		}
		r := &ReviewData{HeadOID: p.headAt(asked.Head)}
		p.reviews[pr.Number] = r
		p.fill(pr.Number, r)
	}
	return p.data(map[string]any{m: map[string]any{"pullRequest": map[string]any{"id": pr.ID, "number": pr.Number, "url": pr.URL}}})
}

func (p *Pulls) find(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	var match []any
	for _, pr := range p.prs {
		if pr.Head != str(q, "head") || pr.Base != str(q, "base") {
			continue
		}
		var author any
		if pr.AuthorID != "" || pr.AuthorLogin != "" {
			author = map[string]any{"id": pr.AuthorID, "login": pr.AuthorLogin}
		}
		node := map[string]any{"id": pr.ID, "number": pr.Number, "url": pr.URL, "state": pr.State,
			"title": pr.Title, "body": pr.Body, "createdAt": pr.CreatedAt.Format(time.RFC3339),
			"baseRefName": pr.Base, "headRefName": pr.Head, "isCrossRepository": pr.Cross, "author": author}
		stackInto(node, pr.Stack)
		match = append(match, node)
	}
	more := len(match) > 20
	if more {
		match = match[len(match)-20:]
	}
	if match == nil {
		match = []any{}
	}
	return p.data(map[string]any{"repository": map[string]any{"id": p.repoID, "pullRequests": map[string]any{
		"pageInfo": map[string]any{"hasPreviousPage": more}, "nodes": match}}})
}

// SetBranchHead puts branch at commit oid for PullRequestsOfHead ("" : the repository has
// no such branch). Without it a branch is at the head of the newest pull request from it
// (its ReviewData.HeadOID), as one left where it was merged.
func (p *Pulls) SetBranchHead(branch, oid string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.heads == nil {
		p.heads = map[string]string{}
	}
	p.heads[branch] = oid
}

// ofHead answers PullRequestsOfHead: the open and merged pull requests from a branch, the
// newest first, and where the branch is.
func (p *Pulls) ofHead(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.refuse("repository", "NOT_FOUND", "Could not resolve to a Repository.")
	}
	head := str(q, "head")
	// The pull requests of the repository's own ref: a fork's branch of the same name is
	// another ref.
	nodes := []any{}
	at, open := "", false
	for i := len(p.prs) - 1; i >= 0 && len(nodes) < 20; i-- {
		pr := p.prs[i]
		if pr.Cross || pr.Head != head || (pr.State != "OPEN" && pr.State != "MERGED" && pr.State != "") {
			continue
		}
		oid := ""
		if r := p.reviews[pr.Number]; r != nil {
			oid = r.HeadOID
		}
		if at == "" {
			at = oid
		}
		open = open || pr.State == "OPEN" || pr.State == ""
		nodes = append(nodes, map[string]any{"number": pr.Number, "state": or(pr.State, "OPEN"), "baseRefName": pr.Base,
			"headRefName": pr.Head, "headRefOid": oid, "isCrossRepository": false})
	}
	set, wasSet := p.heads[head]
	if wasSet {
		at = set
	}
	// The branch is there when it has a commit, and while a pull request from it is open
	// (unless the test took it away).
	var ref any
	if (at != "" || (open && !wasSet)) && str(q, "ref") == "refs/heads/"+head {
		var target any
		if at != "" {
			target = map[string]any{"oid": at}
		}
		ref = map[string]any{"target": target, "associatedPullRequests": map[string]any{"nodes": nodes}}
	}
	return p.data(map[string]any{"repository": map[string]any{"ref": ref}})
}

func str(q Query, k string) string { s, _ := q.Variables[k].(string); return s }

// data is the answer {"data": d}, with the viewer and a rate limit.
func (p *Pulls) data(d map[string]any) answer {
	viewer := map[string]any{"id": p.viewerID, "login": p.viewerLogin, "databaseId": nil}
	if p.arts.viewerDBID != 0 {
		viewer["databaseId"] = p.arts.viewerDBID
	}
	d["viewer"] = viewer
	d["rateLimit"] = map[string]any{"limit": p.rateLimit, "remaining": p.rateRemaining, "resetAt": "2099-01-01T00:00:00Z", "cost": 1}
	b, err := json.Marshal(d)
	if err != nil {
		panic("fakegithub: " + err.Error())
	}
	return answer{data: string(b), status: http.StatusOK}
}

// refuse is GitHub's answer refusing field: null for it, with an error of typ.
func (p *Pulls) refuse(field, typ, message string) answer {
	a := p.data(map[string]any{field: nil})
	b, _ := json.Marshal([]any{map[string]any{"type": typ, "path": []any{field}, "message": message}})
	a.errors = string(b)
	return a
}
