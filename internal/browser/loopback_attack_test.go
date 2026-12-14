package browser

import (
	"net/url"
	"strings"
	"testing"
)

// More ways to say "somewhere else" that a URL parser or the opener may read differently.
func TestAttackOpenLoopbackEscapes(t *testing.T) {
	e, opened := fakeStart(t)
	for _, u := range []string{
		// host tricks
		"http://localhost@evil.example:43123/", "http://evil.example@localhost:43123/", "http://localhost:43123@evil.example/",
		"http://localhost:43123:80/", "http://localhost.:43123/", "http://.localhost:43123/", "http://localhost%2e:43123/",
		"http://localhost%00.evil.example:43123/", "http://local%68ost:43123/", "http://localhost\\@evil.example:43123/",
		"http://localhost:43123\\@evil.example/", "http://evil.example\\.localhost:43123/", "http://127.1:43123/",
		"http://0:43123/", "http://[::ffff:127.0.0.1]:43123/", "http://localhost:43123 .evil.example/",
		"http://１２７.0.0.1:43123/", "http://ⅼocalhost:43123/", "http://localhost。evil.example:43123/",
		// port tricks
		"http://localhost:+43123/", "http://localhost:-1/", "http://localhost:43123x/", "http://localhost:4_3/",
		"http://localhost:0x10/", "http://localhost:１２３/", "http://localhost:65535 /", "http://localhost: 80/",
		"http://localhost:/", "http://localhost:99999999999999999999/",
		// path and others
		"http://localhost:43123//", "http://localhost:43123/.", "http://localhost:43123/..", "http://localhost:43123/%2f",
		"http://localhost:43123/;a=b", "http://localhost:43123/?#a",
		"http://localhost:43123/\\", "http://localhost:43123/ ", "http://localhost:43123/\t", "http://localhost:43123/\n",
		"http://localhost:43123/\r\nHost: evil", "http://localhost:43123/\x00", "http://localhost:43123/?t=\n",
		"http://localhost:43123/?t=\x7f", "http://localhost:43123/?t=\x00",
		// scheme and form tricks
		"HTTPS://localhost:43123/", " http://localhost:43123/", "http://localhost:43123/ ", "\thttp://localhost:43123/",
		"//localhost:43123/", "localhost:43123/", "http:/localhost:43123/", "http:///localhost:43123/", "http://",
		"http://localhost:43123/ ", "ftp://localhost:43123/", "ws://localhost:43123/",
		"view-source:http://localhost:43123/", "http://localhost:43123/?x=1\nhttp://evil.example/",
		"http://localhost:43123/ http://evil.example/", "http://localhost:43123/ -a Calculator",
		"http://localhost:43123/\" --app=\"http://evil.example",
		// the first argument must not be read as an option by the opener
		"--help", "-a", "-e", "-b com.evil", "--version", "-n http://localhost:43123/",
	} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) = nil", u)
		}
	}
	if got := opened(0); len(got) != 0 {
		t.Errorf("opened %q", got)
	}
}

// Everything that is let through starts with "http://localhost:" and is passed on as it
// came, as one argument.
func TestAttackOpenLoopbackPassesThroughOnlyTheSame(t *testing.T) {
	e, opened := fakeStart(t)
	for _, u := range []string{
		"http://localhost:43123/?t=abc", "http://localhost:65535/", "http://localhost:1/?", "http://localhost:80/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=abc",
		"http://localhost:43123/?t=" + strings.Repeat("a", 128),
	} {
		if err := OpenLoopback(e, u); err != nil {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	got := opened(5)
	for _, o := range got {
		if !strings.HasPrefix(o, "http://localhost:") {
			t.Errorf("opened %q", o)
		}
		pu, err := url.Parse(o)
		if err != nil || pu.Hostname() != "localhost" || (pu.Path != "/" && pu.EscapedPath() != "/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ") {
			t.Errorf("opened %q is not the page", o)
		}
	}
	if len(got) != 5 {
		t.Errorf("opened %d", len(got))
	}
}

// Open keeps taking https and only https, and OpenLoopback is not a way to open https.
func TestAttackOpenAndOpenLoopbackDoNotCross(t *testing.T) {
	e, opened := fakeStart(t)
	if err := Open(e, "http://localhost:43123/"); err == nil {
		t.Error("Open took an http URL")
	}
	if err := OpenLoopback(e, "https://github.com/"); err == nil {
		t.Error("OpenLoopback took an https URL")
	}
	if got := opened(0); len(got) != 0 {
		t.Errorf("opened %q", got)
	}
}

// BUG (low): a URL ending in a bare "#" has an empty fragment, which url.Parse hides: the
// string handed to the opener is not the page the check looked at. Harmless in practice (an
// empty fragment), but "no fragment" is the rule.
func TestAttackOpenLoopbackEmptyFragment(t *testing.T) {
	e, opened := fakeStart(t)
	for _, u := range []string{"http://localhost:43123/#", "http://localhost:43123/?t=a#"} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) = nil", u)
		}
	}
	_ = opened
}
