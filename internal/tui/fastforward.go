package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The fast-forward (design.md 5.7, 5.2): GitHub's branch has commits the local one has
// not. F in the overview of a published change opens the confirmation screen (what comes
// in, where to, from where, what runs); y takes them in. When it cannot be done, the
// screen shows why and what to do by hand instead.

// ffView is the fast-forward's screen (a view, view.go).
type ffView struct {
	pv   readmodel.FFPreview
	off  int
	busy bool // taking the commits in
	// reading: read again (what runs changed): y waits for it.
	reading bool
}

type (
	ffPrepMsg struct {
		prepAsk
		again *ffView // the screen that asked to be read again (nil exactly when not reread)
		late.Reply[changeTicket, prepRead[readmodel.FFPreview]]
	}
	ffDoneMsg struct {
		id  string
		n   int // the commits it was to take in
		res readmodel.FFResult
		err error
	}
)

// openFastForward reads the fast-forward's screen: anew, of the open change (F in the
// overview; again nil), or again's of its own change, whichever is open, saying note.
func (m *Model) openFastForward(again *ffView, note string) tea.Cmd {
	if m.opt.FastForward == nil || m.ov == nil && again == nil {
		return nil
	}
	f := m.opt.FastForward
	var id string
	if again != nil {
		id, again.reading = again.pv.ChangeID, true
	} else {
		id = m.ov.ID
	}
	m.setStatus(tPubAsking.In(m.lang))
	ask := prepAsk{id: id, note: note, reread: again != nil, at: askedFor[*ffView](m)}
	return func() tea.Msg {
		pv, err := f.PrepareFastForward(m.ctx, me, id)
		return ffPrepMsg{prepAsk: ask, again: again, Reply: late.Of(ask.ticket(), prepRead[readmodel.FFPreview]{pv, err})}
	}
}

// ffOverviewKey handles F in the overview.
func (m *Model) ffOverviewKey(s string) (tea.Cmd, bool) {
	if s != "F" || m.opt.FastForward == nil || m.ov == nil {
		return nil, false
	}
	if m.ov.State != "published" {
		m.setStatus(tFFOnlyPublished.In(m.lang))
		return nil, true
	}
	return m.openFastForward(nil, ""), true
}

func (msg ffPrepMsg) apply(m *Model) tea.Cmd {
	reread := msg.again != nil
	got, ok := msg.Take(m.prepSlot(msg.prepAsk, reread, reread && slices.Contains(m.stack, view(msg.again))))
	fs := &ffView{pv: got.pv}
	switch {
	case !ok && !reread:
		m.notOpened(msg.at)
		return nil
	case !ok: // closed meanwhile: only that it was not done is left to tell
		if msg.note != "" {
			m.status, m.isErr = tFFFailed.F(m.lang, msg.note), true
		}
		return nil
	case got.err != nil:
		if reread {
			m.drop(msg.again)
		}
		m.setErr(got.err)
		return nil
	case reread:
		m.swap(msg.again, fs, false) // (what runs changed)
		m.noteStatus(msg.note)
		return nil
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		m.pushView(fs)
		m.opened(at, fs)
		m.noteStatus(msg.note)
		return nil
	})
}

// ffOf is the fast-forward's screen of change id, on show or under others (nil: none).
func (m *Model) ffOf(id string) *ffView {
	for _, v := range slices.Backward(m.stack) {
		if ff, ok := v.(*ffView); ok && ff.pv.ChangeID == id {
			return ff
		}
	}
	return nil
}

func (msg ffDoneMsg) apply(m *Model) tea.Cmd { return m.gotFFDone(msg) }

// gotFFDone is the end of a fast-forward: told wherever the user is by then (#347). Away
// from its screen, why it was not done says what was not.
func (m *Model) gotFFDone(msg ffDoneMsg) tea.Cmd {
	ff := m.ffOf(msg.id)
	if ff != nil {
		ff.busy = false
	}
	onIt := ff != nil && m.top() == view(ff)
	failed := func(why string) { m.status, m.isErr = tFFFailed.F(m.lang, why), true }
	guide := msg.res.Guide
	switch {
	case msg.err != nil && onIt:
		m.setErr(msg.err)
		return nil
	case msg.err != nil:
		failed(readmodel.MessageText(m.lang, msg.err).String())
		return nil
	case msg.res.Done:
		if ff != nil {
			m.drop(ff)
		}
		status := tFFDone.N(m.lang, msg.n, msg.n)
		for _, w := range msg.res.Warnings {
			status += " (" + w.String() + ")"
		}
		m.setStatus(status)
		return m.reload()
	case guide != nil && ff != nil && guide.Reason == string(outbox.FFRunsChanged):
		return m.openFastForward(ff, guide.Text.String())
	case guide != nil:
		if ff != nil {
			ff.pv.Guide = guide
			ff.off = 0
		}
		if onIt {
			m.status = ""
		} else {
			failed(guide.Text.String())
		}
		return m.reload()
	}
	return nil
}

func (fs *ffView) title(m *Model) string {
	return tFFTitle.In(m.lang) + oneLine(fs.pv.Branch) + " (" + oneLine(fs.pv.Repo) + " PR #" + itoa(fs.pv.PRNumber) + ")"
}

