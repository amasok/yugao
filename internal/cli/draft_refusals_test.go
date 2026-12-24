package cli

import (
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// Every refusal app.DraftUseOf gives, to every mix of the inputs, has its words in
// draftRefusals (internal/mcpserver has the same test of its own words).
func TestDraftRefusalsHaveWords(t *testing.T) {
	seen := map[app.DraftRefusal]bool{}
	n := reflect.TypeFor[app.DraftGiven]().NumField()
	for mix := range 1 << n {
		var g app.DraftGiven
		for i := range n {
			reflect.ValueOf(&g).Elem().Field(i).SetBool(mix&(1<<i) != 0)
		}
		if _, no := app.DraftUseOf(g); no != app.DraftTaken {
			seen[no] = true
		}
	}
	for no := range seen {
		if _, ok := draftRefusals[no]; !ok || i18n.Message(i18n.Ja, draftRefused(no)) == "" {
			t.Errorf("refusal %d has no words", no)
		}
	}
	if len(seen) != len(draftRefusals) {
		t.Errorf("%d refusals given, %d with words", len(seen), len(draftRefusals))
	}
}

// A refusal without its words is an error with words all the same, not an empty one.
func TestDraftRefusedWithoutWords(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if err := draftRefused(-1); err == nil || i18n.Message(l, err) == "" {
			t.Errorf("%v: %v", l, err)
		}
	}
}
