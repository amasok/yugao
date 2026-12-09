package mdrender

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The word for an image is written in the language of now (Issue #46).
func TestRenderImageInEnglish(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	got := plain(render(t, "![x](https://example.com/a.png)\n").Text)
	mustContain(t, got, "[image: x] ⟨https://example.com/a.png⟩")
	if i18n.HasJapanese(got) {
		t.Errorf("Japanese in %q", got)
	}
}
