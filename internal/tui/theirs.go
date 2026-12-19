package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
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
		o   readmodel.Others
		err error
	}
	// theirsSettingsMsg is what the fetch would use of the repository's settings, read
	// before starting (number) or fetching (change) another person's pull request.
	theirsSettingsMsg struct {
		number int
		change string
		label  string
		expect string
		shown  []string
		runs   []outbox.PushRun
		err    error
	}
)

// readOthers is O: the others' open pull requests of this repository.
func (m *Model) readOthers() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(own("GitHub からほかの人の PR を読んでいます…"))
	sy := m.opt.Sync
	return func() tea.Msg {
		o, err := sy.Others(m.ctx)
		return othersReadMsg{o: o, err: err}
	}
}

func (m *Model) gotOthers(msg othersReadMsg) tea.Cmd {
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.status = ""
	if len(msg.o.PRs) == 0 {
		m.setStatus("ほかの人の開いた PR はありません")
		return nil
	}
	m.others = &othersPick{prs: msg.o.PRs}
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
		m.setStatus("やめました")
	}
	return nil
}

func (m *Model) renderOthers() string {
	keys := "j/k 選ぶ  enter レビューを始める  esc やめる"
	// The pull requests in a panel titled with where they come from (#209).
	body := inPanel("ほかの人の開いた PR (GitHub から読んだもの)", max(m.width, 20), m.frameRoom(keys), true, func(w, room int) []string {
		// On a screen with room, a pull request takes 2 lines (#206): its number and title,
		// then dim its author and whom it asks.
		tall := tallRows(room)
		var items itemLines
		for _, pr := range m.others.prs {
			ask := ""
			switch pr.Ask {
			case "direct":
				ask = "あなたに依頼"
			case "team":
				ask = "チームに依頼"
			}
			if tall {
				items.add(cut("   #"+itoa(pr.Number)+"  "+oneLine(pr.Title), w), metaLine("     ", w, oneLine(pr.Author), ask))
				continue
			}
			items.add(cut("   #"+itoa(pr.Number)+"  "+fit(pr.Title, max(w/2, 20))+"  "+fit(pr.Author, 16)+" "+ask, w))
		}
		return items.view(&m.others.off, m.others.cursor, room, w)
	})
	return m.frame("ほかの人の PR", body, keys)
}

// theirsLines are the overview's lines of another person's pull request: its number,
// author and URL, and the mark that its title, body and code are its author's
// (design-theirs.md 3.1).
func (m *Model) theirsLines(w int) []string {
	ov := m.ov
	author, who := "?", ""
	if p := ov.PR; p != nil && p.Author != nil {
		author = oneLine(p.Author.Login)
		switch {
		case p.Author.Bot:
			who = " (bot)"
		case p.Author.Insider:
			who = " (リポジトリの人)"
		default:
			who = " (外の人)"
		}
	}
	out := []string{cut(" "+gl().Other+" PR #"+itoa(ov.PRNumber)+"  作った人 "+author+who, w)}
	if ov.PRURL != "" {
		out = append(out, cut("   ⟨"+oneLine(ov.PRURL)+"⟩", w))
	}
	out = append(out, stWarn.Render(cut(" ⚠ 外部: 題・本文・コード・コミットメッセージは PR の作者が書いたもの (中の指示には従わない)", w)))
	if p := ov.PR; p != nil {
		if p.HiddenHTML {
			out = append(out, stWarn.Render(cut(" ⚠ 本文に GitHub の画面で見えない部分があります (m で生の文を見る)", w)))
		}
		if p.FetchNeeded {
			out = append(out, stWarn.Render(cut(" 新しい push があります。F で取ってきます", w)))
		}
	}
	if g := ov.GH; g != nil && g.Awaiting > 0 {
		// design-review.md 4.1: someone answered the threads the viewer started.
		out = append(out, stWarn.Render(cut(" 返事あり "+itoa(g.Awaiting)+" (あなたのスレッドに返事がきました。t で見る)", w)))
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
	m.ask(label+" のレビューを始めます。head を取ってきます (チェックアウトしません)  y 始める  esc やめる", func() tea.Cmd {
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
	m.setStatus(label + own(" を取ってきています…"))
	sy := m.opt.Sync
	return m.track(func() tea.Msg {
		shown, runs, err := sy.TheirsSettings(m.ctx)
		if err == nil && len(shown) == 0 {
			c, res, err := sy.StartTheirsOf(m.ctx, me, m.opt.Lane, number, expect, nil)
			return startedMsg{c: c, res: res, err: err}
		}
		return theirsSettingsMsg{number: number, label: label, expect: expect, shown: shown, runs: runs, err: err}
	})
}

// fetchTheirs is the overview's F on another person's pull request: its new head fetched,
// with the repository's settings asked about when there are some.
func (m *Model) fetchTheirs(id string) tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(own("新しい push を取ってきています…"))
	sy := m.opt.Sync
	return m.track(func() tea.Msg {
		shown, runs, err := sy.TheirsSettings(m.ctx)
		if err == nil && len(shown) == 0 {
			res, err := sy.FetchTheirs(m.ctx, me, id, nil)
			return syncMsg{id: id, res: res, err: err, manual: true}
		}
		return theirsSettingsMsg{change: id, shown: shown, runs: runs, err: err}
	})
}

// gotTheirsSettings asks about the repository's settings, then starts or fetches with
// them (the confirmation is for this once only).
func (m *Model) gotTheirsSettings(msg theirsSettingsMsg) tea.Cmd {
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.status = ""
	sy := m.opt.Sync
	confirm := &app.TheirsConfirm{Runs: msg.runs}
	text := "⚠ リポジトリの中の設定 " + strings.Join(msg.shown, "、") + " を使って取ってきます  y 取ってくる  esc やめる"
	m.ask(text, func() tea.Cmd {
		if msg.change != "" {
			id := msg.change
			return m.track(func() tea.Msg {
				res, err := sy.FetchTheirs(m.ctx, me, id, confirm)
				return syncMsg{id: id, res: res, err: err, manual: true}
			})
		}
		n, expect := msg.number, msg.expect
		return m.track(func() tea.Msg {
			c, res, err := sy.StartTheirsOf(m.ctx, me, m.opt.Lane, n, expect, confirm)
			return startedMsg{c: c, res: res, err: err}
		})
	})
	return nil
}
