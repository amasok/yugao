package fakegithub

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Others is GitHub's state of the open pull requests of several repositories, for the
// cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6.2): OthersPRs (the
// repositories' lists, aliased r0 …) and OthersSearch (the searches of the viewer's and
// the teams' review requests) answer from it, and Viewer when nothing else answers it.
//
//	others := fake.ServeOthers("me")
//	others.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "alice", Users: []string{"me"}})
//	others.InTeams("acme/frontend")
//
// OrgErrKind selects how Others fails an organization teams query in OthersSearch.
type OrgErrKind int

const (
	OrgErrPath     OrgErrKind = iota + 1 // path: ["org"], search aliases answered
	OrgErrNoPath                         // error without path, data non-null
	OrgErrNullData                       // data: null with GraphQL error
	OrgErrHTTP                           // HTTP status (e.g. 500)
)

type orgFailure struct {
	kind   OrgErrKind
	typ    string
	status int
}

type Others struct {
	mu          sync.Mutex
	viewer      string
	repos       map[string]*OtherRepo // owner/name, lower case
	teams       map[string]bool       // the teams the viewer is in (combined slugs, lower case)
	teamSlugs   map[string][]string   // owner (lower case) → combined slugs as given
	rawOrgTeams map[string][]string   // owner (lower case) → raw org teams override (for attacks)
	personal    map[string]bool       // owners (lower case) that are user accounts (NOT_FOUND)
	orgErr      map[string]orgFailure // owner (lower case, "" = all) → org error
	searchErr   map[string]string     // alias (direct, any) → the error type it fails with
	remaining   int
}

// OtherRepo is a repository of Others.
type OtherRepo struct {
	Owner, Name string
	// NameWithOwner is what GitHub answers as the repository's name (Owner/Name when "").
	NameWithOwner string
	// Error: the repository is answered null with a GraphQL error of this type
	// (FORBIDDEN, NOT_FOUND).
	Error string
	PRs   []OtherPR
}

// OtherPR is an open pull request of an OtherRepo.
type OtherPR struct {
	Number     int
	Title      string
	Draft      bool
	Head, Base string
	Cross      bool
	Author     string // "" answers a null author
	AuthorType string // User when ""
	UpdatedAt  time.Time
	Users      []string // the users asked to review
	Teams      []string // the teams asked (owner/slug)
	// Reviews and Comments are the counts the viewer's own pull request answers (search
	// mine only).
	Reviews, Comments int
	// HeadOID is the head's commit, Stack GitHub's stack it is in (stacks.go; nil: none).
	HeadOID string
	Stack   *Stack
}

// ServeOthers answers OthersPRs and OthersSearch for the viewer login (and Viewer, unless
// ServePulls answers it).
func (s *Server) ServeOthers(viewer string) *Others {
	o := &Others{viewer: viewer, repos: map[string]*OtherRepo{}, teams: map[string]bool{},
		teamSlugs: map[string][]string{}, rawOrgTeams: map[string][]string{},
		personal: map[string]bool{}, orgErr: map[string]orgFailure{}, searchErr: map[string]string{},
		remaining: 4999}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.others = o
	s.funcs["OthersPRs"] = o.othersPRs
	s.funcs["OthersSearch"] = o.othersSearch
	if _, ok := s.funcs["Viewer"]; !ok {
		s.funcs["Viewer"] = o.viewerAnswer
	}
	return o
}

// Repo adds (or replaces) repository owner/name with prs.
func (o *Others) Repo(owner, name string, prs ...OtherPR) *OtherRepo {
	o.mu.Lock()
	defer o.mu.Unlock()
	r := &OtherRepo{Owner: owner, Name: name, PRs: prs}
	o.repos[strings.ToLower(owner+"/"+name)] = r
	return r
}

// Edit changes repository owner/name under the lock.
func (o *Others) Edit(owner, name string, f func(*OtherRepo)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if r := o.repos[strings.ToLower(owner+"/"+name)]; r != nil {
		f(r)
	}
}

// InTeams makes the viewer a member of teams (owner/slug).
func (o *Others) InTeams(teams ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, t := range teams {
		lt := strings.ToLower(t)
		if o.teams[lt] {
			continue
		}
		o.teams[lt] = true
		if owner, _, ok := strings.Cut(lt, "/"); ok {
			o.teamSlugs[owner] = append(o.teamSlugs[owner], t)
		}
	}
}

// Personal marks owners as personal accounts (org returns NOT_FOUND).
func (o *Others) Personal(owners ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, owner := range owners {
		o.personal[strings.ToLower(owner)] = true
	}
}

