package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// SQLite's substr counts a lead byte and the continuation bytes after it as one character;
// Go reads each stray byte as one (#219).
func TestCutRunesNotUTF8(t *testing.T) {
	t.Parallel()
	s := "\xc3" + strings.Repeat("\x80", 600) + "abc"
	got := cutRunes(s, maxCrossText)
	if n := utf8.RuneCountInString(got); n != maxCrossText {
		t.Errorf("cut to %d characters, want %d", n, maxCrossText)
	}
	if got := cutRunes("あいう", 2); got != "あい" {
		t.Errorf("cutRunes(あいう, 2) = %q", got)
	}
	if got := cutRunes("ab", 5); got != "ab" {
		t.Errorf("cutRunes(ab, 5) = %q", got)
	}
}
