package review

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The edges of a rationale and what a refusal never copies (#213, design-store.md 4 章).

func TestAttackRationaleRuneBoundary(t *testing.T) {
	for name, c := range map[string]struct {
		s  string
		ok bool
	}{
		"500 ascii":                {strings.Repeat("a", 500), true},
		"501 ascii":                {strings.Repeat("a", 501), false},
		"500 three-byte":           {strings.Repeat("あ", 500), true},
		"501 three-byte":           {strings.Repeat("あ", 501), false},
		"500 four-byte (2000 B)":   {strings.Repeat("\U0001F600", 500), true},
		"501 four-byte (2004 B)":   {strings.Repeat("\U0001F600", 501), false},
		"500 plus spaces at ends":  {"  " + strings.Repeat("a", 500) + "  ", true},
		"501 after trimming":       {"  " + strings.Repeat("a", 501) + "  ", false},
		"499 and a NBSP trimmed":   {strings.Repeat("a", 499) + " ", true},
		"500 and U+3000 trimmed":   {"　" + strings.Repeat("a", 500) + "　", true},
		"500 with an inner space":  {strings.Repeat("a", 249) + " " + strings.Repeat("b", 250), true},
		"500 with an inner space+": {strings.Repeat("a", 250) + " " + strings.Repeat("b", 250), false},
	} {
		_, err := checkRationale(c.s)
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, ErrBadRationale)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAttackRationaleLineBoundary(t *testing.T) {
	line := func(sep string, n int) string { return strings.Repeat("a"+sep, n-1) + "a" }
	for name, c := range map[string]struct {
		s  string
		ok bool
	}{
		"20 by LF":                 {line("\n", 20), true},
		"21 by LF":                 {line("\n", 21), false},
		"20 by U+2028":             {line(" ", 20), true},
		"21 by U+2028":             {line(" ", 21), false},
		"20 by U+2029":             {line(" ", 20), true},
		"21 by U+2029":             {line(" ", 21), false},
		"10 LF + 10 U+2028":        {line("\n", 10) + " " + line(" ", 10), true}, // 10 + 10 = 20 lines
		"mixed 20":                 {line("\n", 7) + " " + line(" ", 6) + "\n" + line("\n", 5), true},
		"mixed exactly 20":         {line("\n", 10) + " " + line(" ", 9), true},
		"blank lines count":        {"a" + strings.Repeat("\n", 19) + "b", true},
		"blank lines count 21":     {"a" + strings.Repeat("\n", 20) + "b", false},
		"edge LFs are trimmed":     {strings.Repeat("\n", 30) + line("\n", 20) + strings.Repeat("\n", 30), true},
		"edge U+2028s are trimmed": {strings.Repeat(" ", 30) + line("\n", 20) + strings.Repeat(" ", 30), true},
		"CRLF is refused (CR)":     {"a\r\nb", false},
	} {
		_, err := checkRationale(c.s)
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, ErrBadRationale)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The byte look first: past 2000 bytes it is refused though its characters are few after trimming.
func TestAttackRationaleByteLook(t *testing.T) {
	if _, err := checkRationale(strings.Repeat(" ", 2001) + "a"); !errors.Is(err, ErrBadRationale) {
		t.Errorf("2002 bytes: %v", err)
	}
	// 2000 bytes of spaces and a letter is within the byte look and valid.
	if got, err := checkRationale(strings.Repeat(" ", 1999) + "a"); err != nil || got != "a" {
		t.Errorf("1999 spaces: %q, %v", got, err)
	}
	// Invalid bytes past the limit are the length's refusal, not a scan of them.
	if _, err := checkRationale(strings.Repeat("\xff", 5000)); !errors.Is(err, ErrBadRationale) {
		t.Error(err)
	}
}

func TestAttackRationaleEmptyIsNone(t *testing.T) {
	for _, s := range []string{"", " ", "\n", "\t", " ", " ", " ", "　", " \n\t   "} {
		if got, err := checkRationale(s); err != nil || got != "" {
			t.Errorf("%q = %q, %v", s, got, err)
		}
	}
	// A control among the spaces is refused, not trimmed.
	for _, s := range []string{"\r", " \r ", "\v", "\f", "\x00", "\u0085", "\x1b"} {
		if _, err := checkRationale(s); !errors.Is(err, ErrBadRationale) {
			t.Errorf("%q: %v", s, err)
		}
	}
}

// Every refusal names where and which code point, in both languages, and the message
// holds none of the characters the agent sent.
func TestAttackRationaleRefusalNeverCopies(t *testing.T) {
	for _, c := range []struct {
		name, s, code string
		at            string
	}{
		{"ESC first", "\x1b[2J", "U+001B", "1"},
		{"ESC after wide characters", "あいう\x1b", "U+001B", "4"},
		{"CR", "ok\r", "U+000D", "3"},
		{"NEL", "x\u0085y", "U+0085", "2"},
		{"DEL", "x\x7f", "U+007F", "2"},
		{"C1 U+009F", "x\u009f", "U+009F", "2"},
		{"C1 U+0080", "\u0080x", "U+0080", "1"},
		{"NUL", "a\x00", "U+0000", "2"},
		{"BEL", "a\ab", "U+0007", "2"},
		{"VT", "a\vb", "U+000B", "2"},
		{"FF", "a\fb", "U+000C", "2"},
		{"CSI 8-bit", "ab\u009b31m", "U+009B", "3"},
	} {
		_, err := checkRationale(c.s)
		if !errors.Is(err, ErrBadRationale) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m := i18n.Message(l, err)
			if !strings.Contains(m, c.code) || !strings.Contains(m, c.at) || !termsafe.Safe(m) {
				t.Errorf("%s/%v: %q", c.name, l, m)
			}
			for _, r := range c.s {
				if r < 0x20 && r != 0 && r != '\n' || r == 0x7f || r >= 0x80 && r <= 0x9f {
					if strings.ContainsRune(m, r) {
						t.Errorf("%s/%v: the message copies %U: %q", c.name, l, r, m)
					}
				}
			}
			if strings.ContainsRune(m, 0) {
				t.Errorf("%s/%v: copies NUL", c.name, l)
			}
		}
	}
	// The visible text around it is not in the message either.
	_, err := checkRationale("secret-token-abc\x1b")
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if m := i18n.Message(l, err); strings.Contains(m, "secret") {
			t.Errorf("%v: %q", l, m)
		}
	}
	// A refusal for the length does not copy either.
	_, err = checkRationale("secret-" + strings.Repeat("a", 600))
	if m := i18n.Message(i18n.En, err); strings.Contains(m, "secret") || !strings.Contains(m, "500") || !strings.Contains(m, "20") {
		t.Errorf("long: %q", m)
	}
}

func TestAttackRationaleBrokenUTF8(t *testing.T) {
	for name, s := range map[string]string{
		"lone continuation": "a\x80b",
		"truncated 3-byte":  "a\xe3\x81",
		"overlong slash":    "a\xc0\xafb",
		"surrogate":         "a\xed\xa0\x80b",
		"above U+10FFFF":    "a\xf4\x90\x80\x80",
		"0xff":              "\xff",
		"at the end":        "abc\xe3",
	} {
		_, err := checkRationale(s)
		if !errors.Is(err, ErrBadRationale) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if m := i18n.Message(l, err); !utf8.ValidString(m) || !termsafe.Safe(m) {
				t.Errorf("%s/%v: %q", name, l, m)
			}
		}
	}
	// A real U+FFFD (valid UTF-8) is not broken UTF-8; it stays visible, not refused.
	if got, err := checkRationale("a�b"); err != nil || !utf8.ValidString(got) {
		t.Errorf("U+FFFD: %q, %v", got, err)
	}
}

