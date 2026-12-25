package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The confirmation screen of taking the base GitHub changed a pull request to as the
// change's (#367, openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 8 章): b opens it on what
// PrepareAlignBase read on GitHub again; y approves (the base and where the diff starts are
// written, the link signed again, the change synced), c copies the commands that put the
// local branch on GitHub's head, esc goes back. Nothing is sent to GitHub.

// alignView is the screen align_base (a view, view.go). As linkView, its approval is a
// write waited for as one (m.track).
type alignView struct {
	confirmBase
	pv readmodel.AlignBasePreview
}

// alignTwoCols is the width from which the local branch's frame stands beside the rest.
const alignTwoCols = 100

// alignKey is b on the overview: the screen align_base when GitHub changed the open
// change's base, and nothing to do otherwise (design-tui.md 2 章: what b opens is yugao's
// to decide; the other things it opens come with their stages).
func (m *Model) alignKey() tea.Cmd {
	ov := m.ov
	switch {
	case ov == nil || m.opt.Publish == nil:
		return nil
	case ov.BaseMoved == nil:
		m.setStatus(tAlignNothing.In(m.lang))
		return nil
	}
	return m.askConfirm(readmodel.ScreenAlignBase, confirmAsk{})
}

// alignFlow is how the screen align_base goes (confirm_flow.go): never read again in
// place, and its approval is a write waited for.
func alignFlow() *confirmFlow {
	return &confirmFlow{
		view: reflect.TypeFor[*alignView](), reading: tAlignReading,
		open: func(_ *Model, msg confirmReadMsg, got confirmRead, _ confirmScreen) (confirmScreen, string, error) {
			if got.err != nil {
				return nil, "", got.err
			}
			return &alignView{pv: got.screen.(readmodel.AlignBasePreview)}, msg.note, nil
		},
		failed: func(m *Model, _ confirmScreen, err error) tea.Cmd {
			if errors.Is(err, context.Canceled) {
				m.status = ""
				return nil
			}
			// Why it does not open (the link not verified, the new base not here, …): said,
			// and the change read again (GitHub may have put the base back).
			m.setErr(err)
			return m.reload()
		},
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			pv, p := v.(*alignView).pv, m.opt.Publish
			return func(ctx context.Context) (readmodel.SyncResult, error) { return p.ApproveAlignBase(ctx, me, pv) }
		},
		tracked: true,
		ended:   alignEnded,
	}
}

func alignEnded(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
	to := alignedTo(v)
	if v != nil {
		m.drop(v)
	}
	var ls *app.LinkedSyncError
	switch {
	case msg.err == nil:
	case errors.As(msg.err, &ls):
		// Aligned; the sync after it failed: as after ctrl+r.
		return tea.Batch(m.gotSync(syncMsg{id: msg.id, err: ls.Err, manual: true}), m.reload())
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(tAlignChanged.In(m.lang)))
		return m.reload()
	default:
		// Refused before anything was written.
		m.setErr(msg.err)
		return m.reload()
	}
	cmd := tea.Batch(m.gotSync(syncMsg{id: msg.id, res: msg.res, manual: true}), m.reload())
	if msg.res.BaseMoved == nil && to != "" {
		m.setStatus(tAlignDone.F(m.lang, oneLine(to)))
	}
	return cmd
}

// alignedTo is the base v's screen aligned to ("" without a screen).
func alignedTo(v confirmScreen) string {
	if av, ok := v.(*alignView); ok && av != nil {
		return av.pv.To.String()
	}
	return ""
}

func (av *alignView) title(m *Model) string {
	return tAlignTitle.F(m.lang, oneLine(av.pv.Repo), av.pv.Number)
}

func (av *alignView) keys(m *Model) string {
	if len(av.pv.Commands) > 0 {
		return tAlignKeysCopy.In(m.lang)
	}
	return tAlignKeys.In(m.lang)
}

func (*alignView) help(m *Model) []string { return helpOf(m, tAlignHelp) }

func (av *alignView) lines(m *Model, w, room int) []string {
	return scrolled(av.all(m, w), &av.off, room)
}

// all are the screen's lines, unscrolled: the local branch's frame beside the rest when
// there is room, under it otherwise.
func (av *alignView) all(m *Model, w int) []string {
	if !av.framed() {
		return av.left(m, w)
	}
	if w < alignTwoCols {
		return append(append(av.left(m, w), ""), av.right(m, w)...)
	}
	lw := w * 55 / 100
	rw := w - lw - 3
	left, right := av.left(m, lw), av.right(m, rw)
	return sideBySide(left, right, lw, rw, max(len(left), len(right)))
}

