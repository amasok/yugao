package browser

import (
	"strings"
	"testing"
)

func fakeStart(t *testing.T) *[]string {
	t.Helper()
	var opened []string
	old := start
	start = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { start = old })
	return &opened
}

// OpenLoopback opens only yugao's page on localhost (design.md 1 章).
func TestOpenLoopback(t *testing.T) {
	opened := fakeStart(t)
	for _, u := range []string{"http://localhost:43123/", "http://localhost:1/?t=abc_DEF-123"} {
		if err := OpenLoopback(u); err != nil {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	if len(*opened) != 2 {
		t.Errorf("opened %q", *opened)
	}
}

func TestOpenLoopbackRefuses(t *testing.T) {
	opened := fakeStart(t)
	for _, u := range []string{
		"https://localhost:43123/", "http://127.0.0.1:43123/", "http://[::1]:43123/", "http://localhost/",
		"http://localhost:0/", "http://localhost:65536/", "http://localhost:043123/", "http://localhost:x/",
		"http://localhost:43123/admin", "http://localhost:43123", "http://localhost:43123/#frag",
		"http://user@localhost:43123/", "http://localhost.evil.example:43123/", "http://evil.example/?localhost:1/",
		"http://LOCALHOST:43123/", "http://localhost:43123/%2e%2e/", "file:///etc/passwd", "javascript:alert(1)",
		"http:localhost:43123/", "", "-a Calculator",
	} {
		if err := OpenLoopback(u); err == nil {
			t.Errorf("OpenLoopback(%q) opened", u)
		}
	}
	if len(*opened) != 0 {
		t.Errorf("opened %q", *opened)
	}
}

// Open still opens https only, and not the loopback http page.
func TestOpenStaysHTTPSOnly(t *testing.T) {
	opened := fakeStart(t)
	if err := Open("http://localhost:43123/"); err == nil || !strings.Contains(err.Error(), "https 以外") {
		t.Errorf("Open(loopback) = %v", err)
	}
	if err := Open("https://github.com/amasok/yugao/pull/1"); err != nil {
		t.Errorf("Open(https) = %v", err)
	}
	if len(*opened) != 1 {
		t.Errorf("opened %q", *opened)
	}
}
