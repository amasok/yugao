package tui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang runs the rest of the test with i18n's default language l (the language
// readmodel's and the errors' text is made in, which the root sets to the TUI's:
// openspec/changes/i18n/design.md 4.3, 7 章), and puts it back to Japanese after it. Give the
// same l to Options.Lang. Not with t.Parallel (t.Setenv forbids it): the default is the
// process's.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// The screens' language is Options.Lang (CrossOptions.Lang for the cross-repo view), not
// i18n's default; without one it is Japanese.
func TestModelLanguage(t *testing.T) {
	withLang(t, i18n.En)
	if m := New(context.Background(), Options{Poll: -1, Lang: i18n.En}); m.lang != i18n.En {
		t.Errorf("Options{Lang: en}: %v", m.lang)
	}
	if m := New(context.Background(), Options{Poll: -1}); m.lang != i18n.Ja {
		t.Errorf("Options{}: %v, want ja", m.lang)
	}
	c := NewCross(context.Background(), CrossOptions{Lang: i18n.En, Poll: -1, Auto: -1, PlannedPoll: -1})
	defer c.Close()
	if c.lang != i18n.En {
		t.Errorf("CrossOptions{Lang: en}: %v", c.lang)
	}
}
