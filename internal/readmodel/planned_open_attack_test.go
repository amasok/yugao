package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// Open (where the TUI opens a worktree, maybe an absolute path) is kept through the filter
// whether the rows come from the source or not, and is never in the JSON.
func TestPlannedAttackOpenSurvivesFilterAndStaysOutOfJSON(t *testing.T) {
	const abs = "/home/someone/proj.git-wt/plan"
	rows := []PlannedRow{
		{Key: "k", Repo: "api", Branch: termsafe.VisibleText("plan-x"), Worktree: "plan", Open: termsafe.VisibleText(abs)},
		{Key: "k", Repo: "api", Branch: termsafe.VisibleText("other"), Worktree: ".w/o", Open: ".w/o"},
	}
	p := StatusPlannedOf([]PlannedRepo{{Key: "k", Name: "api", Rows: rows}})
	for name, in := range map[string]StatusPlanned{
		"with source": p,
		"no source":   {State: p.State, Rows: p.Rows, Notes: p.Notes},
	} {
		for _, f := range []CrossFilter{{}, {Repo: "k"}, {Text: "plan"}} {
			got := FilterPlanned(in, FilterCross(f, ""))
			if len(got.Rows) == 0 {
				t.Fatalf("%s %+v: no rows", name, f)
			}
			for _, r := range got.Rows {
				want := map[string]string{"plan": abs, ".w/o": ".w/o"}[string(r.Worktree)]
				if string(r.OpenDir()) != want {
					t.Errorf("%s %+v: %q opens at %q, want %q", name, f, r.Worktree, r.OpenDir(), want)
				}
			}
			b, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "/home/someone") || strings.Contains(string(b), `"Open"`) || strings.Contains(string(b), `"open"`) {
				t.Errorf("%s: JSON holds Open: %s", name, b)
			}
		}
	}
}
