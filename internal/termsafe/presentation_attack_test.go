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
		var v any
		if err := json.Unmarshal(out, &v); err != nil {
			t.Fatalf("%q: %v", out, err)
		}
		walk(v, func(s string) {
			if String(s) != s {
				t.Errorf("JSON(%q) = %q: the value %+q is not what String keeps", raw, out, s)
			}
		})
	}
}

func walk(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			walk(e, f)
		}
	case map[string]any:
		for k, e := range x {
			f(k)
			walk(e, f)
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
