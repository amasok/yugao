package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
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
}

type (
	ffPrepMsg struct {
		id   string
		pv   readmodel.FFPreview
		err  error
		note string // what to say once it opened ("設定が変わりました")
	}
	ffDoneMsg struct {
		id  string
		res readmodel.FFResult
		err error
	}
)

// openFastForward reads the fast-forward's screen of the open change (F in the overview).
func (m *Model) openFastForward(note string) tea.Cmd {
	if m.opt.FastForward == nil || m.ov == nil {
		return nil
	}
	id, f := m.ov.ID, m.opt.FastForward
	m.setStatus("GitHub に問い合わせています…")
	return func() tea.Msg {
		pv, err := f.PrepareFastForward(m.ctx, me, id)
		return ffPrepMsg{id: id, pv: pv, err: err, note: note}
	}
}

// ffOverviewKey handles F in the overview.
func (m *Model) ffOverviewKey(s string) (tea.Cmd, bool) {
	if s != "F" || m.opt.FastForward == nil || m.ov == nil {
		return nil, false
	}
	if m.ov.State != "published" {
		m.setStatus("PR を出した変更で使えます (GitHub のブランチにだけあるコミットを取り込む)")
		return nil, true
	}
	return m.openFastForward(""), true
}

func (m *Model) gotFFPrep(msg ffPrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	if msg.err != nil {
		if onTop[*ffView](m) {
			m.pop()
		}
		m.setErr(msg.err)
		return nil
	}
	if onTop[*ffView](m) {
		m.stack[len(m.stack)-1] = &ffView{pv: msg.pv} // read again: the screen starts over
	} else {
		m.pushView(&ffView{pv: msg.pv})
	}
	if msg.note != "" {
		m.setErr(errors.New(msg.note))
	} else {
		m.status = ""
	}
	return nil
}

func (m *Model) gotFFDone(msg ffDoneMsg) tea.Cmd {
	ff := viewOf[*ffView](m)
	if ff == nil || msg.id != ff.pv.ChangeID {
		return nil
	}
	ff.busy = false
	switch {
	case msg.err != nil:
		m.setErr(msg.err)
		return nil
	case msg.res.Done:
		n := len(ff.pv.Commits) + ff.pv.More
		m.drop(ff)
		status := "GitHub のコミットを " + itoa(n) + " つ取り込みました"
		for _, w := range msg.res.Warnings {
			status += " (" + w.String() + ")"
		}
		m.setStatus(status)
		return m.reload()
	case msg.res.Guide != nil && msg.res.Guide.Reason == string(outbox.FFRunsChanged):
		return m.openFastForward(msg.res.Guide.Text.String())
	case msg.res.Guide != nil:
		ff.pv.Guide = msg.res.Guide
		ff.off = 0
		m.status = ""
		return m.reload()
	}
	return nil
}

func (fs *ffView) title(*Model) string {
	return "GitHub のコミットを取り込む (早送り) ─ " + oneLine(fs.pv.Branch) + " (" + oneLine(fs.pv.Repo) + " PR #" + itoa(fs.pv.PRNumber) + ")"
}

func (fs *ffView) keys(*Model) string {
	if fs.pv.Guide != nil {
		return "j/k スクロール  esc 戻る"
	}
	return "y 取り込む  j/k スクロール  esc やめる"
}

func (*ffView) help(*Model) []string {
	return []string{" 早送り     y 取り込む  j/k スクロール  esc やめる"}
}

func (fs *ffView) key(m *Model, s string) tea.Cmd {
	if fs.busy {
		return nil // taking them in: what comes of it closes the screen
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
		fs.busy = true
		m.setStatus("GitHub のコミットを取り込んでいます…")
		pv, f := fs.pv, m.opt.FastForward
		return func() tea.Msg {
			res, err := f.RunFastForward(m.ctx, me, pv)
			return ffDoneMsg{id: pv.ChangeID, res: res, err: err}
		}
	}
	return nil
}

