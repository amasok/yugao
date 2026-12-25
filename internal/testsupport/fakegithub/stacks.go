package fakegithub

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// GitHub's stacks of pull requests (openspec/changes/stacked-prs design-github.md 1.1・2):
// the read-only fields stack and stackEntry of a PullRequest, a stack's pull requests
// (StackPulls), and the merge of several by REST (ServeStackMerges). The values are given as
// they are set, so that a test can give what is not of a stack's form.

// Stack is the stack a pull request is in: the stack's number, how many pull requests it
// has, the pull request's position in it (1 is the bottom) and the branch under its bottom.
type Stack struct {
	Number, Size, Position int
	Base                   string
	// Queued: the pull request is in the merge queue.
	Queued bool
}

// stackInto puts the fields stack and stackEntry of s into the pull request's node n
// (both null when s is nil).
func stackInto(n map[string]any, s *Stack) {
	if s == nil {
		n["stack"], n["stackEntry"] = nil, nil
		return
	}
	n["stack"] = map[string]any{"number": s.Number, "size": s.Size, "baseRefName": s.Base}
	n["stackEntry"] = map[string]any{"position": s.Position}
}

// SetStack puts pull request number into the stack s (nil: out of any).
func (p *Pulls) SetStack(number int, s *Stack) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.prs {
		if p.prs[i].Number == number {
			p.prs[i].Stack = s
		}
	}
}

// EditPull changes pull request number with f (its Stack is a copy).
func (p *Pulls) EditPull(number int, f func(pr *PR)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pr := p.pr(number); pr != nil {
		if pr.Stack != nil {
			s := *pr.Stack
			pr.Stack = &s
		}
		f(pr)
	}
}

// stackPullNode is a pull request as StackPulls asks for it.
func (p *Pulls) stackPullNode(pr *PR) map[string]any {
	r := p.reviews[pr.Number]
	if r == nil {
		r = &ReviewData{}
	}
	return map[string]any{"__typename": "PullRequest", "id": pr.ID, "number": pr.Number, "title": pr.Title, "state": pr.State,
		"merged": pr.State == "MERGED", "isDraft": pr.Draft, "viewerDidAuthor": pr.AuthorID == p.viewerID,
		"isInMergeQueue": pr.Stack != nil && pr.Stack.Queued,
		"headRefName":    or(r.HeadRef, pr.Head), "headRefOid": r.HeadOID, "baseRefName": or(r.BaseRef, pr.Base),
		"author":         map[string]any{"login": pr.AuthorLogin},
		"baseRepository": map[string]any{"nameWithOwner": or(r.BaseRepo, p.owner+"/"+p.name)}, "mergeCommit": mergeCommit(pr, r)}
}

// ofStack are the pull requests of stack number, from its bottom.
func (p *Pulls) ofStack(number int) []*PR {
	var out []*PR
	for i := range p.prs {
		if s := p.prs[i].Stack; s != nil && s.Number == number {
			out = append(out, &p.prs[i])
		}
	}
	slices.SortStableFunc(out, func(a, b *PR) int { return a.Stack.Position - b.Stack.Position })
	return out
}

// stackPulls answers StackPulls: pull requests by their ids, and the stack of one.
func (p *Pulls) stackPulls(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids, _ := q.Variables["ids"].([]any)
	nodes, errs := []any{}, []any{}
	for i, v := range ids {
		id, _ := v.(string)
		pr := p.prByID(id)
		if pr == nil {
			nodes = append(nodes, nil)
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{"nodes", i},
				"message": "Could not resolve to a node with the global id of '" + id + "'."})
			continue
		}
		nodes = append(nodes, p.stackPullNode(pr))
	}
	d := map[string]any{"nodes": nodes, "node": nil}
	if of := p.prByID(str(q, "of")); of == nil {
		errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{"node"}, "message": "Could not resolve to a node."})
	} else if s := of.Stack; s == nil {
		d["node"] = map[string]any{"stack": nil}
	} else {
		in := []any{}
		for _, pr := range p.ofStack(s.Number) {
			in = append(in, map[string]any{"position": pr.Stack.Position, "pullRequest": p.stackPullNode(pr)})
		}
		d["node"] = map[string]any{"stack": map[string]any{"number": s.Number, "size": s.Size, "baseRefName": s.Base,
			"entries": map[string]any{"totalCount": len(in), "pageInfo": map[string]any{"hasNextPage": false}, "nodes": in}}}
	}
	a := p.data(d)
	if len(errs) > 0 {
		b, _ := json.Marshal(errs)
		a.errors = string(b)
	}
	return a
}

