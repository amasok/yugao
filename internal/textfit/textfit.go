// Package textfit fits text that is already terminal-safe to where it is shown: on one
// line, and within a number of characters. It does not make text safe (termsafe does);
// termsafe.Clip is the one that does both. The standard library only.
package textfit

import (
	"strings"
	"unicode/utf8"
)

// lineBreaks puts a space in the place of each line break and tab.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// OneLine is s with its line breaks and tabs as spaces: a title or a name from GitHub
// with a newline would make a line of its own on the screen (a fake row), and a tab is
// wider than the width of a terminal's cell counts it. "\r\n" is one space.
func OneLine(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	return lineBreaks.Replace(s)
}

// Clip is s cut to at most n characters (runes, never inside one), the last of them "…"
// when it was cut. n is at least 1.
func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
