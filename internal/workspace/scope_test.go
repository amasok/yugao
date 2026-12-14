package workspace

import (
	"reflect"
	"testing"
)

// The scope of a registered repository (openspec/changes/archive/2026-12-14-approval-list design.md 2.1).
func TestScopes(t *testing.T) {
	t.Parallel()
	es := Entries{Repos: []Entry{
		{GitHub: "acme/api", Path: "/r/api"},
		{GitHub: "Acme/Tools", Path: "/r/tools1"},
		{GitHub: "acme/tools", Path: "/r/tools2"},
		{GitHub: "acme/web", Path: "/r/web1"},
		{GitHub: "acme/web", Path: "/r/web2"},
		{GitHub: "ACME/WEB", Path: "/r/web3"},
		{GitHub: "acme/same", Path: "/r/same1", Duplicate: true},
		{GitHub: "", Path: "/r/plain"},
		{GitHub: "acme/x.git", Path: "/r/bad"},
		{GitHub: "acme/only"},
	}}
	got := es.Scopes()
	if want := []string{"acme/same", "Acme/Tools", "acme/web"}; !reflect.DeepEqual(got.Duplicated, want) {
		t.Errorf("Duplicated = %q, want %q", got.Duplicated, want)
	}
	if got.Unscoped != 2 {
		t.Errorf("Unscoped = %d, want 2", got.Unscoped)
	}
	if len(got.ByKey) != 2 || got.ByKey["acme/api"].Path != "/r/api" || got.ByKey["acme/only"].GitHub != "acme/only" {
		t.Errorf("ByKey = %+v", got.ByKey)
	}
	for _, s := range []string{"ACME/tools", "acme/WEB", "acme/same"} {
		if !got.IsDuplicated(s) {
			t.Errorf("IsDuplicated(%q) = false", s)
		}
	}
	if got.IsDuplicated("acme/api") {
		t.Error("IsDuplicated(acme/api) = true")
	}
	if ScopeKey("Acme/API") != "acme/api" {
		t.Errorf("ScopeKey = %q", ScopeKey("Acme/API"))
	}
}