// StackMerges is GitHub's merge of pull requests of a stack by REST (PUT
// …/merge-async, GET …/merge-async/{uuid}). A merge asked for stays pending until the test
// gives its result (Finish, FailMerge), so that a test waits for nothing but its signal.
type StackMerges struct {
	s *Server
	p *Pulls

	mu     sync.Mutex
	asks   []StackAsk
	gets   int
	reqs   map[string]*stackReq
	last   *stackReq
	next   StackFault
	nextIn StackFault
	seq    int
	onAsk  func()
	onGet  func(n int)
}

// StackAsk is one merge asked, as its body said it.
type StackAsk struct {
	Number                 int
	SHA, Method, Action    string
	Bypass                 bool
	Header                 http.Header
	AcceptedUUID, Existing string // what it was answered with (202, 409)
}

// StackFault is what the next request is answered with, in place of what GitHub would.
type StackFault struct {
	Status  int // an error of this status with Message
	Message string
	Body    string // this body with Status (200 when 0)
	// Redirect answers 307 to this address.
	Redirect string
	// Cut closes the connection after doing what was asked.
	Cut bool
	// Enqueue answers a merge asked with 200 enqueued.
	Enqueue bool
	// Status 0 with only Details set: a 409 of a request with these details.
	Details map[string]any
}

func (f StackFault) none() bool {
	return f.Status == 0 && f.Body == "" && f.Redirect == "" && !f.Cut && !f.Enqueue && f.Details == nil
}

type stackReq struct {
	uuid    string
	ask     StackAsk
	status  string
	message string
	sha     string
	gone    bool
}

// ServeStackMerges answers the merges of stacks for p's repository.
func (s *Server) ServeStackMerges(p *Pulls) *StackMerges {
	m := &StackMerges{s: s, p: p, reqs: map[string]*stackReq{}}
	s.Handle("PUT /repos/{owner}/{repo}/pulls/{number}/merge-async", m.put)
	s.Handle("GET /repos/{owner}/{repo}/pulls/{number}/merge-async/{uuid}", m.get)
	return m
}

// Asks are the merges asked so far (refused ones too).
func (m *StackMerges) Asks() []StackAsk {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asks)
}

// Gets is how many times a result was asked for.
func (m *StackMerges) Gets() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gets
}

// NextAsk and NextGet make the next request of each kind do f.
func (m *StackMerges) NextAsk(f StackFault) { m.mu.Lock(); m.next = f; m.mu.Unlock() }
func (m *StackMerges) NextGet(f StackFault) { m.mu.Lock(); m.nextIn = f; m.mu.Unlock() }

// OnAsk runs f as a merge asked arrives, before GitHub looks at it; OnGet runs f with the
// count of the results asked, before the answer.
func (m *StackMerges) OnAsk(f func())      { m.mu.Lock(); m.onAsk = f; m.mu.Unlock() }
func (m *StackMerges) OnGet(f func(n int)) { m.mu.Lock(); m.onGet = f; m.mu.Unlock() }

// Finish merges what the last request asked: its pull request and those under it.
func (m *StackMerges) Finish() {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.last
	if r == nil || r.status != "pending" {
		m.s.t.Errorf("fakegithub: Finish without a pending merge")
		return
	}
	r.status, r.message, r.sha = "merged", "Pull Request successfully merged", m.p.MergeStack(r.ask.Number)
}

// FailMerge ends the last request with a failure: none is merged.
func (m *StackMerges) FailMerge(message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last != nil {
		m.last.status, m.last.message = "failed", message
	}
}

// Forget makes GitHub no longer know the last request (24 hours after its last change).
func (m *StackMerges) Forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last != nil {
		m.last.gone = true
	}
}

// MergeStack merges pull request number and those under it of its stack, and puts what is
// left on the stack's base; it returns the commit made.
func (p *Pulls) MergeStack(number int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	top := p.pr(number)
	if top == nil || top.Stack == nil {
		return ""
	}
	sha, moved := "", false
	for _, pr := range p.ofStack(top.Stack.Number) {
		r := p.reviews[pr.Number]
		switch {
		case pr.Stack.Position <= top.Stack.Position:
			pr.State = "MERGED"
			if r != nil {
				sha = r.MergeCommit
			}
		case !moved:
			moved = true
			pr.Base = top.Stack.Base
			if r != nil && r.BaseRef != "" {
				r.BaseRef = top.Stack.Base
			}
		}
	}
	return sha
}

func (m *StackMerges) pull(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || r.PathValue("owner") != m.p.owner || r.PathValue("repo") != m.p.name {
		m.s.t.Errorf("fakegithub: unexpected request %s %s", r.Method, r.URL.Path)
		restError(w, http.StatusNotFound, "Not Found", nil)
		return 0, false
	}
	return n, true
}

// fault answers as f says (true when it did).
func (f StackFault) answer(w http.ResponseWriter) bool {
	switch {
	case f.Redirect != "":
		w.Header().Set("Location", f.Redirect)
		w.WriteHeader(http.StatusTemporaryRedirect)
	case f.Body != "":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(max(f.Status, http.StatusOK))
		fmt.Fprint(w, f.Body)
	case f.Status != 0:
		restError(w, f.Status, f.Message, nil)
	default:
		return false
	}
	return true
}

