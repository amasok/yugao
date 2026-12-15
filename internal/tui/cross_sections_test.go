package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// sectionsModel is a view of 2 changes, a repository without changes and the others' pull
// requests of the three asks (openspec/changes/archive/2026-12-10-cross-organize/design.md 1 章).
func sectionsModel(opt CrossOptions) *CrossModel {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	opt.Now = func() time.Time { return now }
	c := newCrossAll(context.Background(), opt)
	c.width, c.height = 80, 24
	c.regOK = true
	c.reg.Repos = []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}, {Name: "infra", GitHub: "acme/infra"}}
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, ReadAt: now, Rows: []readmodel.CrossRow{
		{Repo: "api", ChangeID: "c1", Head: "feat/login", Base: "main", Title: "login", Turn: "user", State: "open", Updated: now},
		{Repo: "api", ChangeID: "c2", Head: "fix/css", Base: "main", Title: "css", Turn: "agent", State: "open", Updated: now.Add(-time.Hour)},
	}}
	c.repos["infra"] = readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOK, ReadAt: now}
	c.others = &readmodel.Others{ReadAt: now, PRs: []readmodel.OtherPR{
		{Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: now},
		{Repo: "api", Number: 77, Title: "Tune pool size", Author: "bob", Ask: "team", UpdatedAt: now},
		{Repo: "api", Number: 8, Title: "No ask", Author: "carol", Ask: "none", UpdatedAt: now},
	}}
	c.clamp()
	return c
}

// cursorKey is the key of the cursor's row.
func cursorKey(t *testing.T, c *CrossModel) string {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	if c.cursor < 0 || c.cursor >= len(items) {
		t.Fatalf("cursor %d of %d rows", c.cursor, len(items))
	}
	return items[c.cursor].key()
}

func TestCrossSectionsHeadingsAndFirstCursor(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	s := crossScreen(c)
	for _, want := range []string{"▾ 自分の変更 2", "▾ リポジトリの状態 1", "▾ ほかの人の PR", "▾ あなたに依頼 1", "▾ チームに依頼 1", "▸ 指定なし・見るだけ 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// The folded section's rows are not shown.
	if strings.Contains(s, "No ask") {
		t.Errorf("a row of the folded section shows:\n%s", s)
	}
	// On opening, the cursor is on the first change, not on the heading.
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Fatalf("cursor on %q at first", k)
	}
	// k stops on the heading; home goes back to the first change.
	crossPress(c, "k")
	if k := cursorKey(t, c); k != sectionKey(secChanges) {
		t.Fatalf("k: cursor on %q, want the heading", k)
	}
	crossPress(c, "end", "home")
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Fatalf("home: cursor on %q", k)
	}
	// The heading's row is drawn with the cursor.
	crossPress(c, "k")
	if !strings.Contains(crossScreen(c), "▶▾ 自分の変更 2") {
		t.Errorf("no cursor on the heading:\n%s", crossScreen(c))
	}
}

func TestCrossSectionsFoldKeys(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	// z on a row folds its section and puts the cursor on the heading.
	crossPress(c, "z")
	if k := cursorKey(t, c); k != sectionKey(secChanges) {
		t.Fatalf("z: cursor on %q", k)
	}
	if s := crossScreen(c); !strings.Contains(s, "▸ 自分の変更 2") || strings.Contains(s, "feat/login") {
		t.Fatalf("z did not fold:\n%s", s)
	}
	// enter on the heading opens it again, the cursor stays.
	crossPress(c, "enter")
	if s := crossScreen(c); !strings.Contains(s, "▾ 自分の変更 2") || !strings.Contains(s, "feat/login") {
		t.Fatalf("enter did not open:\n%s", s)
	}
	if k := cursorKey(t, c); k != sectionKey(secChanges) {
		t.Fatalf("enter: cursor on %q", k)
	}
	// z on a heading folds it; z again opens it.
	crossPress(c, "z")
	if !c.folded[secChanges] {
		t.Fatal("z on the heading did not fold")
	}
	crossPress(c, "z")
	if c.folded[secChanges] {
		t.Fatal("z on the folded heading did not open")
	}
	// A row in a kid section: z folds the innermost kid only.
	crossPress(c, "end")
	if k := cursorKey(t, c); k != "o\x00api\x0077" {
		t.Fatalf("end: cursor on %q", k)
	}
	crossPress(c, "z")
	if !c.folded[secTeamUnknown] || c.folded[secTeam] || c.folded[secOthers] {
		t.Fatalf("z on a team row folded %v", c.folded)
	}
	if k := cursorKey(t, c); k != sectionKey(secTeamUnknown) {
		t.Fatalf("z on a team row: cursor on %q", k)
	}
	// Z with sections open folds all; the hidden heading gives way to the top one.
	crossPress(c, "Z")
	for _, id := range []string{secChanges, secRepos, secOthers, secDirect, secTeam, secTeamUnknown, secNone} {
		if !c.folded[id] {
			t.Errorf("Z: %s open", id)
		}
	}
	if k := cursorKey(t, c); k != sectionKey(secOthers) {
		t.Fatalf("Z: cursor on %q, want the others' heading", k)
	}
	// Z with all folded opens all, the kids too.
	crossPress(c, "Z")
	for id, f := range c.folded {
		if f {
			t.Errorf("Z again: %s folded", id)
		}
	}
	if s := crossScreen(c); !strings.Contains(s, "No ask") {
		t.Errorf("Z did not open the kids:\n%s", s)
	}
	// x on a heading is refused, nothing asked.
	crossPress(c, "home", "k", "x")
	if c.confirm != nil || !strings.Contains(c.status, "リポジトリの行で押してください") {
		t.Fatalf("x on a heading: confirm %v status %q", c.confirm, c.status)
	}
}

