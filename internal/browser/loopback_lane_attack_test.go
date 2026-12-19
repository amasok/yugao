package browser

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// OpenLoopback's path rule is the server's (readmodel.ParseLanePath): for a spread of
// shapes, a URL with the path /l/<x> is opened exactly when the lane's parser takes <x>
// as the server cuts it (#221 design-ui.md 3.2).
func TestAttackOpenLoopbackLaneAgreesWithParser(t *testing.T) {
	e, opened := fakeStart(t)
	long64, long65 := strings.Repeat("z", 64), strings.Repeat("z", 65)
	n := 0
	for _, tail := range []string{
		"a", "prj-security", "A.b_c-9", long64, long65, "..", ".", ".a", "-a", "_a", "a/", "a/b", "", "a%2Fb", "a%2e", "a%41",
		"%2E%2E", "a%00", "a%20", "a%0a", "a b", "é", "a;b", "a:b", "a@b", "a\\b",
	} {
		u := "http://localhost:43123/l/" + tail + "?t=abc"
		_, parseErr := readmodel.ParseLanePath("/l/" + tail)
		err := OpenLoopback(e, u)
		if err == nil {
			n++
		}
		if (err == nil) != (parseErr == nil) {
			t.Errorf("OpenLoopback(%q) = %v, but ParseLanePath = %v", u, err, parseErr)
		}
	}
	if got := opened(n); len(got) != n {
		t.Errorf("opened %d of %d", len(got), n)
	}
}

// Another host, scheme, port form, userinfo, fragment or a second query key is no more
// accepted for a lane's path than for the list's.
func TestAttackOpenLoopbackLaneOtherParts(t *testing.T) {
	e, _ := fakeStart(t)
	for _, u := range []string{
		"http://localhost.evil.test:43123/l/a?t=x",
		"http://127.0.0.1:43123/l/a?t=x",
		"http://[::1]:43123/l/a?t=x",
		"https://localhost:43123/l/a?t=x",
		"http://u@localhost:43123/l/a?t=x",
		"http://localhost:043123/l/a?t=x",
		"http://localhost:0/l/a?t=x",
		"http://localhost:65536/l/a?t=x",
		"http://localhost/l/a?t=x",
		"http://localhost:43123/l/a?t=x#frag",
		"http://localhost:43123/L/a?t=x",
		"http://localhost:43123//l/a?t=x",
		"http://localhost:43123/l/a/?t=x",
		"http://localhost:43123/l/a%0a?t=x",
		"http://localhost:43123/l/a\n?t=x",
		"http://localhost:43123/x/../l/a?t=x",
		"http://localhost:43123/l/a?t=x\n",
		" http://localhost:43123/l/a?t=x",
	} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) = nil", u)
		}
	}
}
