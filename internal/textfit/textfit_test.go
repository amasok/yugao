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