func (fs *ffView) lines(_ *Model, w, room int) []string {
	return scrolled(fs.all(w), &fs.off, room)
}

// all are the screen's lines, unscrolled.
func (fs *ffView) all(w int) []string {
	pv := fs.pv
	label := func(k, v string) string { return "   " + fit(k, 12) + " " + v }
	var out []string
	if pv.Guide != nil {
		out = append(out, rule("早送りできません", w))
		for _, l := range wrapText(pv.Guide.Text.String(), w-3) {
			out = append(out, stWarn.Render("   "+l))
		}
	}
	n := len(pv.Commits) + pv.More
	out = append(out, rule("取り込むコミット ("+itoa(n)+")", w))
	out = append(out, label("手元", shortOID(pv.LocalOID)+" → GitHub "+shortOID(pv.RemoteOID)))
	for _, c := range pv.Commits {
		who := stDim.Render("(GitHub の人でない)")
		if c.Author != "" {
			who = "○ github:" + oneLine(c.Author)
		}
		out = append(out, cut("   "+shortOID(c.OID)+"  "+fit(c.Headline, max(w-40, 10))+"  ", w-20)+who)
	}
	if pv.More > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(pv.More)))
	}
	out = append(out, rule("取り込み先", w))
	out = append(out, label("ブランチ", oneLine(pv.Branch)))
	switch {
	case pv.CheckedOut && pv.Worktree != "":
		state := "(きれい)"
		if pv.Guide != nil {
			state = ""
		}
		out = append(out, label("作業ツリー", oneLine(pv.Worktree)+" "+state))
	case pv.CheckedOut:
		out = append(out, label("作業ツリー", stWarn.Render("場所を確かめられません")))
	default:
		out = append(out, label("作業ツリー", stDim.Render("(どこにもチェックアウトされていません。ブランチだけを進めます)")))
	}
	out = append(out, label("取り先", oneLine(pv.URL)+" (PR の結び付きから)"))
	out = append(out, rule("動くもの (確かめてから y)", w))
	for _, r := range pv.Runs {
		out = append(out, ffRunLine(r, w))
	}
	if pv.MoreRuns > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(pv.MoreRuns)+" 件"))
	}
	out = append(out, stDim.Render("   フックは動かしません (post-merge・post-checkout・reference-transaction など)"))
	return out
}

// ffRunLine is one setting: those in the repository marked ⚠, the ones not used said so.
func ffRunLine(r readmodel.FFRun, w int) string {
	name, v := oneLine(r.Name), oneLine(r.Value)
	if r.Hidden {
		v = "(値は隠しています)"
	}
	where := "(" + oneLine(r.Origin) + ")"
	if r.Kind == outbox.RunFile {
		return cut("   "+name+"  "+oneLine(r.Value)+"  (比べます)", w)
	}
	cmd := ""
	if r.Command {
		cmd = "  ・コマンドを動かす"
	}
	switch outbox.FFUse(r.Use) {
	case outbox.FFUnused:
		return stDim.Render(cut("   使わない: "+name+" "+where, w))
	case outbox.FFStops, outbox.FFStopsWorktree:
		return stWarn.Render(cut("   ⚠ リポジトリの中  "+name+" = "+v+"  "+where+"  ・止めます", w))
	case outbox.FFListed:
		return cut("   "+name+" = "+v+"  "+where+"  (比べます)", w)
	}
	if r.InRepo {
		return stWarn.Render(cut("   ⚠ リポジトリの中  "+name+" = "+v+"  "+where+cmd, w))
	}
	if r.Command && strings.HasPrefix(name, "filter.") {
		cmd += " (filter のコマンドはリポジトリの中の設定も読みます)"
	}
	return cut("   "+name+" = "+v+"  "+where+cmd, w)
}

// wrapText cuts s into lines of at most w cells.
func wrapText(s string, w int) []string {
	return strings.Split(ansi.Hardwrap(s, max(w, 10), true), "\n")
}
