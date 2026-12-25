package fakegithub

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A pull request's artifacts, which GitHub has in its REST API only
// (openspec/changes/archive/2026-12-25-pr-artifacts design.md 1 章, design-check.md): the list, in the order
// of the numbers, with commit_oid, per_page and page, and a Link header when there is a
// next page. A pull request without any answers an empty list. FailArtifacts puts a fault
// in.

// artifactsRoute is the route of the list (set by New; answered from what ServePulls serves).
const artifactsRoute = "GET /repos/{owner}/{repo}/pulls/{number}/artifacts"

// Artifact is one artifact of a pull request. AddArtifact fills what is left empty.
type Artifact struct {
	ID        int64
	Number    int
	Name      string
	Type      string // generic by default
	Body      string
	Creator   string // the viewer by default
	CreatorID int64
	Updater   string // updated_by_actor (null when UpdaterID is 0)
	UpdaterID int64
	CommitOID string // null when ""
	CreatedAt time.Time
	UpdatedAt time.Time
	// Extra are keys added to the element, or put in place of its own (a key of a later
	// version of the API, a value not of its form). Omit are keys left out.
	Extra map[string]any
	Omit  []string
}

// ArtifactsFault is what the list of a pull request's artifacts does instead of answering.
type ArtifactsFault struct {
	// Status, when not 0, is answered with Message (GitHub's {"message": …}) and Header.
	Status  int
	Message string
	Header  map[string]string
	// Redirect, when set, is answered as a 302 to this URL.
	Redirect string
	// Body, when set, is the answer's body as it is (a 200): what is not a list.
	Body string
	// LargeOver, when not 0, answers a page asked with a per_page above it with more than
	// 8 MiB (white space, then the list), as a page with long bodies would be.
	LargeOver int
	// Times is how many requests the fault answers (0: all of them).
	Times int
}

// artifacts is the artifacts' state of Pulls.
type artifacts struct {
	viewerDBID int64
	byPR       map[int][]Artifact
	faults     map[int]*ArtifactsFault
	seq        int64
	puts       []ArtifactPut     // those that arrived (artifact_put.go)
	putFault   *ArtifactPutFault // what the next puts do
	foldNames  bool              // names that differ in case only are the same one
}

func newArtifacts() *artifacts {
	return &artifacts{viewerDBID: 1001, byPR: map[int][]Artifact{}, faults: map[int]*ArtifactsFault{}}
}

func (a *artifacts) clone() *artifacts {
	c := &artifacts{viewerDBID: a.viewerDBID, seq: a.seq, byPR: map[int][]Artifact{}, faults: map[int]*ArtifactsFault{},
		puts: slices.Clone(a.puts), putFault: a.putFault.clone(), foldNames: a.foldNames}
	for n, as := range a.byPR {
		for _, x := range as {
			x.Extra, x.Omit = maps.Clone(x.Extra), slices.Clone(x.Omit)
			c.byPR[n] = append(c.byPR[n], x)
		}
	}
	for n, f := range a.faults {
		g := *f
		g.Header = maps.Clone(f.Header)
		c.faults[n] = &g
	}
	return c
}

// ViewerDatabaseID is the number of the viewer's account (viewer.databaseId, and the id
// of a creator in the REST API): 1001 until SetViewerDatabaseID.
func (p *Pulls) ViewerDatabaseID() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.arts.viewerDBID
}

// SetViewerDatabaseID changes the number of the viewer's account (0: GitHub gives null).
func (p *Pulls) SetViewerDatabaseID(id int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arts.viewerDBID = id
}

// AddArtifact adds a to pull request number, filling in what was left empty: an id, the
// next number, the type generic, the viewer as its creator, and the fake's time.
func (p *Pulls) AddArtifact(number int, a Artifact) Artifact {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.arts
	st.seq++
	if a.ID == 0 {
		a.ID = 9000 + st.seq
	}
	if a.Number == 0 {
		for _, x := range st.byPR[number] {
			a.Number = max(a.Number, x.Number)
		}
		a.Number++
	}
	if a.Type == "" {
		a.Type = "generic"
	}
	if a.Creator == "" && a.CreatorID == 0 {
		a.Creator, a.CreatorID = p.viewerLogin, st.viewerDBID
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = p.now
	}
	if a.UpdatedAt.IsZero() {
		a.UpdatedAt = a.CreatedAt
	}
	st.byPR[number] = append(st.byPR[number], a)
	slices.SortStableFunc(st.byPR[number], func(x, y Artifact) int { return x.Number - y.Number })
	return a
}

