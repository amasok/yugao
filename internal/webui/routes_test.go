package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every route of the table is whole: a path once, a handler, a method the table's guards
// know, and, for a path beginning others, its last slash.
func TestRoutesAreWhole(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, rt := range (&Server{}).routes() {
		if !strings.HasPrefix(rt.path, "/") || seen[rt.path] {
			t.Errorf("%q: not a path, or twice", rt.path)
		}
		seen[rt.path] = true
		if rt.handler == nil {
			t.Errorf("%s: no handler", rt.path)
		}
		if rt.method != http.MethodGet && rt.method != http.MethodPost {
			t.Errorf("%s: method %q", rt.path, rt.method)
		}
		if rt.prefix != (rt.path != "/" && strings.HasSuffix(rt.path, "/")) {
			t.Errorf("%s: prefix = %v", rt.path, rt.prefix)
		}
		if rt.method == http.MethodPost && !rt.touch {
			t.Errorf("%s: a POST does not put off the idle stop", rt.path)
		}
	}
}

// The table's side guards every POST, and answers only what is in the table: its handler
// is not reached with a guard missing, by another method, or by a path not there.
func TestRoutesAreGuarded(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	reached := ""
	table := f.srv.routes()
	for i := range table {
		path := table[i].path
		table[i].handler = func(w http.ResponseWriter, _ *http.Request) {
			reached = path
			w.WriteHeader(http.StatusNoContent)
		}
	}
	ask := func(method, path string, edit ...func(*http.Request)) (int, string) {
		reached = ""
		w := httptest.NewRecorder()
		f.srv.serveRoute(w, f.newReq(f.srv, method, path, nil, edit...), table)
		return w.Code, reached
	}
	for _, rt := range table {
		path := rt.path
		if rt.prefix {
			path += "x"
		}
		if rt.crossOnly { // the fixture is of one repository
			if code, got := ask(rt.method, path); code != http.StatusNotFound || got != "" {
				t.Errorf("%s in one repository = %d, reached %q", path, code, got)
			}
			continue
		}
		if code, got := ask(rt.method, path); code != http.StatusNoContent || got != rt.path {
			t.Errorf("%s = %d, reached %q", path, code, got)
		}
		other := http.MethodPost
		if rt.method == http.MethodPost {
			other = http.MethodGet
			if code, got := ask(rt.method, path, func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }); code != http.StatusForbidden || got != "" {
				t.Errorf("%s without the CSRF token = %d, reached %q", path, code, got)
			}
		}
		if code, got := ask(other, path); code != http.StatusMethodNotAllowed || got != "" {
			t.Errorf("%s %s = %d, reached %q", other, path, code, got)
		}
	}
	for _, path := range []string{"/api/approve/new", "/api/approve/finish/", "/api/approve", "/api/", "/app.jsx"} {
		if code, got := ask(http.MethodPost, path); code != http.StatusNotFound || got != "" {
			t.Errorf("%s = %d, reached %q", path, code, got)
		}
	}
}
