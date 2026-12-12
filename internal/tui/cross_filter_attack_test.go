package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the cross-repo view's filters (openspec/changes/archive/2026-12-10-cross-organize/design.md 1.2,
// 1.3, 2).

func headerLine(c *CrossModel) string {
	return strings.SplitN(crossScreen(c), "\n", 2)[0]
}

// The counts at the top right are of everything, whatever the filters.
func TestCrossFilterAttackHeaderCountsUnfiltered(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.others.Viewer = "kai"
	before := headerLine(c)
	if !strings.Contains(before, "あなたに依頼 1") {
		t.Fatalf("header %q", before)
	}
	typeFilter(c, "zzz")
	if h := headerLine(c); h != before {
		t.Errorf("text filter changed the header:\n%q\n%q", before, h)
	}
	crossPress(c, "esc")
	moveTo(t, c, "s\x00infra")
	crossPress(c, "r")
	if h := headerLine(c); h != before {
		t.Errorf("r changed the header:\n%q\n%q", before, h)
	}
}

// A folded section still shows the count of the matches.
func TestCrossFilterAttackFoldedCounts(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "z") // folds the changes
	typeFilter(c, "login")
	s := crossScreen(c)
	if !strings.Contains(s, "▸ 自分の変更 1 / 2") {
		t.Errorf("folded count:\n%s", s)
	}
	if strings.Contains(s, "feat/login") {
		t.Errorf("a folded section shows its rows:\n%s", s)
	}
	// Sections with no match are gone, even the folded one of no-ask.
	if strings.Contains(s, "指定なし") || strings.Contains(s, "ほかの人の PR") {
		t.Errorf("sections without a match show:\n%s", s)
	}
}

// Cursor after r, u and esc is the first row, not a heading; G/end stay on the last row.
func TestCrossFilterAttackCursorAfterKeys(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "G")
	if k := cursorKey(t, c); k != "o\x00api\x0077" {
		t.Fatalf("G on %q", k)
	}
	crossPress(c, "u") // on bob's row: author bob
	if k := cursorKey(t, c); k != "o\x00api\x0077" {
		t.Errorf("u: cursor on %q", k)
	}
	crossPress(c, "u") // off
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Errorf("u off: cursor on %q", k)
	}
	crossPress(c, "G")
	crossPress(c, "r")
	crossPress(c, "G", "k", "k")
	crossPress(c, "esc")
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Errorf("esc: cursor on %q", k)
	}
	// With a filter, G goes to the last row that is not a heading.
	typeFilter(c, "a")
	crossPress(c, "G")
	items, _ := c.layout(80)
	if items[c.cursor].kind == itemSection || c.cursor != lastRow(items) {
		t.Errorf("G under a filter on %q", items[c.cursor].key())
	}
	crossPress(c, "end")
	if c.cursor != lastRow(items) {
		t.Errorf("end under a filter: %d", c.cursor)
	}
}

// esc while typing clears only the typed text; r/u stay.
func TestCrossFilterAttackEscWhileTyping(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "r") // on api's first change
	crossPress(c, "u")
	crossPress(c, "/", "x", "y", "esc")
	if c.filtering || c.filter != "" {
		t.Errorf("filtering %v filter %q", c.filtering, c.filter)
	}
	if c.fRepo != "api" || c.fAuthor != readmodel.AuthorMe {
		t.Errorf("esc while typing took off r/u: %q %q", c.fRepo, c.fAuthor)
	}
	if !strings.Contains(crossScreen(c), "絞り込み:") {
		t.Errorf("filter line gone:\n%s", crossScreen(c))
	}
	// And esc outside typing takes all of them off.
	crossPress(c, "esc")
	if c.fRepo != "" || c.fAuthor != "" {
		t.Errorf("esc left %q %q", c.fRepo, c.fAuthor)
	}
}

// While typing, the typed text is on the typing line, not repeated as a filter part.
func TestCrossFilterAttackTypingLine(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "/", "l", "o")
	s := crossScreen(c)
	if !strings.Contains(s, " / lo▏") || strings.Contains(s, `文字 "lo"`) {
		t.Errorf("typing:\n%s", s)
	}
}

// The others' section is hidden while filtering when it is loading, failed or not read;
// and shown again when the filter goes.
func TestCrossFilterAttackOthersStates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		set  func(c *CrossModel)
	}{
		{"not read", func(c *CrossModel) { c.others = nil }},
		{"reading", func(c *CrossModel) { c.others = nil; c.othBusy = true }},
		{"error", func(c *CrossModel) { c.others = nil; c.othErr = "429" }},
	} {
		c := sectionsModel(CrossOptions{})
		tc.set(c)
		typeFilter(c, "login")
		s := crossScreen(c)
		if strings.Contains(s, "ほかの人の PR") || strings.Contains(s, "GitHub から読めません") {
			t.Errorf("%s: the others' section shows:\n%s", tc.name, s)
		}
		if !strings.Contains(s, "▾ 自分の変更 1 / 2") {
			t.Errorf("%s: own changes:\n%s", tc.name, s)
		}
		crossPress(c, "esc")
		if !strings.Contains(crossScreen(c), "ほかの人の PR") {
			t.Errorf("%s: the section did not come back:\n%s", tc.name, crossScreen(c))
		}
	}
	// Read, but nothing matches: hidden; the team note and error lines go with it.
	c := sectionsModel(CrossOptions{})
	c.others.TeamNote = "チームを確かめられません"
	c.othErr = "boom"
	typeFilter(c, "zzz")
	s := crossScreen(c)
	if strings.Contains(s, "ほかの人の PR") || strings.Contains(s, "チームを確かめられません") || strings.Contains(s, "boom") {
		t.Errorf("others with no match:\n%s", s)
	}
	if !strings.Contains(s, "絞り込みに合う行はありません") {
		t.Errorf("no empty line:\n%s", s)
	}
}

