package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// Going into one repository from the dashboard's rows and R's screen 1
// (openspec/changes/archive/2026-12-15-cross-repo-first design.md 3.2): by the state its
// store was last read in. The texts are in cross_repos_text.go.

// enterState is enter on a repository's state: as the store was last read (cr; nil while
// it is being read), its list opened, the store made, fetched or migrated after the user
// says yes, or why not (design.md 3.2).
func (c *CrossModel) enterState(key string, cr *readmodel.CrossRepo) tea.Cmd {
	name := c.repoLabel(key, "")
	if cr == nil {
		c.setStatus(name + " を読んでいます")
		return nil
	}
	switch cr.Status {
	case readmodel.CrossOK:
		return c.enter(enterReq{name: key})
	case readmodel.CrossMissing:
		// Once fetched, the confirmation of "no data" follows (design-tui.md 2 章).
		return c.enterMissing(key, &fetchFollow{})
	case readmodel.CrossNoData:
		if c.opt.Create != nil {
			c.askNoData(key, name)
			return nil
		}
		c.setStatus(name + " にはまだ yugao のレビューがありません (エージェントが yugao review start で始めます)")
	case readmodel.CrossNewer:
		c.status, c.isErr = name+" は新しい yugao のデータです。新しい yugao で開いてください", true
	case readmodel.CrossOlder:
		return c.migPeek(key)
	default:
		c.status, c.isErr = name+": "+cr.Reason.String(), true
	}
	return nil
}
