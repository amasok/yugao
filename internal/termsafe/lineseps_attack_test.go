package termsafe

import (
	"bytes"
	"strings"
	"testing"
)

// U+2028 / U+2029 become one space in String and Writer, however the bytes are split
// across writes; Visible and Path keep marking them, and JSON keeps escaping them.
func TestAttackLineSeparatorsAsSpace(t *testing.T) {
	for _, sep := range []string{" ", " "} {
		in := "ab" + sep + "cd" + sep + sep + "e"
		want := "ab cd  e"
		if got := String(in); got != want {
			t.Errorf("String(%q) = %q", in, got)
		}
		for cut := 0; cut <= len(in); cut++ {
			var b bytes.Buffer
			w := Writer(&b)
			w.Write([]byte(in[:cut]))
			w.Write([]byte(in[cut:]))
			if b.String() != want {
				t.Errorf("Writer split at %d = %q", cut, b.String())
			}
		}
		var b bytes.Buffer
		w := Writer(&b)
		for i := 0; i < len(in); i++ {
			w.Write([]byte{in[i]})
		}
		if b.String() != want {
			t.Errorf("Writer byte by byte = %q", b.String())
		}
		if v := Visible(in); !strings.Contains(v, "⟨U+202") || strings.Contains(v, sep) {
			t.Errorf("Visible = %q", v)
		}
		if p := Path(in); strings.Contains(p, sep) {
			t.Errorf("Path = %q", p)
		}
	}
}

// The space is not a way to hide a following mark: a separator before a combining mark or a
// variation selector leaves the result safe, and String is stable (a second pass changes nothing).
func TestAttackLineSeparatorsIdempotentAndSafe(t *testing.T) {
	for _, in := range []string{" ́", " ️", " ‍ ", " ‮", "a \u0000b"} {
		s := String(in)
		if !Safe(s) {
			t.Errorf("String(%q) = %q is not Safe", in, s)
		}
		if String(s) != s {
			t.Errorf("String not stable on %q: %q then %q", in, s, String(s))
		}
	}
}