// left are what changed, what aligning does here, and the threads that go out of date.
func (av *alignView) left(m *Model, w int) []string {
	pv, l := av.pv, m.lang
	label := func(k i18n.Text, v string) string { return " " + fit(k.In(l), 10) + " " + v }
	arrow := own(" → ")
	out := []string{rule(tAlignWhat.In(l), w)}
	out = append(out, cut(label(tAlignBase, oneLine(pv.From)+arrow+oneLine(pv.To)), w))
	if pv.HeadMoved {
		how := tAlignHeads
		switch pv.HeadRel {
		case readmodel.AlignAhead:
			how = tAlignHeadsAhead
		case readmodel.AlignBehind:
			how = tAlignHeadsBehind
		case readmodel.AlignApart:
			how = tAlignHeadsApart
		}
		out = append(out, hang(label(tAlignHead, how.F(l, shortOID(pv.LocalOID), shortOID(pv.GitHubOID))), w)...)
	}
	out = append(out, cut(label(tAlignWhy, tAlignWhyGitHub.In(l)), w))
	out = append(out, rule(tAlignThen.In(l), w))
	switch {
	case !pv.Sized() && pv.Theirs:
		out = append(out, hang(tAlignSizeUnknown.In(l), w)...)
	case !pv.Sized():
		out = append(out, hang(tAlignSizeUnread.In(l), w)...)
	case pv.Mixed:
		out = append(out, warnLines(hang(tAlignMixed.F(l, pv.Additions, pv.Deletions, pv.WasAdditions, pv.WasDeletions), w))...)
	case pv.Additions == pv.WasAdditions && pv.Deletions == pv.WasDeletions:
		out = append(out, cut(tAlignSizeSame.F(l, pv.Additions, pv.Deletions), w))
	default:
		out = append(out, cut(tAlignSize.F(l, pv.Additions, pv.Deletions, pv.WasAdditions, pv.WasDeletions), w))
	}
	gone := len(pv.Outdated) + pv.MoreOutdated
	switch {
	case pv.Threads == 0:
	case gone == 0:
		out = append(out, cut(tAlignThreads.N(l, pv.Threads, pv.Threads), w))
	default:
		out = append(out, hang(tAlignThreadsGone.F(l, pv.Threads, gone), w)...)
	}
	if n := len(pv.Dropped); n > 0 {
		kinds := make([]string, 0, n)
		for _, k := range pv.Dropped {
			kinds = append(kinds, groupKindWord(l, k))
		}
		out = append(out, warnLines(hang(tAlignDropped.F(l, n, strings.Join(kinds, tSep.In(l))), w))...)
	}
	out = append(out, hang(tAlignNothingSent.In(l), w)...)
	if gone > 0 {
		out = append(out, rule(tAlignOutdated.In(l), w))
		for _, t := range pv.Outdated {
			out = append(out, cut(tAlignOutdatedRow.F(l, gl().Other, oneLine(t.By), oneLine(t.Path), t.Line), w))
		}
		if pv.MoreOutdated > 0 {
			out = append(out, cut(tAlignOutdatedMore.F(l, pv.MoreOutdated), w))
		}
	}
	return out
}

// framed reports whether the local branch's frame is shown: one's own branch that has
// commands to put it on GitHub's head, or that went apart from it with none to offer.
func (av *alignView) framed() bool {
	return !av.pv.Theirs && (len(av.pv.Commands) > 0 || av.pv.HeadRel == readmodel.AlignApart)
}

// right is the local branch's frame: why it is not moved here, and the commands.
func (av *alignView) right(m *Model, w int) []string {
	pv, l := av.pv, m.lang
	out := []string{rule(tAlignLocal.In(l), w)}
	out = append(out, wrap(tAlignLocalWhy.F(l, oneLine(pv.Head)), " ", w)...)
	if len(pv.Commands) == 0 {
		// (What was last pushed cannot be told: no oid is guessed.)
		return append(out, wrap(tAlignNoCommands.In(l), " ", w)...)
	}
	out = append(out, cut(tAlignCopyKey.In(l), w))
	out = append(out, stDim.Render(cut(tAlignWorktree.F(l, oneLine(pv.Head)), w)))
	for _, c := range pv.Commands {
		// (Wrapped, not cut: the whole command is what c copies.)
		out = append(out, hang("   "+oneLine(c), w)...)
	}
	out = append(out, wrap(tAlignLocalKept.In(l), " ", w)...)
	return out
}

// hang is text (which begins with its own mark) broken into lines of at most w cells, the
// lines after the first under the text after the mark.
func hang(text string, w int) []string {
	const indent = "     "
	lines := wrap(text, "", max(w-len(indent), 10))
	for i := 1; i < len(lines); i++ {
		lines[i] = indent + strings.TrimLeft(lines[i], " ")
	}
	return lines
}

// warnLines are lines in the warning's colour.
func warnLines(lines []string) []string {
	for i, s := range lines {
		lines[i] = stWarn.Render(s)
	}
	return lines
}

func (av *alignView) key(m *Model, s string) tea.Cmd {
	if av.busy || m.confirmHeld(s, "y") {
		return nil // (held: late_screen.go)
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		av.off++
		return nil
	case "k", "up":
		av.off = max(av.off-1, 0)
		return nil
	case "c":
		if len(av.pv.Commands) == 0 {
			return nil
		}
		m.setStatus(tAlignCopied.In(m.lang))
		return tea.SetClipboard(strings.Join(av.pv.Commands, "\n") + "\n")
	case "@":
		// Asking an agent in a line, as @ on the overview does: the screen is left, nothing
		// aligned. (The line is the user's to write: no text is made here.)
		m.pop()
		return m.openAsk(review.RequestAsk)
	case "d":
		// The diff's tab of the review screen under this one.
		m.pop()
		if t, ok := m.top().(*tabsView); ok {
			return t.switchTo(m, tabDiff)
		}
		return nil
	case "y":
		return m.confirmYes(av)
	}
	return nil
}
