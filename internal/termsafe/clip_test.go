package termsafe

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClip(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"", 5, ""},
		{"ok", 5, "ok"},
		{"  a \n\t b  ", 10, "a b"},
		{"a\x1b[31mb‮c", 10, "a[31mbc"},
		{"abcdef", 4, "abc…"},
		{"あいう えお", 4, "あいう…"},
		{"a b", 10, "a b"},
	} {
		if got := Clip(tc.in, tc.n); got != tc.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
	got := Clip(strings.Repeat("x\n", 300), 200)
	if utf8.RuneCountInString(got) != 200 || !strings.HasSuffix(got, "…") || strings.Contains(got, "\n") {
		t.Errorf("long: %q", got)
	}
}
