// Package termsafe removes terminal control characters from text that did not come from the
// app itself (PR titles, bodies, review comments, file names from GitHub or the local store),
// so that such text cannot drive the terminal: no OSC 52 clipboard writes, fake OSC 8 links,
// screen rewrites, or kitty graphics commands (APC).
//
// It drops C0 controls except \n and \t, DEL, and C1 controls (U+0080–U+009F), and replaces
// invalid UTF-8 with U+FFFD. Dropping ESC and the C1 introducers is enough: what is left of an
// escape sequence is plain, visible text.
//
// It also drops the format characters (Unicode's general category Cf), among them the
// characters that change the direction of text (the bidi embeddings and overrides
// U+202A–U+202E, the isolates U+2066–U+2069, the marks LRM, RLM and ALM), which can show a
// name or a date backwards, and invisible characters that can carry text: the zero width
// space (U+200B), the soft hyphen (U+00AD), the word joiner and invisible operators
// (U+2060–U+2064), the BOM (U+FEFF) and the tag characters (U+E0000–U+E007F). It drops as
// well the other invisible characters that are not Cf: the variation selectors
// (U+FE00–U+FE0F, U+E0100–U+E01EF, U+180B–U+180D, U+180F) and the Hangul fillers (U+115F,
// U+1160, U+3164, U+FFA0), the combining grapheme joiner (U+034F), the Khmer inherent
// vowels (U+17B4, U+17B5), the unassigned U+2065, U+FFF0–U+FFF8, U+E0080–U+E00FF and
// U+E01F0–U+E0FFF (a later Unicode may make them invisible format characters), the 66
// noncharacters (U+FDD0–U+FDEF and the last two of each plane, U+FFFE and U+FFFF among
// them: each terminal and each width table does what it likes with them), and the line and
// paragraph separators (U+2028, U+2029: terminals do not break the line on them, and a line
// break is a "\n"; String puts a space in their place, so that the words on each side stay
// apart). Text hidden in them would reach an agent through MCP without
// anyone seeing it on the screen. The zero width joiner and non-joiner (U+200D, U+200C)
// stay, and so does one U+FE0E or U+FE0F right after a visible character: emoji and some
// scripts need them.
package termsafe

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// noPrev is the rune before the first one.
const noPrev rune = -1

// controlRune: the C0 controls but \n and \t, DEL, and the C1 controls.
func controlRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	}
	return false
}

// hiddenRune: the characters that change the direction of text or are invisible, which
// String drops and Visible shows as ⟨U+XXXX⟩.
func hiddenRune(r rune) bool {
	switch {
	case r < 0xad: // ASCII and Latin-1 (the controls are controlRune's)
		return false
	case r == 0x200c || r == 0x200d: // ZWNJ and ZWJ: emoji sequences and some scripts need them
		return false
	case unicode.Is(unicode.Cf, r): // format characters: the direction controls, the zero width space, the soft hyphen, …
	case r >= 0xe0000 && r <= 0xe007f: // tag characters (U+E0000 is not assigned, so not Cf)
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef: // variation selectors
	case r >= 0x180b && r <= 0x180f: // Mongolian variation selectors and vowel separator
	case r == 0x115f || r == 0x1160 || r == 0x3164 || r == 0xffa0: // Hangul fillers: blank, but not spaces
	case r == 0x034f, r == 0x17b4 || r == 0x17b5: // the combining grapheme joiner, the Khmer inherent vowels
	case r == 0x2065, r >= 0xfff0 && r <= 0xfff8: // unassigned, in the blocks of the invisible operators and the specials
	case r >= 0xe0080 && r <= 0xe00ff, r >= 0xe01f0 && r <= 0xe0fff: // unassigned, around the tags and the selectors
	case r >= 0xfdd0 && r <= 0xfdef, r&0xfffe == 0xfffe: // noncharacters: never a letter, in no text meant to be read
	case r == 0x2028 || r == 0x2029: // line and paragraph separators: no terminal breaks the line on them
	default:
		return false
	}
	return true
}

