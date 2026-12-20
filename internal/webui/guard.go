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
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(b)
}

// handler routes `yugao web`'s requests, each behind the gate.
func (s *Server) handler() http.Handler {
	return s.serve(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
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
		case path == "/" || path == "/app.js" || path == "/app.css":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			name := strings.TrimPrefix(path, "/")
			if name == "" {
				name = "index.html"
			}
			s.serveAsset(w, name)
		case path == "/api/screens":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.touch() // reading the page is using it
			s.getScreens(w, r)
		case strings.HasPrefix(path, "/api/results/"):
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.touch()
			s.getResults(w, strings.TrimPrefix(path, "/api/results/"))
		case path == "/api/screens/refresh" || path == "/api/screens/pick" || path == "/api/approve/begin" ||
			path == "/api/approve/finish" || path == "/api/approve/cancel" || (path == "/api/repos/open" && s.cross) ||
			path == "/api/groups/exclude" || path == "/api/groups/discard":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			if !s.allowPost(w, r, "yugao web") {
				return
			}
			s.touch()
			switch path {
			case "/api/screens/refresh":
				s.postRefresh(w, r)
			case "/api/screens/pick":
				s.postPick(w, r)
			case "/api/approve/begin":
				s.postBegin(w, r)
			case "/api/approve/cancel":
				s.postCancel(w, r)
			case "/api/repos/open":
				s.postOpen(w, r)
			case "/api/groups/exclude":
				s.postGroupExclude(w, r)
			case "/api/groups/discard":
				s.postGroupDiscard(w, r)
			default:
				s.postFinish(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

// decode reads the request's JSON into v: at most MaxBody bytes, no field v does not
// have, nothing after it.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return i18n.Errorf(tJSONTrailing)
	}
	return nil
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
