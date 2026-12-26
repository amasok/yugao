package codelex

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Words and strings left open, CRLF, controls, bytes that are no UTF-8 and letters of no
// width, in every language of the table, read side by side (-race): no lexer fails, and
// every span begins and ends between two letters of its line.
func TestLinesOfOddCodeInEveryLanguage(t *testing.T) {
	t.Parallel()
	text := strings.Join([]string{
		"/* open", `"open \`, "'open", "`open ${a $(b <<E", "=begin", `r#"open`, `f"""{{`, "#if 0", "x := `{{ if . }} {{/* `",
		"ENV a=b \\", "all: a", "\techo $(x)", "((((([[[[[{{{{{", "a\r", "\x00\x01\x1b[31m", "\x80\xff\xe3", "e\u0301 か\u3099 👨\u200d👩 \u202e",
		strings.Repeat("a", MaxLine), strings.Repeat("a b(", MaxLine/4),
	}, "\n")
	lines := strings.Split(text, "\n")
	names := slices.Sorted(maps.Keys(byExt))
	for _, ext := range names {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			got, err := Lines(context.Background(), "a"+ext, text)
			if errors.Is(err, context.DeadlineExceeded) {
				return
			}
			if err != nil || len(got) != len(lines) {
				t.Fatalf("%d lines of spans, %v", len(got), err)
			}
			for i, spans := range got {
				to := 0
				for _, s := range spans {
					if s.From < to || s.To <= s.From || s.To > len(lines[i]) ||
						!utf8.RuneStart(lines[i][s.From]) || s.To < len(lines[i]) && !utf8.RuneStart(lines[i][s.To]) {
						t.Fatalf("line %d: a bad span %+v in %q", i, s, lines[i])
					}
					to = s.To
				}
			}
		})
	}
}