func cut(s *Server, w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
			return
		}
	}
	s.t.Errorf("fakegithub: cannot cut the connection")
}

func stackAnswer(w http.ResponseWriter, code int, status string, details map[string]any) {
	// Keys yugao does not know: GitHub adds some without a new version.
	d := maps.Clone(details)
	d["new_detail"] = map[string]any{"x": 1}
	b, _ := json.Marshal(map[string]any{"status": status, "details": d, "new_key": []int{1}})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func (r *stackReq) details() map[string]any {
	switch r.status {
	case "pending":
		return map[string]any{"message": "Merge in progress", "uuid": r.uuid, "merge_method": r.ask.Method, "merge_action": r.ask.Action,
			"expected_head_sha": r.ask.SHA, "bypass_rules": r.ask.Bypass}
	case "merged":
		return map[string]any{"message": r.message, "sha": r.sha}
	}
	return map[string]any{"message": r.message}
}

func (m *StackMerges) put(w http.ResponseWriter, r *http.Request) {
	n, ok := m.pull(w, r)
	if !ok {
		return
	}
	var body struct {
		SHA    string `json:"sha"`
		Method string `json:"merge_method"`
		Action string `json:"merge_action"`
		Bypass bool   `json:"bypass_rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		restError(w, http.StatusBadRequest, "Problems parsing JSON", nil)
		return
	}
	m.mu.Lock()
	hook := m.onAsk
	m.mu.Unlock()
	if hook != nil {
		hook()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.next
	m.next = StackFault{}
	m.asks = append(m.asks, StackAsk{Number: n, SHA: body.SHA, Method: body.Method, Action: body.Action, Bypass: body.Bypass, Header: r.Header.Clone()})
	ask := &m.asks[len(m.asks)-1]
	if f.answer(w) {
		return
	}
	if f.Details != nil {
		stackAnswer(w, http.StatusConflict, "pending", f.Details)
		return
	}
	code, status, details, refusal := m.ask(n, ask, f.Enqueue)
	switch {
	case f.Cut:
		cut(m.s, w)
	case refusal != "":
		restError(w, code, refusal, nil)
	default:
		stackAnswer(w, code, status, details)
	}
}

func (m *StackMerges) ask(n int, ask *StackAsk, enqueue bool) (code int, status string, details map[string]any, refusal string) {
	p := m.p
	p.mu.Lock()
	defer p.mu.Unlock()
	pr := p.pr(n)
	if pr == nil {
		return http.StatusNotFound, "", nil, "Not Found"
	}
	r := p.reviews[n]
	if r == nil {
		r = &ReviewData{}
	}
	allowed := map[string]bool{"merge": !r.NoMerge, "squash": !r.NoSquash, "rebase": !r.NoRebase}
	switch {
	case pr.State == "MERGED":
		return http.StatusOK, "merged", map[string]any{"message": "Pull Request is already merged", "sha": r.MergeCommit}, ""
	case m.last != nil && m.last.status == "pending":
		ask.Existing = m.last.uuid
		return http.StatusConflict, "pending", m.last.details(), ""
	case pr.State != "OPEN":
		return http.StatusUnprocessableEntity, "", nil, "Pull request is not open"
	case r.HeadOID != ask.SHA:
		return http.StatusConflict, "", nil, "Head branch was modified. Review and try the merge again."
	case !allowed[ask.Method]:
		return http.StatusUnprocessableEntity, "", nil, "Merge method is not allowed on this repository"
	case r.MergeRefusal != "":
		return http.StatusForbidden, "", nil, r.MergeRefusal
	}
	if enqueue {
		return http.StatusOK, "enqueued", map[string]any{"message": "Added to the merge queue"}, ""
	}
	m.seq++
	req := &stackReq{uuid: fmt.Sprintf("0a1b2c3d-0000-4000-8000-%012x", m.seq), ask: *ask, status: "pending"}
	m.reqs[req.uuid], m.last = req, req
	ask.AcceptedUUID = req.uuid
	return http.StatusAccepted, "pending", req.details(), ""
}

func (m *StackMerges) get(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.pull(w, r); !ok {
		return
	}
	m.mu.Lock()
	m.gets++
	n, hook := m.gets, m.onGet
	m.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.nextIn
	m.nextIn = StackFault{}
	if f.answer(w) {
		return
	}
	if f.Cut {
		cut(m.s, w)
		return
	}
	req := m.reqs[strings.ToLower(r.PathValue("uuid"))]
	if req == nil || req.gone {
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	}
	stackAnswer(w, http.StatusOK, req.status, req.details())
}
