package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// The planned branches beyond status_planned_test.go (openspec/changes/cross-planned
// design.md 5・6 章).

func TestStatusPlannedAttackEmptyShapes(t *testing.T) {
	for name, p := range map[string]StatusPlanned{
		"nil":   StatusPlannedOf(nil),
		"empty": StatusPlannedOf([]PlannedRepo{}),
		"quiet": StatusPlannedOf([]PlannedRepo{{Name: "api"}, {Name: "web", Text: " \n\t "}}),
	} {
		b, _ := json.Marshal(p)
		if string(b) != `{"state":"ok","reason":"","rows":[],"more":0,"notes":[]}` {
			t.Errorf("%s = %s", name, b)
		}
	}
	b, _ := json.Marshal(PlannedNotRead(""))
	if string(b) != `{"state":"unavailable","reason":"","rows":[],"more":0,"notes":[]}` {
		t.Errorf("not read = %s", b)
	}
}

func TestStatusPlannedAttackRowBoundary(t *testing.T) {
	mk := func(n int) []PlannedRow {
		var rows []PlannedRow
		for i := range n {
			rows = append(rows, PlannedRow{Branch: termsafe.Text(fmt.Sprint("b", i)), Worktree: "w"})
		}
		return rows
	}
	for _, c := range []struct{ n, rows, more int }{{199, 199, 0}, {200, 200, 0}, {201, 200, 1}, {1000, 200, 800}} {
		p := StatusPlannedOf([]PlannedRepo{{Name: "a", Rows: mk(c.n)}})
		if len(p.Rows) != c.rows || p.More != c.more {
			t.Errorf("%d rows: got %d more %d", c.n, len(p.Rows), p.More)
		}
	}
	// The first rows are kept, in the order given, across repositories.
	p := StatusPlannedOf([]PlannedRepo{{Name: "a", Rows: mk(150)}, {Name: "b", Rows: mk(100)}})
	if p.Rows[149].Repo != "a" || p.Rows[150].Repo != "b" || p.Rows[199].Branch != "b49" || p.More != 50 {
		t.Errorf("rows %d more %d", len(p.Rows), p.More)
	}
	// Notes are still given for a repository whose rows were all beyond the bound.
	p = StatusPlannedOf([]PlannedRepo{{Name: "a", Rows: mk(200)}, {Name: "b", Rows: mk(5), Excluded: 2}})
	if len(p.Rows) != 200 || p.More != 5 || len(p.Notes) != 1 || p.Notes[0].Repo != "b" {
		t.Errorf("planned = %+v", p)
	}
}

func TestStatusPlannedAttackBranchBoundary(t *testing.T) {
	for _, c := range []struct {
		n    int
		want int
	}{{127, 127}, {128, 128}, {129, 128}} {
		p := StatusPlannedOf([]PlannedRepo{{Name: "a", Rows: []PlannedRow{{Branch: termsafe.Text(strings.Repeat("x", c.n))}}}})
		if got := utf8.RuneCountInString(string(p.Rows[0].Branch)); got != c.want {
			t.Errorf("%d characters -> %d", c.n, got)
		}
		if (c.n == 129) != strings.HasSuffix(string(p.Rows[0].Branch), "…") {
			t.Errorf("%d characters: %q", c.n, p.Rows[0].Branch)
		}
	}
	// Characters of three bytes are cut as characters, never in the middle of one.
	p := StatusPlannedOf([]PlannedRepo{{Name: "a", Rows: []PlannedRow{{Branch: termsafe.Text(strings.Repeat("日", 500))}}}})
	if b := string(p.Rows[0].Branch); !utf8.ValidString(b) || utf8.RuneCountInString(b) != MaxPlannedBranch {
		t.Errorf("branch = %q", b)
	}
}

func TestStatusPlannedAttackCounts(t *testing.T) {
	p := StatusPlannedOf([]PlannedRepo{
		{Name: "neg", Excluded: -5, NoBranch: -1, More: -9},
		{Name: "huge", Excluded: 1 << 30, NoBranch: MaxCount, More: MaxCount + 1},
	})
	if len(p.Notes) != 1 || p.Notes[0].Repo != "huge" {
		t.Fatalf("notes = %+v", p.Notes)
	}
	n := p.Notes[0]
	if n.Excluded != MaxCount+1 || n.NoBranch != MaxCount || n.More != MaxCount+1 {
		t.Errorf("note = %+v", n)
	}
}

func TestStatusPlannedAttackTexts(t *testing.T) {
	evil := "a\x1b[31m\x1b]0;t\x07b‮c​d\U000e0041e\u009bf\r\ng"
	p := StatusPlannedOf([]PlannedRepo{{
		Name: evil, Rows: []PlannedRow{{Repo: "SPOOF", Branch: termsafe.Text(evil), Worktree: termsafe.Text(evil)}},
		Text: strings.Repeat("長い\n", 500),
	}})
	row := p.Rows[0]
	for _, s := range []string{row.Repo, string(row.Branch), string(row.Worktree), p.Notes[0].Repo, p.Notes[0].Text.String()} {
		if strings.ContainsAny(s, "\x1b\x07‮​\u009b\r") || strings.ContainsRune(s, 0xe0041) {
			t.Errorf("unsafe %q", s)
		}
	}
	if strings.Contains(p.Notes[0].Text.String(), "\n") {
		t.Errorf("note text has a line break: %q", p.Notes[0].Text.String())
	}
	if row.Repo == "SPOOF" {
		t.Error("a row's own repo was taken over the repository's")
	}
	if got := utf8.RuneCountInString(p.Notes[0].Text.String()); got > 200 {
		t.Errorf("note text of %d characters", got)
	}
	r := PlannedNotRead(strings.Repeat("x", 5000) + "\x1b[2J")
	if utf8.RuneCountInString(r.Reason.String()) > 200 || strings.Contains(r.Reason.String(), "\x1b") {
		t.Errorf("reason = %q", r.Reason)
	}
	if got := PlannedNotRead("a\n\n  b\tc").Reason; got != "a b c" {
		t.Errorf("reason = %q", got)
	}
}

func TestStatusPlannedAttackOrder(t *testing.T) {
	p := StatusPlannedOf([]PlannedRepo{
		{Name: "z", Rows: []PlannedRow{{Branch: "2"}, {Branch: "1"}}, Excluded: 1},
		{Name: "a", Rows: []PlannedRow{{Branch: "0"}}, NoBranch: 1},
	})
	if p.Rows[0].Repo != "z" || p.Rows[0].Branch != "2" || p.Rows[1].Branch != "1" || p.Rows[2].Repo != "a" {
		t.Errorf("rows = %+v", p.Rows)
	}
	if len(p.Notes) != 2 || p.Notes[0].Repo != "z" || p.Notes[1].Repo != "a" {
		t.Errorf("notes = %+v", p.Notes)
	}
}
