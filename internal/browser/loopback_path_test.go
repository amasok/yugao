package browser

import (
	"strings"
	"testing"
)

// OpenLoopback opens a screen's path /c/<scope>/<change> (one %2F) and a query of t alone
// (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 6 章), and nothing else of the kind.
func TestOpenLoopbackScreenPath(t *testing.T) {
	e, opened := fakeStart(t)
	ok := []string{
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=Q2x5_-a",
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ",
	}
	for _, u := range ok {
		if err := OpenLoopback(e, u); err != nil {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	if got := opened(len(ok)); len(got) != len(ok) {
		t.Fatalf("opened %q", got)
	}
	for _, u := range []string{
		"http://localhost:43123/c/acme/api/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a",        // the scope unescaped
		"http://localhost:43123/c/acme%2fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a",      // lower case
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ/x?t=a",    // one element more
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a&x=b",  // another query
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?x=a",      // not t
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=",       // empty token
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a%20b",  // not base64url
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a;b",    // not base64url
		"http://localhost:43123/c/acme%2F..%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=a", // two escapes
		"http://localhost:43123/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ#x",        // fragment
		"http://localhost:43123/c/acme%2Fapi/..?t=a",                                  // not a change
		"http://localhost:43123/?t=" + strings.Repeat("a", 129),                       // too long
		"http://localhost:43123/admin%2Fx",
	} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) = nil", u)
		}
	}
}
