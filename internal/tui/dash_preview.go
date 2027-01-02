package tui

import (
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's preview (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 5 章; stage
// 8): its tabs, as the review screen's (tabs.go), changed by gt and gT, and enter opens the
// review screen on the tab shown. The tabs other than the overview show the change read by
// dash_peek.go (stage 9b); when its store is not to be opened (another version, a bare
// repository), a tab shows the counts of the stores' reading (6 章). A pull request not imported yet has its summary
// only, the other tabs saying enter imports it.

var (
	tDashPrevNotInTab = i18n.New("開くと取り込みます (enter)", "enter imports it to show this")
	tDashPrevOpenTab  = i18n.New("enter でこのタブのまま開きます", "enter opens it on this tab")
	tDashPrevNew      = i18n.New("● 新しい返事 %d", "● new replies %d")
	tDashPrevUnrep    = i18n.New("! 自分の返事待ち %d", "! awaiting you %d")
	tDashPrevWait     = i18n.New("… 相手の返事待ち %d", "… awaiting them %d")
	tDashPrevFixed    = i18n.New("+ 修正が入った %d", "+ fixed %d")
	tDashPrevResolved = i18n.New("✓ 解決 %d", "✓ resolved %d")
	tDashPrevOthers   = i18n.New("ほかの人のスレッド %d", "others' threads %d")
	tDashPrevNoThread = i18n.New("スレッドはありません", "no threads")
	tDashPrevBase     = i18n.New("ブランチ %s ・ 差分は開いて読みます", "branch %s: the diff is read when opened")
	tDashPrevSpec     = i18n.New("openspec の変更は開いて探します", "the openspec change is looked for when opened")
)

// openWant is what a key on the dashboard, or a place given, asked of the change it opens. It
// is set just before the change's repository is gone into, and put down as a whole when the
// change is opened (openAt), when the repository could not be (entered, next), at the next key
// on the dashboard (dashKey) and before a place given is opened (startOpen). It stays while
// going in waits for the view's work (way.wait); refused, or a question asked, with no
// command, all but tab is taken back at once (wantKept), and given up later (a bare
// repository's worktrees not read) by the next key or place. tab is set anew by each
// (dashEnterOn).
type openWant struct {
	tab tabKind // the tab to open it on
	ask bool    // the screen of asking the agent on top (@, ask_agent.go)
	// then is run once its overview is read (nil: nothing; dash_results.go).
	then func(*Model) tea.Cmd
	// Of the list then opens, and nothing without then (dashSendFrom): the band that says it
	// was asked for from outside ("" none), and whether leaving it comes back to the dashboard.
	band string
	home bool
}

// wantKept is cmd, what dashEnterOn gave for the change c.want was asked of. With none, and
// no way in that waits (way.wait), nothing is being opened: the next change opened does not
// get what was asked.
func (c *CrossModel) wantKept(cmd tea.Cmd) tea.Cmd {
	if cmd == nil && c.way.wait == nil {
		c.want = openWant{tab: c.want.tab}
	}
	return cmd
}

// openAt opens change id on screen in, as the dashboard's key asked for (c.want, taken).
func (c *CrossModel) openAt(in *Model, id string) tea.Cmd {
	cmd := in.open(id)
	want := c.want
	c.want = openWant{}
	// What the dashboard's row asked for once the change is read (a result's thread, S:
	// dash_results.go); none, a former one left is dropped (an enter of its own).
	in.afterOv, in.afterOvID = want.then, id
	if want.then == nil {
		in.afterOvID = ""
		want.band, want.home = "", false
	}
	if t, ok := in.top().(*tabsView); ok && want.tab != tabOverview {
		cmd = tea.Batch(cmd, t.switchTo(in, want.tab))
	}
	in.afterAt = in.askedHere()
	in.afterAt.typed, in.afterAt.home = c.pressed != c.enterPressed, want.home
	in.outside = nil
	if want.band != "" {
		// (dashSendFrom: what to send)
		in.afterAt.due, in.afterAt.kind = want.band, reflect.TypeFor[*sendView]()
		in.outside = in.afterAt
	}
	if want.ask {
		// @ on the dashboard's row (design-dashboard.md 1 章): the screen of asking the
		// agent, on top of the change's.
		cmd = tea.Batch(cmd, in.openAsk(""))
	}
	return cmd
}

// dashTabOpen reports whether the preview shows tab k.
func dashTabOpen(k tabKind) bool { return tabOpen(k) }

// dashTabStep is gt (next) and gT: the preview's next tab with content, round.
func (c *CrossModel) dashTabStep(next bool) {
	d := c.dash
	dir := tabKind(1)
	if !next {
		dir = tabCount - 1
	}
	k := d.tab
	for range tabCount {
		k = (k + dir) % tabCount
		if dashTabOpen(k) {
			break
		}
	}
	d.tab = k
	if !c.dashPreviewOn() {
		d.preview, d.previewSet = true, true
	}
}

// dashTabBar is the preview's line of tabs, w cells wide.
func (c *CrossModel) dashTabBar(r readmodel.DashRow, w int) string {
	var parts []string
	for k := range tabCount {
		if !dashTabOpen(k) {
			continue
		}
		t := tabShort[k].In(c.lang)
		if k == tabComments && r.Imported() && !r.Many {
			if n := dashThreads(r.States); n > 0 {
				t += " " + itoa(n)
			}
		}
		if k == tabAgent && r.Imported() && !r.Many && r.Proposals > 0 {
			t += " " + itoa(r.Proposals)
		}
		if st, ok := c.peekStat(r); ok && k == tabDiff {
			t += " " + itoa(st.files)
		} else if ok && k == tabSpec && st.specs >= 0 {
			t += " " + itoa(st.specs)
		}
		if k == c.dashTabFor(r) {
			t = stCursor.Render(t)
		} else if !r.Imported() && k != tabOverview {
			t = stDim.Render(t)
		}
		parts = append(parts, t)
	}
	return " " + fitStyled(strings.Join(parts, gl().Sep), w-1)
}

// dashThreads is how many threads n counts.
func dashThreads(n readmodel.ThreadStateCounts) int {
	return n.New + n.Unreplied + n.Waiting + n.Resolved + n.Others
}

// previewLocal is how many drafts and proposals row r has, a count of 0 with no colour.
func previewLocal(l i18n.Lang, r readmodel.DashRow) string {
	drafts, props := tDashPrevDrafts.F(l, r.Drafts), tDashPrevProps.F(l, r.Proposals)
	if r.Drafts > 0 {
		drafts = stYou.Render(drafts)
	}
	if r.Proposals > 0 {
		props = stProposal.Render(props)
	}
	return tDashPrevLocal.F(l, drafts, props)
}

// dashPreview is the preview of row r, w cells wide: its heading, the tabs and the tab shown.
func (c *CrossModel) dashPreview(r readmodel.DashRow, w int, now time.Time) []string {
	if localChange(r) && c.dashTabFor(r) == tabOverview {
		return c.localPreview(r, w, now)
	}
	if r.Kind == readmodel.DashLeft {
		return c.leftPreview(r, w, now)
	}
	if r.Kind == readmodel.DashStackRef {
		return c.stackRefPreview(r, w)
	}
	l := c.lang
	out := []string{" " + stHeader.Render(cut(r.Title, w-1))}
	head := c.repoLabel(r.Key, r.Repo)
	if r.Number > 0 {
		head += " #" + itoa(r.Number)
	}
	if r.Author != "" {
		head += tSep.In(l) + oneLine(r.Author)
	}
	out = append(out, " "+cut(head, w-1))
	out = append(out, c.dashRequestLines(r, w, now)...)
	out = append(out, c.dashTabBar(r, w), "")
	line := func(s string) { out = append(out, " "+cut(s, w-1)) }
	tab := c.dashTabFor(r)
	if tab == tabOverview && r.Section != readmodel.DashApprovals {
		// The stack's layers and what to do next, under the heading (design-tui.md 2.1).
		out = append(out, c.stackLines(r, w)...)
	}
	if tab == tabOverview && c.mergedRow(r) {
		out = append(out, c.mergedLines(r, w, now)...)
	}
	if tab == tabOverview && r.Imported() && !r.Closed && r.Section != readmodel.DashApprovals {
		if minePreview(r) {
			out = append(append(out, c.mineGitHubLines(r, w, now)...), c.mineAgentLines(r, w, now)...)
		}
		out = append(out, c.dashAskBox(r, w)...)
	}
	// The tab's body as the review screen's (dash_peek.go), when the change can be read:
	// the room left less the 2 lines of enter's, in the preview's panel (#209: its frame
	// takes 2 lines more).
	if body := c.peekBody(r, tab, w, max(c.dashRoom()-3, 3)); body != nil {
		for k, p := range c.peek.whole {
			p.end += len(out)
			c.peek.whole[k] = p
		}
		out = append(out, body...)
		return append(out, "", stDim.Render(" "+cut(tDashPrevOpenTab.In(l), w-1)))
	}
	if tab == tabOverview && approvalRow(r) {
		if r.Head != "" {
			line(tDashPrevBranch.F(l, oneLine(r.Head)))
		}
		return append(out, c.dashSendsPreview(r, w)...)
	}
	switch {
	case tab == tabOverview:
		if r.Head != "" {
			line(tDashPrevBranch.F(l, oneLine(r.Head)))
		}
		var when []string
		if a := ago(c.lang, now, r.Updated); a != "" {
			when = append(when, tDashPrevWhen.F(l, a))
		}
		// (one's own open pull request's is on its line of GitHub: mineGitHubLines)
		if m := dashCI(r.Checks); m != "" && !(minePreview(r) && r.Change.PRState == review.PROpen) {
			when = append(when, tDashPrevCI.F(l, m))
		}
		if r.GHDraft {
			when = append(when, tDashGHDraft.In(l))
		}
		if len(when) > 0 {
			line(strings.Join(when, tSep.In(l)))
		}
		out = append(out, "")
		switch {
		case r.Kind == readmodel.DashPlanned:
			line(tDashPrevPlanned.In(l))
		case !r.Imported():
			line(tDashPrevNotIn.In(l))
		default:
			if t := dashTalk(l, r); t != "" {
				line(tDashPrevTalk.F(l, t))
			}
			if !r.Many && (r.Drafts > 0 || r.Proposals > 0) {
				line(previewLocal(l, r))
			}
		}
	case !r.Imported():
		line(tDashPrevNotInTab.In(l))
	case tab == tabComments:
		switch n := r.States; {
		case r.Many:
			line(tDashPrevTalk.F(l, tDashMany.In(l)))
		case dashThreads(n) == 0:
			line(tDashPrevNoThread.In(l))
		default:
			plain := lipgloss.NewStyle()
			for _, p := range []struct {
				t  i18n.Text
				n  int
				st lipgloss.Style
			}{{tDashPrevNew, n.New, stNew}, {tDashPrevUnrep, n.Unreplied, stThread}, {tDashPrevWait, n.Waiting, plain},
				{tDashPrevFixed, n.Fixed, plain}, {tDashPrevResolved, n.Resolved, plain}, {tDashPrevOthers, n.Others, plain}} {
				if p.n > 0 {
					line(p.st.Render(p.t.F(l, p.n)))
				}
			}
		}
		if !r.Many && r.Drafts > 0 {
			line(previewLocal(l, r))
		}
	case tab == tabDiff:
		line(tDashPrevBase.F(l, oneLine(r.Head)))
	case tab == tabSpec:
		line(tDashPrevSpec.In(l))
	case tab == tabAgent && !r.Many:
		line(previewLocal(l, r))
	}
	enter := tDashPrevEnter.In(l)
	if tab != tabOverview && r.Imported() {
		enter = tDashPrevOpenTab.In(l)
	}
	out = append(out, "", stDim.Render(" "+cut(enter, w-1)))
	return out
}
