package fakegithub

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Putting an artifact on a pull request (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 6・9
// 章): PUT …/artifacts/{name} replaces the viewer's artifact of that name, or makes one,
// whoever else has one of the same name; ArtifactPull (GraphQL) reads the pull request and
// the viewer before it. ArtifactPuts are the puts that arrived; FailArtifactPut puts a
// fault in.

const artifactPutRoute = "PUT /repos/{owner}/{repo}/pulls/{number}/artifacts/{name}"

// artifactRoutes are the routes New sets for the artifacts.
var artifactRoutes = []string{artifactsRoute, artifactPutRoute}

func (s *Server) handleArtifacts() {
	s.Handle(artifactsRoute, s.listArtifacts)
	s.Handle(artifactPutRoute, s.putArtifact)
}

// ArtifactPut is one put that arrived (one refused or cut too).
type ArtifactPut struct {
	Number int    // the pull request
	Name   string // as the path has it, unescaped
	Path   string // the path as it was sent
	Token  string // the Authorization header
	Type   string
	Body   string
	Commit string
	Done   bool // the artifact was put
}

// ArtifactPutFault is what a put does instead of being answered.
type ArtifactPutFault struct {
	// Status, when not 0, is answered with Message and Header, and nothing is put.
	Status  int
	Message string
	Header  map[string]string
	// Redirect, when set, is answered as a 307 to this URL (nothing is put).
	Redirect string
	// Cut closes the connection with nothing put; CutAfter, once the artifact is put.
	Cut, CutAfter bool
	// Answer are keys put in place of the answer's own, the artifact put as it was sent
	// (AnswerStatus: the status in place of 200 or 201); Raw is the answer's body as it is.
	Answer       map[string]any
	AnswerStatus int
	Raw          string
	// Times is how many puts the fault meets (0: all of them).
	Times int
}

func (f *ArtifactPutFault) clone() *ArtifactPutFault {
	if f == nil {
		return nil
	}
	g := *f
	g.Header, g.Answer = maps.Clone(f.Header), maps.Clone(f.Answer)
	return &g
}

// ArtifactPuts are the puts that arrived, in order.
func (p *Pulls) ArtifactPuts() []ArtifactPut {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.arts.puts)
}

// Artifacts are the artifacts of pull request number.
func (p *Pulls) Artifacts(number int) []Artifact {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.arts.byPR[number])
}

// FailArtifactPut makes the puts do f (nil: be answered again).
func (p *Pulls) FailArtifactPut(f *ArtifactPutFault) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arts.putFault = f.clone()
}

// FoldArtifactNames makes a put take a name that differs in case only for the same one, as
// GitHub might (it does not, as far as is known).
func (p *Pulls) FoldArtifactNames(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.arts.foldNames = on
}

func hangUp(s *Server, w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		s.t.Errorf("fakegithub: cannot cut the connection")
		return
	}
	if conn, _, err := hj.Hijack(); err == nil {
		_ = conn.Close()
	}
}

