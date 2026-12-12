package termsafe

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

// The rune by rune implementation from before Safe read ASCII byte by byte (#157), kept as
// the reference: Safe, String, Visible, Marked, Path and PathMarked must give exactly what
// it gives, whatever the text.

func refSafe(s string) bool {
	prev := noPrev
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

func refString(s string) string {
	if refSafe(s) {
		return s
	}
	return stringAfter(s, noPrev)
}

// refMark is how Visible and Path show a hidden character.
const refMark = "⟨U+%04X⟩"

func refVisible(s string) string {
	if refSafe(s) {
		return s
	}
	var b strings.Builder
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
			fmt.Fprintf(&b, refMark, r)
		case !controlRune(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func refMarked(s string) bool {
	if refSafe(s) {
		return false
	}
	return refVisible(s) != refString(s)
}

func refPath(s string) string {
	if refSafe(s) && !strings.ContainsAny(s, "\n\t") {
		return s
	}
	var b strings.Builder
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
			fmt.Fprintf(&b, refMark, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func refPathMarked(s string) bool {
	p := refPath(s)
	return p != s && p != refString(s)
}

// checkSameAsRef fails t when a function gives other than the reference for s.
func checkSameAsRef(t *testing.T, s string) {
	t.Helper()
	if got, want := Safe(s), refSafe(s); got != want {
		t.Errorf("Safe(%q) = %v, want %v", s, got, want)
	}
	if got, want := String(s), refString(s); got != want {
		t.Errorf("String(%q) = %q, want %q", s, got, want)
	}
	if got, want := Visible(s), refVisible(s); got != want {
		t.Errorf("Visible(%q) = %q, want %q", s, got, want)
	}
	if got, want := Marked(s), refMarked(s); got != want {
		t.Errorf("Marked(%q) = %v, want %v", s, got, want)
	}
	if got, want := Path(s), refPath(s); got != want {
		t.Errorf("Path(%q) = %q, want %q", s, got, want)
	}
	if got, want := PathMarked(s), refPathMarked(s); got != want {
		t.Errorf("PathMarked(%q) = %v, want %v", s, got, want)
	}
}

// pieces are what the random texts are made of: printable ASCII, every ASCII control,
// DEL, C1 controls, direction controls, invisible and presentation characters, combining
// marks, emoji, wide characters, and bytes that are not UTF-8 (alone and as broken
// sequences). The characters are given by number, so that none is in this file as is.
var pieces = func() []string {
	p := []string{"a", "Z", "0", " ", "<", "&", "~", "\\", "\"", "\n", "\t", "\x7f",
		"e" + string(rune(0x301)), "\x80", "\xff", "\xc3", "\xe2\x80",
		"\xed\xa0\x80", "\xf4\x90\x80\x80", "\xc0\xaf"}
	for _, r := range []rune{0x80, 0x85, 0x9b, 0x9f, 0xa0, 0xad, 0xe9, 0x34f, 0x61c, 0x115f,
		0x17b4, 0x180e, 0x200b, 0x200c, 0x200d, 0x200e, 0x200f, 0x2028, 0x2029, 0x202a, 0x202e,
		0x2060, 0x2065, 0x2066, 0x2069, 0x3164, 0x65e5, 0xfe0e, 0xfe0f, 0xfe00, 0xfeff, 0xfff0,
		0xfffd, 0xe0001, 0xe0041, 0xe0100, 0xe01f0, 0x2764, 0x1f44d} {
		p = append(p, string(r))
	}
	for c := 0; c < 0x20; c++ {
		p = append(p, string(rune(c)))
	}
	return p
}()

func randomText(r *rand.Rand) string {
	var b strings.Builder
	n := r.IntN(24)
	ascii := r.IntN(3) == 0 // a third of the texts are ASCII only (printable and controls)
	for range n {
		if ascii {
			b.WriteByte(byte(r.IntN(0x80)))
			continue
		}
		b.WriteString(pieces[r.IntN(len(pieces))])
	}
	return b.String()
}

func TestSameAsRuneByRune(t *testing.T) {
	t.Parallel()
	rlo, vs16, lsep := string(rune(0x202e)), string(rune(0xfe0f)), string(rune(0x2028))
	for _, s := range []string{"", "a", "plain ascii\tcode\n", "\x1b[31m", "a\x7f", "\x00", "abc" + rlo,
		"abc\xff", rlo + "abc", "x" + vs16, " " + vs16, vs16, "a" + lsep + "b", strings.Repeat("<", 1<<10)} {
		checkSameAsRef(t, s)
	}
	r := rand.New(rand.NewPCG(157, 1))
	for range 20000 {
		checkSameAsRef(t, randomText(r))
	}
	// Every single byte, and every byte before and after each piece.
	for c := range 256 {
		b := string([]byte{byte(c)})
		checkSameAsRef(t, b)
		for _, p := range pieces {
			checkSameAsRef(t, b+p)
			checkSameAsRef(t, p+b)
		}
	}
}

func FuzzSameAsRuneByRune(f *testing.F) {
	for _, p := range pieces {
		f.Add("abc" + p + "def")
	}
	f.Fuzz(func(t *testing.T, s string) {
		checkSameAsRef(t, s)
	})
}
