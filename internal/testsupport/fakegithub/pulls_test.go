package fakegithub

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func createBody(head string, draft bool) string {
	b, _ := json.Marshal(map[string]any{
		"query":     "mutation CreatePullRequest($r: ID!) { createPullRequest(input: {}) { pullRequest { id } } }",
		"variables": map[string]any{"r": "R_1", "base": "main", "head": head, "t": "T", "b": "B", "draft": draft},
	})
	return string(b)
}

// A create makes a pull request; a second from the same branch into the same base is
// refused with the data and the error together, as GitHub does.
func TestPullsCreate(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	code, body := post(t, s, createBody("feat/x", true))
	if code != http.StatusOK || !strings.Contains(body, `"url":"https://github.com/octo/hello/pull/1"`) {
		t.Fatalf("%d %s", code, body)
	}
	_, body = post(t, s, createBody("feat/x", false))
	if !strings.Contains(body, `"data":{`) || !strings.Contains(body, `"createPullRequest":null`) ||
		!strings.Contains(body, "A pull request already exists for octo:feat/x.") {
		t.Errorf("second create = %s", body)
	}
	if l := p.List(); len(l) != 1 || !l[0].Draft || l[0].AuthorID != "U_me" || l[0].State != "OPEN" {
		t.Errorf("pulls = %+v", l)
	}
	if c := p.Creates(); len(c) != 2 || c[1].Draft {
		t.Errorf("creates = %+v", c)
	}
	p.NoDrafts(true)
	_, body = post(t, s, createBody("feat/y", true))
	if !strings.Contains(body, "Draft pull requests are not supported") {
		t.Errorf("draft = %s", body)
	}
}

// A create from a branch into itself, or from a branch not on GitHub, is refused.
func TestPullsCreateNeedsTheBranch(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	if _, body := post(t, s, createBody("main", false)); !strings.Contains(body, "No commits between main and main") {
		t.Errorf("into itself = %s", body)
	}
	p.Branches(func(head string) bool { return head == "feat/x" })
	if _, body := post(t, s, createBody("feat/y", false)); !strings.Contains(body, "Head ref must be a branch") {
		t.Errorf("no branch = %s", body)
	}
	if _, body := post(t, s, createBody("feat/x", false)); !strings.Contains(body, `"number":1`) {
		t.Errorf("with the branch = %s", body)
	}
	if len(p.List()) != 1 {
		t.Errorf("pulls = %+v", p.List())
	}
}

// CutAfter changes the state and then closes the connection without an answer, for the
// next n requests of the operation only.
func TestCutAfter(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	s.CutAfter("CreatePullRequest", 1)
	resp, err := s.Client().Post(s.URL+"/graphql", "application/json", strings.NewReader(createBody("feat/x", false)))
	if err == nil {
		resp.Body.Close()
		t.Fatal("the answer came")
	}
	if len(p.List()) != 1 {
		t.Errorf("pulls = %+v", p.List())
	}
	if code, _ := post(t, s, createBody("feat/y", false)); code != http.StatusOK {
		t.Errorf("the second was cut too: %d", code)
	}
}

// Answer and Fail win over the state; Clear gives it back.
func TestPullsAnswerWins(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	s.Fail("CreatePullRequest", http.StatusBadGateway, "down")
	if code, _ := post(t, s, createBody("feat/x", false)); code != http.StatusBadGateway || len(p.List()) != 0 {
		t.Errorf("code %d, pulls %+v", code, p.List())
	}
	s.Clear("CreatePullRequest")
	if post(t, s, createBody("feat/x", false)); len(p.List()) != 1 {
		t.Errorf("pulls = %+v", p.List())
	}
}
