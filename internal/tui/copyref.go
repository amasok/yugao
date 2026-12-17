package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// y and Y copy the pull request the row or the review screen is of (openspec/changes/
// archive/2026-12-17-external-tools design-tui.md 3 章): y its owner/name#number, Y its URL on github.com.
// The string is made by yugao of the registration's owner/name (checked again here) and the
// number only, never of a title or a branch's name, and written to the terminal's clipboard
// as c of the overview does (tea.SetClipboard, OSC 52); it is shown in the footer too, for
// a terminal that does not take it.

var (
	tCopyDone  = i18n.New("写しました: %s  (端末が対応していればクリップボードに入ります)", "copied: %s  (to the clipboard, if the terminal takes it)")
	tCopyNoPR  = i18n.New("PR がありません", "there is no pull request")
	tCopyNoRef = i18n.New("PR のリポジトリ (owner/name) が分からないので写せません", "the pull request's repository (owner/name) is not known: nothing was copied")
)

// prRef is scope#number ("", false when scope is not an owner/name or number not one).
func prRef(scope string, number int) (string, bool) {
	if number <= 0 || !readmodel.ValidScope(scope) {
		return "", false
	}
	return scope + "#" + strconv.Itoa(number), true
}

// prURL is the pull request's URL on github.com ("", false as prRef).
func prURL(scope string, number int) (string, bool) {
	if number <= 0 || !readmodel.ValidScope(scope) {
		return "", false
	}
	return "https://github.com/" + scope + "/pull/" + strconv.Itoa(number), true
}

// copyPR is what y (url false) or Y (url true) does with the pull request number of the
// repository scope: the footer's text, and the clipboard's command (nil when nothing is
// copied).
func copyPR(l i18n.Lang, scope string, number int, url bool) (status string, cmd tea.Cmd) {
	if number <= 0 {
		return tCopyNoPR.In(l), nil
	}
	build := prRef
	if url {
		build = prURL
	}
	s, ok := build(scope, number)
	if !ok {
		return tCopyNoRef.In(l), nil
	}
	return tCopyDone.F(l, s), tea.SetClipboard(s)
}

// scopeOf is the GitHub owner/name of the repository of the registration's key ("" when
// it has none): its registration's, or, for the repository started in while it is not
// registered, its temporary entry's.
func (c *CrossModel) scopeOf(key string) string {
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key {
			return r.GitHub
		}
	}
	if c.opt.Here != nil && key == c.opt.Here.Key {
		return c.repos[key].GitHub
	}
	return ""
}

// dashCopy is y or Y on the dashboard's row r.
func (c *CrossModel) dashCopy(r readmodel.DashRow, url bool) tea.Cmd {
	status, cmd := copyPR(c.lang, c.scopeOf(r.Key), r.Number, url)
	c.setStatus(status)
	return cmd
}

// copyKey is y or Y on the review screen: the change's pull request, of the registration's
// owner/name the screen was opened for (Options.Scope) only, as the dashboard's rows: not
// of the store's, which may name another repository (a fork's remote).
func (m *Model) copyKey(url bool) tea.Cmd {
	if m.ov == nil {
		return nil
	}
	status, cmd := copyPR(m.lang, m.opt.Scope, m.ov.PRNumber, url)
	m.setStatus(status)
	return cmd
}