// The planned section: shown with matching rows and "n / total"; hidden when the read is
// not done, failed, or nothing matches; no count with no rows and no filter.
func TestCrossFilterAttackPlanned(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.reg.Worktrees = ".worktrees"
	c.planned = &readmodel.StatusPlanned{State: readmodel.PlannedOK, Rows: []readmodel.PlannedRow{
		{Repo: "api", Branch: "add-cache", Worktree: ".worktrees/add-cache", Head: "add-cache"},
		{Repo: "infra", Branch: "tf-fix", Worktree: ".worktrees/tf-fix", Head: "tf-fix"},
	}}
	if s := crossScreen(c); !strings.Contains(s, "▾ PR 予定 2") {
		t.Fatalf("planned:\n%s", s)
	}
	typeFilter(c, "cache")
	s := crossScreen(c)
	if !strings.Contains(s, "▾ PR 予定 1 / 2") || strings.Contains(s, "tf-fix") {
		t.Errorf("text:\n%s", s)
	}
	crossPress(c, "esc")

	// An author other than me: no planned rows.
	moveTo(t, c, "o\x00api\x0052")
	crossPress(c, "u")
	if s := crossScreen(c); strings.Contains(s, "▾ PR 予定") {
		t.Errorf("alice's filter shows planned:\n%s", s)
	}
	crossPress(c, "esc")

	// My rows: planned rows show.
	crossPress(c, "u")
	if s := crossScreen(c); !strings.Contains(s, "▾ PR 予定 2 / 2") {
		t.Errorf("own:\n%s", s)
	}
	crossPress(c, "esc")

	// Repo filter by infra keeps its planned row only.
	moveTo(t, c, "s\x00infra")
	crossPress(c, "r")
	if s := crossScreen(c); !strings.Contains(s, "▾ PR 予定 1 / 2") || strings.Contains(s, "add-cache") {
		t.Errorf("repo:\n%s", s)
	}
	crossPress(c, "esc")

	// Reading, failed: hidden under a filter, shown without.
	for _, p := range []*readmodel.StatusPlanned{nil, {State: readmodel.PlannedUnavailable, Reason: "no place"}} {
		c.planned = p
		typeFilter(c, "login")
		if s := crossScreen(c); strings.Contains(s, "▾ PR 予定") || strings.Contains(s, "no place") {
			t.Errorf("planned %v shows under a filter:\n%s", p, s)
		}
		crossPress(c, "esc")
		if s := crossScreen(c); !strings.Contains(s, "▾ PR 予定") {
			t.Errorf("planned %v is gone with no filter:\n%s", p, s)
		}
	}
}

// The others' read notes of another repository do not show under a repository filter.
func TestCrossFilterAttackOthersNotesByRepo(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	c.others.Notes = []readmodel.RepoNote{{Repo: "infra", Text: "NOTE-INFRA"}, {Repo: "api", Text: "NOTE-API"}}
	if s := crossScreen(c); !strings.Contains(s, "NOTE-INFRA") {
		t.Fatalf("no note:\n%s", s)
	}
	crossPress(c, "r") // api
	s := crossScreen(c)
	if strings.Contains(s, "NOTE-INFRA") || !strings.Contains(s, "NOTE-API") {
		t.Errorf("notes under the api filter:\n%s", s)
	}
}

// A repository filter on a repo, with the text of the other repo: nothing, with the line.
func TestCrossFilterAttackRepoPlusOtherText(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	moveTo(t, c, "s\x00infra")
	crossPress(c, "r")
	typeFilter(c, "login")
	s := crossScreen(c)
	if !strings.Contains(s, "絞り込みに合う行はありません") || !strings.Contains(s, `文字 "login"`) {
		t.Errorf("repo infra + text login:\n%s", s)
	}
	// r still takes the repo filter off from the empty screen.
	crossPress(c, "r")
	if c.fRepo != "" {
		t.Errorf("r on an empty screen kept the filter")
	}
}

// A registration that gone while the repo filter is on and the cursor is on its row.
func TestCrossFilterAttackRepoGoneKeepsOthers(t *testing.T) {
	t.Parallel()
	c := sectionsModel(CrossOptions{})
	crossPress(c, "r") // api
	typeFilter(c, "rate")
	c.fAuthor = "alice"
	// A reload that keeps api: the filters stay.
	c.Update(regMsg{gen: c.gen, reg: c.reg})
	if c.fRepo != "api" || c.fAuthor != "alice" || c.filter != "rate" {
		t.Errorf("a reload that kept api changed the filters: %q %q %q", c.fRepo, c.fAuthor, c.filter)
	}
}
