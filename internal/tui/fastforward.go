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

// ffState is the fast-forward screen's state.
type ffState struct {
	pv   readmodel.FFPreview
	off  int
	busy bool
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
		if m.cur() == scrFastForward {
			m.ff = nil
			m.pop()
		}
		m.setErr(msg.err)
		return nil
	}
	m.ff = &ffState{pv: msg.pv}
	if m.cur() != scrFastForward {
		m.push(scrFastForward)
	}
	if msg.note != "" {
		m.setErr(errors.New(msg.note))
	} else {
		m.status = ""
	}
	return nil
}

func (m *Model) gotFFDone(msg ffDoneMsg) tea.Cmd {
	if m.ff == nil || msg.id != m.ff.pv.ChangeID {
		return nil
	}
	m.ff.busy = false
	switch {
	case msg.err != nil:
		m.setErr(msg.err)
		return nil
	case msg.res.Done:
		n := len(m.ff.pv.Commits) + m.ff.pv.More
		m.ff = nil
		m.pop()
		status := "GitHub のコミットを " + itoa(n) + " つ取り込みました"
		for _, w := range msg.res.Warnings {
			status += " (" + w + ")"
		}
		m.setStatus(status)
		return m.reload()
	case msg.res.Guide != nil && msg.res.Guide.Reason == string(outbox.FFRunsChanged):
		return m.openFastForward(msg.res.Guide.Text)
	case msg.res.Guide != nil:
		m.ff.pv.Guide = msg.res.Guide
		m.ff.off = 0
		m.status = ""
		return m.reload()
	}
	return nil
}

func (m *Model) fastForwardKeys() string {
	if m.ff == nil || m.ff.pv.Guide != nil {
		return "j/k スクロール  esc 戻る"
	}
	return "y 取り込む  j/k スクロール  esc やめる"
}

func (m *Model) fastForwardKey(s string) tea.Cmd {
	fs := m.ff
	if fs != nil && fs.busy {
		return nil // taking them in: what comes of it closes the screen
	}
	switch s {
	case "esc", "q":
		m.ff = nil
		m.pop()
		return nil
	case "j", "down":
		if fs != nil {
			fs.off++
		}
		return nil
	case "k", "up":
		if fs != nil {
			fs.off = max(fs.off-1, 0)
		}
		return nil
	case "y":
		if fs == nil || fs.pv.Guide != nil || m.opt.FastForward == nil {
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

func (m *Model) fastForwardLines(w int) []string {
	pv := m.ff.pv
	label := func(k, v string) string { return "   " + fit(k, 12) + " " + v }
	var out []string
	if pv.Guide != nil {
		out = append(out, rule("早送りできません", w))
		for _, l := range wrapText(pv.Guide.Text, w-3) {
			out = append(out, stWarn.Render("   "+l))
		}
	}
	n := len(pv.Commits) + pv.More
	out = append(out, rule("取り込むコミット ("+itoa(n)+")", w))
	out = append(out, label("手元", shortOID(pv.LocalOID)+" → GitHub "+shortOID(pv.RemoteOID)))
	for _, c := range pv.Commits {
		who := stDim.Render("(GitHub の人でない)")
		if c.Author != "" {
			who = "○ github:" + c.Author
		}
		out = append(out, cut("   "+shortOID(c.OID)+"  "+fit(c.Headline, max(w-40, 10))+"  ", w-20)+who)
	}
	if pv.More > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(pv.More)))
	}
	out = append(out, rule("取り込み先", w))
	out = append(out, label("ブランチ", pv.Branch))
	switch {
	case pv.CheckedOut && pv.Worktree != "":
		state := "(きれい)"
		if pv.Guide != nil {
			state = ""
		}
		out = append(out, label("作業ツリー", pv.Worktree+" "+state))
	case pv.CheckedOut:
		out = append(out, label("作業ツリー", stWarn.Render("場所を確かめられません")))
	default:
		out = append(out, label("作業ツリー", stDim.Render("(どこにもチェックアウトされていません。ブランチだけを進めます)")))
	}
	out = append(out, label("取り先", pv.URL+" (PR の結び付きから)"))
	out = append(out, rule("動くもの (確かめてから y)", w))
	for _, r := range pv.Runs {
		out = append(out, m.ffRunLine(r, w))
	}
	if pv.MoreRuns > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(pv.MoreRuns)+" 件"))
	}
	out = append(out, stDim.Render("   フックは動かしません (post-merge・post-checkout・reference-transaction など)"))
	return out
}

// ffRunLine is one setting: those in the repository marked ⚠, the ones not used said so.
func (m *Model) ffRunLine(r readmodel.FFRun, w int) string {
	v := r.Value
	if r.Hidden {
		v = "(値は隠しています)"
	}
	where := "(" + r.Origin + ")"
	if r.Kind == outbox.RunFile {
		return cut("   "+r.Name+"  "+r.Value+"  (比べます)", w)
	}
	cmd := ""
	if r.Command {
		cmd = "  ・コマンドを動かす"
	}
	switch outbox.FFUse(r.Use) {
	case outbox.FFUnused:
		return stDim.Render(cut("   使わない: "+r.Name+" "+where, w))
	case outbox.FFStops, outbox.FFStopsWorktree:
		return stWarn.Render(cut("   ⚠ リポジトリの中  "+r.Name+" = "+v+"  "+where+"  ・止めます", w))
	case outbox.FFListed:
		return cut("   "+r.Name+" = "+v+"  "+where+"  (比べます)", w)
	}
	if r.InRepo {
		return stWarn.Render(cut("   ⚠ リポジトリの中  "+r.Name+" = "+v+"  "+where+cmd, w))
	}
	if r.Command && strings.HasPrefix(r.Name, "filter.") {
		cmd += " (filter のコマンドはリポジトリの中の設定も読みます)"
	}
	return cut("   "+r.Name+" = "+v+"  "+where+cmd, w)
}

func (m *Model) renderFastForward() string {
	w := max(m.width, 20)
	keys := m.fastForwardKeys()
	if m.ff == nil {
		return m.frame("GitHub のコミットを取り込む (早送り)", nil, keys)
	}
	head := "GitHub のコミットを取り込む (早送り) ─ " + m.ff.pv.Branch + " (" + m.ff.pv.Repo + " PR #" + itoa(m.ff.pv.PRNumber) + ")"
	lines := m.fastForwardLines(w)
	room := m.room(keys)
	m.ff.off = max(min(m.ff.off, len(lines)-room), 0)
	return m.frame(head, lines[m.ff.off:], keys)
}

// wrapText cuts s into lines of at most w cells.
func wrapText(s string, w int) []string {
	return strings.Split(ansi.Hardwrap(s, max(w, 10), true), "\n")
}
