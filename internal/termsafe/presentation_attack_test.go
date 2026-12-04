package termsafe

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

// A selector kept "right after a visible character" must not be kept where the character
// before it is a JSON token (a quote, a colon): the value of the string would begin with a
// hidden character.
func TestJSONAttackSelectorAfterQuote(t *testing.T) {
	for _, raw := range []string{
		`{"a":"` + vs16 + `x"}`,
		`["` + vs15 + `"]`,
		`{"k` + vs16 + `":1}`,
		`{"a":"x","b":"` + vs16 + vs16 + `"}`,
	} {
		out, ok := JSON([]byte(raw), "")
		if !ok {
			t.Fatalf("JSON(%q) not ok", raw)
		}
		// JSON keeps the values (escaped): a selector String would drop is written as
		// ️, never raw at the start of a string or after another selector.
		for _, before := range []string{`"`, vs15, vs16} {
			for _, sel := range []string{vs15, vs16} {
				if strings.Contains(string(out), before+sel) {
					t.Errorf("JSON(%+q) = %+q: a selector left raw after %+q", raw, out, before)
				}
			}
		}
		var got, want any
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		json.Unmarshal([]byte(raw), &want)
		if gb, _ := json.Marshal(got); !bytes.Equal(gb, mustMarshal(want)) {
			t.Errorf("JSON(%+q) changed the values: %+q", raw, out)
		}
	}
	// After an escape, the value's character before is not the escape's last digit.
	out, _ := JSON([]byte(`["\u000a`+vs16+`"]`), "")
	if strings.Contains(string(out), vs16) {
		t.Errorf("a selector after an escaped newline left raw: %+q", out)
	}
}

const bs = "\\"

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Inside a string, an emoji's selector after a visible character stays raw, and after an
// escape (any, including \\ and \" and \u digits) it does not.
func TestJSONAttackSelectorAfterEscapes(t *testing.T) {
	out, _ := JSON([]byte(`["❤`+vs16+`"]`), "")
	if !strings.Contains(string(out), "❤"+vs16) {
		t.Errorf("the emoji's selector was escaped: %+q", out)
	}
	for _, esc := range []string{`\\`, `\"`, `\n`, bs + "u0041", bs + "u00e9", bs + "ud83d" + bs + "udc4d"} {
		raw := `["` + esc + vs16 + `"]`
		out, ok := JSON([]byte(raw), "")
		if !ok {
			t.Fatalf("JSON(%q) not ok", raw)
		}
		if strings.Contains(string(out), vs16) {
			t.Errorf("JSON(%q) = %+q: a selector raw after an escape", raw, out)
		}
		var got, want any
		if json.Unmarshal(out, &got) != nil || json.Unmarshal([]byte(raw), &want) != nil || !bytes.Equal(mustMarshal(got), mustMarshal(want)) {
			t.Errorf("JSON(%q) = %+q changed the value", raw, out)
		}
	}
}

// Writer in any split equals String of the whole, and String is idempotent, for strings
// built from the characters that matter.
func TestAttackWriterSplitsEqualString(t *testing.T) {
	alpha := []string{"a", "é", "👍", " ", "\n", "\x1b", vs15, vs16, zwsp, bom, "‍", "\U000E0100", "‮", "́", " ", "‌"}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 2000; i++ {
		var sb strings.Builder
		for n := rng.Intn(12); n >= 0; n-- {
			sb.WriteString(alpha[rng.Intn(len(alpha))])
		}
		in := sb.String()
		want := String(in)
		if String(want) != want {
			t.Fatalf("String not idempotent on %+q: %+q -> %+q", in, want, String(want))
		}
		if vis := Visible(in); !Safe(vis) {
			t.Fatalf("Visible(%+q) = %+q is not safe", in, vis)
		}
		b := []byte(in)
		var out bytes.Buffer
		w := Writer(&out)
		for j := 0; j < len(b); {
			k := min(1+rng.Intn(5), len(b)-j)
			w.Write(b[j : j+k])
			j += k
		}
		if out.String() != want {
			t.Fatalf("Writer(%+q) = %+q, String = %+q", in, out.String(), want)
		}
	}
}

// Bits cannot ride in a run of selectors between visible characters.
func TestAttackNoRunOfSelectors(t *testing.T) {
	in := "x" + strings.Repeat(vs16+vs15, 50) + "y"
	if got := String(in); strings.Count(got, vs15)+strings.Count(got, vs16) > 1 {
		t.Errorf("String kept a run: %+q", got)
	}
	if got := Visible(in); strings.Count(got, "⟨") != 99 {
		t.Errorf("Visible = %+q", got)
	}
}
