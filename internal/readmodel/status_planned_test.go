package readmodel

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// The planned branches' shape (openspec/changes/cross-planned design.md 5・6 章): the keys
// are a promise; texts are made safe, a branch cut to 128 characters, at most 200 rows.

func jsonKeys(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestStatusPlannedKeys(t *testing.T) {
	p := StatusPlannedOf([]PlannedRepo{{Name: "api", Rows: []PlannedRow{{Branch: "b", Worktree: ".worktrees/b"}}, Excluded: 1}})
	for _, c := range []struct {
		v    any
		want []string
	}{
		{p, []string{"more", "notes", "reason", "rows", "state"}},
		{p.Rows[0], []string{"branch", "repo", "worktree"}},
		{p.Notes[0], []string{"excluded", "more", "no_branch", "repo", "text"}},
	} {
		if got := jsonKeys(t, c.v); !reflect.DeepEqual(got, c.want) {
			t.Errorf("keys of %T = %v, want %v", c.v, got, c.want)
		}
	}
	// Not asked for: no key in the status.
	if got := jsonKeys(t, Status{}); strings.Contains(fmt.Sprint(got), "planned") {
		t.Errorf("status keys = %v", got)
	}
	if got := jsonKeys(t, Status{Planned: &p}); !strings.Contains(fmt.Sprint(got), "planned") {
		t.Errorf("status keys = %v", got)
	}
	n := PlannedNotRead("x")
	if b, _ := json.Marshal(n); string(b) != `{"state":"unavailable","reason":"x","rows":[],"more":0,"notes":[]}` {
		t.Errorf("not read = %s", b)
	}
}

func TestStatusPlannedBoundsAndSafety(t *testing.T) {
	long := strings.Repeat("あ", 200)
	var rows []PlannedRow
	for i := range 150 {
		rows = append(rows, PlannedRow{Branch: termsafe.Text(fmt.Sprintf("b%d", i)), Worktree: termsafe.Text(fmt.Sprintf("w/%d", i))})
	}
	repos := []PlannedRepo{
		{Name: "a\x1b[2Jpi", Rows: []PlannedRow{{Branch: termsafe.Text(long + "\x1b]0;x\x07"), Worktree: ".w/‮x"}}, Text: "bad\n\x1b[31mline"},
		{Name: "big", Rows: rows},
		{Name: "big2", Rows: rows},
	}
	p := StatusPlannedOf(repos)
	if len(p.Rows) != MaxPlannedRows || p.More != 1+300-MaxPlannedRows {
		t.Fatalf("rows %d more %d", len(p.Rows), p.More)
	}
	r := p.Rows[0]
	if utf8.RuneCountInString(string(r.Branch)) != MaxPlannedBranch || strings.ContainsAny(string(r.Branch)+string(r.Worktree)+r.Repo, "\x1b\x07‮") {
		t.Errorf("row = %q", r)
	}
	if strings.ContainsAny(p.Notes[0].Text.String(), "\x1b\n") || !strings.HasPrefix(p.Notes[0].Text.String(), "bad ") {
		t.Errorf("note = %q", p.Notes[0].Text.String())
	}
	if len(p.Notes) != 1 {
		t.Errorf("notes = %+v", p.Notes)
	}
}
