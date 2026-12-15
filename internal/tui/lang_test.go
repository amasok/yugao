package tui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The screens' language is Options.Lang (CrossOptions.Lang for the cross-repo view), not
// i18n's default; without one it is Japanese.
func TestModelLanguage(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	if m := New(context.Background(), Options{Poll: -1, Lang: i18n.En}); m.lang != i18n.En {
		t.Errorf("Options{Lang: en}: %v", m.lang)
	}
	if m := New(context.Background(), Options{Poll: -1}); m.lang != i18n.Ja {
		t.Errorf("Options{}: %v, want ja", m.lang)
	}
	c := newCrossAll(context.Background(), CrossOptions{Lang: i18n.En, Poll: -1, Auto: -1, PlannedPoll: -1})
	defer c.Close()
	if c.lang != i18n.En {
		t.Errorf("CrossOptions{Lang: en}: %v", c.lang)
	}
}
