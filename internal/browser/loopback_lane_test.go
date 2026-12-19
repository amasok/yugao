package browser

import (
	"strings"
	"testing"
)

// OpenLoopback opens the list narrowed to a lane, /l/<lane> written with no escape (#221
// openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3.2), and no other path of the kind.
func TestOpenLoopbackLanePath(t *testing.T) {
	e, opened := fakeStart(t)
	ok := []string{
		"http://localhost:43123/l/prj-security?t=Q2x5_-a",
		"http://localhost:43123/l/A.b_c-9",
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
		"http://localhost:43123/l/a%2Fb?t=a",  // an escape
		"http://localhost:43123/l/a%41?t=a",   // an escape of a letter
		"http://localhost:43123/l/..?t=a",     // not a lane
		"http://localhost:43123/l/%2E%2E?t=a", // escaped ..
		"http://localhost:43123/l/a/b?t=a",    // one element more
		"http://localhost:43123/l/?t=a",       // no lane
		"http://localhost:43123/l/-x?t=a",     // not a lane
		"http://localhost:43123/l/a?t=a&x=b",  // another query
		"http://localhost:43123/l/a#x",        // fragment
		"http://localhost:43123/L/a?t=a",      // not /l/
		"http://localhost:43123/l/" + strings.Repeat("z", 65),
	} {
		if err := OpenLoopback(e, u); err == nil {
			t.Errorf("OpenLoopback(%q) = nil", u)
		}
	}
}