// presentation: U+FE0E or U+FE0F (text or emoji style) right after a visible character,
// which emoji need (❤️). Elsewhere (in a run of them, or after a space, a control or a
// hidden character) they could carry text as the other selectors can, and are hidden.
func presentation(r, prev rune) bool {
	return (r == 0xfe0e || r == 0xfe0f) && prev > 0x20 && !controlRune(prev) && !hiddenRune(prev)
}

// unsafeRune reports whether String drops r, which comes after prev (noPrev for none).
func unsafeRune(r, prev rune) bool {
	return controlRune(r) || hiddenRune(r) && !presentation(r, prev)
}

// Safe reports whether s has nothing String would change.
//
// Text of ASCII only is read byte by byte: of ASCII, String changes only the controls
// (controlRune: below 0x20 but \n and \t, and DEL); hiddenRune and presentation concern no
// ASCII character. From the first byte of 0x80 or more, the rest is read rune by rune
// (safeAfter), after the ASCII character before it.
func Safe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			prev := noPrev
			if i > 0 {
				prev = rune(s[i-1])
			}
			return safeAfter(s[i:], prev)
		}
		if c < 0x20 && c != '\n' && c != '\t' || c == 0x7f {
			return false
		}
	}
	return true
}

// safeAfter is Safe of s, which comes after prev (noPrev for none), read rune by rune.
func safeAfter(s string, prev rune) bool {
	for i, r := range s {
		if unsafeRune(r, prev) {
			return false
		}
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				return false
			}
		}
		prev = r
	}
	return true
}

// String returns s without terminal control characters (see the package doc).
func String(s string) string {
	if Safe(s) {
		return s
	}
	return stringAfter(s, noPrev)
}

// stringAfter is String of s, which comes after prev.
func stringAfter(s string, prev rune) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		p := prev
		prev = r
		if r == utf8.RuneError {
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
		}
		switch {
		case r == 0x2028 || r == 0x2029:
			// A break between words: a space, so that the words on each side stay apart.
			b.WriteByte(' ')
		case !unsafeRune(r, p):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Visible is String, except that the direction controls and the invisible characters are
// shown as ⟨U+202E⟩ instead of dropped: for code and paths, where a reader must see that
// they are there (a line of code that reads differently than it runs).
func Visible(s string) string {
	if Safe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	prev := noPrev
	for i, r := range s {
		p := prev
		prev = r
		switch {
		case r == utf8.RuneError:
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
			b.WriteRune(r)
		case hiddenRune(r) && !presentation(r, p):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		case !controlRune(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Path is Visible for a file's path, which is shown on one line: the controls Visible
// keeps or drops (\n, \t, \r, ESC, …) are shown as ⟨U+000A⟩ too, so that a path cannot
// make a line of its own on the screen nor hide a part of itself.
func Path(s string) string {
	if Safe(s) && !strings.ContainsAny(s, "\n\t") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	prev := noPrev
	for i, r := range s {
		p := prev
		prev = r
		switch {
		case r == utf8.RuneError:
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
			b.WriteRune(r)
		case r < 0x20 || controlRune(r), hiddenRune(r) && !presentation(r, p):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PathMarked reports whether Path shows a character of s as ⟨U+XXXX⟩ (a control, a
// direction control, a tag character, …). Like Marked, it reads s itself.
func PathMarked(s string) bool {
	p := Path(s)
	return p != s && p != String(s)
}

// Writer returns a writer that passes everything written to it through String. A multibyte
// character split across two writes is kept whole. It may be written to from several
// goroutines at once (the web's log): each write goes to w whole, one after another.
func Writer(w io.Writer) io.Writer { return &writer{w: w} }

type writer struct {
	mu      sync.Mutex // over all below, w's writes too
	w       io.Writer
	pending []byte // the start of a multibyte character whose rest has not been written yet
	prev    rune   // the last character written before (noPrev at first)
	started bool
}

func (t *writer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	buf := append(t.pending, p...)
	cut := incompleteTail(buf)
	t.pending = append([]byte(nil), buf[cut:]...)
	prev := noPrev
	if t.started {
		prev = t.prev
	}
	s := string(buf[:cut])
	if r, w := utf8.DecodeLastRuneInString(s); w > 0 {
		t.prev, t.started = r, true
	}
	if _, err := io.WriteString(t.w, stringAfter(s, prev)); err != nil {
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
