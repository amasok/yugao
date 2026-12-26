package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The two screens of B on the user's own change (#419, openspec/changes/archive/2026-12-26-send-all
// design-link.md 5.2, 5.3): the open pull requests of its head, one of them linked with y
// (linkPickView), and the pull request it was linked to without asking, taken off with u
// (linkedView). An agent's proposal has its own screen (link.go).

type (
	// findLinkMsg is what FindLink read, asked for at at.
	findLinkMsg struct {
		err error
		at  *asked
		late.Reply[lateSpot, app.LinkChoices]
	}
	// linkedPRMsg is what AutoLinkedPR read, asked for at at.
	linkedPRMsg struct {
		err error
		at  *asked
		late.Reply[lateSpot, app.LinkedPRScreen]
	}
)

// linkKey is B on the overview.
func (m *Model) linkKey() tea.Cmd {
	ov := m.ov
	published := ov.State == string(review.StatePublished)
	switch {
	case m.opt.Sync == nil:
		return nil
	case m.linkProposed():
		// An agent's proposal waits: B is its confirmation screen (link_pr), not the
		// search of the head's pull requests (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1.1).
		return m.prepareLink()
	case published && ov.AutoLinked != nil && (ov.GH == nil || !ov.GH.LinkUnverified):
		return m.openLinked()
	case ov.State != string(review.StateOpen) && !(published && ov.GH != nil && ov.GH.LinkUnverified):
		m.setStatus(tGhLinkOnly.In(m.lang))
		return nil
	}
	return m.findLink()
}

// findLink reads the open pull requests of the open change's head.
func (m *Model) findLink() tea.Cmd {
	m.setStatus(tGhSearching.In(m.lang))
	id, sy, spot, ctx := m.ov.ID, m.opt.Sync, m.spot(), m.ctx
	at := askedFor[*linkPickView](m)
	return func() tea.Msg {
		got, err := sy.FindLink(ctx, me, id)
		return findLinkMsg{err: err, at: at, Reply: late.Of(spot, got)}
	}
}

func (m *Model) gotFindLink(msg findLinkMsg) tea.Cmd {
	return askRead(m, msg.err, msg.Reply, func(got app.LinkChoices) tea.Cmd {
		return m.openLate(msg.at, func(at *asked) tea.Cmd {
			m.status = ""
			v := &linkPickView{got: got}
			m.pushView(v)
			m.opened(at, v)
			return nil
		})
	})
}

// linkPickView is the choice of the pull request to link (a view, view.go).
type linkPickView struct {
	got app.LinkChoices
	cur int
	off int
}

func (v *linkPickView) at() (app.LinkChoice, bool) {
	if v.cur < 0 || v.cur >= len(v.got.Choices) {
		return app.LinkChoice{}, false
	}
	return v.got.Choices[v.cur], true
}

func (v *linkPickView) title(m *Model) string {
	name := ""
	if m.ov != nil {
		name = oneLine(m.ov.Title)
	}
	return tLinkPickTitle.F(m.lang, termsafe.Visible(v.got.Repo), name)
}

func (v *linkPickView) keys(m *Model) string {
	var out []string
	if ch, ok := v.at(); ok && ch.Blocked == "" {
		out = append(out, tLinkPickYes.F(m.lang, ch.Candidate.PR.Number))
	}
	if len(v.got.Choices) > 1 {
		out = append(out, tLinkPickChoose.In(m.lang))
	}
	out = append(out, tLinkPickOpen.In(m.lang))
	if canSetBase(m.ov) {
		out = append(out, tLinkPickSetBase.In(m.lang))
	}
	return strings.Join(append(out, tKeyCancel.In(m.lang)), "  ")
}

func (*linkPickView) help(m *Model) []string { return helpOf(m, tLinkPickHelp) }

func (v *linkPickView) lines(m *Model, w, room int) []string {
	l := m.lang
	warn := func(s string) []string {
		out := wrap(s, " ", w)
		for i := range out {
			out[i] = stWarn.Render(out[i])
		}
		return out
	}
	var out []string
	switch {
	case v.got.Published:
		out = append(warn(tLinkPickUnsigned.In(l)), "")
	case len(v.got.Why) > 0:
		out = append(wrap(tLinkPickWhy.F(l, missWords(l, v.got.Why)), " ", w), "")
	}
	first, last := 0, 0
	for i, ch := range v.got.Choices {
		mark := "  "
		if i == v.cur {
			mark, first = gl().Bar+" ", len(out)
		}
		pr := ch.Candidate.PR
		by := termsafe.VisibleText(pr.AuthorLogin).String()
		if pr.ByViewer {
			by = tLinkPickYou.In(l)
		}
		branch := termsafe.Visible(pr.Head) + own(" → ") + termsafe.Visible(pr.Base)
		num := "#" + itoa(pr.Number) + "  "
		tail := "  " + branch + "  " + by
		head := mark + num + oneLine(termsafe.TextOf(review.CutLinkTitle(pr.Title)))
		if cellWidth(head)+cellWidth(tail) <= w {
			head += tail
			tail = ""
		}
		head = cut(head, w)
		if i == v.cur {
			head = stHeader.Render(head)
		}
		out = append(out, head)
		if tail != "" {
			out = append(out, wrap(strings.TrimSpace(tail), "    ", w)...)
		}
		out = append(out, v.notes(m, ch, w)...)
		if i == v.cur {
			last = len(out)
		}
	}
	if !v.got.Complete {
		out = append(append(out, ""), warn(tLinkPickUnread.In(l))...)
	}
	out = append(append(out, ""), wrap(tLinkPickAfter.In(l), " ", w)...)
	v.off = scrollSpan(v.off, first, last, room, len(out))
	return scrolled(out, &v.off, room)
}

