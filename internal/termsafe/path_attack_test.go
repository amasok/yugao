package termsafe

import (
	"fmt"
	"strings"
	"testing"
)

// Path shows a newline, a tab, a CR and the other controls as ⟨U+XXXX⟩, so that a file
// name from another person's pull request cannot make a fake line on the screen (#52).
func TestPathAttackLineBreaks(t *testing.T) {
	for in, want := range map[string]string{
		"a.go":                        "a.go",
		"dir/日本語.go":                  "dir/日本語.go",
		"a\nM  fake.go":               "a⟨U+000A⟩M  fake.go",
		"a\tb":                        "a⟨U+0009⟩b",
		"a\r\nb":                      "a⟨U+000D⟩⟨U+000A⟩b",
		"x\x1b[2Jy":                   "x⟨U+001B⟩[2Jy",
		"del\x7f":                     "del⟨U+007F⟩",
		"c1\u0085":                    "c1⟨U+0085⟩",
		"a\U0000202Eb":                "a⟨U+202E⟩b",
		"soft­hyphen":                 "soft⟨U+00AD⟩hyphen",
		"bad\xff":                     "bad\U0000FFFD",
		"❤\U0000FE0F.txt":             "❤\U0000FE0F.txt",
		"👨‍👩.txt":                     "👨‍👩.txt",
		"already ⟨U+000A⟩ in name.go": "already ⟨U+000A⟩ in name.go",
	} {
		got := Path(in)
		if got != want {
			t.Errorf("Path(%+q) = %+q, want %+q", in, got, want)
		}
		if strings.ContainsAny(got, "\n\r\t") || !Safe(got) {
			t.Errorf("Path(%+q) = %+q is not one safe line", in, got)
		}
	}
}

// PathMarked is whether Path shows a ⟨U+XXXX⟩ for s's own characters.
func TestPathMarked(t *testing.T) {
	for in, want := range map[string]bool{
		"a.go": false, "": false, "⟨U+000A⟩": false, "bad\xff": false, "❤\U0000FE0F": false,
		"a\nb": true, "a\tb": true, "a\rb": true, "a\x1bb": true, "a\U0000202Eb": true, "aㅤb": true,
	} {
		if got := PathMarked(in); got != want {
			t.Errorf("PathMarked(%+q) = %v, want %v", in, got, want)
		}
	}
}

// Invisible characters that are not Cf (or not assigned yet) are dropped by String and
// shown by Visible and Path, edges included; their neighbours stay.
func TestStringAttackInvisibleNotCf(t *testing.T) {
	for _, rg := range []struct {
		name     string
		lo, hi   rune
		bef, aft rune // the neighbours, kept (-1: none to check)
	}{
		{"combining grapheme joiner", 0x034f, 0x034f, 0x034e, 0x0350},
		{"Khmer inherent vowels", 0x17b4, 0x17b5, 0x17b3, 0x17b6},
		{"unassigned before the isolates", 0x2065, 0x2065, -1, -1},
		{"unassigned specials", 0xfff0, 0xfff8, 0xffef, -1},
		{"unassigned after the tags", 0xe0080, 0xe00ff, -1, -1},
		{"unassigned after the selectors", 0xe01f0, 0xe0fff, -1, 0xe1000},
		{"line separator", 0x2028, 0x2028, 0x2027, -1},
		{"paragraph separator", 0x2029, 0x2029, -1, -1},
	} {
		for r := rg.lo; r <= rg.hi; r++ {
			in := "a" + string(r) + "b"
			if got := String(in); got != "a"+droppedAs(r)+"b" {
				t.Errorf("%s: String(%+q) = %+q", rg.name, in, got)
			}
			if Safe(in) {
				t.Errorf("%s: Safe(%+q)", rg.name, in)
			}
			want := fmt.Sprintf("a⟨U+%04X⟩b", r)
			if got := Visible(in); got != want {
				t.Errorf("%s: Visible(%+q) = %+q, want %+q", rg.name, in, got, want)
			}
			if got := Path(in); got != want {
				t.Errorf("%s: Path(%+q) = %+q, want %+q", rg.name, in, got, want)
			}
		}
		for _, r := range []rune{rg.bef, rg.aft} {
			if r < 0 {
				continue
			}
			if in := "a" + string(r) + "b"; String(in) != in {
				t.Errorf("%s: the neighbour U+%04X was dropped", rg.name, r)
			}
		}
	}
	// Split across writes, a separator is a space all the same.
	var b strings.Builder
	w := Writer(&b)
	for _, c := range []byte("x y͏z") {
		_, _ = w.Write([]byte{c})
	}
	if b.String() != "x yz" {
		t.Errorf("Writer = %+q", b.String())
	}
}

// The invisible characters #52 found (the soft hyphen, the Hangul fillers, the Mongolian
// selectors) and the other format characters (Cf) are dropped; the joiners stay.
func TestStringAttackFormatChars(t *testing.T) {
	drop := []rune{0x00ad, 0x115f, 0x1160, 0x3164, 0xffa0, 0x180b, 0x180c, 0x180d, 0x180e, 0x180f,
		0x0600, 0x0605, 0x06dd, 0x070f, 0x0890, 0x0891, 0x08e2, 0x206a, 0x206f,
		0xfff9, 0xfffb, 0x110bd, 0x110cd, 0x13430, 0x1343f, 0x1bca0, 0x1bca3, 0x1d173, 0x1d17a}
	keep := []rune{0x00ac, 0x00ae, 0x115e, 0x1161, 0x3163, 0x3165, 0xff9f, 0xffa1, 0x180a, 0x1810,
		0x200c, 0x200d, 0xfffc, 0x1d172, 0x1d17b, 0x2070}
	for _, r := range drop {
		in := "a" + string(r) + "b"
		if got := String(in); got != "ab" {
			t.Errorf("U+%04X kept: %+q", r, got)
		}
		if Safe(in) {
			t.Errorf("Safe(U+%04X) = true", r)
		}
		if got, want := Visible(in), fmt.Sprintf("a⟨U+%04X⟩b", r); got != want {
			t.Errorf("Visible(U+%04X) = %+q, want %+q", r, got, want)
		}
	}
	for _, r := range keep {
		in := "a" + string(r) + "b"
		if got := String(in); got != in {
			t.Errorf("U+%04X dropped: %+q", r, got)
		}
		if !Safe(in) {
			t.Errorf("Safe(U+%04X) = false", r)
		}
	}
	// Emoji sequences with the zero width joiner and a presentation selector stay whole.
	for _, s := range []string{"👨‍👩‍👧", "🏳️‍🌈", "❤️‍🔥"} {
		if got := String(s); got != s {
			t.Errorf("String(%+q) = %+q", s, got)
		}
	}
}