// OrgTeams overrides the combinedSlug list returned by org for owner (pass no slugs
// to return an empty list).
func (o *Others) OrgTeams(owner string, slugs ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.rawOrgTeams[strings.ToLower(owner)] = append([]string{}, slugs...)
}

// ClearOrgTeams clears any OrgTeams override for owner.
func (o *Others) ClearOrgTeams(owner string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.rawOrgTeams, strings.ToLower(owner))
}

// FailOrg makes org queries for owner ("" for all owners) fail as kind.
func (o *Others) FailOrg(owner string, kind OrgErrKind, typ string, status int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	lo := strings.ToLower(owner)
	if kind == 0 {
		delete(o.orgErr, lo)
		return
	}
	o.orgErr[lo] = orgFailure{kind: kind, typ: typ, status: status}
}

// FailSearch makes the search alias ("direct" or "any") answer null with a GraphQL error
// of type typ ("" takes it away).
func (o *Others) FailSearch(alias, typ string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if typ == "" {
		delete(o.searchErr, alias)
		return
	}
	o.searchErr[alias] = typ
}

// Remaining sets the points left the answers say (of 5000).
func (o *Others) Remaining(n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.remaining = n
}

func (o *Others) rate() map[string]any {
	return map[string]any{"remaining": o.remaining, "limit": 5000, "cost": 1,
		"resetAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
}

func (o *Others) viewerAnswer(Query) answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	return jsonAnswer(map[string]any{"viewer": map[string]any{"id": "U_" + o.viewer, "login": o.viewer}, "rateLimit": o.rate()}, nil)
}

func jsonAnswer(data map[string]any, errs []map[string]any) answer {
	d, _ := json.Marshal(data)
	a := answer{data: string(d), status: http.StatusOK}
	if len(errs) > 0 {
		e, _ := json.Marshal(errs)
		a.errors = string(e)
	}
	return a
}

func (p OtherPR) node(withRequests bool, repo string) map[string]any {
	return p.nodeRequests(withRequests, withRequests, repo)
}

func (p OtherPR) nodeRequests(withUserReq, withTeamReq bool, repo string) map[string]any {
	n := map[string]any{"number": p.Number, "title": p.Title, "isDraft": p.Draft,
		"headRefName": p.Head, "baseRefName": p.Base, "isCrossRepository": p.Cross,
		"updatedAt": p.UpdatedAt.UTC().Format(time.RFC3339), "author": nil, "headRefOid": p.HeadOID}
	stackInto(n, p.Stack)
	if p.Author != "" {
		typ := p.AuthorType
		if typ == "" {
			typ = "User"
		}
		n["author"] = map[string]any{"login": p.Author, "__typename": typ}
	}
	if repo != "" {
		n["repository"] = map[string]any{"nameWithOwner": repo}
	}
	if withUserReq || withTeamReq {
		var reqs []any
		for _, u := range p.Users {
			rr := map[string]any{"__typename": "User"}
			if withUserReq {
				rr["login"] = u
			}
			reqs = append(reqs, map[string]any{"requestedReviewer": rr})
		}
		for _, t := range p.Teams {
			rr := map[string]any{"__typename": "Team"}
			if withTeamReq {
				rr["combinedSlug"] = t
			}
			reqs = append(reqs, map[string]any{"requestedReviewer": rr})
		}
		if len(reqs) > 10 {
			reqs = reqs[:10]
		}
		n["reviewRequests"] = map[string]any{"nodes": reqs}
	}
	return n
}

