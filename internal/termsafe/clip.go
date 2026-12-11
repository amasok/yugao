package termsafe

import (
	"strings"
	"unicode/utf8"
)

// Clip is s made safe (String), on one line with its runs of white space (line breaks
// and tabs among them) folded into one space and none at either end, and cut to at most
// n characters (never inside one), the last of them "…" when it was cut. n is at least 1.
// It is for a short message made of text that did not come from the app (an error).
func Clip(s string, n int) string {
	s = strings.Join(strings.Fields(String(s)), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
