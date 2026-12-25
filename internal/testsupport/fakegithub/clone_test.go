package fakegithub

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// clone copies every field of Pulls, or says in a comment why not: a field added to Pulls
// (or to what it holds) must be added there too, and the count here with it.
func TestCloneCopiesEveryField(t *testing.T) {
	for typ, want := range map[reflect.Type]int{
		reflect.TypeOf(Pulls{}):       34,
		reflect.TypeOf(Update{}):      3,
		reflect.TypeOf(ReviewData{}):  32,
		reflect.TypeOf(Thread{}):      15,
		reflect.TypeOf(Write{}):       6,
		reflect.TypeOf(ReviewWrite{}): 6,
		reflect.TypeOf(Server{}):      9,
		// Copied by value: a slice or a map added to one of these must be copied too.
		reflect.TypeOf(PR{}):                14, // Stack is a pointer never written through (SetStack puts another)
		reflect.TypeOf(Comment{}):           11,
		reflect.TypeOf(Review{}):            8,
		reflect.TypeOf(Pending{}):           4,
		reflect.TypeOf(Check{}):             5,
		reflect.TypeOf(Person{}):            2,
		reflect.TypeOf(Merge{}):             3,
		reflect.TypeOf(HeadBranch{}):        8,
		reflect.TypeOf(Deletion{}):          4,
		reflect.TypeOf(ReviewThreadWrite{}): 5,
	} {
		if n := typ.NumField(); n != want {
			t.Errorf("%s has %d fields, clone.go knows %d: copy the new ones in Clone", typ, n, want)
		}
	}
}

// A clone answers from a copy of the state: the pull requests, the reviews, the answers
// and the queries asked so far; what either changes after does not reach the other.
func TestCloneIsACopy(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	s.Answer("Extra", `{"x":1}`)
	if code, body := post(t, s, createBody("feat/x", false)); code != http.StatusOK || !strings.Contains(body, `"number":1`) {
		t.Fatalf("%d %s", code, body)
	}
	p.EditReview(1, func(r *ReviewData) {
		r.Threads = append(r.Threads, Thread{Path: "a.go", Line: 2, Comments: []Comment{{Author: "rev", Body: "one"}}})
		r.Requested = []string{"rev"}
	})
	p.SetPending(1, &Pending{Body: "pending"})
	p.Lock(1, true)
	p.AddUser("rev")

	c, cp, err := s.Clone(t)
	if err != nil {
		t.Fatal(err)
	}
	if c.URL == s.URL {
		t.Fatal("the clone is the same server")
	}
	if !reflect.DeepEqual(c.Queries(), s.Queries()) || len(c.Queries()) != 1 {
		t.Errorf("queries = %+v, want %+v", c.Queries(), s.Queries())
	}
	if !reflect.DeepEqual(c.Requests(), s.Requests()) || len(c.Requests()) != 1 {
		t.Errorf("requests = %+v, want %+v", c.Requests(), s.Requests())
	}
	if !reflect.DeepEqual(cp.List(), p.List()) || !reflect.DeepEqual(cp.Creates(), p.Creates()) ||
		!reflect.DeepEqual(cp.ReviewOf(1), p.ReviewOf(1)) {
		t.Errorf("pulls = %+v %+v, want %+v %+v", cp.List(), cp.ReviewOf(1), p.List(), p.ReviewOf(1))
	}

	// The clone's changes stay in the clone.
	cp.EditReview(1, func(r *ReviewData) {
		r.Threads[0].Comments[0].Body = "changed"
		r.Requested[0] = "other"
		r.Pending.Body = "changed"
	})
	if _, body := post(t, c, createBody("feat/y", false)); !strings.Contains(body, `"number":2`) {
		t.Errorf("create on the clone = %s", body)
	}
	if code, body := post(t, c, `{"query":"query Extra { x }"}`); code != http.StatusOK || !strings.Contains(body, `"x":1`) {
		t.Errorf("answer on the clone = %d %s", code, body)
	}
	r := p.ReviewOf(1)
	if r.Threads[0].Comments[0].Body != "one" || r.Requested[0] != "rev" || r.Pending.Body != "pending" {
		t.Errorf("the original's review changed: %+v", r)
	}
	if len(p.List()) != 1 || len(p.Creates()) != 1 || len(s.Queries()) != 1 || len(s.Requests()) != 1 {
		t.Errorf("the original changed: %d pulls, %d creates, %d queries, %d requests",
			len(p.List()), len(p.Creates()), len(s.Queries()), len(s.Requests()))
	}
	// And the original's in the original.
	p.EditReview(1, func(r *ReviewData) { r.Threads[0].Comments[0].Body = "again" })
	if got := cp.ReviewOf(1).Threads[0].Comments[0].Body; got != "changed" {
		t.Errorf("the clone's comment = %q", got)
	}
}

// What holds a test's functions is not copied: Clone says so.
func TestCloneRefusesFunctions(t *testing.T) {
	for name, set := range map[string]func(s *Server){
		"OnViewer": func(s *Server) { s.ServePulls("octo", "hello").OnViewer(func() {}) },
		"Others":   func(s *Server) { s.ServeOthers("me") },
		"Wrap":     func(s *Server) { s.Wrap(func(h http.Handler) http.Handler { return h }) },
		"Handle":   func(s *Server) { s.Handle("GET /user", func(http.ResponseWriter, *http.Request) {}) },
	} {
		s := New(t)
		set(s)
		if _, _, err := s.Clone(t); err == nil {
			t.Errorf("%s: cloned", name)
		}
	}
	// Branches is not copied: every head branch is there in the clone until it is set.
	s := New(t)
	s.ServePulls("octo", "hello").Branches(func(string) bool { return false })
	c, _, err := s.Clone(t)
	if err != nil {
		t.Fatal(err)
	}
	if _, body := post(t, c, createBody("feat/x", false)); !strings.Contains(body, `"number":1`) {
		t.Errorf("create on the clone = %s", body)
	}
}