// newest are prs, the newest first.
func newest(prs []OtherPR) []OtherPR {
	out := append([]OtherPR(nil), prs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (o *Others) othersPRs(q Query) answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	data := map[string]any{"rateLimit": o.rate()}
	var errs []map[string]any
	for i := 0; ; i++ {
		owner, ok1 := q.Variables["o"+strconv.Itoa(i)].(string)
		name, ok2 := q.Variables["n"+strconv.Itoa(i)].(string)
		if !ok1 || !ok2 {
			break
		}
		alias := "r" + strconv.Itoa(i)
		r := o.repos[strings.ToLower(owner+"/"+name)]
		if r == nil || r.Error != "" {
			typ := "NOT_FOUND"
			if r != nil {
				typ = r.Error
			}
			data[alias] = nil
			errs = append(errs, map[string]any{"type": typ, "path": []string{alias}, "message": "Could not resolve to a Repository"})
			continue
		}
		nwo := r.NameWithOwner
		if nwo == "" {
			nwo = r.Owner + "/" + r.Name
		}
		prs := newest(r.PRs)
		var nodes []any
		for j, p := range prs {
			if j >= 30 {
				break
			}
			nodes = append(nodes, p.node(true, ""))
		}
		data[alias] = map[string]any{"nameWithOwner": nwo, "pullRequests": map[string]any{"totalCount": len(prs), "nodes": nodes}}
	}
	return jsonAnswer(data, errs)
}

// ownerOf is the owner of a search's "user:<owner>".
func ownerOf(query string) string {
	for _, f := range strings.Fields(query) {
		if v, ok := strings.CutPrefix(f, "user:"); ok {
			return strings.ToLower(v)
		}
	}
	return ""
}

func (o *Others) othersSearch(q Query) answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	hasOrg := strings.Contains(q.Query, "org:")
	ownerArg, _ := q.Variables["owner"].(string)
	if hasOrg {
		lo := strings.ToLower(ownerArg)
		f, ok := o.orgErr[lo]
		if !ok {
			f, ok = o.orgErr[""]
		}
		if ok {
			switch f.kind {
			case OrgErrHTTP:
				st := f.status
				if st == 0 {
					st = http.StatusInternalServerError
				}
				return answer{status: st, errors: `[{"message":"server error"}]`}
			case OrgErrNullData:
				e, _ := json.Marshal([]map[string]any{{"type": f.typ, "path": []string{"org"}, "message": "Resource not accessible by integration"}})
				return answer{status: http.StatusOK, data: "null", errors: string(e)}
			case OrgErrNoPath:
				return jsonAnswer(map[string]any{"direct": nil, "any": nil, "org": nil, "rateLimit": o.rate()},
					[]map[string]any{{"type": f.typ, "message": "Resource not accessible by integration"}})
			}
		}
	}
	data := map[string]any{"rateLimit": o.rate()}
	var errs []map[string]any
	for _, alias := range []string{"direct", "any", "mine"} {
		if typ := o.searchErr[alias]; typ != "" {
			data[alias] = nil
			errs = append(errs, map[string]any{"type": typ, "path": []string{alias}, "message": "Resource not accessible by integration"})
			continue
		}
		query, _ := q.Variables[alias].(string)
		owner := ownerOf(query)
		type hit struct {
			p    OtherPR
			repo string
		}
		var hits []hit
		for _, r := range o.repos {
			if strings.ToLower(r.Owner) != owner {
				continue
			}
			for _, p := range r.PRs {
				if alias == "mine" {
					if strings.EqualFold(p.Author, o.viewer) {
						hits = append(hits, hit{p, r.Owner + "/" + r.Name})
					}
					continue
				}
				if strings.EqualFold(p.Author, o.viewer) {
					continue
				}
				asked := false
				for _, u := range p.Users {
					asked = asked || strings.EqualFold(u, o.viewer)
				}
				if alias == "any" {
					for _, t := range p.Teams {
						asked = asked || o.teams[strings.ToLower(t)]
					}
				}
				if asked {
					hits = append(hits, hit{p, r.Owner + "/" + r.Name})
				}
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].p.UpdatedAt.After(hits[j].p.UpdatedAt) })
		var nodes []any
		for i, h := range hits {
			if i >= 100 {
				break
			}
			switch alias {
			case "any":
				nodes = append(nodes, h.p.nodeRequests(false, true, h.repo))
			case "mine":
				n := h.p.node(false, h.repo)
				n["reviews"] = map[string]any{"totalCount": h.p.Reviews}
				n["comments"] = map[string]any{"totalCount": h.p.Comments}
				nodes = append(nodes, n)
			default:
				nodes = append(nodes, h.p.node(false, h.repo))
			}
		}
		data[alias] = map[string]any{"issueCount": len(hits), "nodes": nodes}
	}
	if hasOrg {
		lo := strings.ToLower(ownerArg)
		f, ok := o.orgErr[lo]
		if !ok {
			f, ok = o.orgErr[""]
		}
		switch {
		case ok && f.kind == OrgErrPath:
			data["org"] = nil
			errs = append(errs, map[string]any{"type": f.typ, "path": []string{"org"}, "message": "Resource not accessible by integration"})
		case o.personal[lo]:
			data["org"] = nil
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []string{"org"}, "message": "Could not resolve to an Organization"})
		default:
			var slugs []string
			if raw, has := o.rawOrgTeams[lo]; has {
				slugs = raw
			} else if viewerArg, _ := q.Variables["viewer"].(string); strings.EqualFold(viewerArg, o.viewer) {
				slugs = o.teamSlugs[lo]
			}
			var nodes []any
			for i, s := range slugs {
				if i >= 100 {
					break
				}
				nodes = append(nodes, map[string]any{"combinedSlug": s})
			}
			data["org"] = map[string]any{"teams": map[string]any{"nodes": nodes}}
		}
	}
	return jsonAnswer(data, errs)
}