// wrapAfter is head and text after it in lines of at most w cells, those after the first
// under the text.
func wrapAfter(head, text string, w int) []string {
	pad := strings.Repeat(" ", cellWidth(head))
	out := wrap(text, pad, w)
	out[0] = head + strings.TrimPrefix(out[0], pad)
	return out
}

// notes are the lines under choice ch: why it cannot be linked, and what the user is to
// know before linking it.
func (v *linkPickView) notes(m *Model, ch app.LinkChoice, w int) []string {
	l := m.lang
	var out []string
	add := func(mark, s string, warn bool) {
		for _, x := range wrapAfter("      "+mark+" ", s, w) {
			if warn {
				x = stWarn.Render(x)
			}
			out = append(out, x)
		}
	}
	switch {
	case ch.Blocked == review.MissBase && canSetBase(m.ov):
		add(gl().Dot, tLinkPickBase.F(l, termsafe.Visible(v.got.Base)), false)
	case ch.Blocked == review.MissBase:
		add(gl().Dot, tLinkPickBaseNo.F(l, termsafe.Visible(v.got.Base)), false)
	case ch.Blocked != "":
		add(gl().Dot, tLinkPickBlocked.F(l, ch.Blocked.In(l)), false)
	}
	if ch.CommitDiffers {
		add("⚠", differWords(l, ch, v.got.LocalOID), true)
	}
	if ch.Undone {
		add(gl().Dot, tLinkPickUndone.In(l), false)
	}
	if ch.Proposed {
		add(gl().Agent, tLinkPickProposed.In(l), false)
	}
	return out
}

// differWords says how the commit here and GitHub's differ, by how many when it is known.
func differWords(l i18n.Lang, ch app.LinkChoice, local string) string {
	here, there := shortOID(local), shortOID(ch.HeadOID)
	switch {
	case !ch.Counted || ch.Ahead == 0 && ch.Behind == 0:
		return tLinkPickDiffer.F(l, here, there)
	case ch.Ahead == 0:
		return tLinkPickBehind.N(l, ch.Behind, ch.Behind, here, there)
	case ch.Behind == 0:
		return tLinkPickAhead.N(l, ch.Ahead, ch.Ahead, here, there)
	}
	return tLinkPickApart.F(l, ch.Ahead, ch.Behind, here, there)
}

func (v *linkPickView) key(m *Model, s string) tea.Cmd {
	if m.confirmHeld(s, "y") {
		return nil
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		v.cur = max(min(v.cur+1, len(v.got.Choices)-1), 0)
		return nil
	case "k", "up":
		v.cur = max(v.cur-1, 0)
		return nil
	case "b":
		if !canSetBase(m.ov) {
			m.setStatus(tBaseNothing.In(m.lang))
			return nil
		}
		m.pop()
		return m.openSetBase()
	}
	ch, ok := v.at()
	if !ok {
		return nil
	}
	switch s {
	case "o":
		return m.openPull(v.got.Repo, ch.Candidate.PR.Number)
	case "y":
		if ch.Blocked != "" {
			m.status, m.isErr = tLinkPickBlocked.F(m.lang, ch.Blocked.In(m.lang)), true
			return nil
		}
		m.pop()
		m.setStatus(tLinkReading.In(m.lang))
		cand, sy, ctx := ch.Candidate, m.opt.Sync, m.ctx
		return m.track(func() tea.Msg {
			res, err := sy.LinkPR(ctx, me, cand)
			return syncMsg{id: string(cand.ChangeID), res: res, err: err, manual: true}
		})
	}
	return nil
}

// openPull opens pull request number of repo in the browser.
func (m *Model) openPull(repo string, number int) tea.Cmd {
	owner, name, _ := strings.Cut(repo, "/")
	u := review.PullURL(owner, name, number)
	if !validPRURL(u, repo, number) {
		m.setErr(i18n.Errorf(tBadPRURL, termsafe.Visible(u)))
		return nil
	}
	open, opened := m.opt.OpenURL, tOpenedBrowser.In(m.lang)
	return func() tea.Msg {
		if err := open(u); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{status: opened}
	}
}

