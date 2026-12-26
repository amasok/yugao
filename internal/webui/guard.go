package webui

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/strictjson"
)

//go:embed assets/index.html assets/app.js assets/app.css assets/register.html assets/register.js
var assets embed.FS

// csrfPlaceholder is where index.html takes the CSRF token.
const csrfPlaceholder = "{{CSRF}}"

// csp lets the page load its own files only.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// gate is the guards of design-web.md 5 章, the same for `yugao web` and the TUI's
// registration server: the Host, the start's token moved once into the cookie, the
// cookie, and a POST's CSRF token, Origin, Content-Type and Sec-Fetch-Site.
type gate struct {
	port   int
	origin string
	token  string // the start's token, used once ("" none: `yugao web --serve`)
	cookie string // the cookie's value after the token
	csrf   string
	// lang is the language of why a request was refused (the log, the registration's
	// error): the server's.
	lang i18n.Lang

	tokenMu   sync.Mutex
	tokenUsed bool
	// tokens are the one-time tokens of a path (openspec/changes/archive/2026-12-15-web-anywhere design-open.md
	// 3 章), by the SHA-256 of the token, in memory only; order is their making's order.
	tokens map[[32]byte]tokenEntry
	order  [][32]byte

	// now is the tokens' clock.
	now func() time.Time
	// logf gets why a POST was refused.
	logf func(format string, args ...any)
	// refused, when set, is told every request the guards refused: the registration is
	// called off by it (design.md 3.1 の 4).
	refused func(why string)
	// used, when set, is told a token was used (the idle stop is put off).
	used func()
	// newPage, when set, gives the id of the index.html being served (opened.go).
	newPage func() string
}

// tokenEntry is a token's path and when it is no longer good.
type tokenEntry struct {
	path  string
	until time.Time
}

const (
	// TokenTTL is how long a token of a path is good.
	TokenTTL = 60 * time.Second
	// maxTokens is how many tokens of a path are kept at once: past it, the oldest goes.
	maxTokens = 16
)

func newGate(port int, lang i18n.Lang, logf func(string, ...any)) *gate {
	return &gate{port: port, origin: "http://localhost:" + strconv.Itoa(port), token: random(32),
		cookie: random(32), csrf: random(32), lang: lang, logf: logf, now: time.Now, tokens: map[[32]byte]tokenEntry{}}
}

// tokenPath reports whether path is one a token may be made for and sent to: / or a
// screen's /c/<scope>/<change> (escaped, readmodel.ParseWebPath), or the list narrowed to a
// lane /l/<lane> (readmodel.ParseLanePath, #221).
func tokenPath(path string) bool {
	if path == "/" || lanePath(path) {
		return true
	}
	_, _, err := readmodel.ParseWebPath(path)
	return err == nil
}

// lanePath reports whether path is the list narrowed to a lane, /l/<lane>.
func lanePath(path string) bool {
	_, err := readmodel.ParseLanePath(path)
	return err == nil
}

// issueToken makes a one-time token of path (TokenTTL, once, that path only).
func (g *gate) issueToken(path string) (string, error) {
	if !tokenPath(path) {
		return "", readmodel.ErrBadWebPath
	}
	tok := random(32)
	h := sha256.Sum256([]byte(tok))
	g.tokenMu.Lock()
	defer g.tokenMu.Unlock()
	for len(g.order) >= maxTokens {
		delete(g.tokens, g.order[0])
		g.order = g.order[1:]
	}
	g.tokens[h] = tokenEntry{path: path, until: g.now().Add(TokenTTL)}
	g.order = append(g.order, h)
	return tok, nil
}

// takeTableToken looks tok up and drops it, whether it is good or not: its path when it
// is good, "" else.
func (g *gate) takeTableToken(tok string) (path string, found bool) {
	h := sha256.Sum256([]byte(tok))
	g.tokenMu.Lock()
	defer g.tokenMu.Unlock()
	e, ok := g.tokens[h]
	if !ok {
		return "", false
	}
	delete(g.tokens, h)
	g.order = slices.DeleteFunc(g.order, func(k [32]byte) bool { return k == h })
	if !g.now().Before(e.until) {
		return "", true
	}
	return e.path, true
}

func (g *gate) cookieName() string { return "yugao_" + strconv.Itoa(g.port) }

// refuse answers a request the guards refused, and tells refused.
func (g *gate) refuse(w http.ResponseWriter, status int, why string) {
	if g.refused != nil {
		g.refused(why)
	}
	http.Error(w, http.StatusText(status), status)
}

