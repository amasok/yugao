package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// notesCross is countCross with the syncs' notes given.
type notesCross struct {
	countCross
	notes []readmodel.CrossSyncNote
}

func (c *notesCross) SyncNotes() []readmodel.CrossSyncNote { return c.notes }

// dashNotesModel is dashModel at w x h with mine notes (2 pull requests from a fork in
// web) and a sync's note of api, on the section of your pull requests.
func dashNotesModel(t *testing.T, w, h int, syncText string) *CrossModel {
	t.Helper()
	c := dashModel(t, w, h)
	c.opt.Cross = &notesCross{notes: []readmodel.CrossSyncNote{
		{Key: "api", Repo: "api", ChangeID: "chg_pub000000000000000000001", Text: termsafe.TextOf(syncText), At: reposNow},
	}}
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me",
		Mine:     []readmodel.MinePR{{Key: "api", Repo: "api", Number: 9, Title: "First import", Head: "import", Base: "main", UpdatedAt: reposNow}},
		MineFork: map[string]int{"web": 2},
	}})
	rpress(c, "2")
	if c.dash.sec != readmodel.DashMine {
		t.Fatalf("2 did not open the section of your pull requests: %v", c.dash.sec)
	}
	return c
}

// #199: the section of your pull requests says why some are not shown, and why the syncs
// did not write, with the texts status prints.
func TestDashMineShowsNotes(t *testing.T) {
	t.Parallel()
	c := dashNotesModel(t, 120, 30, "取り込めませんでした: boom")
	s := crossScreen(c)
	for _, want := range []string{"fork からの PR 2 件は出していません", "取り込めませんでした: boom", "First import"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q not shown:\n%s", want, s)
		}
	}
	// Not on the other sections.
	rpress(c, "1")
	if s := crossScreen(c); strings.Contains(s, "fork からの PR") || strings.Contains(s, "取り込めませんでした") {
		t.Errorf("the notes are on another section:\n%s", s)
	}
}

// A note is one line cut to the width; the screen keeps its size.
func TestDashMineNotesCutToWidth(t *testing.T) {
	t.Parallel()
	long := "取り込めませんでした: " + strings.Repeat("とても長いわけ ", 40)
	c := dashNotesModel(t, 80, 24, long)
	raw := c.View().Content
	for i, l := range strings.Split(raw, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line %d is %d wide: %q", i, w, ansi.Strip(l))
		}
	}
	if n := strings.Count(raw, "\n") + 1; n > 24 {
		t.Errorf("%d lines", n)
	}
	s := crossScreen(c)
	if !strings.Contains(s, "取り込めませんでした: とても長いわけ") || !strings.Contains(s, "First import") {
		t.Errorf("the note or the row is not shown:\n%s", s)
	}
}

// A note's text is drawn as made safe: no escape of it reaches the screen.
func TestDashMineNotesEscaped(t *testing.T) {
	t.Parallel()
	c := dashNotesModel(t, 120, 30, "取り込めませんでした: evil\x1b]0;pwn\x07 reason")
	if raw := c.View().Content; strings.Contains(raw, "\x1b]0;") {
		t.Errorf("the note's escape reached the screen")
	}
}

// A repository's filter keeps its notes only.
func TestDashMineNotesFollowTheRepoFilter(t *testing.T) {
	t.Parallel()
	c := dashNotesModel(t, 120, 30, "取り込めませんでした: boom")
	c.dash.filters[c.dash.sec] = dashFilter{repos: []string{"api"}}
	s := crossScreen(c)
	if !strings.Contains(s, "取り込めませんでした: boom") {
		t.Errorf("api's note went:\n%s", s)
	}
	if strings.Contains(s, "fork からの PR") {
		t.Errorf("web's note is shown under api's filter:\n%s", s)
	}
}