func (s *Server) putArtifact(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.pulls
	s.mu.Unlock()
	number, err := strconv.Atoi(r.PathValue("number"))
	if p == nil || err != nil || r.PathValue("owner") != p.owner || r.PathValue("repo") != p.name {
		s.t.Errorf("fakegithub: unexpected request %s %s", r.Method, r.URL.Path)
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var in struct {
		Type   string  `json:"type"`
		Body   *string `json:"body"`
		Commit string  `json:"commit_oid"`
	}
	bad := json.Unmarshal(raw, &in) != nil || in.Body == nil
	put := ArtifactPut{Number: number, Name: r.PathValue("name"), Path: r.URL.EscapedPath(), Token: r.Header.Get("Authorization"),
		Type: in.Type, Commit: in.Commit}
	if in.Body != nil {
		put.Body = *in.Body
	}

	p.mu.Lock()
	fault := p.arts.putFault.clone()
	if f := p.arts.putFault; f != nil && f.Times > 0 {
		if f.Times--; f.Times == 0 {
			p.arts.putFault = nil
		}
	}
	if fault == nil {
		fault = &ArtifactPutFault{}
	}
	pr := p.pr(number)
	refused := fault.Status != 0 || fault.Redirect != "" || fault.Cut
	put.Done = !refused && !bad && pr != nil && !allDigits(put.Name)
	var made Artifact
	status := http.StatusOK
	if put.Done {
		made, status = p.arts.put(p.viewerLogin, p.now, put)
	}
	p.arts.puts = append(p.arts.puts, put)
	p.mu.Unlock()

	switch {
	case fault.Cut:
		hangUp(s, w)
		return
	case fault.Redirect != "":
		w.Header().Set("Location", fault.Redirect)
		w.WriteHeader(http.StatusTemporaryRedirect)
		return
	case fault.Status != 0:
		restError(w, fault.Status, fault.Message, fault.Header)
		return
	case pr == nil:
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	case !put.Done:
		restError(w, http.StatusUnprocessableEntity, "Validation Failed", nil)
		return
	case fault.CutAfter:
		hangUp(s, w)
		return
	}
	el := made.element()
	maps.Copy(el, fault.Answer)
	if fault.AnswerStatus != 0 {
		status = fault.AnswerStatus
	}
	b, _ := json.Marshal(el)
	if fault.Raw != "" {
		b = []byte(fault.Raw)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func allDigits(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) < 0
}

// put replaces the viewer's artifact of the put's name (200), or makes one (201).
func (a *artifacts) put(login string, now time.Time, in ArtifactPut) (Artifact, int) {
	a.seq++
	at := now.Add(time.Duration(a.seq) * time.Second)
	as := a.byPR[in.Number]
	for i := range as {
		same := as[i].Name == in.Name || a.foldNames && strings.EqualFold(as[i].Name, in.Name)
		if as[i].CreatorID != a.viewerDBID || !same {
			continue
		}
		as[i].Type, as[i].Body, as[i].CommitOID = in.Type, in.Body, in.Commit
		as[i].Updater, as[i].UpdaterID, as[i].UpdatedAt = login, a.viewerDBID, at
		return as[i], http.StatusOK
	}
	x := Artifact{ID: 9000 + a.seq, Number: 1, Name: in.Name, Type: in.Type, Body: in.Body, CommitOID: in.Commit,
		Creator: login, CreatorID: a.viewerDBID, CreatedAt: at, UpdatedAt: at}
	for _, o := range as {
		x.Number = max(x.Number, o.Number+1)
	}
	a.byPR[in.Number] = append(as, x)
	return x, http.StatusCreated
}

// artifactPull answers the reading of a pull request and the viewer before a put.
func (p *Pulls) artifactPull(q Query) answer {
	p.mu.Lock()
	defer p.mu.Unlock()
	viewer := map[string]any{"id": p.viewerID, "login": p.viewerLogin, "databaseId": nil}
	if p.arts.viewerDBID != 0 {
		viewer["databaseId"] = p.arts.viewerDBID
	}
	data := map[string]any{"viewer": viewer, "repository": nil}
	if str(q, "o") != p.owner || str(q, "n") != p.name {
		return p.data(data)
	}
	pr := p.pr(intVar(q, "number", 0))
	if pr == nil {
		data["repository"] = map[string]any{"pullRequest": nil}
		return p.data(data)
	}
	repo, cross, head := p.owner+"/"+p.name, pr.Cross, ""
	if r := p.reviews[pr.Number]; r != nil {
		cross = cross || or(r.HeadRepo, repo) != repo
		head = r.HeadOID
	}
	data["repository"] = map[string]any{"pullRequest": map[string]any{"id": pr.ID, "state": pr.State, "merged": pr.State == "MERGED",
		"headRefOid": head, "isCrossRepository": cross, "viewerDidAuthor": pr.AuthorLogin != "" && pr.AuthorLogin == p.viewerLogin}}
	return p.data(data)
}
