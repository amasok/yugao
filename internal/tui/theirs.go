package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// Other people's pull requests in the repository's screen (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md 3.1, 3.2): the list's O, starting one (fetched, never checked out),
// and the overview's F.

// othersPick is O's list of the others' open pull requests of this repository.
type othersPick struct {
	prs    []readmodel.OtherPR
	cursor int
	off    int // the first line shown of the list (#206)
}

type (
	othersReadMsg struct {
		err error
		late.Reply[lateSpot, readmodel.Others]
	}
	// theirsSettingsMsg is what the fetch would use of the repository's settings, read
	// before starting (number) or fetching (change) another person's pull request.
	theirsSettingsMsg struct {
		err error
		late.Reply[lateSpot, theirsSettings]
	}
	theirsSettings struct {
		number int
		change string
		label  string
		expect string
		shown  []string
		runs   []outbox.PushRun
	}
)

// readOthers is O: the others' open pull requests of this repository.
func (m *Model) readOthers() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(tTheirsReading.In(m.lang))
	sy, at := m.opt.Sync, m.spot()
	return func() tea.Msg {
		o, err := sy.Others(m.ctx)
		return othersReadMsg{err: err, Reply: late.Of(at, o)}
	}
}

func (msg othersReadMsg) apply(m *Model) tea.Cmd {
	return askRead(m, msg.err, msg.Reply, m.gotOthers)
}

func (m *Model) gotOthers(o readmodel.Others) tea.Cmd {
	m.status = ""
	if len(o.PRs) == 0 {
		m.setStatus(tTheirsNone.In(m.lang))
		return nil
	}
	m.others = &othersPick{prs: o.PRs}
	return nil
}

// othersKey handles O's list.
func (m *Model) othersKey(s string) tea.Cmd {
	p := m.others
	switch s {
	case "j", "down":
		p.cursor = min(p.cursor+1, len(p.prs)-1)
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
	case "enter":
		m.others = nil
		pr := p.prs[p.cursor]
		return m.askTheirs(pr.Number, theirsLabel(pr.Number, pr.Author, pr.Title))
	case "esc", "q":
		m.others = nil
		m.setStatus(tCancelled.In(m.lang))
	}
	return nil
}

func (m *Model) renderOthers() string {
	keys := tTheirsKeys.In(m.lang)
	// The pull requests in a panel titled with where they come from (#209).
	body := inPanel(tTheirsPanel.In(m.lang), max(m.width, 20), m.frameRoom(keys), true, func(w, room int) []string {
		// On a screen with room, a pull request takes 2 lines (#206): its number and title,
		// then dim its author and whom it asks.
		tall := tallRows(room)
		var items itemLines
		for _, pr := range m.others.prs {
			ask := ""
			switch pr.Ask {
			case "direct":
				ask = tTheirsAskDirect.In(m.lang)
			case "team":
				ask = tTheirsAskTeam.In(m.lang)
			}
			if tall {
				items.add(cut("   #"+itoa(pr.Number)+"  "+oneLine(pr.Title), w), metaLine("     ", w, oneLine(pr.Author), ask))
				continue
			}
			items.add(cut("   #"+itoa(pr.Number)+"  "+fit(pr.Title, max(w/2, 20))+"  "+fit(pr.Author, 16)+" "+ask, w))
		}
		return items.view(&m.others.off, m.others.cursor, room, w)
	})
	return m.frame(tTheirsTitle.In(m.lang), body, keys)
}

// theirsLines are the overview's lines of another person's pull request: its number,
// author and URL, and the mark that its title, body and code are its author's
// (design-theirs.md 3.1).
func (m *Model) theirsLines(w int) []string {
	ov, l := m.ov, m.lang
	author, who := "?", ""
	if p := ov.PR; p != nil && p.Author != nil {
		author = oneLine(p.Author.Login)
		switch {
		case p.Author.Bot:
			who = " (bot)"
		case p.Author.Insider:
			who = tTheirsInsider.In(l)
		default:
			who = tTheirsOutsider.In(l)
		}
	}
	out := []string{cut(tTheirsHead.F(l, gl().Other, ov.PRNumber, author, who), w)}
	if ov.PRURL != "" {
		out = append(out, cut("   ⟨"+oneLine(ov.PRURL)+"⟩", w))
	}
	out = append(out, stWarn.Render(cut(tTheirsExternal.In(l), w)))
	if p := ov.PR; p != nil {
		if p.HiddenHTML {
			out = append(out, stWarn.Render(cut(tTheirsHidden.In(l), w)))
		}
	}
	out = append(out, m.artifactsLine(w)...)
	out = append(out, m.newPushLine(w)...)
	if g := ov.GH; g != nil && g.Awaiting > 0 {
		// design-review.md 4.1: someone answered the threads the viewer started.
		out = append(out, stWarn.Render(cut(tTheirsAnswered.F(l, g.Awaiting), w)))
	}
	if ov.Suggested > 0 {
		// #318: the agent suggests withdrawing drafts accepted.
		for _, s := range wrap("⚠ "+app.SuggestedNote(l, ov.Suggested), " ", w) {
			out = append(out, stWarn.Render(s))
		}
	}
	if ov.Withdrawn > 0 {
		// #316: the agent withdrew drafts since the last review approved.
		for _, s := range wrap("⚠ "+app.WithdrawnNote(l, ov.Withdrawn), " ", w) {
			out = append(out, stWarn.Render(s))
		}
	}
	return out
}

