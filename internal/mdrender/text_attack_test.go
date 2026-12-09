package mdrender

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The image mark is the language of the time of drawing, and Japanese is as before.
func TestAttackImageMarkByLanguage(t *testing.T) {
	src := "![x](https://example.com/a.png)\n"
	ja := plain(render(t, src).Text)
	mustContain(t, ja, "[画像: x] ⟨https://example.com/a.png⟩")
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	en := plain(render(t, src).Text)
	mustContain(t, en, "[image: x] ⟨https://example.com/a.png⟩")
	i18n.SetDefault(i18n.Ja)
	again := plain(render(t, src).Text)
	mustContain(t, again, "[画像: x]")
}