// openLinked reads the pull request the open change was linked to without asking.
func (m *Model) openLinked() tea.Cmd {
	id, sy, spot, ctx := m.ov.ID, m.opt.Sync, m.spot(), m.ctx
	at := askedFor[*linkedView](m)
	return func() tea.Msg {
		scr, err := sy.AutoLinkedPR(ctx, me, id)
		return linkedPRMsg{err: err, at: at, Reply: late.Of(spot, scr)}
	}
}

func (m *Model) gotLinkedPR(msg linkedPRMsg) tea.Cmd {
	return askRead(m, msg.err, msg.Reply, func(scr app.LinkedPRScreen) tea.Cmd {
		return m.openLate(msg.at, func(at *asked) tea.Cmd {
			v := &linkedView{scr: scr}
			m.pushView(v)
			m.opened(at, v)
			return nil
		})
	})
}

// linkedView is the pull request the change was linked to without asking (a view, view.go).
type linkedView struct {
	scr app.LinkedPRScreen
	off int
}

func (v *linkedView) title(m *Model) string { return tLinkedTitle.F(m.lang, v.scr.Number) }

func (v *linkedView) keys(m *Model) string {
	if v.scr.Blocked != nil {
		return ""
	}
	return tLinkedKeys.In(m.lang)
}

func (*linkedView) help(m *Model) []string { return helpOf(m, tLinkedHelp) }

func (v *linkedView) lines(m *Model, w, room int) []string {
	l, s := m.lang, v.scr
	label := func(k, text string) []string { return wrapAfter(" "+fit(k, 12)+" ", text, w) }
	out := label("PR", tLinkPR.F(l, s.Number, oneLine(s.Title)))
	author := oneLine(s.Author)
	if author == "" {
		author = tLinkUnknown.In(l)
	}
	out = append(out, label(tLinkAuthor.In(l), author)...)
	out = append(out, label(tLinkBranch.In(l), oneLine(s.Head)+own(" → ")+oneLine(s.Base))...)
	out = append(out, label(tLinkedAt.In(l), s.LinkedAt.Local().Format("2006-01-02 15:04"))...)
	out = append(out, label(tLinkedWhy.In(l), tLinkedSame.F(l, shortOID(s.HeadOID)))...)
	if s.ProposedBy != "" {
		out = append(out, label(tLinkProposal.In(l), tLinkedFrom.F(l, oneLine(s.ProposedBy)))...)
	}
	out = append(out, "")
	if s.Blocked != nil {
		out = append(out, wrap(i18n.Message(l, s.Blocked), " ", w)...)
	} else {
		out = append(out, wrap(tLinkedOff.In(l), " ", w)...)
	}
	return scrolled(out, &v.off, room)
}

func (v *linkedView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "esc", "q":
		m.pop()
	case "j", "down":
		v.off++
	case "k", "up":
		v.off = max(v.off-1, 0)
	case "u":
		return v.off1(m)
	}
	return nil
}

// off1 is u: the pull request taken off, asked first when something is discarded.
func (v *linkedView) off1(m *Model) tea.Cmd {
	if v.scr.Blocked != nil {
		m.setErr(v.scr.Blocked)
		return nil
	}
	if v.scr.Discards.Any() {
		m.ask(tLinkedAsk.F(m.lang, discardWords(m.lang, v.scr.Discards)), func() tea.Cmd { return v.unlink(m) })
		return nil
	}
	return v.unlink(m)
}

func (v *linkedView) unlink(m *Model) tea.Cmd {
	scr, sy, l := v.scr, m.opt.Sync, m.lang
	m.drop(v) // (u again does nothing: what it shows is over either way)
	return m.write(tLinkedDone.F(l, scr.Number), func(ctx context.Context) error {
		err := sy.UnlinkPR(ctx, me, scr)
		if errors.Is(err, app.ErrChanged) {
			return errors.New(tLinkedChanged.In(l))
		}
		return err
	}, nil)
}

// discardWords are the kinds and numbers of what taking a pull request off discards.
func discardWords(l i18n.Lang, n review.UnlinkCounts) string {
	var out []string
	add := func(t i18n.Text, n int) {
		if n > 0 {
			out = append(out, t.N(l, n, n))
		}
	}
	add(tLinkedReplies, n.Replies)
	if n.Edits > 0 {
		out = append(out, tLinkedEdit.In(l))
	}
	add(tLinkedArts, n.Artifacts)
	add(tLinkedRevs, n.Reviewers)
	add(tLinkedGroup, n.Group)
	return strings.Join(out, tLinkedAnd.In(l))
}
