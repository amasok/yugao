package fakegithub

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	Teams  []string // the teams' node ids of a request
	Review string   // AddThreadReply's pending review ("" sent at once)
}

// Person is what GitHub answers for a user's login or a team's slug: its node id and its
// name (a test may give another name, or an id not of its form).
type Person struct {
	ID   string
	Name string
}

// AddUser makes login a user GitHub knows (node id "U_<login>"). A login it does not know
// is answered with null and a NOT_FOUND error, as GitHub does.
func (p *Pulls) AddUser(login string) { p.SetUser(login, Person{ID: "U_" + login, Name: login}) }

// SetUser makes GitHub answer user(login) with who.
func (p *Pulls) SetUser(login string, who Person) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.users == nil {
		p.users = map[string]Person{}
	}
	p.users[strings.ToLower(login)] = who
}

// AddTeam makes slug (without the organization) a team of the repository's owner (node id
// "T_<slug>"). A slug it does not know is answered with null, without an error.
func (p *Pulls) AddTeam(slug string) { p.SetTeam(slug, Person{ID: "T_" + slug, Name: slug}) }

// SetTeam makes GitHub answer team(slug) with who.
func (p *Pulls) SetTeam(slug string, who Person) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.teams == nil {
		p.teams = map[string]Person{}
	}
	p.teams[strings.ToLower(slug)] = who
}

// OwnerIsUser makes the repository's owner a user (it has no teams) or an organization
// again (the default).
func (p *Pulls) OwnerIsUser(user bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ownerIsUser = user
}

// TeamsError makes every team lookup answer null with an error of type typ
// (INSUFFICIENT_SCOPES for a token without read:org, FORBIDDEN); "" takes it away.
func (p *Pulls) TeamsError(typ string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.teamsError = typ
}

// RefuseRequests makes GitHub refuse every review request with message (a reviewer who is
// not a collaborator, say); "" takes it away.
func (p *Pulls) RefuseRequests(message string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requestRefusal = message
}

// Collaborators makes logins the repository's only collaborators: a review request drops
// any other user without an error, as GitHub does. Until it is called, every user is one.
func (p *Pulls) Collaborators(logins ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.collaborators = map[string]bool{}
	for _, l := range logins {
		p.collaborators[strings.ToLower(l)] = true
	}
}

// DropTeams makes a review request leave the teams asked out of the pull request's review
// requests (as a team's automatic assignment may, putting users in its place).
func (p *Pulls) DropTeams(drop bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.teamsDropped = drop
}

// OmitRequestList makes a review request's answer leave out the pull request's review
// requests (an answer not of the expected form).
func (p *Pulls) OmitRequestList(omit bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requestsUnlisted = omit
}

func (p *Pulls) ownerType() string {
	if p.ownerIsUser {
		return "User"
	}
	return "Organization"
}

// teamID is the node id of team "<org>/<slug>" (one AddTeam did not make is "T_<slug>").
func (p *Pulls) teamID(combined string) string {
	_, slug, _ := strings.Cut(combined, "/")
	if t, ok := p.teams[strings.ToLower(slug)]; ok {
		return t.ID
	}
	return "T_" + slug
}

// aliases are the variables of a lookup named prefix and a number, by their number.
func aliases(q Query, prefix string) []string {
	var out []string
	for i := 0; ; i++ {
		k := prefix + strconv.Itoa(i)
		if _, ok := q.Variables[k]; !ok {
			return out
		}
		out = append(out, k)
	}
}

func (p *Pulls) reviewerUsers(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := map[string]any{}
	var errs []any
	for _, a := range aliases(q, "u") {
		who, ok := p.users[strings.ToLower(str(q, a))]
		if !ok {
			d[a] = nil
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{a},
				"message": "Could not resolve to a User with the login of '" + str(q, a) + "'."})
			continue
		}
		d[a] = map[string]any{"id": who.ID, "login": who.Name}
	}
	return p.withErrors(p.data(d), errs)
}

