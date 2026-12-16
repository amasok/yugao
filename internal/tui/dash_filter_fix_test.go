package tui

import (
	"slices"
	"testing"
)

// gt and gT change the preview's tab without reading GitHub; g alone reads it once its
// wait is over, or at once when another key comes.
func TestDashGTDoesNotReadGitHub(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	c.dashKey("g")
	seq := c.dash.gSeq
	if cmd := c.dashKey("t"); cmd != nil {
		t.Errorf("gt returned a command (a reading of GitHub)")
	}
	if cmd := c.dashGDone(dashGMsg{seq: seq}); cmd != nil {
		t.Errorf("the wait after gt read GitHub")
	}
	if c.dash.tab == tabOverview {
		t.Errorf("gt did not change the tab")
	}
	c.dashKey("g")
	if cmd := c.dashGDone(dashGMsg{seq: c.dash.gSeq}); cmd == nil {
		t.Errorf("g alone did not read GitHub after its wait")
	}
	// (Another model: GitHub is read 60 seconds apart.)
	c = filterModel(t, reposOpts())
	c.dashKey("g")
	if cmd := c.dashKey("j"); cmd == nil {
		t.Errorf("g then j did not read GitHub")
	}
}

// Started in a repository not registered, / keeps its repo: word as the repository.
func TestDashSlashHereNotRegistered(t *testing.T) {
	t.Parallel()
	c := newHere(t, false).c
	word := c.repoWord(hereKeyAPI)
	f, bad := c.parseFilter("repo:" + word + " is:new")
	if len(bad) != 0 || !slices.Equal(f.repos, []string{hereKeyAPI}) {
		t.Errorf("repo:%s is:new = %+v bad %v", word, f, bad)
	}
	p := &dashPick{}
	found := false
	for _, o := range c.pickOpts(p, 0, nil) {
		found = found || o.val == hereKeyAPI
	}
	if !found {
		t.Errorf("the repository started in is not in f's column")
	}
}

// A bot's login is an author: can name.
func TestDashAuthorBot(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	if f, bad := c.parseFilter("author:dependabot[bot]"); len(bad) != 0 || !slices.Equal(f.authors, []string{"dependabot[bot]"}) {
		t.Errorf("author:dependabot[bot] = %+v bad %v", f, bad)
	}
}
