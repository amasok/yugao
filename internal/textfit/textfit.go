// Package textfit fits text that is already terminal-safe to where it is shown: on one
// line, and within a number of characters. It does not make text safe (termsafe does);
// termsafe.Clip is the one that does both. The standard library only.
package textfit

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Fold is s as two names are compared to tell whether a service might take them for the
// same (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 1 章): upper and lower case
// folded (Unicode's simple folding), the full width forms of ASCII made ASCII, the spaces
// of every kind in a row made one space and those at the ends dropped. It is for doubting,
// never for showing.
//
// It is not the whole of NFKC: the standard library has no tables for it, and this layer
// may not reach an external module (ADR 0004). The other compatibility forms (half width
// katakana, ligatures) stay as they are; GitHub tells even upper from lower case
// (design.md 9 章の 13), so what is left out is not taken for the same there.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "\uFFFD") {
		if 0xFF01 <= r && r <= 0xFF5E {
			r -= 0xFEE0 // the full width form of an ASCII character
		}
		// The smallest of the characters that differ from r in case only.
		least := r
		for c := unicode.SimpleFold(r); c != r; c = unicode.SimpleFold(c) {
			least = min(least, c)
		}
		b.WriteRune(least)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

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
