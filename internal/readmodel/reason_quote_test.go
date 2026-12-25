package readmodel

import (
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

func TestReasonToQuote(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                      "",
		" \n\u3000":             "",
		"直した":                   "直した",
		"a\n\n b\u3000\u2800 c": "a b c",
		"直した」 「ok":              "直した』 『ok",
		"直した｣ ｢ok":              "直した』 『ok",
		"a\" “b” ＂c":            "a' 'b' 'c",
	} {
		if got := (&ReviewProposalView{Reason: termsafe.Text(in)}).ReasonToQuote(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
