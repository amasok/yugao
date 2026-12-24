// Package fakegithub is a fake GitHub API for the tests: a fakehttp server that records each
// GraphQL request (POST /graphql) and answers it with the data a test set for its operation.
// REST routes are set on the embedded fakehttp server with Handle.
//
//	fake := fakegithub.New(t)
//	fake.Answer("Viewer", `{"viewer":{"login":"me"}}`)
//	// point the GitHub client at fake.URL, with fake.Client()
//	q := fake.Queries() // what was asked, with the variables
//
// ServePulls answers the operations of pull requests from a state (pulls.go), and CutAfter
// loses an answer on the way. An operation without an answer fails the test and is
// answered with GraphQL's error form.
// Only tests import it (archtest checks this).
package fakegithub

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakehttp"
)

// Query is one GraphQL request the server received.
type Query struct {
	Operation string         // the operation's name (operationName, or the name in the query)
	Query     string         // the query document
	Variables map[string]any // the variables, as JSON decodes them
}

// Server is a fake GitHub API: GraphQL at URL + "/graphql", REST routes set with Handle.
type Server struct {
	*fakehttp.Server

	t       testing.TB
	mu      sync.Mutex
	answers map[string]answer
	funcs   map[string]func(Query) answer // operations answered from a state (ServePulls)
	cuts    map[string]int                // operations whose next answers are cut (CutAfter)
	queries []Query
	pulls   *Pulls        // what ServePulls serves (nil: none)
	others  *Others       // what ServeOthers serves (nil: none)
	ahead   time.Duration // of the machine's clock (NextSecond)
}

// NextSecond puts GitHub's clock (the Date header of the answers) a second later: GitHub's
// time is to the second, and a reading in the same second as the last may be taken for an
// older one.
func (s *Server) NextSecond() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ahead += time.Second
}

// CutAfter makes the next n requests of op be handled (what they change is changed) and
// then answered by closing the connection, as if the answer was lost on the way.
func (s *Server) CutAfter(op string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cuts[op] = n
}

type answer struct {
	data   string // JSON of "data"
	errors string // JSON of "errors" (a GraphQL error), when set
	status int
}

// New starts a fake GitHub with no answers; it is closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{Server: fakehttp.New(t), t: t, answers: map[string]answer{}, funcs: map[string]func(Query) answer{}, cuts: map[string]int{}}
	s.Handle("POST /graphql", s.graphql)
	return s
}

// Answer answers the operation named op with {"data": data}. data is JSON. op "" answers
// an operation without a name.
func (s *Server) Answer(op, data string) { s.set(op, answer{data: data, status: http.StatusOK}) }

// Fail answers the operation named op with status and a GraphQL error carrying message.
func (s *Server) Fail(op string, status int, message string) {
	b, _ := json.Marshal(message)
	s.set(op, answer{errors: `[{"message":` + string(b) + `}]`, status: status})
}

func (s *Server) set(op string, a answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[op] = a
}

// Clear takes away the answer Answer or Fail set for op.
func (s *Server) Clear(op string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.answers, op)
}

// Queries are the GraphQL requests received so far, in order.
func (s *Server) Queries() []Query {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

// opName finds the name of the first operation in a query document: "query Name(...)",
// "mutation Name {", after comments or fragments. An operation without a name ("{ viewer }",
// "query { ... }") is "": a test answers it with Answer("", ...).
var opName = regexp.MustCompile(`(?m)^\s*(?:query|mutation|subscription)\s+([_A-Za-z][_0-9A-Za-z]*)`)

func (s *Server) graphql(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query         string         `json:"query"`
		OperationName string         `json:"operationName"`
		Variables     map[string]any `json:"variables"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		s.t.Errorf("fakegithub: a GraphQL request that is not JSON: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	op := req.OperationName
	if op == "" {
		if m := opName.FindStringSubmatch(req.Query); m != nil {
			op = m[1]
		}
	}
	s.mu.Lock()
	q := Query{Operation: op, Query: req.Query, Variables: req.Variables}
	s.queries = append(s.queries, q)
	a, ok := s.answers[op]
	fn := s.funcs[op]
	cut := s.cuts[op] > 0
	if cut {
		s.cuts[op]--
	}
	w.Header().Set("Date", time.Now().Add(s.ahead).UTC().Format(http.TimeFormat))
	s.mu.Unlock()
	if !ok && fn != nil {
		a, ok = fn(q), true
	}
	if cut {
		hj, isHJ := w.(http.Hijacker)
		if !isHJ {
			s.t.Errorf("fakegithub: cannot cut the connection")
			return
		}
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if !ok {
		s.t.Errorf("fakegithub: no answer for the operation %q", op)
		w.WriteHeader(http.StatusOK) // GraphQL reports errors in the body
		_, _ = io.WriteString(w, `{"errors":[{"message":"fakegithub: no answer for this operation"}]}`)
		return
	}
	w.WriteHeader(a.status)
	if a.errors != "" && a.data != "" { // GitHub answers what it did and what it did not
		_, _ = io.WriteString(w, `{"data":`+a.data+`,"errors":`+a.errors+`}`)
		return
	}
	if a.errors != "" {
		_, _ = io.WriteString(w, `{"errors":`+a.errors+`}`)
		return
	}
	_, _ = io.WriteString(w, `{"data":`+a.data+`}`)
}
