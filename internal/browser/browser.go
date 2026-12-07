// Package browser opens URLs in the user's web browser.
package browser

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// Open opens url in the default browser (macOS: open, Linux: xdg-open). Only https URLs
// are opened: `open` would also run file:// paths and custom schemes (other apps).
func Open(rawURL string) error {
	if u, err := url.Parse(rawURL); err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("https 以外の URL は開きません: %q", rawURL)
	}
	return start(rawURL)
}

// OpenLoopback opens the page of a server yugao runs on this machine (`yugao web`,
// openspec/changes/archive/2026-12-07-web-approval design.md 1 章): only http://localhost:<port>/, with a
// query (the token) and nothing else: no other host, path, user or fragment.
func OpenLoopback(rawURL string) error {
	if !loopbackURL(rawURL) {
		return errors.New("手元の yugao のページ (http://localhost:<port>/) 以外は開きません")
	}
	return start(rawURL)
}

func loopbackURL(rawURL string) bool {
	if strings.Contains(rawURL, "#") { // an empty fragment ("/#") is not seen by url.Parse
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.Opaque != "" || u.User != nil || u.Fragment != "" ||
		u.RawFragment != "" || u.Hostname() != "localhost" || u.Path != "/" || u.RawPath != "" {
		return false
	}
	p, err := strconv.Atoi(u.Port())
	// The port as the server printed it: digits only, no leading zero.
	return err == nil && p > 0 && p <= 65535 && strconv.Itoa(p) == u.Port() && u.Host == "localhost:"+u.Port()
}

// start runs the command that opens rawURL (a variable so that a test sees what would be
// opened without opening it).
var start = func(rawURL string) error {
	var cmd string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
	case "linux":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("ブラウザを開ける環境ではありません（DISPLAY が未設定）")
		}
		cmd = "xdg-open"
	default:
		return errors.New("unsupported OS: " + runtime.GOOS)
	}
	return exec.Command(cmd, rawURL).Start()
}
