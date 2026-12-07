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
)

//go:embed assets/index.html assets/app.js assets/app.css
var assets embed.FS

// csrfPlaceholder is where index.html takes the CSRF token.
const csrfPlaceholder = "{{CSRF}}"

// csp lets the page load its own files only.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

func (s *Server) cookieName() string { return "yugao_" + strconv.Itoa(s.port) }

// handler routes the requests, each behind the guards of design-web.md 5 章.
func (s *Server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		// DNS rebinding: only the one name the passkeys are bound to.
		if r.Host != "localhost:"+strconv.Itoa(s.port) {
			http.Error(w, "misdirected", http.StatusMisdirectedRequest)
			return
		}
		path := r.URL.Path
		if r.Method == http.MethodGet && path == "/" && r.URL.Query().Has("t") {
			s.takeToken(w, r)
			return
		}
		if !s.hasCookie(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		switch {
		case path == "/" || path == "/app.js" || path == "/app.css":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.serveAsset(w, path)
		case path == "/api/screens":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.getScreens(w, r)
		case strings.HasPrefix(path, "/api/results/"):
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.getResults(w, strings.TrimPrefix(path, "/api/results/"))
		case path == "/api/screens/refresh" || path == "/api/approve/begin" || path == "/api/approve/finish":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			if why := s.postRefused(r); why != "" {
				s.logf("yugao web: 断った要求 %s %s: %s", r.Method, path, why)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			s.touch()
			switch path {
			case "/api/screens/refresh":
				s.postRefresh(w, r)
			case "/api/approve/begin":
				s.postBegin(w, r)
			default:
				s.postFinish(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// takeToken moves the start's token into the cookie, once, and sends the browser to / so
// that the token stays out of the history and the Referer.
func (s *Server) takeToken(w http.ResponseWriter, r *http.Request) {
	got := r.URL.Query().Get("t")
	s.mu.Lock()
	ok := !s.tokenUsed && equal(got, s.token)
	if ok {
		s.tokenUsed = true
	}
	s.mu.Unlock()
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.cookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) hasCookie(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName())
	return err == nil && equal(c.Value, s.cookie)
}

// postRefused is why a POST is refused ("" when it passes): the cookie was checked; the
// CSRF token, the Origin, the Content-Type and Sec-Fetch-Site are.
func (s *Server) postRefused(r *http.Request) string {
	if !equal(r.Header.Get("X-Yugao-CSRF"), s.csrf) {
		return "CSRF のトークンが合いません"
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != s.origin {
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

func (s *Server) serveAsset(w http.ResponseWriter, path string) {
	name, ctype := "assets/index.html", "text/html; charset=utf-8"
	switch path {
	case "/app.js":
		name, ctype = "assets/app.js", "text/javascript; charset=utf-8"
	case "/app.css":
		name, ctype = "assets/app.css", "text/css; charset=utf-8"
	}
	b, err := assets.ReadFile(name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if path == "/" {
		b = bytes.Replace(b, []byte(csrfPlaceholder), []byte(s.csrf), 1)
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(b)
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
