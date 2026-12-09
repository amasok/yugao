package github

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The reasons kept with what could not be read are written in the language of now (Issue
// #46): in English, no Japanese; in Japanese, as before.
func TestErrTextLanguage(t *testing.T) {
	cases := []GraphQLError{{Type: "FORBIDDEN", Message: "no"}, {Type: "INSUFFICIENT_SCOPES", Message: "scope"}, {Type: "NOT_FOUND"}}
	if got := errText(cases[0]); got != "権限がありません (no)" {
		t.Errorf("Japanese = %q", got)
	}
	if got := errText(cases[2]); got != "見つかりません" {
		t.Errorf("Japanese = %q", got)
	}
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for _, e := range cases {
		if got := errText(e); i18n.HasJapanese(got) || got == "" {
			t.Errorf("errText(%+v) = %q", e, got)
		}
	}
	for _, s := range []string{tNotFound.In(i18n.En), tUnread.In(i18n.En)} {
		if i18n.HasJapanese(s) {
			t.Errorf("%q", s)
		}
	}
}
