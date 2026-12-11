package browser

import (
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// The refusals are pairs (Issue #46): in English, no Japanese.
func TestRefusalsInEnglish(t *testing.T) {
	for _, err := range []error{Open(env.Map(nil), "http://example.com/"), OpenLoopback(env.Map(nil), "https://example.com/"), i18n.Errorf(tNoDisplay)} {
		if err == nil {
			t.Fatal("no error")
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
}