// What is folded stays in the model; a new one starts from the first state.
func TestCrossSectionsFoldedStateIsTheModels(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "z")
	c.clamp() // read again
	if !c.folded[secChanges] {
		t.Fatal("reading again opened the section")
	}
	c2 := sectionsModel(CrossOptions{})
	if c2.folded[secChanges] || !c2.folded[secNone] {
		t.Fatalf("a new view: %v", c2.folded)
	}
}

// The rows read again: the cursor stays on its row, even when rows come above it.
func TestCrossSectionsCursorKeptOnReading(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "j")
	if k := cursorKey(t, c); k != "c\x00api\x00c2" {
		t.Fatalf("j: %q", k)
	}
	cr := c.repos["infra"]
	cr.Rows = []readmodel.CrossRow{{Repo: "infra", ChangeID: "c9", Head: "x", Base: "main", Turn: "user", State: "open", Updated: c.opt.Now().Add(time.Minute)}}
	c.repos["infra"] = cr
	c.clamp()
	if k := cursorKey(t, c); k != "c\x00api\x00c2" {
		t.Fatalf("after reading: %q", k)
	}
}

func TestCrossSectionsFitTheScreen(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "Z", "Z")
	lines := strings.Split(c.View().Content, "\n")
	if len(lines) != 24 {
		t.Fatalf("%d lines, want 24", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Fatalf("a line of width %d: %q", w, ansi.Strip(l))
		}
	}
	if !strings.Contains(crossScreen(c), "z・Z 畳む") {
		t.Errorf("no keys:\n%s", crossScreen(c))
	}
	crossPress(c, "?")
	if !strings.Contains(crossScreen(c), "見出しで enter・z その段を畳む・開く") {
		t.Errorf("no fold keys in the help:\n%s", crossScreen(c))
	}
}

// Z before the others' pull requests are read opens the sections not shown yet too: no
// section stays folded once they are read.
func TestCrossSectionsZOpensSectionsNotShownYet(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	others := c.others
	c.others = nil
	c.clamp()
	crossPress(c, "Z") // all folded
	crossPress(c, "Z") // all open
	c.others = others
	c.clamp()
	for id, f := range c.folded {
		if f {
			t.Errorf("%s folded after Z Z", id)
		}
	}
	if !strings.Contains(crossScreen(c), "No ask") {
		t.Errorf("the no-ask section is folded:\n%s", crossScreen(c))
	}
}

// A repositories' section of notes only (the repositories have changes) shows no count.
func TestCrossSectionsNotesOnlyHaveNoCount(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	sec := &crossSection{id: secRepos}
	sec.add("  api  取り込めません", nil)
	sec.count = sec.rows()
	var lines []string
	c.putSections([]*crossSection{sec}, nil, func(s string, _ *crossItem) { lines = append(lines, s) })
	if len(lines) != 2 || lines[0] != " ▾ リポジトリの状態" {
		t.Fatalf("lines = %q", lines)
	}
	// The planned section with no branches: no "0" either.
	c.reg.Worktrees = ".worktrees"
	c.planned = &readmodel.StatusPlanned{State: readmodel.PlannedOK}
	s := crossScreen(c)
	if !strings.Contains(s, "▾ PR 予定\n") || !strings.Contains(s, "PR 予定のブランチはありません") {
		t.Fatalf("the planned section:\n%s", s)
	}
}

func TestCrossSectionsEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	c := sectionsModel(CrossOptions{Lang: i18n.En})
	s := crossScreen(c)
	for _, want := range []string{"▾ My changes 2", "▸ No one asked 1", "z/Z fold"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}