// The visible form: invisible and directional characters are shown, none is dropped.
func TestAttackRationaleVisibleForms(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a‮b", "a⟨U+202E⟩b"},
		{"a‭b", "a⟨U+202D⟩b"},
		{"a⁦b⁩", "a⟨U+2066⟩b⟨U+2069⟩"},
		{"a​b", "a⟨U+200B⟩b"},
		{"a\xef\xbb\xbfb", "a⟨U+FEFF⟩b"},
		{"a\U000E0001b", "a⟨U+E0001⟩b"},
		{"a\U000E007Fb", "a⟨U+E007F⟩b"},
		{"️", "⟨U+FE0F⟩"},
		{"a b", "a\nb"},
		{"a b", "a\nb"},
		{"a  b", "a\n\nb"},
	} {
		got, err := checkRationale(c.in)
		if err != nil || got != c.want {
			t.Errorf("%q = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

// Whatever is accepted comes out safe: no control but "\n" and tab, no line separator, and
// each line passed through visible exactly once.
func TestAttackRationaleAcceptedIsSafe(t *testing.T) {
	var seen []string
	spy := func(l string) string { seen = append(seen, l); return termsafe.Visible(l) }
	for r := rune(0); r < 0x3100; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		s := "a" + string(r) + "b"
		seen = nil
		got, err := CheckRationale(s, spy)
		if err != nil {
			if !errors.Is(err, ErrBadRationale) {
				t.Fatalf("%U: %v", r, err)
			}
			continue
		}
		for _, o := range got {
			if o != '\n' && o != '\t' && (o < 0x20 || o == 0x7f || o >= 0x80 && o <= 0x9f || o == 0x2028 || o == 0x2029) {
				t.Errorf("%U accepted and written as %U in %q", r, o, got)
			}
		}
		for _, l := range seen {
			if strings.ContainsAny(l, "\n  ") {
				t.Errorf("%U: visible got a line with a separator: %q", r, l)
			}
		}
		if len(seen) != strings.Count(got, "\n")+1 {
			t.Errorf("%U: visible called %d times for %q", r, len(seen), got)
		}
		if strings.TrimFunc(got, rationaleSpace) != got && got != "" {
			// "a…b" never ends in a space except a visible one; make sure no space-only edge.
			t.Errorf("%U: untrimmed %q", r, got)
		}
	}
}

// The largest accepted rationale of the nastiest characters fits the stored bound.
func TestAttackRationaleStoredBound(t *testing.T) {
	for _, r := range []string{"\U000E0041", "‮", "️", "​"} {
		got, err := checkRationale(strings.Repeat(r, 500))
		if err != nil {
			t.Fatalf("%U: %v", []rune(r)[0], err)
		}
		if n := utf8.RuneCountInString(got); n > MaxStoredReason {
			t.Errorf("%U: %d stored characters > %d", []rune(r)[0], n, MaxStoredReason)
		}
	}
	// Twenty lines of the longest escapes.
	s := strings.TrimSuffix(strings.Repeat(strings.Repeat("\U000E0041", 24)+"\n", 20), "\n")
	if got, err := checkRationale(s); err != nil || utf8.RuneCountInString(got) > MaxStoredReason {
		t.Errorf("%d, %v", utf8.RuneCountInString(got), err)
	}
}
