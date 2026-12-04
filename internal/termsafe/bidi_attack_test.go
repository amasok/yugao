package termsafe

import (
	"bytes"
	"testing"
)

// Visible shows the direction controls and tag characters, and drops the other controls.
func TestVisible(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                  "plain",
		"a\U0000202Eb":           "a⟨U+202E⟩b",
		"x\U00002066y\U00002069": "x⟨U+2066⟩y⟨U+2069⟩",
		"t\U000E0041":            "t⟨U+E0041⟩",
		"\x1b]52;c;x\x07end":     "]52;c;xend",
		"bad\xffutf8":            "bad\U0000FFFDutf8",
		"keep\ttab\nnewline":     "keep\ttab\nnewline",
	} {
		if got := Visible(in); got != want {
			t.Errorf("Visible(%q) = %q, want %q", in, got, want)
		}
		if !Safe(Visible(in)) {
			t.Errorf("Visible(%q) is not safe", in)
		}
	}
}

// Marked is whether Visible shows a ⟨U+XXXX⟩ for s's own characters: text that already
// reads ⟨U+202E⟩ is not marked, and the edges of the ranges are exact.
func TestMarked(t *testing.T) {
	for in, want := range map[string]bool{
		"plain": false, "⟨U+202E⟩": false, "x\x1b[2J": false,
		"a\U0000202Ab": true, "a\U0000202Eb": true, "\U00002066": true, "\U00002069": true, "\U000E0000": true, "\U000E007F": true,
		"\U00002029": false, "\U0000202F": false, "\U00002065": false, "\U0000206A": false, "\U000DFFFF": false, "\U000E0080": false,
	} {
		if got := Marked(in); got != want {
			t.Errorf("Marked(%q) = %v, want %v", in, got, want)
		}
		if got := Visible(in) != String(in); got != want {
			t.Errorf("Visible(%q) differs from String: %v, Marked says %v", in, got, want)
		}
	}
}

// The edges of the dropped ranges: the code point right outside stays.
func TestStringAttackBidiAndTagEdges(t *testing.T) {
	drop := []rune{0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0xe0000, 0xe0001, 0xe007f}
	keep := []rune{0x2029, 0x202f, 0x2065, 0x206a, 0x200d, 0x200b, 0x200e, 0x200f, 0x061c, 0xdfff0, 0xe0080, 0xe0100, 0xfe0f}
	for _, r := range drop {
		if got := String("a" + string(r) + "b"); got != "ab" {
			t.Errorf("U+%04X kept: %q", r, got)
		}
		if Safe("a" + string(r)) {
			t.Errorf("Safe(U+%04X) = true", r)
		}
	}
	for _, r := range keep {
		s := "a" + string(r) + "b"
		if got := String(s); got != s {
			t.Errorf("U+%04X dropped: %q", r, got)
		}
		if !Safe(s) {
			t.Errorf("Safe(U+%04X) = false", r)
		}
	}
}

// Written a byte at a time, the bidi controls (3 bytes) and tag characters (4 bytes) are
// still dropped and the text around them is whole.
func TestWriterAttackSplitBidiAndTags(t *testing.T) {
	in := "期限 ‮10-21‬ 👨‍👩 \U000e0069\U000e0067 終"
	want := "期限 10-21 👨‍👩  終"
	for _, step := range []int{1, 2, 3, 5} {
		var out bytes.Buffer
		w := Writer(&out)
		b := []byte(in)
		for i := 0; i < len(b); i += step {
			j := min(i+step, len(b))
			if n, err := w.Write(b[i:j]); err != nil || n != j-i {
				t.Fatalf("step %d: Write = %d, %v", step, n, err)
			}
		}
		if out.String() != want {
			t.Errorf("step %d: %q, want %q", step, out.String(), want)
		}
	}
}

// What comes out of Unmarshal and JSON has no bidi controls either.
func TestUnmarshalAndJSONAttackBidi(t *testing.T) {
	out, ok := JSON([]byte("{\"a\":\"x‮y\",\"b\":\"\U00010000\"}"), "")
	if !ok || !Safe(string(out)) {
		t.Fatalf("JSON: %q %v", out, ok)
	}
	var v struct{ A string }
	if err := Unmarshal([]byte("{\"A\":\"x‮y\U000e0041\"}"), &v); err != nil || v.A != "xy" {
		t.Errorf("Unmarshal: %q %v", v.A, err)
	}
}
