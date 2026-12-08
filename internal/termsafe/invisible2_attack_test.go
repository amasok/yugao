package termsafe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The newly hidden characters (U+034F, U+17B4-5, U+2065, U+FFF0-8, U+E0080-E00FF,
// U+E01F0-E0FFF, U+2028-9) against the writer's split writes, JSON, and the presentation
// selector that comes right after them.

var newlyHidden = []rune{0x034f, 0x17b4, 0x17b5, 0x2065, 0xfff0, 0xfff8, 0xe0080, 0xe00ff, 0xe01f0, 0xe0fff, 0x2028, 0x2029}

// A selector right after one of them is not "after a visible character": it goes too (a
// bit for each could carry text), in String, Visible and Path.
func TestAttackNewHiddenBeforePresentationSelector(t *testing.T) {
	for _, h := range newlyHidden {
		for _, sel := range []rune{0xfe0e, 0xfe0f} {
			in := "a" + string(h) + string(sel) + "b"
			if got := String(in); got != "a"+droppedAs(h)+"b" {
				t.Errorf("String(U+%04X U+%04X) = %+q", h, sel, got)
			}
			want := fmt.Sprintf("a⟨U+%04X⟩⟨U+%04X⟩b", h, sel)
			if got := Visible(in); got != want {
				t.Errorf("Visible = %+q, want %+q", got, want)
			}
			if got := Path(in); got != want {
				t.Errorf("Path = %+q, want %+q", got, want)
			}
			if Safe(in) {
				t.Errorf("Safe(U+%04X U+%04X)", h, sel)
			}
			if !Marked(in) {
				t.Errorf("Marked(U+%04X U+%04X) = false", h, sel)
			}
		}
	}
	// The neighbour that stays: an emoji selector after a visible character is untouched.
	if in := "❤️"; String(in) != in {
		t.Errorf("emoji selector lost: %+q", String(in))
	}
}

// Written a byte at a time, in halves, and after a hidden character in the previous write,
// the Writer gives what String gives.
func TestAttackWriterSplitNewHidden(t *testing.T) {
	var inputs []string
	for _, h := range newlyHidden {
		s := string(h)
		inputs = append(inputs,
			"a"+s+"b",
			s+"️",
			"❤"+s+"️"+"x",
			"❤️"+s+"️️",
		)
	}
	for _, in := range inputs {
		want := String(in)
		// every split point, and byte by byte
		for cut := 0; cut <= len(in); cut++ {
			var b bytes.Buffer
			w := Writer(&b)
			_, _ = w.Write([]byte(in[:cut]))
			_, _ = w.Write([]byte(in[cut:]))
			if b.String() != want {
				t.Errorf("split at %d of %+q: %+q, want %+q", cut, in, b.String(), want)
			}
		}
		var b bytes.Buffer
		w := Writer(&b)
		for i := 0; i < len(in); i++ {
			if n, err := w.Write([]byte{in[i]}); n != 1 || err != nil {
				t.Fatalf("Write = %d, %v", n, err)
			}
		}
		if b.String() != want {
			t.Errorf("bytewise %+q: %+q, want %+q", in, b.String(), want)
		}
	}
}

// JSON: a raw character, its \u escape and a surrogate pair all come out escaped (the
// first) or stay escaped (the others), valid JSON, the same value.
func TestAttackJSONNewHidden(t *testing.T) {
	for _, h := range newlyHidden {
		val := "a" + string(h) + "️" + "b"
		raw, _ := json.Marshal(map[string]string{"k": val})
		// encoding/json escapes U+2028/9 itself; put the character raw to test ours
		raw = bytes.ReplaceAll(raw, []byte(` `), []byte(" "))
		raw = bytes.ReplaceAll(raw, []byte(` `), []byte(" "))
		out, ok := JSON(raw, "  ")
		if !ok {
			t.Fatalf("U+%04X: not ok for %s", h, raw)
		}
		if !Safe(string(out)) {
			t.Errorf("U+%04X: unsafe output %+q", h, out)
		}
		var got map[string]string
		if err := json.Unmarshal(out, &got); err != nil || got["k"] != val {
			t.Errorf("U+%04X: value changed: %+q %v", h, got["k"], err)
		}
	}
	// the \uXXXX escape of a supplementary character stays an escape; a raw one becomes it
	raw := "{\"k\":\"x" + string(rune(0xe0080)) + "y\"}"
	if out, ok := JSON([]byte(raw), ""); !ok || !strings.Contains(string(out), `\`+`udb40`+`\`+`udc80`) || !Safe(string(out)) {
		t.Errorf("raw supplementary: %q %v", out, ok)
	}
	esc := `\` + `udb40` + `\` + `udc80`
	out, ok := JSON([]byte(`{"k":"x`+esc+`y"}`), "")
	if !ok || !Safe(string(out)) || !strings.Contains(string(out), esc) {
		t.Errorf("escaped pair: %s %v", out, ok)
	}
}

// Unmarshal clears the decoded strings, the escapes included.
func TestAttackUnmarshalNewHidden(t *testing.T) {
	var v struct{ A string }
	if err := Unmarshal([]byte(`{"A":"x͏y z󠂀w￰"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != "xy zw" { // the line separator is a space
		t.Errorf("A = %+q", v.A)
	}
}

// The ranges' edges: the first and last character of each is hidden, the next outside is
// not (unless it is hidden for another reason).
func TestAttackNewHiddenEdges(t *testing.T) {
	hidden := []rune{0x034f, 0x17b4, 0x17b5, 0x2065, 0xfff0, 0xfff1, 0xfff7, 0xfff8, 0xe0080, 0xe0081, 0xe00fe, 0xe00ff, 0xe01f0, 0xe01f1, 0xe0ffe, 0xe0fff, 0x2028, 0x2029}
	for _, r := range hidden {
		if !hiddenRune(r) {
			t.Errorf("U+%04X is not hidden", r)
		}
	}
	// visible neighbours
	for _, r := range []rune{0x034e, 0x0350, 0x17b3, 0x17b6, 0x2027, 0xffef, 0xfffc, 0xfffd, 0xe1000} {
		if hiddenRune(r) {
			t.Errorf("U+%04X is hidden", r)
		}
	}
}
