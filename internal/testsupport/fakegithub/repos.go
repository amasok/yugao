package fakegithub

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OwnerRepos is GitHub's state of owners' repositories
// (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1 章): OwnerRepos (the pages of
// repositoryOwner.repositories, cursors "c<offset>") and OneRepo answer from it.
//
//	owners := fake.ServeOwnerRepos()
//	owners.Many("acme", 250)
//	owners.Owner("me", "User", fakegithub.Repo{NameWithOwner: "me/x", Archived: true})
type OwnerRepos struct {
	mu        sync.Mutex
	owners    map[string]*fakeOwner // lower-case login
	sso       map[string]bool
	remaining int
	cost      int
}

type fakeOwner struct {
	login, typ string
	repos      []Repo
	// total is the totalCount answered (len(repos) when 0).
	total int
}

// Repo is a repository of an owner as OwnerRepos answers it. Its texts are answered as
// they are (an attack may put anything in them).
type Repo struct {
	NameWithOwner string
	Private       bool
	Visibility    string // PUBLIC when ""
	Archived      bool
	Fork          bool
	Disabled      bool
	Locked        bool
	DiskUsage     any // a number when nil (1)
	PushedAt      time.Time
	DefaultBranch string // main when ""; "-" answers a null defaultBranchRef
}

// ServeOwnerRepos answers OwnerRepos and OneRepo.
func (s *Server) ServeOwnerRepos() *OwnerRepos {
	o := &OwnerRepos{owners: map[string]*fakeOwner{}, sso: map[string]bool{}, remaining: 4999, cost: 1}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.funcs["OwnerRepos"] = o.ownerRepos
	s.funcs["OneRepo"] = o.oneRepo
	return o
}

// Owner adds (or replaces) owner login of type typ (Organization or User) with repos.
func (o *OwnerRepos) Owner(login, typ string, repos ...Repo) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.owners[strings.ToLower(login)] = &fakeOwner{login: login, typ: typ, repos: repos}
}

// Many adds owner login (an Organization) with n repositories login/r0000 ….
func (o *OwnerRepos) Many(login string, n int) {
	repos := make([]Repo, n)
	for i := range repos {
		repos[i] = Repo{NameWithOwner: fmt.Sprintf("%s/r%04d", login, i)}
	}
	o.Owner(login, "Organization", repos...)
}

// Total answers n as the owner's totalCount.
func (o *OwnerRepos) Total(login string, n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.owners[strings.ToLower(login)].total = n
}

// SSO makes login's readings be refused by its SAML SSO.
func (o *OwnerRepos) SSO(login string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sso[strings.ToLower(login)] = true
}

// Remaining is the points answered as left (and spent, cost a query).
func (o *OwnerRepos) Remaining(n, cost int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.remaining, o.cost = n, cost
}

func (o *OwnerRepos) rate() map[string]any {
	return map[string]any{"remaining": o.remaining, "limit": 5000, "cost": o.cost,
		"resetAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
}

func (r Repo) node() map[string]any {
	vis := r.Visibility
	if vis == "" {
		vis = "PUBLIC"
	}
	var disk any = 1
	if r.DiskUsage != nil {
		disk = r.DiskUsage
	}
	n := map[string]any{"nameWithOwner": r.NameWithOwner, "isPrivate": r.Private, "visibility": vis,
		"isArchived": r.Archived, "isFork": r.Fork, "isDisabled": r.Disabled, "isLocked": r.Locked,
		"diskUsage": disk, "pushedAt": nil, "defaultBranchRef": map[string]any{"name": "main"}}
	if !r.PushedAt.IsZero() {
		n["pushedAt"] = r.PushedAt.UTC().Format(time.RFC3339)
	}
	switch r.DefaultBranch {
	case "":
	case "-":
		n["defaultBranchRef"] = nil
	default:
		n["defaultBranchRef"] = map[string]any{"name": r.DefaultBranch}
	}
	return n
}

func ssoError(path string) []map[string]any {
	return []map[string]any{{"type": "FORBIDDEN", "path": []string{path},
		"message": "Resource protected by organization SAML enforcement. You must grant your Personal Access token access to this organization."}}
}

func (o *OwnerRepos) ownerRepos(q Query) answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	login, _ := q.Variables["owner"].(string)
	lo := strings.ToLower(login)
	data := map[string]any{"rateLimit": o.rate(), "repositoryOwner": nil}
	if o.sso[lo] {
		return jsonAnswer(data, ssoError("repositoryOwner"))
	}
	ow, ok := o.owners[lo]
	if !ok {
		return jsonAnswer(data, []map[string]any{{"type": "NOT_FOUND", "path": []string{"repositoryOwner"},
			"message": "Could not resolve to a RepositoryOwner with the login of '" + login + "'."}})
	}
	start := 0
	if after, _ := q.Variables["after"].(string); after != "" {
		start, _ = strconv.Atoi(strings.TrimPrefix(after, "c"))
	}
	end := min(start+100, len(ow.repos))
	start = min(start, end)
	nodes := make([]map[string]any, 0, end-start)
	for _, r := range ow.repos[start:end] {
		nodes = append(nodes, r.node())
	}
	total := ow.total
	if total == 0 {
		total = len(ow.repos)
	}
	data["repositoryOwner"] = map[string]any{"__typename": ow.typ, "login": ow.login,
		"repositories": map[string]any{"totalCount": total,
			"pageInfo": map[string]any{"hasNextPage": end < len(ow.repos), "endCursor": "c" + strconv.Itoa(end)},
			"nodes":    nodes}}
	o.remaining -= o.cost
	return jsonAnswer(data, nil)
}

func (o *OwnerRepos) oneRepo(q Query) answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	owner, _ := q.Variables["owner"].(string)
	name, _ := q.Variables["name"].(string)
	data := map[string]any{"rateLimit": o.rate(), "repository": nil}
	if o.sso[strings.ToLower(owner)] {
		return jsonAnswer(data, ssoError("repository"))
	}
	if ow, ok := o.owners[strings.ToLower(owner)]; ok {
		for _, r := range ow.repos {
			if strings.EqualFold(r.NameWithOwner, owner+"/"+name) {
				data["repository"] = r.node()
				o.remaining -= o.cost
				return jsonAnswer(data, nil)
			}
		}
	}
	return jsonAnswer(data, []map[string]any{{"type": "NOT_FOUND", "path": []string{"repository"},
		"message": "Could not resolve to a Repository with the name '" + owner + "/" + name + "'."}})
}
