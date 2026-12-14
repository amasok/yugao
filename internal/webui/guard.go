package webui

import (
	"bytes"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"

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
	token  string // the start's token, used once
	cookie string // the cookie's value after the token
	csrf   string

	tokenMu   sync.Mutex
	tokenUsed bool

	// logf gets why a POST was refused.
	logf func(format string, args ...any)
	// refused, when set, is told every request the guards refused: the registration is
	// called off by it (design.md 3.1 の 4).
	refused func(why string)
}

func newGate(port int, logf func(string, ...any)) *gate {
	return &gate{port: port, origin: "http://localhost:" + strconv.Itoa(port), token: random(32),
		cookie: random(32), csrf: random(32), logf: logf}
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
			g.refuse(w, http.StatusMisdirectedRequest, "Host が localhost:<port> ではありません")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Has("t") {
			g.takeToken(w, r)
			return
		}
		// A browser asks for the icon on its own: no page of ours asks for it.
		if r.Method == http.MethodGet && r.URL.Path == "/favicon.ico" {
			http.NotFound(w, r)
			return
		}
		if !g.hasCookie(r) {
			g.refuse(w, http.StatusForbidden, "cookie がありません")
			return
		}
		route(w, r)
	})
}

// allowPost checks a POST (the cookie was checked): it answers 403 and is false when the
// CSRF token, the Origin, the Content-Type or Sec-Fetch-Site does not pass.
func (g *gate) allowPost(w http.ResponseWriter, r *http.Request, name string) bool {
	if why := g.postRefused(r); why != "" {
		g.logf("%s: 断った要求 %s %s: %s", name, r.Method, r.URL.Path, why)
		g.refuse(w, http.StatusForbidden, why)
		return false
	}
	return true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// takeToken moves the start's token into the cookie, once, and sends the browser to / so
// that the token stays out of the history and the Referer.
func (g *gate) takeToken(w http.ResponseWriter, r *http.Request) {
	got := r.URL.Query().Get("t")
	g.tokenMu.Lock()
	used := g.tokenUsed
	ok := !used && equal(got, g.token)
	if ok {
		g.tokenUsed = true
	}
	g.tokenMu.Unlock()
	if !ok {
		why := "トークンが合いません"
		if used {
			why = "トークンの 2 回目です"
		}
		g.refuse(w, http.StatusForbidden, why)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: g.cookieName(), Value: g.cookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (g *gate) hasCookie(r *http.Request) bool {
	c, err := r.Cookie(g.cookieName())
	return err == nil && equal(c.Value, g.cookie)
}

// postRefused is why a POST is refused ("" when it passes): the cookie was checked; the
// CSRF token, the Origin, the Content-Type and Sec-Fetch-Site are.
func (g *gate) postRefused(r *http.Request) string {
	if !equal(r.Header.Get("X-Yugao-CSRF"), g.csrf) {
		return "CSRF のトークンが合いません"
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != g.origin {
		return "Origin が合いません"
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return "Content-Type が application/json ではありません"
	}
	if v := r.Header.Values("Sec-Fetch-Site"); len(v) > 1 || (len(v) == 1 && v[0] != "same-origin") {
		return "Sec-Fetch-Site が same-origin ではありません"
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
			// A screen's own path (openspec/changes/web-anywhere design.md 6.1): the page,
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
		case path == "/api/screens/refresh" || path == "/api/approve/begin" || path == "/api/approve/finish" ||
			path == "/api/approve/cancel" || (path == "/api/repos/open" && s.cross):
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
			case "/api/approve/begin":
				s.postBegin(w, r)
			case "/api/approve/cancel":
				s.postCancel(w, r)
			case "/api/repos/open":
				s.postOpen(w, r)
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
		return errors.New("JSON のあとに続きがあります")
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
