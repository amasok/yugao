package usercmd

import (
	"errors"
	"slices"
	"testing"
)

func TestTargetValid(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		scope  string
		number int
		want   bool
	}{
		{"acme/api", 52, true},
		{"a/b.c_d-e", 1, true},
		{"acme/api", 1_000_000_000, true},
		{"acme/api", 1_000_000_001, false},
		{"acme/api", 0, false},
		{"acme/api", -1, false},
		{"-x/y", 1, false},
		{"a/..", 1, false},
		{"a b/c", 1, false},
		{"a/b/c", 1, false},
		{"a/b c", 1, false},
		{"a/b;c", 1, false},
		{"a/$b", 1, false},
		{"a/b\n", 1, false},
		{"a/repo.git", 1, false},
		{"", 1, false},
		{"acme", 1, false},
		{"/api", 1, false},
	} {
		if got := TargetOf(tc.scope, tc.number).Valid(); got != tc.want {
			t.Errorf("%q #%d: valid %v, want %v", tc.scope, tc.number, got, tc.want)
		}
	}
	if got := TargetOf("acme/api", 52).String(); got != "acme/api#52" {
		t.Errorf("String = %q", got)
	}
}

func TestExpand(t *testing.T) {
	t.Parallel()
	ok := TargetOf("acme/api", 52)
	for _, tc := range []struct {
		argv []string
		want []string
	}{
		{[]string{"tool", "open", "{target}"}, []string{"tool", "open", "acme/api#52"}},
		{[]string{"/opt/bin/tool", "--pr={target}", ""}, []string{"/opt/bin/tool", "--pr=acme/api#52", ""}},
		{[]string{"tool", "{target}", "a b", "{target}:{target}"}, []string{"tool", "acme/api#52", "a b", "acme/api#52:acme/api#52"}},
	} {
		got, err := Expand(tc.argv, ok)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, %v", tc.argv, got, err)
		}
	}
	for _, argv := range [][]string{nil, {"tool"}, {"./tool", "{target}"}, {"tool", "{number}"}, {"{target}", "{target}"}} {
		if got, err := Expand(argv, ok); !errors.Is(err, ErrCommand) || got != nil {
			t.Errorf("%q: %q, %v", argv, got, err)
		}
	}
	if got, err := Expand([]string{"tool", "{target}"}, TargetOf("-rf/api", 52)); !errors.Is(err, ErrTarget) || got != nil {
		t.Errorf("a - owner: %q, %v", got, err)
	}
}

func TestFirstLine(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":         "",
		"\n\n  \n": "",
		"\x1b[31merror:\x1b[0m page is stale\nsecond": "error: page is stale",
		"\r\n\x1b]0;title\x07 first \r\nsecond":       "first",
		"\x1b[2J\x1b[H\nreal":                         "real",
		"a\x00b\x07c":                                 "abc",
		"\x1b[31":                                     "",
		"bad \xff utf8":                               "bad \uFFFD utf8",
		// tput sgr0 is ESC ( B ESC [ m: three bytes, then a CSI.
		"\x1b[31merror: x\x1b(B\x1b[m":  "error: x",
		"\x1b(B\x1b[m\nreal error":      "real error",
		"abc\x1b\nnext":                 "abc",
		"\x1b]0;title\x1b\\shown\nnext": "shown",
		"\x1b]0;never ended\nnext":      "next",
		// A progress written over with carriage returns: what was written last.
		"10%\r20%\rerror: x\nnext": "error: x",
		"kept\r\r\nnext":           "kept",
	} {
		if got := firstLine([]byte(in)); got.String() != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	long := make([]byte, MaxStderr)
	for i := range long {
		long[i] = 'x'
	}
	if got := []rune(firstLine(long).String()); len(got) != StderrShown || got[StderrShown-1] != '…' {
		t.Errorf("a long line: %d characters", len(got))
	}
}
