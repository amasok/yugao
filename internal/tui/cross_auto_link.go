package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// Linking the user's own changes to their pull requests without asking, from the dashboard
// (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 2 章): a change of no pull request whose
// branches are those of one of the viewer's open pull requests, as each reading of them
// says, is looked at by app.Sync.AutoLink, which alone decides. What cannot be read is not
// said: it is looked at again at a later reading.

const (
	// crossLinkGap is how soon a change is not looked at again, as app.Sync's own gap: its
	// Sync is made anew for each look.
	crossLinkGap = 5 * time.Minute
	// crossLinkMax is how many changes of a repository are looked at in one opening of its
	// store.
	crossLinkMax = 10
)

type (
	crossLinkMsg = late.Reply[crossTicket, crossLinked]
	crossLinked  struct {
		repo   string // the registration's key
		linked int
	}
	// crossLook is when a change was looked at, and at which reading of the pull requests.
	crossLook struct {
		at      time.Time
		reading time.Time
	}
)

// autoLinkMine looks at the changes the last reading of the viewer's pull requests has a
// candidate for, one repository at a time.
func (c *CrossModel) autoLinkMine() tea.Cmd {
	if c.opt.AutoLink == nil || c.linkBusy || c.others == nil || c.inner != nil || c.waitIn != nil || c.opening != "" ||
		c.auto != nil && c.auto.running {
		return nil
	}
	heads := map[string]map[[2]string]bool{}
	for _, p := range c.others.Mine {
		if p.Fork {
			continue
		}
		k := p.RepoKey()
		if heads[k] == nil {
			heads[k] = map[[2]string]bool{}
		}
		heads[k][[2]string{p.Head.String(), p.Base.String()}] = true
	}
	now := c.opt.Now()
	for _, r := range c.reg.Repos {
		key := r.RepoKey()
		cr, ok := c.repos[key]
		if !ok || cr.Status != readmodel.CrossOK || cr.Bare || r.GitHub == "" || heads[key] == nil || c.peeking[key] {
			continue
		}
		var ids []string
		for _, row := range cr.Rows {
			if len(ids) == crossLinkMax {
				break
			}
			if row.State != string(review.StateOpen) || row.PRNumber != 0 || !heads[key][[2]string{row.Head.String(), row.Base.String()}] {
				continue
			}
			k := key + "\x00" + row.ChangeID
			if was, ok := c.linkLooks[k]; ok && (was.reading.Equal(c.others.ReadAt) || now.Before(was.at.Add(crossLinkGap))) {
				continue
			}
			if c.linkLooks == nil {
				c.linkLooks = map[string]crossLook{}
			}
			c.linkLooks[k] = crossLook{at: now, reading: c.others.ReadAt}
			ids = append(ids, row.ChangeID)
		}
		if len(ids) == 0 {
			continue
		}
		c.linkBusy = true
		at, ctx, look := c.ticket(), c.bg, c.opt.AutoLink
		return func() tea.Msg {
			return late.Of(at, crossLinked{repo: key, linked: look(ctx, me, key, ids)})
		}
	}
	return nil
}

func (c *CrossModel) gotCrossLinked(msg crossLinkMsg) tea.Cmd {
	c.linkBusy = false
	if done, ok := msg.Take(c.slot()); ok && done.linked > 0 {
		c.setStatus(tAutoLinkedN.N(c.lang, done.linked, done.linked))
		c.enqueue(done.repo)
	}
	return c.next()
}
