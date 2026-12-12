package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the sections of the cross-repo view (openspec/changes/archive/2026-12-10-cross-organize
// design.md 1 章).

// A folded section stays folded after going into a repository and coming back.
func TestCrossSectionsAttackFoldedSurvivesEnterAndBack(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "end") // the web row (no data), in "repos"
	if k := cursorKey(t, c); !strings.Contains(k, "web") {
		t.Fatalf("end: cursor on %q\n%s", k, crossScreen(c))
	}
	crossPress(c, "z")
	if !c.folded[secRepos] {
		t.Fatalf("z did not fold repos: %v", c.folded)
	}
	if k := cursorKey(t, c); k != sectionKey(secRepos) {
		t.Fatalf("z: cursor on %q", k)
	}
	crossPress(c, "k", "enter") // the change row: into its repository
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	crossPress(c, "esc", "esc")
	if c.inner != nil {
		t.Fatalf("did not come back:\n%s", crossScreen(c))
	}
	pump(c, c.loadReg(), 5*time.Second)
	if !c.folded[secRepos] || c.folded[secChanges] || !c.folded[secNone] {
		t.Fatalf("folded after coming back: %v", c.folded)
	}
	s := crossScreen(c)
	if !strings.Contains(s, "▸ リポジトリの状態") || strings.Contains(s, "▶ web") {
		t.Errorf("repos open after coming back:\n%s", s)
	}
	// And the other way: an opened-by-the-user state stays too.
	crossPress(c, "Z", "Z")
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in the second time:\n%s", crossScreen(c))
	}
	crossPress(c, "esc", "esc")
	pump(c, c.loadReg(), 5*time.Second)
	for id, f := range c.folded {
		// others/none, not shown before the others are read, opens with Z too.
		if f {
			t.Errorf("%s folded after Z Z and a visit", id)
		}
	}
}

// The cursor stays on its row while the view reads again: others, planned-free, a
// registration change, a peek.
func TestCrossSectionsAttackCursorKeptOnRereads(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "j")
	want := "c\x00api\x00c2"
	if k := cursorKey(t, c); k != want {
		t.Fatalf("j: %q", k)
	}
	check := func(what string) {
		t.Helper()
		if k := cursorKey(t, c); k != want {
			t.Fatalf("%s: cursor on %q, want %q", what, k, want)
		}
	}
	// A peek with a newer row above.
	now := c.opt.Now()
	_, _ = c.Update(peekMsg{gen: c.gen, name: "infra", stamp: "s1", repo: readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOK, ReadAt: now,
		Rows: []readmodel.CrossRow{{Repo: "infra", ChangeID: "n1", Head: "n", Base: "main", Turn: "user", State: "open", Updated: now.Add(time.Hour)}}}})
	check("peek")
	// Others read again, with PRs in the section above... and below.
	o := *c.others
	o.PRs = append([]readmodel.OtherPR{{Repo: "api", Number: 1, Title: "t", Author: "z", Ask: "direct", UpdatedAt: now}}, o.PRs...)
	_, _ = c.Update(othersMsg{gen: c.gen, others: o})
	check("others")
	// A cursor on a row of a folded-away section moves to the heading, kept there.
	crossPress(c, "z")
	hk := sectionKey(secChanges)
	if k := cursorKey(t, c); k != hk {
		t.Fatalf("z: %q", k)
	}
	_, _ = c.Update(peekMsg{gen: c.gen, name: "api", stamp: "s2", repo: c.repos["api"]})
	if k := cursorKey(t, c); k != hk {
		t.Fatalf("peek after fold: %q", k)
	}
	_, _ = c.Update(othersMsg{gen: c.gen, others: o})
	if k := cursorKey(t, c); k != hk {
		t.Fatalf("others after fold: %q", k)
	}
}

