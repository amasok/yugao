package fakegithub

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"
)

// Clone starts another fake GitHub for t (closed when t ends) with a copy of s's state:
// the answers (Answer, Fail), the cuts (CutAfter), the queries received, the requests the
// HTTP server recorded, and the pull requests ServePulls serves (pulls, nil when s serves
// none). Nothing is shared: what the clone is asked or changes does not reach s, and the
// other way round. It is for a fixture built once and copied for each test (Issue #149).
//
// A state that holds a test's functions cannot be copied, and Clone returns an error
// instead: routes set with Handle, wrappers (Wrap), ServeOthers, and OnViewer. Branches
// and Commits are not copied either: the caller sets them again on pulls, for its own
// repository.
func (s *Server) Clone(t testing.TB) (c *Server, pulls *Pulls, err error) {
	t.Helper()
	s.mu.Lock()
	switch {
	case s.others != nil:
		err = errors.New("fakegithub: Clone of a server that serves Others")
	case s.pulls != nil && s.pulls.hasHook():
		err = errors.New("fakegithub: Clone of pulls with an OnViewer or OnUpdate hook")
	}
	if err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	answers := maps.Clone(s.answers)
	cuts := maps.Clone(s.cuts)
	queries := make([]Query, len(s.queries))
	for i, q := range s.queries {
		if q.Variables, err = cloneVars(q.Variables); err != nil {
			s.mu.Unlock()
			return nil, nil, err
		}
		queries[i] = q
	}
	var p *Pulls
	if s.pulls != nil {
		p = s.pulls.clone()
	}
	s.mu.Unlock()

	h, patterns, ok := s.Server.Clone(t)
	if !ok {
		return nil, nil, errors.New("fakegithub: Clone of a server with wrappers (Wrap)")
	}
	if !slices.Equal(patterns, append([]string{"POST /graphql"}, artifactRoutes...)) {
		return nil, nil, errors.New("fakegithub: Clone of a server with routes set by the test (Handle)")
	}
	c = &Server{Server: h, t: t, answers: answers, funcs: map[string]func(Query) answer{}, cuts: cuts, queries: queries}
	c.Handle("POST /graphql", c.graphql)
	c.handleArtifacts()
	if p != nil {
		c.servePulls(p)
	}
	return c, p, nil
}

// cloneVars is a copy of a query's variables (they came from JSON, and go back the same).
func cloneVars(v map[string]any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// hasHook reports whether p has an OnViewer or OnUpdate hook.
func (p *Pulls) hasHook() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.onViewer != nil || p.onUpdate != nil
}

// clone is a deep copy of p without its Branches function. Every field of Pulls is
// either copied here or said why not (TestCloneCopiesEveryField counts them).
func (p *Pulls) clone() *Pulls {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := &Pulls{
		owner: p.owner, name: p.name, repoID: p.repoID,
		viewerID: p.viewerID, viewerLogin: p.viewerLogin,
		noDrafts: p.noDrafts,
		heads:    maps.Clone(p.heads),
		// branch: a function of the test that set it (the caller sets it again)
		// commit, headAt: the same (Commits, HeadsAt; the caller sets them again)
		prs:     slices.Clone(p.prs),
		creates: slices.Clone(p.creates),
		now:     p.now,
		// onViewer: Clone refuses pulls that have one
		seq:           p.seq,
		rateLimit:     p.rateLimit,
		rateRemaining: p.rateRemaining,
		locked:        maps.Clone(p.locked),
		merges:        slices.Clone(p.merges),
		deletions:     slices.Clone(p.deletions),
		updates:       slices.Clone(p.updates), // the pointers' strings are not changed
		// onUpdate: Clone refuses pulls that have one
		users:            maps.Clone(p.users),
		teams:            maps.Clone(p.teams),
		ownerIsUser:      p.ownerIsUser,
		teamsError:       p.teamsError,
		requestRefusal:   p.requestRefusal,
		collaborators:    maps.Clone(p.collaborators),
		requestsUnlisted: p.requestsUnlisted,
		teamsDropped:     p.teamsDropped,
		arts:             p.arts.clone(),
		defaultBranch:    p.defaultBranch,
	}
	if p.reviews != nil {
		c.reviews = make(map[int]*ReviewData, len(p.reviews))
		for n, r := range p.reviews {
			c.reviews[n] = r.clone()
		}
	}
	for _, w := range p.writes {
		w.Users, w.Teams = slices.Clone(w.Users), slices.Clone(w.Teams)
		c.writes = append(c.writes, w)
	}
	for _, w := range p.reviewWrites {
		w.Threads = slices.Clone(w.Threads)
		c.reviewWrites = append(c.reviewWrites, w)
	}
	return c
}

// clone is a deep copy of r.
func (r *ReviewData) clone() *ReviewData {
	c := *r
	c.Checks = slices.Clone(r.Checks)
	c.Requested = slices.Clone(r.Requested)
	c.RequestedTeams = slices.Clone(r.RequestedTeams)
	c.Latest = slices.Clone(r.Latest)
	c.Reviews = slices.Clone(r.Reviews)
	c.Comments = slices.Clone(r.Comments)
	c.Threads = slices.Clone(r.Threads)
	for i := range c.Threads {
		c.Threads[i].Comments = slices.Clone(c.Threads[i].Comments)
	}
	if r.Pending != nil {
		pr := *r.Pending
		c.Pending = &pr
	}
	return &c
}
