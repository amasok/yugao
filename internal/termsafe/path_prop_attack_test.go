package termsafe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Every rune, one by one: hiddenRune is the format characters (Cf) but the joiners, plus
// the listed invisible ones, and nothing else (#52).
func TestAttackHiddenRuneExhaustive(t *testing.T) {
	extra := func(r rune) bool {
		return r >= 0xe0000 && r <= 0xe007f || r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef ||
			r >= 0x180b && r <= 0x180f || r == 0x115f || r == 0x1160 || r == 0x3164 || r == 0xffa0 ||
			r == 0x034f || r == 0x17b4 || r == 0x17b5 || r == 0x2065 || r >= 0xfff0 && r <= 0xfff8 ||
			r >= 0xe0080 && r <= 0xe00ff || r >= 0xe01f0 && r <= 0xe0fff || r == 0x2028 || r == 0x2029 ||
			unicode.Is(unicode.Noncharacter_Code_Point, r)
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		want := (unicode.Is(unicode.Cf, r) || extra(r)) && r != 0x200c && r != 0x200d
		if got := hiddenRune(r); got != want {
			t.Fatalf("hiddenRune(U+%04X) = %v, want %v", r, got, want)
		}
	}
	for _, r := range []rune{0xad, 0x200b, 0x200e, 0x202e, 0x2066, 0x2060, 0xfeff, 0x61c, 0xe0041, 0x180e, 0x3164} {
		if !hiddenRune(r) {
			t.Errorf("U+%04X is not hidden", r)
		}
	}
	for _, r := range []rune{0x200c, 0x200d, 'a', 0xac, 0xae, 0x3000, 0xa0, 0x2027, 0x034e, 0x0350, 0x17b3, 0x17b6, 0xffef, 0xfffc} {
		if hiddenRune(r) {
			t.Errorf("U+%04X is hidden", r)
		}
	}
}

// The noncharacters are dropped by String and shown by Visible and Path.
func TestNoncharacters(t *testing.T) {
	for _, r := range []rune{0xfdd0, 0xfdef, 0xfffe, 0xffff, 0x1fffe, 0x1ffff, 0x10ffff} {
		s := "a" + string(r) + "b"
		if Safe(s) || String(s) != "ab" {
			t.Errorf("U+%04X: String = %+q", r, String(s))
		}
		if want := "a" + fmt.Sprintf(refMark, r) + "b"; Visible(s) != want || Path(s) != want {
			t.Errorf("U+%04X: Visible = %+q, Path = %+q", r, Visible(s), Path(s))
		}
	}
	for _, r := range []rune{0xfdcf, 0xfdf0, 0xfffd, 0x1fffd} {
		if s := string(r); String(s) != s {
			t.Errorf("U+%04X is dropped", r)
		}
	}
}

// The presentation selector after a hidden character (the soft hyphen) is not kept, and an
// emoji sequence with ZWJ and U+FE0F stays whole in String, Visible and Path.
func TestAttackPresentationAfterHidden(t *testing.T) {
	if got := String("a­️"); got != "a" {
		t.Errorf("String = %+q", got)
	}
	if got := Path("a­️"); got != "a⟨U+00AD⟩⟨U+FE0F⟩" {
		t.Errorf("Path = %+q", got)
	}
	for _, s := range []string{"👨‍👩‍👧‍👦", "🏳️‍🌈", "❤️", "👩🏽‍💻", "a‌b"} {
		if String(s) != s || Visible(s) != s || Path(s) != s || PathMarked(s) || Marked(s) || !Safe(s) {
			t.Errorf("%+q changed: %+q %+q %+q", s, String(s), Visible(s), Path(s))
		}
	}
}

// Path against String, Visible, Marked, the Writer and JSON, on random text made of the
// hard characters.
func TestAttackPathConsistency(t *testing.T) {
	pool := []string{"a", "b", "/", " ", "日", "\n", "\t", "\r", "\x1b", "\x7f", "\u0085", "\u009b", "­", "​",
		"‌", "‍", "‮", "⁦", "️", "︎", "ㅤ", "᠎", "\U000e0041", "\xff", "\xc3",
		"❤", "👨", "⟨U+000A⟩", " ", "�", "\u0000"}
	rnd := rand.New(rand.NewSource(52))
	for n := 0; n < 20000; n++ {
		var b strings.Builder
		for i, k := 0, rnd.Intn(8); i < k; i++ {
			b.WriteString(pool[rnd.Intn(len(pool))])
		}
		s := b.String()
		p := Path(s)
		if !utf8.ValidString(p) || !Safe(p) || strings.ContainsAny(p, "\n\r\t") {
			t.Fatalf("Path(%+q) = %+q is not one safe line", s, p)
		}
		if Path(p) != p {
			t.Fatalf("Path is not idempotent on %+q: %+q then %+q", s, p, Path(p))
		}
		plain := Safe(s) && !strings.ContainsAny(s, "\n\t")
		if plain != (p == s) {
			t.Fatalf("Path(%+q) = %+q (plain %v)", s, p, plain)
		}
		// Path never shows less than Visible: Visible's marks are Path's marks.
		if strings.Count(p, "⟨U+") < strings.Count(Visible(s), "⟨U+") {
			t.Fatalf("Path(%+q) = %+q marks less than Visible %+q", s, p, Visible(s))
		}
		// Without the line breaks and tabs, Path is Visible with the controls marked too.
		if !strings.ContainsAny(s, "\n\t") && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 }) && p != Visible(s) {
			t.Fatalf("Path(%+q) = %+q, Visible = %+q", s, p, Visible(s))
		}
		// Marked says Path shows a mark of its own.
		if want := p != s && p != String(s); PathMarked(s) != want {
			t.Fatalf("PathMarked(%+q) = %v", s, PathMarked(s))
		}
		// A path that is Path's own output is as it is: the text "⟨U+000A⟩" is not a mark.
		if PathMarked(p) {
			t.Fatalf("PathMarked(Path(%+q)) is true", s)
		}
		// What Path shows survives the Writer and JSON as it is.
		var w bytes.Buffer
		_, _ = Writer(&w).Write([]byte(p))
		if w.String() != p {
			t.Fatalf("Writer changed Path(%+q): %+q", s, w.String())
		}
		j, _ := json.Marshal(p)
		if out, ok := JSON(j, ""); !ok {
			t.Fatalf("JSON refused %s", j)
		} else {
			var back string
			if err := json.Unmarshal(out, &back); err != nil || back != p {
				t.Fatalf("JSON changed Path(%+q): %+q %v", s, back, err)
			}
		}
	}
}

// A mark that already is in the text is not taken for one made by Path.
func TestAttackPathLiteralMark(t *testing.T) {
	const s = "a⟨U+000A⟩b"
	if Path(s) != s || PathMarked(s) {
		t.Errorf("Path = %+q marked %v", Path(s), PathMarked(s))
	}
	if !PathMarked("a⟨U+000A⟩\nb") {
		t.Error("a real newline next to a literal mark is not marked")
	}
}
