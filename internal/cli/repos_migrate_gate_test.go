package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// `yugao repos migrate --all` (#377): which terminal is asked about, and the entries of
// the registration that could not be read.

// The terminal is asked about with --json as it was given (the question goes to the
// standard error then), and not at all when the settings allow the migration.
func TestReposMigrateAsksAboutTheRightTerminal(t *testing.T) {
	for _, tc := range []struct {
		args []string
		auto bool
		want []bool
	}{
		{[]string{"migrate", "--all"}, false, []bool{false}},
		{[]string{"migrate", "--all", "--json"}, false, []bool{true}},
		{[]string{"migrate", "--all", "--json=false"}, false, []bool{false}},
		{[]string{"migrate", "--all", "--json"}, true, nil},
		{[]string{"migrate", "--all"}, true, nil},
	} {
		r := runMigrate(t, &fakeRepos{stores: migStores()}, tc.auto, "", true, "n\n", tc.args...)
		if !slices.Equal(r.asked, tc.want) {
			t.Errorf("%v (setting %v): asked about %v, want %v", tc.args, tc.auto, r.asked, tc.want)
		}
	}
}

// Entries that could not be read are said on the standard error (not into the JSON's
// stream), counted in the JSON, and end the command with 1: their stores were not looked
// at.
func TestReposMigrateSaysSkippedEntries(t *testing.T) {
	current := []readmodel.StoreMigration{{Key: "a", Name: "a", Result: readmodel.StoreCurrent}}
	for _, args := range [][]string{{"migrate", "--all"}, {"migrate", "--all", "--json"}} {
		r := runMigrate(t, &fakeRepos{stores: current, skipped: 2}, true, "", false, "", args...)
		if ExitCode(r.err) != 1 || !strings.Contains(r.errOut, "登録の 2 件を読めませんでした") || strings.Contains(r.out, "読めませんでした") {
			t.Errorf("%v: %v\nout: %s\nerr: %s", args, r.err, r.out, r.errOut)
		}
	}
	r := runMigrate(t, &fakeRepos{stores: current, skipped: 2}, true, "", false, "", "migrate", "--all", "--json")
	if !strings.Contains(r.out, `"skipped": 2`) {
		t.Errorf("the JSON does not count them:\n%s", r.out)
	}
	// None skipped: the key is not there, and the command ends with 0.
	r = runMigrate(t, &fakeRepos{stores: current}, true, "", false, "", "migrate", "--all", "--json")
	if r.err != nil || strings.Contains(r.out, "skipped") {
		t.Errorf("%v\n%s", r.err, r.out)
	}
}
