package readmodel

import (
	"errors"
	"strings"
	"testing"
)

// ParseWebPath cuts a screen's path as WebPath made it, from its escaped form only
// (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 1 章).
func TestParseWebPath(t *testing.T) {
	t.Parallel()
	id := "chg_" + strings.Repeat("0", 26)
	scope, change, err := ParseWebPath(WebPath("acme/api.v2_x-y", id))
	if err != nil || scope != "acme/api.v2_x-y" || change != id {
		t.Fatalf("round trip = %q %q %v", scope, change, err)
	}
	for _, p := range []string{
		"",
		"/",
		"/c/",
		"/c/acme%2Fapi",
		"/c/acme%2Fapi/",
		"/c/acme/api/" + id,          // the scope unescaped is two elements
		"/c/acme%2fapi/" + id,        // lower case escape
		"/c/acme%2Fapi%2Fx/" + id,    // two escapes
		"/c/acme%2Eapi/" + id,        // another escape
		"/c/acme%00%2Fapi/" + id,     // a NUL
		"/c/acme%2F..%2F/" + id,      // ..
		"/c/acme%2F../" + id,         // name ..
		"/c/acme%2F./" + id,          // name .
		"/c/acme%2Fapi.git/" + id,    // .git
		"/c/acme%2Fapi.GIT/" + id,    // .git without case
		"/c/-acme%2Fapi/" + id,       // not an owner
		"/c/acme%2Fapi/" + id + "/",  // a third element
		"/c/acme%2Fapi//" + id,       // //
		"/c/acme%2Fapi/" + id + "?t", // a query
		"/c/acme%2Fapi/" + id + "#x", // a fragment
		"/c/acme%2Fapi/chg_1",        // not an id
		"/c/acme%2Fapi/" + id + "%41",
		"/C/acme%2Fapi/" + id,
		"c/acme%2Fapi/" + id,
		"/x/c/acme%2Fapi/" + id,
		"/c/ac me%2Fapi/" + id,
	} {
		if s, c, err := ParseWebPath(p); !errors.Is(err, ErrBadWebPath) || s != "" || c != "" {
			t.Errorf("ParseWebPath(%q) = %q %q %v", p, s, c, err)
		}
	}
}
