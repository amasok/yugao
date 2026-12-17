package readmodel

import (
	"strings"
	"testing"
)

func TestValidScope(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"acme/api", "a/b", "A-1/x.y_z-", "acme/.github"} {
		if !ValidScope(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "acme", "acme/", "/api", "-acme/api", "acme/api/x", "acme/.", "acme/..",
		"acme/api.git", "acme/API.GIT", "ac me/api", "acme/a%2Fb", "acme/api\n", strings.Repeat("a", 40) + "/x",
		"acme/" + strings.Repeat("x", 101)} {
		if ValidScope(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
