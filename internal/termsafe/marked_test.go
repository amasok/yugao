package termsafe

import (
	"strings"
	"testing"
)

// Marked is whether Visible shows a ⟨U+XXXX⟩ for s's own characters: text that already
// reads ⟨U+202E⟩ is not marked, the edges of the ranges are exact, and a control that
// both drop is not a mark.
func TestMarked(t *testing.T) {
	for in, want := range map[string]bool{
		"plain": false, "⟨U+202E⟩": false, "x\x1b[2J": false, "bad\xff": false, "": false,
		"a\U0000202Ab": true, "a\U0000202Eb": true, "\U00002066": true, "\U00002069": true, "\U000E0000": true, "\U000E007F": true,
		"\U00002029": true, "\U0000202F": false, "\U0000206A": true, "\U00002070": false, "\U000DFFFD": false, "\U000DFFFF": true, "\U000E0080": true,
		"\U00002027": false, "\U000E1000": false,
	} {
		if got := Marked(in); got != want {
			t.Errorf("Marked(%q) = %v, want %v", in, got, want)
		}
		if got := Marked(in); got != (strings.Count(Visible(in), "⟨U+") > strings.Count(in, "⟨U+")) {
			t.Errorf("Marked(%q) = %v, but Visible shows %q", in, got, Visible(in))
		}
	}
}
