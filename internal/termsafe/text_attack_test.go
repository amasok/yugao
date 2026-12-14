package termsafe

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

var textPool = []string{
	"", "a", " ", "\n", "\t", "x️", "❤️", "️", "︎", "‍", "‌", "́", "é", "👨‍👩‍👧", "🇯🇵", "1️⃣",
	"\x1b", "\x1b[2J", "\x1b]52;c;AAAA\a", "\x9b", "\x00", "\x7f", "‮", "⁦", "​", " ",
	"\U000E0041", "\U000E0100", "\xff", "\xe3\x81", "\x81", "あ", "…", "⟨U+FE0F⟩",
}

func pick(r *rand.Rand, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(textPool[r.Intn(len(textPool))])
	}
	return b.String()
}

func makers() map[string]func(string) Text {
	return map[string]func(string) Text{"TextOf": TextOf, "VisibleText": VisibleText, "PathText": PathText}
}

// Every maker's result is unchanged by String, and so is any join of two or three of them
// (a + b + c), also when each part was cut by Clip.
func TestTextJoinAttack(t *testing.T) {
	r := rand.New(rand.NewSource(155))
	for name, mk := range makers() {
		for i := 0; i < 20000; i++ {
			a, b, c := mk(pick(r, r.Intn(4))), mk(pick(r, r.Intn(4))), TextOf(pick(r, r.Intn(4)))
			if n := r.Intn(5); n > 0 {
				a = a.Clip(n)
			}
			if string(a) != String(string(a)) {
				t.Fatalf("%s: %q is not a fixed point of String", name, a)
			}
			j := a + b + c
			if string(j) != String(string(j)) || !Safe(string(j)) || !utf8.ValidString(string(j)) {
				t.Fatalf("%s: %q + %q + %q = %q, String changes it", name, a, b, c, j)
			}
		}
	}
}

// Clip: at most n runes, a prefix of the text plus the mark, safe, and the same as
// textfit.Clip (cut at runes) for n >= 1.
func TestTextClipAttack(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 20000; i++ {
		s := String(pick(r, r.Intn(6)))
		x := Text(s)
		n := r.Intn(8) - 2
		got := x.Clip(n)
		if !Safe(string(got)) {
			t.Fatalf("Clip(%q, %d) = %q not safe", s, n, got)
		}
		if n <= 0 {
			if n < 0 && got != "" || n == 0 && got != "" {
				t.Fatalf("Clip(%q, %d) = %q, want empty", s, n, got)
			}
			continue
		}
		if utf8.RuneCountInString(string(got)) > n {
			t.Fatalf("Clip(%q, %d) = %q has more than n runes", s, n, got)
		}
		var want string
		if utf8.RuneCountInString(s) <= n {
			want = s
		} else {
			want = string([]rune(s)[:n-1]) + "…"
		}
		if string(got) != want {
			t.Fatalf("Clip(%q, %d) = %q, want %q", s, n, got, want)
		}
	}
	// Combining marks and emoji selectors are cut between runes, which stays safe.
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"éé", 2, "e…"},
		{"❤️❤️", 2, "❤…"},
		{"❤️", 1, "…"},
		{"❤️", 2, "❤️"},
		{"1️⃣a", 2, "1…"},
		{"👨‍👩‍👧", 3, "👨‍…"},
	} {
		if got := TextOf(c.in).Clip(c.n); string(got) != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// A cut text followed by a Text that starts with a selector never shows the selector as a
// kept one (the join stays what String keeps).
func TestTextClipThenSelector(t *testing.T) {
	for _, n := range []int{1, 2, 3} {
		j := TextOf("ab❤️cd").Clip(n) + TextOf("️x")
		if string(j) != String(string(j)) {
			t.Errorf("n=%d: %q is changed by String", n, j)
		}
	}
}
