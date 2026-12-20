package webui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// ja is t in Japanese: the tests' servers are made with the zero Lang.
func ja(t i18n.Text) string { return t.In(i18n.Ja) }

// whyJa is whyNotWeb in Japanese.
func whyJa(in app.WebScreenIn) []string { return whyNotWeb(i18n.Ja, in) }

// The TUI's language given to the Registrar is the registration's (its page is written in
// it, design.md 4.5), not i18n's default; without one it is Japanese.
func TestRegistrarKeepsTheLanguage(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		reg, err := Registrar{Lang: l}.Register(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		g := reg.(*Registration)
		if g.opt.Lang != l {
			t.Errorf("Registrar{Lang: %v}: the registration's language is %v", l, g.opt.Lang)
		}
		g.Close()
	}
	reg, err := Registrar{}.Register(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.(*Registration).Close()
	if got := reg.(*Registration).opt.Lang; got != i18n.Ja {
		t.Errorf("Registrar{}: %v, want ja", got)
	}
}
