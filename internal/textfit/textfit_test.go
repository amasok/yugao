package textfit

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                 "",
		"plain":            "plain",
		"a\nb":             "a b",
		"a\r\nb":           "a b",
		"a\rb":             "a b",
		"a\tb":             "a b",
		"a\n\nb":           "a  b",
		"  keep  spaces  ": "  keep  spaces  ",
		"題\n名":             "題 名",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClip(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"", 3, ""},
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"あいうえお", 5, "あいうえお"},
		{"あいうえおか", 5, "あいうえ…"},
		{"abc", 1, "…"},
		{" a\nb ", 10, " a\nb "}, // cuts only: the spaces and the line break stay
	} {
		if got := Clip(tc.in, tc.n); got != tc.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
	long := strings.Repeat("字", 1000)
	if got := Clip(long, 300); utf8.RuneCountInString(got) != 300 || !utf8.ValidString(got) {
		t.Errorf("Clip of 1000 to 300: %d runes", utf8.RuneCountInString(got))
	}
}

// Fold makes the same of names that differ in case, in the full width forms of ASCII and
// in their spaces only, and of nothing else.
func TestFold(t *testing.T) {
	same := [][]string{
		{"test-report", "Test-Report", "TEST-REPORT", "ｔｅｓｔ－ｒｅｐｏｒｔ", "Ｔｅｓｔ-Ｒｅｐｏｒｔ"},
		{"a b", "A  B", " a\tb ", "a\u3000b", "a\u00a0b"},
		{"straße", "STRAßE"},
		{"ǆ", "ǅ", "Ǆ"}, // three cases
		{"σ", "Σ", "ς"},
		{"k", "K", "\u212a"}, // the Kelvin sign
		{"設計メモ"},
		{"v１", "V1"},
	}
	for i, names := range same {
		for _, n := range names {
			if Fold(n) != Fold(names[0]) {
				t.Errorf("Fold(%q) = %q, Fold(%q) = %q", n, Fold(n), names[0], Fold(names[0]))
			}
			if Fold(Fold(n)) != Fold(n) {
				t.Errorf("Fold of Fold(%q) = %q", n, Fold(Fold(n)))
			}
		}
		for j, others := range same {
			if i != j && Fold(names[0]) == Fold(others[0]) {
				t.Errorf("%q and %q fold to the same", names[0], others[0])
			}
		}
	}
	for _, differ := range [][2]string{{"test-report", "test_report"}, {"ab", "a b"}, {"report", "reports"}, {"メモ", "めも"}} {
		if Fold(differ[0]) == Fold(differ[1]) {
			t.Errorf("%q and %q fold to the same", differ[0], differ[1])
		}
	}
	if got := Fold("a\xffb"); !utf8.ValidString(got) {
		t.Errorf("Fold of what is not UTF-8 = %q", got)
	}
}
