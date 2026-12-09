package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang puts the default back to Japanese for the tests after it, and a model does not
// follow the default after it is made.
func TestWithLangRestoresAndModelKeepsItsLang(t *testing.T) {
	t.Run("en", func(t *testing.T) { withLang(t, i18n.En) })
	if i18n.Default() != i18n.Ja {
		t.Errorf("the default stayed %v", i18n.Default())
	}
	i18n.SetDefault(i18n.En)
	defer i18n.SetDefault(i18n.Ja)
	m := New(t.Context(), Options{Poll: -1, Lang: i18n.Ja})
	if m.lang != i18n.Ja {
		t.Errorf("Options{Lang: ja} with the default en: %v", m.lang)
	}
}
