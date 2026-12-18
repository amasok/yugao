package review

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

func TestGroupIDForm(t *testing.T) {
	var r [16]byte
	for i := range r {
		r[i] = byte(i * 37)
	}
	id := NewGroupID(r)
	if !ValidGroupID(string(id)) || len(id) != 24 || !strings.HasPrefix(string(id), "grp_") {
		t.Fatalf("NewGroupID = %q", id)
	}
	if NewGroupID([16]byte{1}) == NewGroupID([16]byte{2}) {
		t.Error("two seeds made one id")
	}
	for _, bad := range []string{"", "grp_", "grp_abcdefghijklmnopqrs", "grp_abcdefghijklmnopqrstu", "grp_ABCDEFGHIJKLMNOPQRST",
		"grp_abcdefghijklmnopqrs1", "grp_abcdefghijklmnopqrs8", "gr__abcdefghijklmnopqrst", "grp_abcdefghijklmnopqrst\n",
		"grp_abcdefghijklmnopqrs\x1b"} {
		if ValidGroupID(bad) {
			t.Errorf("ValidGroupID(%q) = true", bad)
		}
		if _, err := ParseGroupID(bad); !errors.Is(err, ErrBadGroupID) {
			t.Errorf("ParseGroupID(%q) = %v", bad, err)
		}
	}
	if !ValidGroupID("grp_abcdefghijklmnopq234") {
		t.Error("a valid id refused")
	}
}

func TestGroupLabelAndKind(t *testing.T) {
	for _, ok := range []string{"", "a", "req-7", "A.b_c-9", strings.Repeat("x", 64)} {
		if !ValidGroupLabel(ok) {
			t.Errorf("ValidGroupLabel(%q) = false", ok)
		}
	}
	for _, bad := range []string{strings.Repeat("x", 65), "a b", "a/b", "日本", "a\n", "a\x1b", "é"} {
		if ValidGroupLabel(bad) {
			t.Errorf("ValidGroupLabel(%q) = true", bad)
		}
	}
	for _, k := range GroupKinds {
		if !ValidGroupKind(k) {
			t.Errorf("ValidGroupKind(%q) = false", k)
		}
	}
	for _, k := range []string{"", "push_branch", "PUBLISH_PR"} {
		if ValidGroupKind(k) {
			t.Errorf("ValidGroupKind(%q) = true", k)
		}
	}
}

func checkRationale(s string) (string, error) { return CheckRationale(s, termsafe.Visible) }

func TestRationaleBounds(t *testing.T) {
	ok := []string{strings.Repeat("あ", 500), strings.Repeat("a\n", 19) + "a", "  x  ", strings.Repeat("a ", 19) + "a"}
	for _, s := range ok {
		if _, err := checkRationale(s); err != nil {
			t.Errorf("%q…: %v", s[:min(len(s), 12)], err)
		}
	}
	bad := []string{strings.Repeat("あ", 501), strings.Repeat("a\n", 20) + "a", strings.Repeat("a ", 20) + "a",
		strings.Repeat("a ", 20) + "a", strings.Repeat("a", 2001)}
	for _, s := range bad {
		if _, err := checkRationale(s); !errors.Is(err, ErrBadRationale) {
			t.Errorf("%q…: %v", s[:12], err)
		}
	}
	if got, err := checkRationale(" \n\t "); err != nil || got != "" {
		t.Errorf("only spaces = %q, %v", got, err)
	}
	if got, _ := checkRationale("  a b c  "); got != "a\nb\nc" {
		t.Errorf("separators = %q", got)
	}
}

// A character refused is named by its place and code point; the error never copies it.
func TestRationaleRefusesControlsWithoutCopyingThem(t *testing.T) {
	for _, c := range []struct{ s, code string }{{"ab\x1b[31mc", "U+001B"}, {"ab\rc", "U+000D"}, {"ab\u0085c", "U+0085"},
		{"ab\x7fc", "U+007F"}, {"ab\x00c", "U+0000"}, {"ab\u009bc", "U+009B"}} {
		_, err := checkRationale(c.s)
		if !errors.Is(err, ErrBadRationale) {
			t.Fatalf("%q: %v", c.s, err)
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			if !strings.Contains(msg, c.code) || !strings.Contains(msg, "3") || !termsafe.Safe(msg) {
				t.Errorf("%q in %v: %q", c.s, l, msg)
			}
		}
	}
	_, err := checkRationale("ab\xffc")
	if msg := i18n.Message(i18n.Ja, err); !errors.Is(err, ErrBadRationale) || !strings.Contains(msg, "3") ||
		strings.Contains(msg, "\xff") {
		t.Errorf("broken UTF-8: %v", err)
	}
}

func TestRationaleVisibleForm(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a‮b", "a⟨U+202E⟩b"},
		{"x\U000E0041y", "x⟨U+E0041⟩y"},
		{"❤️", "❤️"},
		{"a\n️b", "a\n⟨U+FE0F⟩b"},
		{"tab\tok", "tab\tok"},
	} {
		got, err := checkRationale(c.in)
		if err != nil || got != c.want {
			t.Errorf("%q = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	// The visible form of the longest rationale fits the store's bound.
	got, err := checkRationale(strings.Repeat("\U000E0041", 500))
	if err != nil || len([]rune(got)) > MaxStoredReason {
		t.Errorf("%d characters, %v", len([]rune(got)), err)
	}
}

func TestInGroupErrorNamesTheGroup(t *testing.T) {
	err := InGroupError("grp_abcdefghijklmnopqrst")
	if !errors.Is(err, ErrInGroup) || !strings.Contains(i18n.Message(i18n.En, err), "grp_abcdefghijklmnopqrst") {
		t.Errorf("%v", err)
	}
}
