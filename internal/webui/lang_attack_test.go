package webui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

func TestWithLangRestores(t *testing.T) {
	t.Run("en", func(t *testing.T) { withLang(t, i18n.En) })
	if i18n.Default() != i18n.Ja {
		t.Errorf("the default stayed %v", i18n.Default())
	}
}
