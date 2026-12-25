package settings

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckOpenCommand(t *testing.T) {
	t.Parallel()
	many := func(n int) []string {
		out := []string{"tool", OpenTarget}
		for len(out) < n {
			out = append(out, "x")
		}
		return out
	}
	for _, tc := range []struct {
		argv []string
		want OpenProblem
		mark string
	}{
		{[]string{"my-explain", "open", "{target}"}, OpenOK, ""},
		{[]string{"/opt/bin/my-explain", "--pr={target}"}, OpenOK, ""},
		{[]string{"tool", "", "{target}{target}", "a b $x ; #"}, OpenOK, ""},
		{many(MaxOpenArgs), OpenOK, ""},
		{many(MaxOpenArgs + 1), OpenTooMany, ""},
		{[]string{"tool", "{target}", strings.Repeat("x", MaxOpenArgBytes)}, OpenOK, ""},
		{[]string{"tool", "{target}", strings.Repeat("x", MaxOpenArgBytes+1)}, OpenTooLong, ""},
		{[]string{"tool", "{target}", "a\nb"}, OpenControl, ""},
		{[]string{"tool", "{target}", "a\x00b"}, OpenControl, ""},
		{[]string{"tool", "{target}", "a\x1b[31m"}, OpenControl, ""},
		{[]string{"to\tol", "{target}"}, OpenControl, ""},
		{[]string{"tool", "{target}", "\xff"}, OpenControl, ""},
		{[]string{"./tool", "{target}"}, OpenProgram, ""},
		{[]string{"bin/tool", "{target}"}, OpenProgram, ""},
		{[]string{"../tool", "{target}"}, OpenProgram, ""},
		{[]string{"~/bin/tool", "{target}"}, OpenProgram, ""},
		{[]string{"", "{target}"}, OpenProgram, ""},
		{[]string{" tool", "{target}"}, OpenProgram, ""},
		{[]string{"{target}", "{target}"}, OpenProgramMark, ""},
		{[]string{"to}ol", "{target}"}, OpenProgramMark, ""},
		{[]string{"tool"}, OpenNoTarget, ""},
		{[]string{"tool", "open"}, OpenNoTarget, ""},
		{[]string{"tool", "{number}"}, OpenUnknownMark, "{number}"},
		{[]string{"tool", "{target}", "{owner}/{name}"}, OpenUnknownMark, "{owner}"},
		{[]string{"tool", "{target}", "a{"}, OpenUnknownMark, "{"},
		{[]string{"tool", "{target}", "a}b"}, OpenUnknownMark, "}"},
		{[]string{"tool", "{target}}"}, OpenUnknownMark, "}"},
		{[]string{"tool", "{{target}"}, OpenUnknownMark, "{"},
		{[]string{"tool", "{target}", "{TARGET}"}, OpenUnknownMark, "{TARGET}"},
		{[]string{"tool", "{target}", "{}"}, OpenUnknownMark, "{}"},
		{[]string{"tool", "{ target }"}, OpenUnknownMark, "{ target }"},
	} {
		if got, mark := CheckOpenCommand(tc.argv); got != tc.want || mark != tc.mark {
			t.Errorf("%.60q: %v %q, want %v %q", tc.argv, got, mark, tc.want, tc.mark)
		}
	}
}

func TestExpandOpenCommand(t *testing.T) {
	t.Parallel()
	in := []string{"{target}", "open", "--pr={target}", "{target} {target}", ""}
	got := ExpandOpenCommand(in, "acme/api#52")
	want := []string{"{target}", "open", "--pr=acme/api#52", "acme/api#52 acme/api#52", ""}
	if !slices.Equal(got, want) || in[2] != "--pr={target}" {
		t.Errorf("got %q (argv now %q)", got, in)
	}
}
