package tui

import (
	"slices"

	"github.com/amasok/yugao/internal/termsafe"
)

// The notes of the dashboard's section of your pull requests (#199): why some of them are
// not shown (mineRows' notes: the ones not confirmed, those from a fork, a search that
// failed) and why the last syncs did not write a repository's changes (app.Cross's
// SyncNotes). Their texts are the ones status prints (readmodel's and app's pairs), made
// safe where they were made (termsafe.Text); each goes on one line cut to the width.

// dashNote is one note: the repository's registration key ("" when of none) and its text.
type dashNote struct {
	key, repo string
	text      termsafe.Text
}

// dashMineNotes are the notes of the section of your pull requests, of the repositories its
// filter keeps (every one without a repository's filter), the mine notes first.
func (c *CrossModel) dashMineNotes() []dashNote {
	var out []dashNote
	_, notes, _ := c.mineRows()
	for _, n := range notes {
		out = append(out, dashNote{key: n.RepoKey(), repo: n.Repo, text: n.Text})
	}
	if c.opt.Cross != nil {
		for _, n := range c.opt.Cross.SyncNotes() {
			out = append(out, dashNote{key: n.RepoKey(), repo: n.Repo, text: n.Text})
		}
	}
	if c.dash == nil {
		return out
	}
	if keep := c.dash.filters[c.dash.sec].repos; len(keep) > 0 {
		out = slices.DeleteFunc(out, func(n dashNote) bool { return n.key != "" && !slices.Contains(keep, n.key) })
	}
	return out
}

// dashNoteLines are notes, one line each cut to w cells, at most most lines (renderDash
// leaves the rows half of the table's); the repository's name goes first unless one
// repository is shown (it is in the heading).
func (c *CrossModel) dashNoteLines(notes []dashNote, w, most int) []string {
	var out []string
	one := c.dash != nil && c.dash.oneRepo() != ""
	for _, n := range notes {
		if len(out) >= most {
			break
		}
		s := "  "
		if !one && (n.key != "" || n.repo != "") {
			s += oneLine(c.repoLabel(n.key, n.repo)) + "  "
		}
		s += oneLine(n.text)
		out = append(out, stDim.Render(cut(s, w)))
	}
	return out
}
