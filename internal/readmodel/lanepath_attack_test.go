package readmodel

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on /l/<lane> (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3.2, 4 章の 7):
// the one function every reader of a lane's path shares takes review.ValidLane's lanes and
// nothing else, and LanePath and ParseLanePath agree.

func TestAttackParseLanePathAgreesWithValidLane(t *testing.T) {
	t.Parallel()
	for _, l := range []string{
		"", "a", "A", "0", "a.b", "a_b", "a-b", "Prj-1.2_x", strings.Repeat("a", 63), strings.Repeat("a", 64), strings.Repeat("a", 65),
		".", "..", ".a", "_a", "-a", "a b", " a", "a ", "a\n", "\na", "a\r", "a\t", "a\x00", "a\x1b[31m", "a/b", "a\\b", "a%2Fb", "a%2e",
		"a%41", "a?x", "a#x", "a;b", "a:b", "a*", "ｐｒｊ", "é", "a​", "a‮", " a", "%", "/", "//", "*", "~",
	} {
		got, err := ParseLanePath("/l/" + l)
		if ok := review.ValidLane(l); ok != (err == nil) {
			t.Errorf("ParseLanePath(%q): err = %v, ValidLane = %v", "/l/"+l, err, ok)
		}
		if err != nil {
			if !errors.Is(err, ErrBadWebPath) {
				t.Errorf("ParseLanePath(%q) = %v, want ErrBadWebPath", "/l/"+l, err)
			}
			if got != "" {
				t.Errorf("ParseLanePath(%q) lane = %q on an error", "/l/"+l, got)
			}
			if lp := LanePath(l); lp != "" {
				t.Errorf("LanePath(%q) = %q, want empty", l, lp)
			}
			continue
		}
		if string(got) != l || LanePath(l) != "/l/"+l {
			t.Errorf("round trip %q = %q, %q", l, got, LanePath(l))
		}
	}
}

// The prefix is exactly "/l/": a different case, a double slash, a missing or extra
// slash, a query or a fragment are not it.
func TestAttackParseLanePathPrefixAndShape(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		"/L/a", "l/a", "//l/a", "/l//a", "/l/a/", "/l/a//", "/l/a/b", "/ l/a", " /l/a", "/l/a ", "/l/a?t=x", "/l/a?", "/l/a#f",
		"/l/a%2F", "/l/%61", "/c/a", "/lane/a", "/l", "/l/", "l", "", "/", "http://localhost/l/a", "/l/a\x00", "/l/\x00a",
		"/api/l/a", "/l/a/../b", "/l/../a",
	} {
		if got, err := ParseLanePath(p); err == nil {
			t.Errorf("ParseLanePath(%q) = %q, want an error", p, got)
		}
	}
}

// 64 bytes is the longest lane and 65 is not, at the path too (the bytes, not the runes).
func TestAttackParseLanePathLengthBound(t *testing.T) {
	t.Parallel()
	if _, err := ParseLanePath("/l/" + strings.Repeat("a", 64)); err != nil {
		t.Errorf("64: %v", err)
	}
	if _, err := ParseLanePath("/l/" + strings.Repeat("a", 65)); err == nil {
		t.Error("65 accepted")
	}
	if _, err := ParseLanePath("/l/" + strings.Repeat("a", 4096)); err == nil {
		t.Error("4096 accepted")
	}
	if LanePath(strings.Repeat("a", 65)) != "" {
		t.Error("LanePath of 65")
	}
}
