package fakegithub

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func findBody(head string) string {
	b, _ := json.Marshal(map[string]any{
		"query":     "query FindPullRequests($o: String!) { viewer { id } }",
		"variables": map[string]any{"o": "octo", "n": "hello", "head": head, "base": "main"},
	})
	return string(b)
}

// The look reads the newest 20, oldest first, and says there are older ones, as GitHub's
// `last: 20` does.
func TestAttackFindNewest20(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	for i := 0; i < 25; i++ {
		p.Add(PR{Head: "feat/x", Base: "main", State: "CLOSED", Title: fmt.Sprintf("t%d", i)})
	}
	p.Add(PR{Head: "feat/other", Base: "main"})
	_, body := post(t, s, findBody("feat/x"))
	var r struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					PageInfo struct{ HasPreviousPage bool }
					Nodes    []struct{ Title string }
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	n := r.Data.Repository.PullRequests.Nodes
	if len(n) != 20 || n[0].Title != "t5" || n[19].Title != "t24" || !r.Data.Repository.PullRequests.PageInfo.HasPreviousPage {
		t.Errorf("nodes %d, first %q, more %v", len(n), n[0].Title, r.Data.Repository.PullRequests.PageInfo.HasPreviousPage)
	}
}

// A closed or merged pull request does not stop a create from the same branch, a fork's
// does not either; an open one of the same branch into another base does not.
func TestAttackCreateAfterClosedMergedFork(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	p.Add(PR{Head: "a", Base: "main", State: "CLOSED"})
	p.Add(PR{Head: "a", Base: "main", State: "MERGED"})
	p.Add(PR{Head: "a", Base: "main", Cross: true})
	p.Add(PR{Head: "a", Base: "dev"})
	_, body := post(t, s, createBody("a", false))
	if strings.Contains(body, "already exists") {
		t.Errorf("refused: %s", body)
	}
	if len(p.List()) != 5 {
		t.Errorf("pulls = %d", len(p.List()))
	}
	// Numbers and urls of the made ones are distinct.
	seen := map[int]bool{}
	for _, pr := range p.List() {
		if seen[pr.Number] {
			t.Errorf("number %d twice", pr.Number)
		}
		seen[pr.Number] = true
	}
}

// Creates for a repository that is not served, and refused ones, are recorded and make
// nothing.
func TestAttackCreateWrongRepoRecorded(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	b, _ := json.Marshal(map[string]any{
		"query":     "mutation CreatePullRequest($r: ID!) { x }",
		"variables": map[string]any{"r": "R_other", "base": "main", "head": "a", "t": "T", "b": "B", "draft": false},
	})
	_, body := post(t, s, string(b))
	if !strings.Contains(body, "NOT_FOUND") || len(p.List()) != 0 || len(p.Creates()) != 1 {
		t.Errorf("body %s, pulls %d, creates %d", body, len(p.List()), len(p.Creates()))
	}
}

// Many creates at once with CutAfter on: exactly n answers are lost, the rest are
// answered, and the state counts one pull request per branch.
func TestAttackCutAfterConcurrent(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	s.CutAfter("CreatePullRequest", 3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	cut, ok := 0, 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := s.Client().Post(s.URL+"/graphql", "application/json", strings.NewReader(createBody(fmt.Sprintf("b%d", i), false)))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				cut++
				return
			}
			resp.Body.Close()
			ok++
		}()
	}
	wg.Wait()
	if cut != 3 || ok != 7 || len(p.List()) != 10 {
		t.Errorf("cut %d, ok %d, pulls %d", cut, ok, len(p.List()))
	}
}