// serve puts the headers on every answer, and lets through to route only the requests
// whose Host is localhost:<port> and that carry the cookie; the start's token is moved
// into the cookie on the way.
func (g *gate) serve(route func(w http.ResponseWriter, r *http.Request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		// DNS rebinding: only the one name the passkeys are bound to.
		if r.Host != "localhost:"+strconv.Itoa(g.port) {
			g.refuse(w, http.StatusMisdirectedRequest, tGuardHost.In(g.lang))
			return
		}
		if r.Method == http.MethodGet && r.URL.Query().Has("t") {
			g.takeToken(w, r)
			return
		}
		// A browser asks for the icon on its own: no page of ours asks for it.
		if r.Method == http.MethodGet && r.URL.Path == "/favicon.ico" {
			http.NotFound(w, r)
			return
		}
		if !g.hasCookie(r) {
			g.refuse(w, http.StatusForbidden, tGuardNoCookie.In(g.lang))
			return
		}
		route(w, r)
	})
}

// allowPost checks a POST (the cookie was checked): it answers 403 and is false when the
// CSRF token, the Origin, the Content-Type or Sec-Fetch-Site does not pass.
func (g *gate) allowPost(w http.ResponseWriter, r *http.Request, name string) bool {
	if why := g.postRefused(r); why != "" {
		g.logf("%s", tLogRefused.F(g.lang, name, r.Method, r.URL.Path, why))
		g.refuse(w, http.StatusForbidden, why)
		return false
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// takeToken moves a token into the cookie, once (openspec/changes/archive/2026-12-15-web-anywhere
// design-open.md 3 章): a token of a path is dropped from the table as it is looked up,
// good or not, and must be used on its own path (compared escaped); the start's token is
// of /. The browser is then sent to the path kept with the token (never one made of the
// request) by a small page of the same origin: a navigation started from another site
// (a dashboard) carries the SameSite=Strict cookie only once it moves again from here.
func (g *gate) takeToken(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	got := q.Get("t")
	if err != nil || len(q) != 1 || len(q["t"]) != 1 || got == "" {
		g.refuse(w, http.StatusForbidden, tGuardTokenForm.In(g.lang))
		return
	}
	escaped := r.URL.EscapedPath()
	to, found := g.takeTableToken(got)
	switch {
	case found && to == "":
		g.refuse(w, http.StatusForbidden, tGuardTokenExpired.In(g.lang))
		return
	case found && to != escaped:
		g.refuse(w, http.StatusForbidden, tGuardTokenPath.In(g.lang))
		return
	case !found:
		g.tokenMu.Lock()
		used := g.tokenUsed
		ok := escaped == "/" && !used && equal(got, g.token)
		if ok {
			g.tokenUsed = true
		}
		g.tokenMu.Unlock()
		if !ok {
			why := tGuardTokenWrong.In(g.lang)
			if used && equal(got, g.token) {
				why = tGuardTokenTwice.In(g.lang)
			}
			g.refuse(w, http.StatusForbidden, why)
			return
		}
		to = "/"
	}
	if !tokenPath(to) { // never: a path is checked as its token is made
		g.refuse(w, http.StatusForbidden, tGuardTokenPath.In(g.lang))
		return
	}
	if g.used != nil {
		g.used()
	}
	http.SetCookie(w, &http.Cookie{Name: g.cookieName(), Value: g.cookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<!doctype html><meta http-equiv="refresh" content="0;url=`+html.EscapeString(to)+`">`)
}

func (g *gate) hasCookie(r *http.Request) bool {
	c, err := r.Cookie(g.cookieName())
	return err == nil && equal(c.Value, g.cookie)
}

// postRefused is why a POST is refused ("" when it passes): the cookie was checked; the
// CSRF token, the Origin, the Content-Type and Sec-Fetch-Site are.
func (g *gate) postRefused(r *http.Request) string {
	if !equal(r.Header.Get("X-Yugao-CSRF"), g.csrf) {
		return tGuardCSRF.In(g.lang)
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != g.origin {
		return tGuardOrigin.In(g.lang)
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return tGuardContentType.In(g.lang)
	}
	if v := r.Header.Values("Sec-Fetch-Site"); len(v) > 1 || (len(v) == 1 && v[0] != "same-origin") {
		return tGuardFetchSite.In(g.lang)
	}
	return ""
}

// equal compares a secret in constant time (an empty one is never equal).
func equal(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// serveAsset answers one of the embedded files; the page (an .html) gets the CSRF token.
func (g *gate) serveAsset(w http.ResponseWriter, name string) {
	ctype := "text/html; charset=utf-8"
	switch {
	case strings.HasSuffix(name, ".js"):
		ctype = "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		ctype = "text/css; charset=utf-8"
	}
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if strings.HasSuffix(name, ".html") {
		b = bytes.Replace(b, []byte(csrfPlaceholder), []byte(g.csrf), 1)
	}
	if name == "index.html" && g.newPage != nil {
		b = bytes.Replace(b, []byte(pagePlaceholder), []byte(g.newPage()), 1)
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(b)
}

// handler routes `yugao web`'s requests, each behind the gate.
func (s *Server) handler() http.Handler {
	routes := s.routes()
	return s.serve(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.EscapedPath(), "/c/"):
			// A screen's own path (openspec/changes/archive/2026-12-15-web-anywhere design.md 6.1): the page,
			// which opens its section and the screen. Cut as every other reader cuts it,
			// from the escaped path.
			if _, _, err := readmodel.ParseWebPath(r.URL.EscapedPath()); err != nil || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.touch()
			s.serveAsset(w, "index.html")
		case strings.HasPrefix(r.URL.EscapedPath(), "/l/"):
			// The list narrowed to a lane (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md
			// 3.1): the same page, which reads the lane from its path. Taken as /c/ is.
			if !lanePath(r.URL.EscapedPath()) || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.touch()
			s.serveAsset(w, "index.html")
		default:
			s.serveRoute(w, r, routes)
		}
	})
}

// route is one path of the page or its API: how it is asked for, and what answers it.
type route struct {
	path   string
	prefix bool   // path is the beginning of the paths taken (it ends with /)
	method string // the one method taken; any but GET passes allowPost first
	// touch: being asked for is using the page (the idle stop is put off).
	touch bool
	// crossOnly: not found but in the web of several repositories.
	crossOnly bool
	handler   http.HandlerFunc
}

// routes are the paths of `yugao web`, but for a screen's own (/c/) and a lane's (/l/),
// which handler cuts from the escaped path. A path not here is not found.
func (s *Server) routes() []route {
	const get, post = http.MethodGet, http.MethodPost
	return []route{
		{path: "/", method: get, handler: s.getAsset("index.html")},
		{path: "/app.js", method: get, handler: s.getAsset("app.js")},
		{path: "/app.css", method: get, handler: s.getAsset("app.css")},
		{path: "/api/screens", method: get, touch: true, handler: s.getScreens}, // reading the page is using it
		{path: "/api/results/", prefix: true, method: get, touch: true, handler: func(w http.ResponseWriter, r *http.Request) {
			s.getResults(w, strings.TrimPrefix(r.URL.Path, "/api/results/"))
		}},
		{path: "/api/screens/refresh", method: post, touch: true, handler: s.postRefresh},
		{path: "/api/screens/open", method: post, touch: true, handler: s.postOpenScreen},
		{path: "/api/screens/pick", method: post, touch: true, handler: s.postPick},
		{path: "/api/approve/begin", method: post, touch: true, handler: s.postBegin},
		{path: "/api/approve/finish", method: post, touch: true, handler: s.postFinish},
		{path: "/api/approve/cancel", method: post, touch: true, handler: s.postCancel},
		{path: "/api/repos/open", method: post, touch: true, crossOnly: true, handler: s.postOpen},
		{path: "/api/groups/exclude", method: post, touch: true, handler: s.postGroupExclude},
		{path: "/api/groups/discard", method: post, touch: true, handler: s.postGroupDiscard},
	}
}

// serveRoute answers r with its route of routes, those of `yugao web`.
func (s *Server) serveRoute(w http.ResponseWriter, r *http.Request, routes []route) {
	s.gate.serveRoute(w, r, routes, routeUse{name: "yugao web", cross: s.cross, touch: s.touch})
}

// getAsset answers the embedded file name.
func (g *gate) getAsset(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { g.serveAsset(w, name) }
}

// routeUse is what a server's table of routes is served with.
type routeUse struct {
	name  string // the server, in the log of a refused POST
	cross bool   // the crossOnly routes are found
	touch func() // called for a touch route (nil: the server has no idle stop)
}

// serveRoute answers r with its route of routes, or as not found. The method and the
// guards of a POST are checked here, whatever the route: a handler never does it, and is
// not reached (nor does it change anything) by a request they refuse.
func (g *gate) serveRoute(w http.ResponseWriter, r *http.Request, routes []route, use routeUse) {
	i := slices.IndexFunc(routes, func(rt route) bool {
		return rt.path == r.URL.Path || (rt.prefix && strings.HasPrefix(r.URL.Path, rt.path))
	})
	if i < 0 || (routes[i].crossOnly && !use.cross) {
		http.NotFound(w, r)
		return
	}
	rt := routes[i]
	if r.Method != rt.method {
		methodNotAllowed(w, rt.method)
		return
	}
	if rt.method != http.MethodGet && !g.allowPost(w, r, use.name) {
		return
	}
	if rt.touch && use.touch != nil {
		use.touch()
	}
	rt.handler(w, r)
}

// decode reads the request's JSON into v: at most MaxBody bytes, no field v does not
// have, nothing after it.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
	err := strictjson.Decode(r.Body, v)
	if errors.Is(err, strictjson.ErrTrailing) {
		return i18n.Errorf(tJSONTrailing)
	}
	return err
}

// writeJSON answers v with status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// apiError is a refusal the page shows.
type apiError struct {
	Error string `json:"error"`
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}
