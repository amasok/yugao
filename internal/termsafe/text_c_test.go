package termsafe

import (
	"errors"
	"testing"
	"unicode/utf8"
)

// ErrorText is the text of an error through String once; nil is empty.
func TestErrorText(t *testing.T) {
	if got := ErrorText(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	err := errors.New("bad \x1b]0;t\x07‮name\nnext")
	if got, want := ErrorText(err), TextOf(err.Error()); got != want || !Safe(string(got)) {
		t.Errorf("ErrorText = %q, want %q", got, want)
	}
}

// CutBytes keeps at most n bytes and never cuts inside a character, so what is left is
// still safe and valid UTF-8.
func TestCutBytes(t *testing.T) {
	x := TextOf("aあいb")
	for n, want := range map[int]string{-1: "", 0: "", 1: "a", 2: "a", 3: "a", 4: "aあ", 7: "aあい", 8: "aあいb", 100: "aあいb"} {
		got, cut := x.CutBytes(n)
		if string(got) != want || cut != (len(x) > n) {
			t.Errorf("CutBytes(%d) = %q, %v, want %q", n, got, cut, want)
		}
		if !utf8.ValidString(string(got)) || !Safe(string(got)) {
			t.Errorf("CutBytes(%d) = %q is not whole", n, got)
		}
	}
}