// theirsLabel is "PR #34 (octocat: Fix parser)".
// author and title are termsafe.Texts, or strings of a preview not made Texts yet.
func theirsLabel[S ~string](number int, author, title S) string {
	a := shownVisible(author)
	if a == "" {
		a = "?"
	}
	return "PR #" + itoa(number) + " (" + a + ": " + shown(title) + ")"
}

// askTheirs asks before starting the review of pull request number (design-theirs.md
// 3.1): an open change of it is opened at once.
func (m *Model) askTheirs(number int, label string) tea.Cmd {
	for _, it := range m.board {
		if isTheirs(it) && it.PRNumber == number && it.State == "open" {
			return m.open(it.ID)
		}
	}
	m.ask(tTheirsStartAsk.F(m.lang, label), func() tea.Cmd {
		return m.startTheirs(number, label, "")
	})
	return nil
}

// startTheirs starts the review of pull request number: the repository's settings the
// fetch would use are read first, and asked about when there are some (2 の 3).
// expect: the owner/name the pull request was read of ("" when read of this repository).
func (m *Model) startTheirs(number int, label, expect string) tea.Cmd {
	if m.opt.Sync == nil {
		m.setErr(app.ErrNoTheirs)
		return nil
	}
	m.setStatus(tTheirsFetching.F(m.lang, label))
	sy, at, place := m.opt.Sync, m.spot(), m.startPlace()
	return m.track(func() tea.Msg {
		shown, runs, err := sy.TheirsSettings(m.ctx)
		if err == nil && len(shown) == 0 {
			c, _, err := sy.StartTheirsOf(m.ctx, me, m.opt.Lane, number, expect, nil)
			return startedOf(place, c, err)
		}
		return theirsSettingsMsg{err: err, Reply: late.Of(at, theirsSettings{number: number, label: label, expect: expect, shown: shown, runs: runs})}
	})
}

// fetchTheirs is the overview's F on another person's pull request: its new head fetched,
// with the repository's settings asked about when there are some.
func (m *Model) fetchTheirs(id string) tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(tTheirsFetchPush.In(m.lang))
	sy, at := m.opt.Sync, m.spot()
	return m.track(func() tea.Msg {
		shown, runs, err := sy.TheirsSettings(m.ctx)
		if err == nil && len(shown) == 0 {
			res, err := sy.FetchTheirs(m.ctx, me, id, nil)
			return syncMsg{id: id, res: res, err: err, manual: true}
		}
		return theirsSettingsMsg{err: err, Reply: late.Of(at, theirsSettings{change: id, shown: shown, runs: runs})}
	})
}

func (msg theirsSettingsMsg) apply(m *Model) tea.Cmd {
	return askRead(m, msg.err, msg.Reply, m.gotTheirsSettings)
}

// gotTheirsSettings asks about the repository's settings, then starts or fetches with
// them (the confirmation is for this once only).
func (m *Model) gotTheirsSettings(ts theirsSettings) tea.Cmd {
	m.status = ""
	sy := m.opt.Sync
	confirm := &app.TheirsConfirm{Runs: ts.runs}
	text := tTheirsSettings.F(m.lang, strings.Join(ts.shown, tTheirsListSep.In(m.lang)))
	m.ask(text, func() tea.Cmd {
		if ts.change != "" {
			id := ts.change
			return m.track(func() tea.Msg {
				res, err := sy.FetchTheirs(m.ctx, me, id, confirm)
				return syncMsg{id: id, res: res, err: err, manual: true}
			})
		}
		n, expect, at := ts.number, ts.expect, m.startPlace()
		return m.track(func() tea.Msg {
			c, _, err := sy.StartTheirsOf(m.ctx, me, m.opt.Lane, n, expect, confirm)
			return startedOf(at, c, err)
		})
	})
	return nil
}