func (fs *ffView) keys(m *Model) string {
	if fs.pv.Guide != nil {
		return "" // only esc back and the scroll (K3): "? all keys" alone
	}
	return tFFKeys.In(m.lang)
}

func (*ffView) help(m *Model) []string { return helpOf(m, tFFHelp) }

func (fs *ffView) key(m *Model, s string) tea.Cmd {
	if fs.busy {
		return nil // taking them in: what comes of it closes the screen
	}
	if m.confirmHeld(s, "y") {
		return nil // (late_screen.go)
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		fs.off++
		return nil
	case "k", "up":
		fs.off = max(fs.off-1, 0)
		return nil
	case "y":
		if fs.pv.Guide != nil || m.opt.FastForward == nil {
			return nil
		}
		if fs.reading {
			m.setStatus(tReadingAgain.In(m.lang))
			return nil
		}
		fs.busy = true
		m.setStatus(tFFTaking.In(m.lang))
		pv, f := fs.pv, m.opt.FastForward
		// Counted: going out of the repository waits for it, its screen closed or not.
		return m.track(func() tea.Msg {
			res, err := f.RunFastForward(m.ctx, me, pv)
			return ffDoneMsg{id: pv.ChangeID, n: len(pv.Commits) + pv.More, res: res, err: err}
		})
	}
	return nil
}

func (fs *ffView) lines(m *Model, w, room int) []string {
	return scrolled(fs.all(m.lang, w), &fs.off, room)
}

// all are the screen's lines, unscrolled.
func (fs *ffView) all(l i18n.Lang, w int) []string {
	pv := fs.pv
	label := func(k, v string) string { return "   " + fit(k, 12) + " " + v }
	var out []string
	if pv.Guide != nil {
		out = append(out, rule(tFFCannot.In(l), w))
		for _, g := range wrapText(pv.Guide.Text.String(), w-3) {
			out = append(out, stWarn.Render("   "+g))
		}
	}
	n := len(pv.Commits) + pv.More
	out = append(out, rule(tFFCommits.F(l, n), w))
	out = append(out, label(tFFLocal.In(l), shortOID(pv.LocalOID)+own(" → GitHub ")+shortOID(pv.RemoteOID)))
	for _, c := range pv.Commits {
		who := stDim.Render(tFFNotGitHub.In(l))
		if c.Author != "" {
			who = gl().Other + " github:" + oneLine(c.Author)
		}
		out = append(out, cut("   "+shortOID(c.OID)+"  "+fit(c.Headline, max(w-40, 10))+"  ", w-20)+who)
	}
	if pv.More > 0 {
		out = append(out, stDim.Render(tFFMore.F(l, pv.More)))
	}
	out = append(out, rule(tFFInto.In(l), w))
	out = append(out, label(tFFBranch.In(l), oneLine(pv.Branch)))
	switch {
	case pv.CheckedOut && pv.Worktree != "":
		state := tFFClean.In(l)
		if pv.Guide != nil {
			state = ""
		}
		out = append(out, label(tFFWorktree.In(l), oneLine(pv.Worktree)+" "+state))
	case pv.CheckedOut:
		out = append(out, label(tFFWorktree.In(l), stWarn.Render(tFFNoPlace.In(l))))
	default:
		out = append(out, label(tFFWorktree.In(l), stDim.Render(tFFNoCheckout.In(l))))
	}
	out = append(out, label(tFFFrom.In(l), tFFFromLink.F(l, oneLine(pv.URL))))
	out = append(out, rule(tFFRuns.In(l), w))
	for _, r := range pv.Runs {
		out = append(out, ffRunLine(l, r, w))
	}
	if pv.MoreRuns > 0 {
		out = append(out, stDim.Render(tPubMore.F(l, pv.MoreRuns)))
	}
	out = append(out, stDim.Render(tFFNoHooks.In(l)))
	return out
}

// ffRunLine is one setting: those in the repository marked ⚠, the ones not used said so.
func ffRunLine(l i18n.Lang, r readmodel.FFRun, w int) string {
	name, v := oneLine(r.Name), oneLine(r.Value)
	if r.Hidden {
		v = tPubHidden.In(l)
	}
	where := "(" + oneLine(r.Origin) + ")"
	if r.Kind == outbox.RunFile {
		return cut(tFFFile.F(l, name, oneLine(r.Value)), w)
	}
	cmd := ""
	if r.Command {
		cmd = tFFCommand.In(l)
	}
	switch outbox.FFUse(r.Use) {
	case outbox.FFUnused:
		return stDim.Render(cut(tFFUnused.F(l, name, where), w))
	case outbox.FFStops, outbox.FFStopsWorktree:
		return stWarn.Render(cut(tFFStops.F(l, name, v, where), w))
	case outbox.FFListed:
		return cut(tFFListed.F(l, name, v, where), w)
	}
	if r.InRepo {
		return stWarn.Render(cut(tFFInRepo.F(l, name, v, where, cmd), w))
	}
	if r.Command && strings.HasPrefix(name, "filter.") {
		cmd += tFFFilter.In(l)
	}
	return cut("   "+name+" = "+v+"  "+where+cmd, w)
}

// wrapText cuts s into lines of at most w cells.
func wrapText(s string, w int) []string {
	return strings.Split(hardwrapCells(s, max(w, 10), true), "\n")
}
