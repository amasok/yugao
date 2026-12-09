package testguard

import "testing"

// A fresh test binary gets Japanese whatever odd value its environment had (empty, upper,
// locale-like), and one inheriting the private directory keeps what it was given.
func TestLanguageOfHelpersOddValues(t *testing.T) {
	for _, v := range []string{"", "EN", "en_US.UTF-8", "fr", "\x1b[31m"} {
		if got := langHelper(t, LangVar+"="+v, EnvDir+"="); got != "ja" {
			t.Errorf("fresh binary with %s=%q: %q, want ja", LangVar, v, got)
		}
	}
	if got := langHelper(t, LangVar+"=EN"); got != "EN" {
		t.Errorf("inheriting helper changed the value: %q", got)
	}
}