// While reading, before the user touches anything, the cursor is on the first row that is
// not a heading, whatever arrives and in whatever order.
func TestCrossSectionsAttackFirstCursorWhileLoading(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.repos = map[string]readmodel.CrossRepo{}
	c.others = nil
	c.picked, c.selKey = false, ""
	c.clamp()
	now := c.opt.Now()
	firstKey := func() string { return cursorKey(t, c) }
	// Only "repos" rows (reading...): the first row is a status row.
	if k := firstKey(); !strings.HasPrefix(k, "s\x00") && !strings.Contains(k, "api") {
		t.Fatalf("loading: cursor on %q\n%s", k, crossScreen(c))
	}
	if strings.HasPrefix(firstKey(), "h\x00") {
		t.Fatalf("on a heading while loading")
	}
	// A repository arrives with changes: they are a section above the repos.
	_, _ = c.Update(peekMsg{gen: c.gen, name: "api", stamp: "1", repo: readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, ReadAt: now,
		Rows: []readmodel.CrossRow{{Repo: "api", ChangeID: "c1", Head: "a", Base: "main", Turn: "user", State: "open", Updated: now}}}})
	if k := firstKey(); k != "c\x00api\x00c1" {
		t.Fatalf("after the first peek: %q\n%s", k, crossScreen(c))
	}
	// An older change arrives: sorted below, the cursor stays on the first row.
	_, _ = c.Update(peekMsg{gen: c.gen, name: "infra", stamp: "1", repo: readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOK, ReadAt: now,
		Rows: []readmodel.CrossRow{{Repo: "infra", ChangeID: "c0", Head: "b", Base: "main", Turn: "user", State: "open", Updated: now.Add(time.Hour)}}}})
	if k := firstKey(); strings.HasPrefix(k, "h\x00") {
		t.Fatalf("after the second peek: heading %q", k)
	}
	items, _ := c.layout(80)
	if firstRow(items) != c.cursor {
		t.Fatalf("cursor %d, first row %d", c.cursor, firstRow(items))
	}
	// Others arrive: still the first row.
	_, _ = c.Update(othersMsg{gen: c.gen, others: *sectionsModel(CrossOptions{}).others})
	items, _ = c.layout(80)
	if firstRow(items) != c.cursor {
		t.Fatalf("after others: cursor %d, first row %d", c.cursor, firstRow(items))
	}
}

// Z hides the cursor's row and the cursor goes to the outermost folded heading; z in a
// kid section folds only the kid.
func TestCrossSectionsAttackHiddenCursorGivesWay(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	// A row of direct.
	crossPress(c, "end", "k", "k", "k")
	if k := cursorKey(t, c); k != "o\x00api\x0052" {
		t.Fatalf("cursor on %q, want the direct row", k)
	}
	crossPress(c, "z")
	if !c.folded[secDirect] || c.folded[secOthers] || c.folded[secTeam] {
		t.Fatalf("z in direct: %v", c.folded)
	}
	if k := cursorKey(t, c); k != sectionKey(secDirect) {
		t.Fatalf("cursor on %q", k)
	}
	// z on the folded direct heading opens it.
	crossPress(c, "z")
	if c.folded[secDirect] {
		t.Fatal("z on the heading did not open")
	}
	// Folding the parent while on a kid's row: the cursor goes to the parent.
	crossPress(c, "j") // the direct row
	c.folded[secOthers] = true
	c.clamp()
	if k := cursorKey(t, c); k != sectionKey(secOthers) {
		t.Fatalf("parent folded: cursor on %q", k)
	}
	// Z with only some open still folds all.
	c.folded = map[string]bool{secNone: true, secOthers: true}
	crossPress(c, "Z")
	for _, id := range []string{secChanges, secRepos, secOthers, secDirect, secTeam, secNone} {
		if !c.folded[id] {
			t.Errorf("Z: %s open", id)
		}
	}
	// Z when everything is folded opens everything, the cursor stays on its heading.
	k := cursorKey(t, c)
	crossPress(c, "Z")
	if cursorKey(t, c) != k {
		t.Errorf("cursor moved on opening: %q -> %q", k, cursorKey(t, c))
	}
}