// EditArtifact changes the artifact art (its number) of pull request number with f; it
// reports whether there is one.
func (p *Pulls) EditArtifact(number, art int, f func(a *Artifact)) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.arts.byPR[number] {
		if p.arts.byPR[number][i].Number == art {
			f(&p.arts.byPR[number][i])
			return true
		}
	}
	return false
}

// RemoveArtifact deletes the artifact art (its number) of pull request number.
func (p *Pulls) RemoveArtifact(number, art int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arts.byPR[number] = slices.DeleteFunc(p.arts.byPR[number], func(a Artifact) bool { return a.Number == art })
}

// FailArtifacts makes the list of pull request number's artifacts do f (nil: answer again).
func (p *Pulls) FailArtifacts(number int, f *ArtifactsFault) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f == nil {
		delete(p.arts.faults, number)
		return
	}
	g := *f
	g.Header = maps.Clone(f.Header)
	p.arts.faults[number] = &g
}

func (a Artifact) element() map[string]any {
	m := map[string]any{
		"id": a.ID, "number": a.Number, "name": a.Name, "type": a.Type, "body": a.Body,
		"creator":          map[string]any{"login": a.Creator, "id": a.CreatorID},
		"updated_by_actor": nil, "commit_oid": nil,
		"created_at": a.CreatedAt.UTC().Format(time.RFC3339), "updated_at": a.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if a.UpdaterID != 0 {
		m["updated_by_actor"] = map[string]any{"login": a.Updater, "id": a.UpdaterID}
	}
	if a.CommitOID != "" {
		m["commit_oid"] = a.CommitOID
	}
	maps.Copy(m, a.Extra)
	for _, k := range a.Omit {
		delete(m, k)
	}
	return m
}

// listArtifacts answers the route. Without ServePulls, or for another repository, it is a
// request nobody expects.
func (s *Server) listArtifacts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.pulls
	s.mu.Unlock()
	number, err := strconv.Atoi(r.PathValue("number"))
	if p == nil || err != nil || r.PathValue("owner") != p.owner || r.PathValue("repo") != p.name {
		s.t.Errorf("fakegithub: unexpected request %s %s", r.Method, r.URL.Path)
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	}
	p.mu.Lock()
	fault := p.arts.faults[number]
	if fault != nil {
		f := *fault
		if fault.Times > 0 {
			if fault.Times--; fault.Times == 0 {
				delete(p.arts.faults, number)
			}
		}
		fault = &f
	}
	head := ""
	if rv := p.reviews[number]; rv != nil {
		head = rv.HeadOID
	}
	found := p.pr(number) != nil
	all := slices.Clone(p.arts.byPR[number])
	p.mu.Unlock()

	q := r.URL.Query()
	perPage, page := 30, 1
	if v := q.Get("per_page"); v != "" {
		perPage, _ = strconv.Atoi(v)
	}
	if v := q.Get("page"); v != "" {
		page, _ = strconv.Atoi(v)
	}
	if perPage < 1 || perPage > 100 || page < 1 {
		restError(w, http.StatusUnprocessableEntity, "Validation Failed", nil)
		return
	}
	if fault != nil {
		switch {
		case fault.Redirect != "":
			w.Header().Set("Location", fault.Redirect)
			w.WriteHeader(http.StatusFound)
			return
		case fault.Status != 0:
			restError(w, fault.Status, fault.Message, fault.Header)
			return
		case fault.Body != "":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, fault.Body)
			return
		}
	}
	if !found {
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	}
	// commit_oid: current (the default) is those bound to the head or to nothing; a commit
	// is those bound to it or to nothing; all is every one.
	if oid := q.Get("commit_oid"); oid != "all" {
		if oid == "" || oid == "current" {
			oid = head
		}
		all = slices.DeleteFunc(all, func(a Artifact) bool { return a.CommitOID != "" && a.CommitOID != oid })
	}
	from := min((page-1)*perPage, len(all))
	to := min(from+perPage, len(all))
	out := make([]map[string]any, 0, to-from)
	for _, a := range all[from:to] {
		out = append(out, a.element())
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic("fakegithub: " + err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	if to < len(all) {
		next := *r.URL
		nq := next.Query()
		nq.Set("page", strconv.Itoa(page+1))
		next.RawQuery = nq.Encode()
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s>; rel="next"`, r.Host, next.String()))
	}
	if fault != nil && fault.LargeOver > 0 && perPage > fault.LargeOver {
		fmt.Fprint(w, strings.Repeat(" ", 8<<20))
	}
	w.Write(b)
}

// restError answers status with GitHub's REST error form.
func restError(w http.ResponseWriter, status int, message string, header map[string]string) {
	for k, v := range header {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]string{"message": message})
	w.Write(b)
}
