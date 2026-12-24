package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every route of the tables is whole: a path once, a handler, a method the table's guards
// know, and, for a path beginning others, its last slash.
func TestRoutesAreWhole(t *testing.T) {
	t.Parallel()
	for name, routes := range map[string][]route{"yugao web": (&Server{}).routes(), "registration": (&Registration{}).routes()} {
		seen := map[string]bool{}
		for _, rt := range routes {
			if !strings.HasPrefix(rt.path, "/") || seen[rt.path] {
				t.Errorf("%s: %q: not a path, or twice", name, rt.path)
			}
			seen[rt.path] = true
			if rt.handler == nil {
				t.Errorf("%s: %s: no handler", name, rt.path)
			}
			if rt.method != http.MethodGet && rt.method != http.MethodPost {
				t.Errorf("%s: %s: method %q", name, rt.path, rt.method)
			}
			if rt.prefix != (rt.path != "/" && strings.HasSuffix(rt.path, "/")) {
				t.Errorf("%s: %s: prefix = %v", name, rt.path, rt.prefix)
			}
			if name == "yugao web" && rt.method == http.MethodPost && !rt.touch {
				t.Errorf("%s: a POST does not put off the idle stop", rt.path)
			}
		}
	}
}

// stubRoutes gives every route of table a handler that says it was reached.
func stubRoutes(table []route, reached *string) {
	for i := range table {
		path := table[i].path
		table[i].handler = func(w http.ResponseWriter, _ *http.Request) {
			*reached = path
			w.WriteHeader(http.StatusNoContent)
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
	stubRoutes(table, &reached)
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

// The registration's own handler, through every guard: a path not in its table (those of
// `yugao web` among them) is not found, and another method not allowed, neither calling
// the registration off; a POST of any of its routes with a guard missing is refused,
// leaves the registration's step as it was, and calls it off.
func TestRegistrationRoutesAreGuarded(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	// Without the CSRF token: 404 and 405 come before the checks of a POST, which would
	// call the registration off.
	noCSRF := func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }
	paths := map[string]bool{}
	for _, rt := range c.reg.routes() {
		paths[rt.path] = true
		other := http.MethodPost
		if rt.method == http.MethodPost {
			other = http.MethodGet
		}
		if code, _ := c.do(other, rt.path, nil, noCSRF); code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d", other, rt.path, code)
		}
	}
	unknown := []string{"/api/register/", "/api/register/begin/", "/api/register/new", "/register.html", "/app.js"}
	for _, rt := range (&Server{}).routes() {
		if !paths[rt.path] {
			unknown = append(unknown, rt.path)
		}
	}
	for _, path := range unknown {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			if code, _ := c.do(method, path, nil, noCSRF); code != http.StatusNotFound {
				t.Errorf("%s %s = %d", method, path, code)
			}
		}
	}
	if isInterrupted(c.reg) {
		t.Error("a path or a method not taken called the registration off")
	}

	for _, rt := range c.reg.routes() {
		if rt.method != http.MethodPost {
			continue
		}
		t.Run(rt.path, func(t *testing.T) {
			t.Parallel()
			c := startReg(t, RegisterOptions{})
			code, _ := c.do(rt.method, rt.path, map[string]any{}, noCSRF)
			if code != http.StatusForbidden {
				t.Errorf("without the CSRF token = %d", code)
			}
			if !isInterrupted(c.reg) {
				t.Error("not called off")
			}
			c.reg.mu.Lock()
			defer c.reg.mu.Unlock()
			if c.reg.step != regFailed || c.reg.createCh != nil {
				t.Errorf("step = %v, a challenge made: %v", c.reg.step, c.reg.createCh != nil)
			}
		})
	}
}