// Keys on a narrow screen, with no rows and with nothing read: no panic, no wrong state.
func TestCrossSectionsAttackNarrowAndEmpty(t *testing.T) {
	t.Parallel()
	keys := []string{"enter", "z", "Z", "x", "j", "k", "home", "end", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "G", "?", "esc", "enter"}
	sizes := [][2]int{{20, 6}, {1, 1}, {0, 0}, {20, 3}, {200, 2}}
	build := map[string]func() *CrossModel{
		"rows": func() *CrossModel { return sectionsModel(CrossOptions{}) },
		"nodata": func() *CrossModel {
			c := sectionsModel(CrossOptions{})
			c.repos = map[string]readmodel.CrossRepo{}
			c.others = nil
			c.clamp()
			return c
		},
		"noregs": func() *CrossModel {
			c := sectionsModel(CrossOptions{})
			c.reg.Repos = nil
			c.repos = map[string]readmodel.CrossRepo{}
			c.others = nil
			c.clamp()
			return c
		},
		"unloaded": func() *CrossModel { c := sectionsModel(CrossOptions{}); c.regOK = false; c.clamp(); return c },
		"folded": func() *CrossModel {
			c := sectionsModel(CrossOptions{})
			for _, id := range []string{secChanges, secRepos, secOthers} {
				c.folded[id] = true
			}
			c.clamp()
			return c
		},
	}
	for name, mk := range build {
		for _, sz := range sizes {
			c := mk()
			c.width, c.height = sz[0], sz[1]
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s %v: panic %v", name, sz, r)
					}
				}()
				c.clamp()
				_ = c.View()
				for _, k := range keys {
					_, cmd := c.Update(keyMsg(k))
					_ = cmd
					_ = c.View()
				}
				for _, k := range []string{"z", "Z", "enter", "x", "end", "z", "Z"} {
					crossPress(c, k)
					_ = c.View()
				}
			}()
		}
	}
}

// x, enter and z on a heading or with no rows never ask to unregister or go in.
func TestCrossSectionsAttackHeadingKeysDoNothingElse(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "k") // the changes heading
	crossPress(c, "x")
	if c.confirm != nil {
		t.Fatal("x on a heading asked")
	}
	crossPress(c, "enter")
	if c.inner != nil || c.opening != "" || c.waitIn != nil {
		t.Fatal("enter on a heading went into a repository")
	}
	// Heading of a section with a "more" row.
	crossPress(c, "Z")
	crossPress(c, "x", "enter")
	if c.confirm != nil || c.opening != "" {
		t.Fatal("x/enter on a folded heading acted on a repository")
	}
}

// Filtering does not change what is folded, and the filter's home puts the cursor on a row.
func TestCrossSectionsAttackFilterKeepsFolded(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "z") // folds changes
	crossPress(c, "/", "r", "a", "t", "e", "enter")
	if !c.folded[secChanges] || !c.folded[secNone] {
		t.Fatalf("filter changed folded: %v", c.folded)
	}
	items, _ := c.layout(80)
	if len(items) == 0 {
		t.Fatalf("no rows:\n%s", crossScreen(c))
	}
	if it := items[c.cursor]; it.kind == itemSection {
		// With a filter, the first non-heading row exists (the rate limiter); the cursor
		// must be on it after the filter is typed.
		t.Errorf("cursor on heading %q after filtering:\n%s", it.sec, crossScreen(c))
	}
	crossPress(c, "esc")
	if !c.folded[secChanges] {
		t.Fatalf("esc opened the section: %v", c.folded)
	}
}

// English: headings and keys, with the keys working the same.
func TestCrossSectionsAttackEnglishKeys(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	c := sectionsModel(CrossOptions{Lang: i18n.En})
	crossPress(c, "Z")
	s := crossScreen(c)
	if !strings.Contains(s, "▸ My changes") {
		t.Fatalf("no English heading:\n%s", s)
	}
	if strings.Contains(s, "自分の変更") || strings.Contains(s, "リポジトリの状態") {
		t.Fatalf("Japanese heading in English:\n%s", s)
	}
	crossPress(c, "x")
	if strings.Contains(c.status, "リポジトリの行") {
		t.Fatalf("Japanese status in English: %q", c.status)
	}
	if c.status == "" {
		t.Fatal("no status for x on a heading")
	}
	crossPress(c, "?")
	if h := crossScreen(c); strings.Contains(h, "畳む") || strings.Contains(h, "見出し") {
		t.Fatalf("Japanese help in English:\n%s", h)
	}
}

var _ = tea.Quit
