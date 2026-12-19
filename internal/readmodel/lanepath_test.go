package readmodel

import (
	"errors"
	"strings"
	"testing"
)

// ParseLanePath takes the web list's path narrowed to a lane, /l/<lane>, and nothing else
// of the kind (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3.2).
func TestParseLanePath(t *testing.T) {
	t.Parallel()
	for _, l := range []string{"prj-security", "a", "A.b_c-9", strings.Repeat("z", 64)} {
		got, err := ParseLanePath(LanePath(l))
		if err != nil || string(got) != l {
			t.Errorf("round trip %q = %q %v", l, got, err)
		}
	}
	for _, p := range []string{
		"", "/", "/l", "/l/", "/l//", "/l/..", "/l/.", "/l/.x", "/l/-x", "/l/_x",
		"/l/a%2Fb", "/l/a/b", "/l/a/", "/l/a?x", "/l/a#x", "/l/a b", "/l/a%41", "/L/a", "l/a", "/x/l/a",
		"/l/" + strings.Repeat("z", 65), "/l/ä", "/l/a\x00", "/c/a",
	} {
		if l, err := ParseLanePath(p); !errors.Is(err, ErrBadWebPath) || l != "" {
			t.Errorf("ParseLanePath(%q) = %q %v", p, l, err)
		}
	}
	for _, l := range []string{"", "..", "a/b", "-x", strings.Repeat("z", 65)} {
		if p := LanePath(l); p != "" {
			t.Errorf("LanePath(%q) = %q", l, p)
		}
	}
}
