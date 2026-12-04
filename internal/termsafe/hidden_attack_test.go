package termsafe

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The characters as escapes, so that the source shows them.
const (
	vs15 = "\U0000FE0E" // text presentation
	vs16 = "\U0000FE0F" // emoji presentation
	zwsp = "\U0000200B"
	bom  = "\U0000FEFF"
)

// Invisible characters that can carry text (variation selectors, the zero width space,
// the word joiner, the BOM) and the direction marks are dropped by String and shown by
// Visible; one emoji presentation selector right after a visible character stays.
func TestStringAttackHidden(t *testing.T) {
	// Text smuggled in variation selectors: one selector for each byte, after an emoji.
	smuggled := "👍"
	for _, b := range []byte("rm -rf") {
		if b < 16 {
			smuggled += string(rune(0xfe00 + int(b)))
		} else {
			smuggled += string(rune(0xe0100 + int(b) - 16))
		}
	}
	for _, c := range []struct{ in, str, vis string }{
		{smuggled, "👍", "👍⟨U+E0162⟩⟨U+E015D⟩⟨U+E0110⟩⟨U+E011D⟩⟨U+E0162⟩⟨U+E0156⟩"},
		{"a" + zwsp + "b\U00002060c" + bom + "d", "abcd", "a⟨U+200B⟩b⟨U+2060⟩c⟨U+FEFF⟩d"},
		{"x\U0000200Ey\U0000200Fz\U0000061C", "xyz", "x⟨U+200E⟩y⟨U+200F⟩z⟨U+061C⟩"},
		{"a\U0000FE00b", "ab", "a⟨U+FE00⟩b"},
		// Emoji presentation: kept after a visible character, once.
		{"❤" + vs16 + " ok", "❤" + vs16 + " ok", "❤" + vs16 + " ok"},
		{"✔" + vs15, "✔" + vs15, "✔" + vs15},
		// Not after a visible character: at the start, after a space or a control, or a
		// run of them (a bit for each could carry text).
		{vs16 + "x", "x", "⟨U+FE0F⟩x"},
		{"a " + vs16, "a ", "a ⟨U+FE0F⟩"},
		{"a\n" + vs16, "a\n", "a\n⟨U+FE0F⟩"},
		{"a\x1b" + vs16, "a", "a⟨U+FE0F⟩"},
		{"❤" + vs16 + vs15 + vs16, "❤" + vs16, "❤" + vs16 + "⟨U+FE0E⟩⟨U+FE0F⟩"},
		{"a" + zwsp + vs16, "a", "a⟨U+200B⟩⟨U+FE0F⟩"},
	} {
		if got := String(c.in); got != c.str {
			t.Errorf("String(%+q) = %+q, want %+q", c.in, got, c.str)
		}
		if got := Visible(c.in); got != c.vis {
			t.Errorf("Visible(%+q) = %+q, want %+q", c.in, got, c.vis)
		}
		if !Safe(String(c.in)) || !Safe(Visible(c.in)) {
			t.Errorf("not safe after: %+q", c.in)
		}
		if Safe(c.in) != (c.in == c.str) {
			t.Errorf("Safe(%+q) = %v", c.in, Safe(c.in))
		}
	}
}

// Written a byte at a time, a presentation selector after an emoji in an earlier write
// stays, and smuggled selectors still go.
func TestWriterAttackHiddenSplit(t *testing.T) {
	in := "❤" + vs16 + " a" + vs16 + vs16 + " " + vs16 + "\U000E0100" + zwsp + " end"
	want := "❤" + vs16 + " a" + vs16 + "  end"
	for _, step := range []int{1, 2, 3, 4, 7} {
		var out bytes.Buffer
		w := Writer(&out)
		b := []byte(in)
		for i := 0; i < len(b); i += step {
			if _, err := w.Write(b[i:min(i+step, len(b))]); err != nil {
				t.Fatal(err)
			}
		}
		if out.String() != want {
			t.Errorf("step %d: %+q, want %+q", step, out.String(), want)
		}
	}
}

// JSON escapes the hidden characters keeping the values (those outside the BMP as their
// surrogate pairs), and leaves an emoji's presentation selector as it is.
func TestJSONAttackHidden(t *testing.T) {
	in := map[string]string{"a": "❤" + vs16, "b": "x" + zwsp + "y\U000E0041\U000E0100z"}
	b, _ := json.Marshal(in)
	out, ok := JSON(b, "")
	if !ok || !Safe(string(out)) {
		t.Fatalf("JSON = %q %v", out, ok)
	}
	if !strings.Contains(string(out), "❤"+vs16) {
		t.Errorf("the emoji's selector was escaped: %s", out)
	}
	var back map[string]string
	if err := json.Unmarshal(out, &back); err != nil || back["a"] != in["a"] || back["b"] != in["b"] {
		t.Errorf("values changed: %+q %v", back, err)
	}
}
