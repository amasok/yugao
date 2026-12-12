package termsafe

import (
	"strings"
	"testing"
)

// Attacks on the byte by byte path of Safe (#157): what must never pass, wherever the
// first non-ASCII byte is, and what the ASCII part before it does to the rest.

// mustBeUnsafe are characters String drops (given by number: none is in this file as is).
var mustBeUnsafe = func() []string {
	var out []string
	for _, r := range []rune{
		0x80, 0x85, 0x9b, 0x9f, // C1
		0xad, 0x34f, 0x61c, 0x115f, 0x1160, 0x17b4, 0x17b5, 0x180b, 0x180e, 0x180f, // invisible
		0x200b, 0x200e, 0x200f, 0x2028, 0x2029, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, // bidi, separators
		0x2060, 0x2064, 0x2065, 0x2066, 0x2067, 0x2068, 0x2069, 0x3164, 0xfeff, 0xffa0, 0xfff0, 0xfff8,
		0xe0001, 0xe0020, 0xe007f, 0xe0100, 0xe01ef, 0xe0080, 0xe01f0,
	} {
		out = append(out, string(r))
	}
	// Bytes that are not UTF-8, alone and cut off.
	out = append(out, "\x80", "\xbf", "\xc0", "\xc3", "\xe2", "\xe2\x80", "\xf0\x9f\x91", "\xff",
		"\xed\xa0\x80", "\xf4\x90\x80\x80", "\xc0\xaf", "\xe0\x80\x80")
	return out
}()

// TestFastPathNeverPassesUnsafe: a text with one unsafe thing in it is not Safe, after
// ASCII of any length, with any ASCII character just before it, and with printable ASCII
// or a safe character after it. String and Visible must change it.
func TestFastPathNeverPassesUnsafe(t *testing.T) {
	t.Parallel()
	prefixes := []string{"", "a", " ", "\n", "\t", "~", "0", strings.Repeat("x", 100), strings.Repeat("ab\n", 33)}
	suffixes := []string{"", "z", " ", "\n", string(rune(0xe9)), string(rune(0x65e5))}
	for _, u := range mustBeUnsafe {
		for _, p := range prefixes {
			for _, s := range suffixes {
				text := p + u + s
				if Safe(text) {
					t.Errorf("Safe(%q) = true", text)
				}
				if String(text) == text && !strings.Contains(u, "\xff") && len(u) > 0 && u[0] < 0x80 {
					t.Errorf("String(%q) did not change it", text)
				}
				checkSameAsRef(t, text)
			}
		}
	}
}

// TestFastPathASCIIControls: every ASCII byte at every place of an ASCII text, and as the
// last byte before a non-ASCII character.
func TestFastPathASCIIControls(t *testing.T) {
	t.Parallel()
	tail := string(rune(0xe9))
	for c := range 0x80 {
		want := !(c < 0x20 && c != '\n' && c != '\t' || c == 0x7f)
		for _, text := range []string{
			string(rune(c)), "abc" + string(rune(c)), string(rune(c)) + "abc", "ab" + string(rune(c)) + "cd",
			string(rune(c)) + tail, "abc" + string(rune(c)) + tail, tail + string(rune(c)),
		} {
			if got := Safe(text); got != want {
				t.Errorf("Safe(%q) = %v, want %v", text, got, want)
			}
			checkSameAsRef(t, text)
		}
	}
}

// TestFastPathPresentationAtTheEdge: U+FE0E and U+FE0F right after the last ASCII byte,
// which is the edge between the byte path and the rune path. Only after a printable
// character above a space do they stay.
func TestFastPathPresentationAtTheEdge(t *testing.T) {
	t.Parallel()
	for _, sel := range []rune{0xfe0e, 0xfe0f, 0xfe00} {
		for c := range 0x80 {
			for _, text := range []string{
				string(rune(c)) + string(sel),
				"abc" + string(rune(c)) + string(sel),
				"abc" + string(rune(c)) + string(sel) + string(sel),
				"abc" + string(rune(c)) + string(sel) + "d",
				string(rune(c)) + string(rune(0xe9)) + string(sel),
			} {
				checkSameAsRef(t, text)
			}
		}
	}
	// What the rule says, stated apart from the reference.
	vs16 := string(rune(0xfe0f))
	for text, want := range map[string]bool{
		"a" + vs16:           true,  // after a visible character
		"~" + vs16:           true,  // the last printable ASCII
		" " + vs16:           false, // after a space
		"\n" + vs16:          false,
		"\t" + vs16:          false,
		vs16:                 false, // at the start
		"a" + vs16 + vs16:    false, // a run of them
		"ab " + vs16:         false,
		"ab\n" + vs16 + "cd": false,
		"ab" + vs16 + "cd":   true,
	} {
		if got := Safe(text); got != want {
			t.Errorf("Safe(%q) = %v, want %v", text, got, want)
		}
	}
	// After a DEL or a control the text is unsafe anyway.
	for _, text := range []string{"\x7f" + vs16, "\x1b" + vs16, "a\x00" + vs16} {
		if Safe(text) {
			t.Errorf("Safe(%q) = true", text)
		}
	}
}

// TestFastPathEveryRuneAfterASCII: every code point (and every lone byte of 0x80 or more)
// after a few ASCII prefixes, and a lone selector pair, is the same as the reference.
func TestFastPathEveryRuneAfterASCII(t *testing.T) {
	t.Parallel()
	prefixes := []string{"", "a", " ", "\n", "~"}
	for r := rune(0); r <= 0x10ffff; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue // string(r) is U+FFFD: covered by the invalid bytes below
		}
		for _, p := range prefixes {
			s := p + string(r)
			if got, want := Safe(s), refSafe(s); got != want {
				t.Fatalf("Safe(%q) = %v, want %v", s, got, want)
			}
		}
		if r%97 == 0 { // the whole set of functions on a sample
			checkSameAsRef(t, "a"+string(r)+string(rune(0xfe0f)))
		}
	}
	for b := 0x80; b < 0x100; b++ {
		for _, p := range prefixes {
			s := p + string([]byte{byte(b)})
			if got, want := Safe(s), refSafe(s); got != want {
				t.Fatalf("Safe(%q) = %v, want %v", s, got, want)
			}
		}
	}
}

// TestFastPathLongASCIIThenOne: a long safe ASCII text followed by one thing.
func TestFastPathLongASCIIThenOne(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("The quick brown fox\n\t<>&\"\\ ", 4000)
	if !Safe(long) {
		t.Fatal("long ASCII is not Safe")
	}
	for _, u := range append(mustBeUnsafe, "\x00", "\x7f", "\x1b") {
		text := long + u
		if Safe(text) {
			t.Errorf("long + %q is Safe", u)
		}
		if got, want := String(text), refString(text); got != want {
			t.Errorf("String(long + %q) differs from the reference", u)
		}
		if got, want := Visible(text), refVisible(text); got != want {
			t.Errorf("Visible(long + %q) differs from the reference", u)
		}
	}
}
