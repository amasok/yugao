package mcpserver

import (
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// Every refusal app.DraftUseOf gives, to every mix of the inputs, has its words in
// draftRefusals (internal/cli has the same test of its own words).
func TestDraftRefusalsHaveWords(t *testing.T) {
	t.Parallel()
	seen := map[app.DraftRefusal]bool{}
	n := reflect.TypeFor[app.DraftGiven]().NumField()
	for mix := range 1 << n {
		var g app.DraftGiven
		for i := range n {
			reflect.ValueOf(&g).Elem().Field(i).SetBool(mix&(1<<i) != 0)
		}
		use, why := app.DraftUseOf(g)
		if (use == app.DraftUseNone) != (why != app.DraftTaken) {
			t.Errorf("%+v: use %d, refusal %d", g, use, why)
		}
		if why != app.DraftTaken {
			seen[why] = true
		}
	}
	for why := range seen {
		if draftRefusals[why] == nil {
			t.Errorf("refusal %d has no words", why)
		}
	}
	if len(seen) != len(draftRefusals) {
		t.Errorf("%d refusals given, %d with words", len(seen), len(draftRefusals))
	}
}

// A refusal without its words is an error all the same, not a success.
func TestDraftRefusedWithoutWords(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if err := draftRefused(-1); err == nil || i18n.Message(l, err) == "" {
			t.Errorf("%v: %v", l, err)
		}
	}
}
