package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// A model does not follow the default after it is made.
func TestModelKeepsItsLang(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	m := New(t.Context(), Options{Poll: -1, Lang: i18n.Ja})
	if m.lang != i18n.Ja {
		t.Errorf("Options{Lang: ja} with the default en: %v", m.lang)
	}
}