func (p *Pulls) reviewerTeams(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !strings.EqualFold(str(q, "o"), p.owner) {
		return p.refuse("owner", "NOT_FOUND", "Could not resolve to a RepositoryOwner with the login of '"+str(q, "o")+"'.")
	}
	if p.ownerIsUser {
		return p.data(map[string]any{"owner": map[string]any{"__typename": "User"}})
	}
	owner := map[string]any{"__typename": "Organization"}
	var errs []any
	for _, a := range aliases(q, "t") {
		if p.teamsError != "" {
			owner[a] = nil
			errs = append(errs, map[string]any{"type": p.teamsError, "path": []any{"owner", a},
				"message": "Your token has not been granted the required scopes to execute this query."})
			continue
		}
		who, ok := p.teams[strings.ToLower(str(q, a))]
		if !ok {
			owner[a] = nil
			continue
		}
		owner[a] = map[string]any{"id": who.ID, "slug": who.Name}
	}
	return p.withErrors(p.data(map[string]any{"owner": owner}), errs)
}

// withErrors is a with errs as its GraphQL errors (none: a as it is).
func (p *Pulls) withErrors(a answer, errs []any) answer {
	if len(errs) > 0 {
		b, _ := json.Marshal(errs)
		a.errors = string(b)
	}
	return a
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
	p.servePending(s)
	p.serveReviewSend(s)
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
		node := map[string]any{"id": c.ID, "url": c.URL, "body": c.Body,
			"createdAt": c.CreatedAt.UTC().Format(time.RFC3339), "author": author}
		if c.ReviewState != "" {
			node["pullRequestReview"] = map[string]any{"state": c.ReviewState}
		}
		out = append(out, node)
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
	// starter: the thread's first comment's author (comments(first: 1)).
	starter := []any{}
	if len(t.Comments) > 0 {
		first := p.recent(t.Comments[:1])
		if m, ok := first[0].(map[string]any); ok {
			starter = append(starter, map[string]any{"id": m["id"], "author": m["author"]})
		}
	}
	return p.data(map[string]any{"node": map[string]any{"__typename": "PullRequestReviewThread",
		"isResolved": t.Resolved, "viewerCanReply": !t.CannotReply,
		"pullRequest": map[string]any{"id": pr.ID, "state": pr.State, "locked": p.locked[n], "baseRefName": p.baseOf(pr)},
		"starter":     map[string]any{"nodes": starter},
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
		"locked": p.locked[n], "baseRefName": p.baseOf(pr), "comments": map[string]any{"nodes": p.recent(cs)}}}})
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
	id, body, review := str(q, "t"), str(q, "b"), str(q, "r")
	p.writes = append(p.writes, Write{Op: "AddThreadReply", Target: id, Body: body, Review: review})
	n, t := p.thread(id)
	pr := p.pr(n)
	switch {
	case t == nil || pr == nil:
		return p.refuse("addPullRequestReviewThreadReply", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	case t.CannotReply || p.locked[n]:
		return p.refuse("addPullRequestReviewThreadReply", "FORBIDDEN", "Unable to reply to this thread.")
	}
	if review != "" {
		// Added to the viewer's pending review: only to the pending review of the thread's
		// pull request (openspec/changes/archive/2026-12-06-review-others design-pending.md 3 章).
		if rn, _ := p.pendingFor(review); rn != n {
			return p.refuse("addPullRequestReviewThreadReply", "NOT_FOUND", "Could not resolve to a node with the global id of '"+review+"'.")
		}
	}
	if r := p.reviews[n]; review == "" && r != nil && r.Pending != nil && or(r.Pending.Author, p.viewerLogin) == p.viewerLogin {
		// As GitHub: a reply without a review's id goes to the viewer's pending review.
		review = r.Pending.ID
	}
	c := p.made(pr.URL+"#discussion_r%d", "PRRC", body)
	state := "COMMENTED"
	if review != "" {
		c.ReviewState, state = "PENDING", "PENDING"
	}
	t.Comments = append(t.Comments, c)
	return p.data(map[string]any{"addPullRequestReviewThreadReply": map[string]any{"comment": map[string]any{
		"id": c.ID, "url": c.URL, "createdAt": c.CreatedAt.UTC().Format(time.RFC3339),
		"pullRequestReview": map[string]any{"state": state}}}})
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
	list := func(k string) []string {
		var out []string
		if vs, ok := q.Variables[k].([]any); ok {
			for _, v := range vs {
				if s, ok := v.(string); ok {
					out = append(out, s)
				}
			}
		}
		return out
	}
	users, teams := list("u"), list("t")
	p.writes = append(p.writes, Write{Op: "RequestReviews", Target: id, Users: users, Teams: teams})
	var pr *PR
	for i := range p.prs {
		if p.prs[i].ID == id {
			pr = &p.prs[i]
		}
	}
	if pr == nil {
		return p.refuse("requestReviews", "NOT_FOUND", "Could not resolve to a node with the global id of '"+id+"'.")
	}
	if p.requestRefusal != "" {
		return p.refuse("requestReviews", "UNPROCESSABLE", p.requestRefusal)
	}
	if p.reviews == nil {
		p.reviews = map[int]*ReviewData{}
	}
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
		p.reviews[pr.Number] = r
	}
	// The author is the pull request's: by id, or by login when a test gave only the login
	// (Add fills in the viewer, SetViewer's, when it gave neither).
	author, authorLogin := pr.AuthorID, pr.AuthorLogin
	if author == "" && authorLogin == "" {
		author, authorLogin = p.viewerID, p.viewerLogin
	}
	for _, u := range users {
		login := u
		if len(u) > 2 && u[:2] == "U_" {
			login = u[2:]
		}
		for l, who := range p.users {
			if who.ID == u {
				login = l
			}
		}
		// GitHub drops the pull request's author and, once the collaborators are set, a
		// user who is not one, without an error (docs/github.md の requestReviews).
		isAuthor := (author != "" && u == author) || (author == "" && strings.EqualFold(login, authorLogin))
		if isAuthor || (p.collaborators != nil && !p.collaborators[strings.ToLower(login)]) {
			continue
		}
		have := false
		for _, l := range r.Requested {
			have = have || l == login
		}
		if !have {
			r.Requested = append(r.Requested, login)
		}
	}
	for _, t := range teams {
		if p.teamsDropped {
			break
		}
		combined := p.owner + "/" + strings.TrimPrefix(t, "T_")
		for slug, who := range p.teams {
			if who.ID == t {
				combined = p.owner + "/" + slug
			}
		}
		if !slices.Contains(r.RequestedTeams, combined) {
			r.RequestedTeams = append(r.RequestedTeams, combined)
		}
	}
	if p.requestsUnlisted {
		return p.data(map[string]any{"requestReviews": map[string]any{"pullRequest": map[string]any{"id": id}}})
	}
	var nodes []any
	for _, login := range r.Requested {
		uid := "U_" + login
		if who, ok := p.users[strings.ToLower(login)]; ok {
			uid = who.ID
		}
		nodes = append(nodes, map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "id": uid}})
	}
	for _, combined := range r.RequestedTeams {
		slug := combined[strings.Index(combined, "/")+1:]
		tid := "T_" + slug
		if who, ok := p.teams[strings.ToLower(slug)]; ok {
			tid = who.ID
		}
		nodes = append(nodes, map[string]any{"requestedReviewer": map[string]any{"__typename": "Team", "id": tid}})
	}
	return p.data(map[string]any{"requestReviews": map[string]any{"pullRequest": map[string]any{"id": id,
		"reviewRequests": map[string]any{"totalCount": len(nodes), "nodes": nonNil(nodes)}}}})
}
