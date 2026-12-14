package termsafe

import (
	"encoding/json"
	"testing"
)

// The makers of Text are the functions they are named after, as a Text (#155).
func TestTextMakers(t *testing.T) {
	for _, s := range []string{"", "plain", osc52 + "a" + csi, "a\nb\tc", "‮evil‬", "❤️ x️", "dir/" + osc8 + "f.go"} {
		if got := TextOf(s); string(got) != String(s) || !Safe(string(got)) {
			t.Errorf("TextOf(%q) = %q, want %q", s, got, String(s))
		}
		if got := VisibleText(s); string(got) != Visible(s) {
			t.Errorf("VisibleText(%q) = %q, want %q", s, got, Visible(s))
		}
		if got := PathText(s); string(got) != Path(s) {
			t.Errorf("PathText(%q) = %q, want %q", s, got, Path(s))
		}
		if got := TextOf(s); got.String() != string(got) {
			t.Errorf("String() = %q, want %q", got.String(), got)
		}
	}
	if TextsOf(nil) != nil {
		t.Error("TextsOf(nil) is not nil")
	}
	got := TextsOf([]string{"a\x1b‮", "b"})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("TextsOf = %q", got)
	}
	if e := TextsOf([]string{}); e == nil || len(e) != 0 {
		t.Errorf("TextsOf(empty) = %#v, want an empty slice", e)
	}
}

// A Text is written to JSON as the same string (the CLI's --json and the MCP results keep
// their shape).
func TestTextJSONIsTheString(t *testing.T) {
	type both struct {
		T  Text   `json:"t"`
		TS []Text `json:"ts"`
	}
	type plain struct {
		T  string   `json:"t"`
		TS []string `json:"ts"`
	}
	a, err := json.Marshal(both{T: TextOf("a<b>&\"x\""), TS: TextsOf([]string{"c", ""})})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(plain{T: "a<b>&\"x\"", TS: []string{"c", ""}})
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Errorf("JSON = %s, want %s", a, b)
	}
}

// Clip cuts at a character, as textfit.Clip does, and what is left is still safe.
func TestTextClip(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want Text
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"あいうえ", 2, "あ…"},
		{"❤️abc", 2, "❤…"}, // the selector after the heart is cut, not split
		{"abc", 1, "…"},
		{"abc", 0, ""},
		{"abc", -1, ""},
		{"", 0, ""},
	} {
		got := TextOf(c.in).Clip(c.n)
		if got != c.want || !Safe(string(got)) {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// Two Texts joined are still safe: nothing at the start of one is dropped after the other.
func TestTextJoinedIsSafe(t *testing.T) {
	parts := []string{"", "a", "❤️", "️", "︎ x", osc52, "\x1b", "[2J", "‍", "́", "\U000E0041", " ", "\n"}
	for _, a := range parts {
		for _, b := range parts {
			j := TextOf(a) + TextOf(b)
			if string(j) != String(string(j)) || !Safe(string(j)) {
				t.Errorf("TextOf(%q)+TextOf(%q) = %q, not safe", a, b, j)
			}
		}
	}
}
