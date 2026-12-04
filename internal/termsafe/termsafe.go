// Package termsafe removes terminal control characters from text that did not come from the
// app itself (PR titles, bodies, review comments, file names from GitHub or the local store),
// so that such text cannot drive the terminal: no OSC 52 clipboard writes, fake OSC 8 links,
// screen rewrites, or kitty graphics commands (APC).
//
// It drops C0 controls except \n and \t, DEL, and C1 controls (U+0080–U+009F), and replaces
// invalid UTF-8 with U+FFFD. Dropping ESC and the C1 introducers is enough: what is left of an
// escape sequence is plain, visible text.
//
// It also drops the characters that change the direction of text (the bidi embeddings and
// overrides U+202A–U+202E, the isolates U+2066–U+2069), which can show a name or a date
// backwards, and the tag characters (U+E0000–U+E007F), which are invisible: text hidden in
// them would reach an agent through MCP without anyone seeing it on the screen. The zero
// width joiner (U+200D) stays: emoji need it.
package termsafe

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

func unsafeRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // bidi embeddings, overrides, isolates
		return true
	case r >= 0xe0000 && r <= 0xe007f: // tag characters
		return true
	}
	return false
}

// Safe reports whether s has nothing String would change.
func Safe(s string) bool {
	for i, r := range s {
		if unsafeRune(r) {
			return false
		}
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				return false
			}
		}
	}
	return true
}

// String returns s without terminal control characters (see the package doc).
func String(s string) string {
	if Safe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
		}
		if !unsafeRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// visibleRune reports whether r is one of the characters Visible shows as ⟨U+XXXX⟩: the
// direction controls and the tag characters, which String drops.
func visibleRune(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r >= 0xe0000 && r <= 0xe007f
}

// Marked reports whether Visible shows a character of s as ⟨U+XXXX⟩ (a direction control
// or a tag character). It reads s itself: text that already reads "⟨U+202E⟩" is not
// marked.
func Marked(s string) bool {
	return strings.IndexFunc(s, visibleRune) >= 0
}

// Visible is String, except that the direction controls and the tag characters are shown
// as ⟨U+202E⟩ instead of dropped: for code and paths, where a reader must see that they
// are there (a line of code that reads differently than it runs).
func Visible(s string) string {
	if Safe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i, r := range s {
		switch {
		case r == utf8.RuneError:
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
			b.WriteRune(r)
		case visibleRune(r):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		case !unsafeRune(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Writer returns a writer that passes everything written to it through String. A multibyte
// character split across two writes is kept whole.
func Writer(w io.Writer) io.Writer { return &writer{w: w} }

type writer struct {
	w       io.Writer
	pending []byte // the start of a multibyte character whose rest has not been written yet
}

func (t *writer) Write(p []byte) (int, error) {
	buf := append(t.pending, p...)
	cut := incompleteTail(buf)
	t.pending = append([]byte(nil), buf[cut:]...)
	if _, err := io.WriteString(t.w, String(string(buf[:cut]))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// incompleteTail is where an unfinished UTF-8 sequence at the end of b starts (len(b) if none).
func incompleteTail(b []byte) int {
	for i := len(b) - 1; i >= 0 && i > len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return i
			}
			break
		}
	}
	return len(b)
}
