// Package browser opens URLs in the user's web browser: https ones (Open), and the pages of
// yugao's own servers on this computer (OpenLoopback: http://localhost:<port>/, a screen's
// /c/<scope>/<change> and a lane's /l/<lane>, with the query t only).
package browser

import (
	"context"
	"errors"
	"net/url"
	"runtime"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Open opens url in the default browser (macOS: open, Linux: xdg-open). Only https URLs
// are opened: `open` would also run file:// paths and custom schemes (other apps). The
// command is found in e's PATH (and the display read from e).
func Open(e env.Env, rawURL string) error {
	if u, err := url.Parse(rawURL); err != nil || u.Scheme != "https" || u.Host == "" {
		return i18n.Errorf(tNotHTTPS, rawURL)
	}
	return start(e, rawURL)
}

// OpenLoopback opens the page of a server yugao runs on this machine (`yugao web`,
// openspec/changes/archive/2026-12-07-web-approval design.md 1 章): only http://localhost:<port>/, with a
// query (the token) and nothing else: no other host, path (but loopbackPath's), user or
// fragment.
func OpenLoopback(e env.Env, rawURL string) error {
	if !loopbackURL(rawURL) {
		return i18n.Errorf(tNotLoopback)
	}
	return start(e, rawURL)
}

// IsLoopbackURL reports whether OpenLoopback would open rawURL.
func IsLoopbackURL(rawURL string) bool { return loopbackURL(rawURL) }

func loopbackURL(rawURL string) bool {
	if strings.Contains(rawURL, "#") { // an empty fragment ("/#") is not seen by url.Parse
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.Opaque != "" || u.User != nil || u.Fragment != "" ||
		u.RawFragment != "" || u.Hostname() != "localhost" || !loopbackPath(u) || !loopbackQuery(u.RawQuery) {
		return false
	}
	p, err := strconv.Atoi(u.Port())
	// The port as the server printed it: digits only, no leading zero.
	return err == nil && p > 0 && p <= 65535 && strconv.Itoa(p) == u.Port() && u.Host == "localhost:"+u.Port()
}

// loopbackPath reports whether u's path is /, /l/<lane> or a screen's /c/<scope>/<change>, cut as
// every other reader cuts it (readmodel.ParseWebPath, of the escaped path: the scope's
// one %2F, openspec/changes/archive/2026-12-15-web-anywhere design-open.md 6 章).
func loopbackPath(u *url.URL) bool {
	if u.Path == "/" && u.RawPath == "" {
		return true
	}
	if u.RawPath == "" {
		// The list narrowed to a lane, /l/<lane> (#221 openspec/changes/archive/2026-12-19-approval-lane
		// design-ui.md 3.2): written with no escape (a lane holds none, so RawPath is
		// empty only when the URL had none). A screen's path always holds its %2F.
		_, err := readmodel.ParseLanePath(u.Path)
		return err == nil
	}
	_, _, err := readmodel.ParseWebPath(u.RawPath)
	return err == nil && u.EscapedPath() == u.RawPath
}

// loopbackQuery reports whether the query is empty or t=<a token> alone (base64url).
func loopbackQuery(q string) bool {
	if q == "" {
		return true
	}
	tok, ok := strings.CutPrefix(q, "t=")
	if !ok || tok == "" || len(tok) > 128 {
		return false
	}
	for _, c := range tok {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// start runs the command that opens rawURL: open (macOS) or xdg-open (Linux, when e has a
// display), found in e's PATH and given e's variables.
func start(e env.Env, rawURL string) error {
	var name string
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "linux":
		if env.Get(e, "DISPLAY") == "" && env.Get(e, "WAYLAND_DISPLAY") == "" {
			return i18n.Errorf(tNoDisplay)
		}
		name = "xdg-open"
	default:
		return errors.New("unsupported OS: " + runtime.GOOS)
	}
	// Not stopped by a context: the browser outlives the call (as before).
	cmd, err := env.Command(context.Background(), e, name, rawURL)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap the opener (a long-running yugao web opens many).
	go func() { _ = cmd.Wait() }()
	return nil
}
