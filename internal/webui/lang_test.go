package webui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang runs the rest of the test with i18n's default language l (the language
// readmodel's and the errors' text is made in, which the root sets to the server's:
// openspec/changes/i18n/design.md 4.3, 7 章), and puts it back to Japanese after it. Not with
// t.Parallel (t.Setenv forbids it): the default is the process's.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// The TUI's language given to the Registrar is the registration's (its page is written in
// it, design.md 4.5); without one it is Japanese.
func TestRegistrarKeepsTheLanguage(t *testing.T) {
	withLang(t, i18n.Ja) // (the registration's language is the Registrar's, not the default)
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
