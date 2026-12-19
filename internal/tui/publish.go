package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screen (design.md 3.7, spec pr-publish): what the approval sends, read
// again when it opens; y approves it and sends it at once. The outbox's progress shows in
// the overview.

// pubView is the confirmation screen (a view and an mdView, view.go): its state goes
// with it when it closes.
type pubView struct {
	pv       readmodel.PublishPreview
	draft    bool
	taskOff  bool // t: the Asana task's link left out of the body
	off      int  // the scroll
	busy     bool // approving
	reads    int  // reads again on their way (after e): y waits for the last (#43)
	showDiff bool // d: the unreviewed commits' diff in place of the body
	diff     *readmodel.Diff
	diffErr  string
	// The reviewers' section (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1): revOn
	// while r has the cursor in it, on row revSel (drawn on line revLine); add is the +
	// line.
	revOn   bool
	revSel  int
	revLine int
	add     *nameInput
	addLine int // the line of the + line, kept on the screen with why under it
}

type (
	prepMsg struct {
		id    string
		again bool
		keep  *pubKeep // the choices to keep when the screen is read again
		pv    readmodel.PublishPreview
		err   error
		note  string // what to say once it opened ("画面を開いたあとに内容が変わりました")
	}
	approvedMsg struct {
		id  string
		err error
	}
	sendMsg struct {
		res readmodel.SendResult
		err error
	}
	pubDiffMsg struct {
		d   readmodel.Diff
		err error
	}
)

// taskLink is the Asana task's link the user leaves in ("" none, or left out).
func (ps *pubView) taskLink() string {
	if ps.taskOff {
		return ""
	}
	return ps.pv.TaskLink
}

// body is the body the approval sends: the description, with the task's link at its end
// when it is left in (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 4・6 章).
func (ps *pubView) body() termsafe.Text {
	if ps.taskLink() != "" {
		return ps.pv.BodyWithTask
	}
	return ps.pv.Body
}

// taskLines are the screen's Asana line: none without a .asana.json to read.
func (ps *pubView) taskLines(label func(k, v string) string, w int) []string {
	pv := ps.pv
	switch {
	case pv.TaskLink != "" && ps.taskOff:
		return []string{spread(label("Asana", "[ ] 外しました"), "(t で戻す) ", w)}
	case pv.TaskLink != "":
		out := []string{spread(label("Asana", "[x] "+pv.TaskLink), "(t で外す) ", w)}
		if pv.TaskFrom != "" {
			out = append(out, stDim.Render("            "+pv.TaskFrom+" から"))
		}
		return out
	case pv.TaskNote != "":
		return []string{label("Asana", stDim.Render(pv.TaskNote))}
	}
	return nil
}

// pubKeep are the user's choices on the confirmation screen, kept when it is read again.
// hadLink: the screen had a task's link to leave in or out (only then is taskOff the
// user's choice, over the screen's own).
// picks: the reviewers' rows picked or not, by reviewerPick; typed: the names added with +
// (looked up again only with +: the screen read again offers what it reads).
type pubKeep struct {
	draft, taskOff, hadLink bool
	picks                   map[string]bool
	typed                   []string
}

// reviewerPick is a reviewer row's key in pubKeep.picks.
func reviewerPick(team bool, name string) string {
	if team {
		return "t:" + strings.ToLower(name)
	}
	return "u:" + strings.ToLower(name)
}

// lostTyped reports whether one of the names typed (reviewerPick) is not a row of ps.
func (ps *pubView) lostTyped(typed []string) bool {
	for _, k := range typed {
		if !slices.ContainsFunc(ps.pv.Reviewers, func(r readmodel.PublishReviewer) bool { return reviewerPick(r.Team, r.Name.String()) == k }) {
			return true
		}
	}
	return false
}

// keepPub is what the open confirmation screen's user chose.
func (m *Model) keepPub() *pubKeep {
	ps := viewOf[*pubView](m)
	if ps == nil {
		return &pubKeep{}
	}
	k := &pubKeep{draft: ps.draft, taskOff: ps.taskOff, hadLink: ps.pv.TaskLink != "", picks: map[string]bool{}}
	for _, r := range ps.pv.Reviewers {
		if r.CanPick() {
			k.picks[reviewerPick(r.Team, r.Name.String())] = r.Selected
		}
		if r.Source == readmodel.SourceTyped {
			k.typed = append(k.typed, reviewerPick(r.Team, r.Name.String()))
		}
	}
	return k
}

// prepare reads the confirmation screen of the open change.
func (m *Model) prepare(again bool, keep *pubKeep, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	if ps := viewOf[*pubView](m); ps != nil {
		ps.reads++
	}
	m.setStatus(own("GitHub に問い合わせています…"))
	return func() tea.Msg {
		pv, err := p.Prepare(m.ctx, me, id, again)
		return prepMsg{id: id, again: again, keep: keep, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotPrep(msg prepMsg) tea.Cmd {
	if msg.id != m.changeID {
		m.remoteConfirm = "" // (not opened: the screen asked from outside is not this)
		return nil
	}
	// The screen read again: under another screen opened meanwhile, it closes there and the
	// new one opens on top (it does not stay behind, waiting for a read already in).
	old := viewOf[*pubView](m)
	if msg.err != nil {
		m.remoteConfirm = "" // (not opened)
		if old != nil {
			m.drop(old)
		}
		m.setErr(msg.err)
		return nil
	}
	ps := &pubView{pv: msg.pv, draft: msg.pv.Draft, taskOff: msg.pv.TaskOff}
	if old != nil {
		ps.reads = max(old.reads-1, 0) // another read again still on its way (#43)
	}
	if msg.keep != nil {
		ps.draft = msg.keep.draft
		if msg.keep.hadLink {
			ps.taskOff = msg.keep.taskOff
		}
		for i := range ps.pv.Reviewers {
			r := &ps.pv.Reviewers[i]
			if on, ok := msg.keep.picks[reviewerPick(r.Team, r.Name.String())]; ok && r.CanPick() {
				r.Selected = on
			}
		}
	}
	reopen(m, old, ps)
	m.openedFromOutside(viewOrNil(old), ps)
	note := msg.note
	if msg.keep != nil && ps.lostTyped(msg.keep.typed) {
		lost := "+ で足した名前は、もう一度 + で足してください"
		if note == "" {
			note = lost
		} else {
			note += "。" + lost
		}
	}
	if note != "" {
		m.setErr(errors.New(note))
	} else {
		m.status = ""
	}
	return nil
}

// send sends the outbox (on start, ctrl+r, after an approval, r).
func (m *Model) send() tea.Cmd {
	if m.opt.Publish == nil || m.sending {
		return nil
	}
	m.sending = true
	p := m.opt.Publish
	return func() tea.Msg {
		res, err := p.Send(m.ctx)
		return sendMsg{res: res, err: err}
	}
}

func (m *Model) gotSend(msg sendMsg) tea.Cmd {
	m.sending = false
	switch {
	case msg.err != nil:
		m.setErr(msg.err)
	case msg.res.PRNumber > 0:
		did := " を作りました "
		if msg.res.PRFound {
			did = " を見つけて結び付けました "
		}
		m.setStatus("PR #" + itoa(msg.res.PRNumber) + did + oneLine(msg.res.PRURL) + " (o でブラウザで開く)")
	case msg.res.Stopped != "":
		m.setErr(errors.New(msg.res.Stopped))
	case msg.res.Busy:
		m.setStatus("別のプロセスが送っています")
	case len(msg.res.Merged) > 0:
		m.setStatus("merge しました")
	case len(msg.res.Reviewed) > 0 && msg.res.Stacked:
		// openspec/changes/archive/2026-12-06-review-others design-review.md 2 章.
		m.setStatus("GitHub の下書きのレビューに積みました。Submit は GitHub で")
	case len(msg.res.Reviewed) > 0:
		m.setStatus("レビューを送りました")
	case len(msg.res.Responded) > 0 && msg.res.Stacked:
		// openspec/changes/archive/2026-12-06-review-others design-pending.md 4 章.
		m.setStatus("GitHub の下書きのレビューに積みました。Submit は GitHub で (o で開く)")
	case len(msg.res.Responded) > 0:
		m.setStatus("返信を送りました")
	}
	// What was sent is read back from GitHub at once (design.md 6.4).
	cmds := []tea.Cmd{m.reload()}
	for _, id := range append(append([]string{}, msg.res.Responded...), msg.res.Reviewed...) {
		cmds = append(cmds, m.syncWith(id, false, app.SyncOptions{Auto: true, Force: true}))
	}
	return tea.Batch(cmds...)
}

func (ps *pubView) keys(*Model) string {
	if ps.add != nil {
		return addNameKeys
	}
	if ps.revOn {
		return "j/k 動く  space 入れる / 外す  + 足す  r/esc 段から出る"
	}
	if ps.showDiff {
		return "d 本文に戻る  j/k スクロール  esc やめる"
	}
	s := "y 承認して送る  e 題と本文を直す  D draft"
	if ps.pv.TaskLink != "" {
		s += "  t Asana"
	}
	s += "  r レビュアー  + 足す"
	if ps.pv.Unreviewed > 0 {
		s += "  d 未レビューの差分"
	}
	return s + "  m 整形 / 生  j/k スクロール  esc やめる"
}

func (*pubView) help(m *Model) []string { return helpOf(m, tPubHelp) }

// showsMD: the body, drawn or raw (m), and not the unreviewed diff in its place.
func (ps *pubView) showsMD(*Model) bool { return !ps.showDiff }

func (ps *pubView) title(*Model) string {
	if ps.pv.Reapprove {
		return own("承認し直す ─ ") + oneLine(ps.pv.Repo)
	}
	return own("PR を出す ─ ") + oneLine(ps.pv.Repo)
}

func (ps *pubView) lines(m *Model, w, room int) []string {
	lines := ps.all(m, w)
	if !ps.showDiff {
		switch {
		case ps.add != nil:
			// The + line and why under it (two lines) are kept on the screen.
			ps.off = showLines(ps.off, ps.addLine, 2, room)
		case ps.revOn:
			ps.off = showLines(ps.off, ps.revLine, 1, room)
		}
	}
	return scrolled(lines, &ps.off, room)
}

// all are the screen's lines, unscrolled (they note the lines of the reviewers' cursor and
// of +).
func (ps *pubView) all(m *Model, w int) []string {
	pv := ps.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	var out []string
	out = append(out, label("GitHub", "@"+oneLine(pv.Viewer)+" として作る"))
	where := own("リモートにブランチがない → 新しく作る")
	if pv.RemoteHas {
		where = "リモートの " + oneLine(pv.Head) + " @ " + shortOID(pv.RemoteOID) + " を進める"
	}
	out = append(out, label("push 先", oneLine(pv.PushURL)+"  "+where))
	base := oneLine(pv.Base) + " @ " + shortOID(pv.BaseOID) + " (" + oneLine(pv.BaseRef) + ")"
	out = append(out, label("base", base))
	for _, wn := range pv.Warnings {
		out = append(out, "            "+stWarn.Render("⚠ "+wn.String()))
	}
	out = append(out, label("head", oneLine(pv.Head)+" @ "+shortOID(pv.HeadOID)))
	box := "[ ]"
	if ps.draft {
		box = "[x]"
	}
	out = append(out, spread(label("種類", box+" draft (既定はしない)"), "(D で切り替え) ", w))
	out = append(out, label("題", oneLine(pv.Title)))
	out = append(out, ps.taskLines(label, w)...)
	out = append(out, ps.reviewerLines(len(out), w)...)
	if pv.Reapprove && len(pv.Changed) > 0 {
		out = append(out, rule("承認したあとに変わった点", w))
		for _, c := range pv.Changed {
			out = append(out, "   "+c)
		}
	}
	if ps.showDiff {
		return append(out, unreviewedLines(pv.UnreviewedOf, ps.diff, ps.diffErr, w)...)
	}
	out = append(out, rule("push するコミット ("+itoa(len(pv.Commits))+")", w))
	for _, c := range pv.Commits {
		if c.Unreviewed {
			out = append(out, stWarn.Render(cut(" ⚠ "+shortOID(c.OID)+"  "+oneLine(c.Subject), w-30))+stDim.Render(own("  ← 最後に頼まれたあとのコミット (未レビュー)")))
			continue
		}
		out = append(out, "   "+shortOID(c.OID)+"  "+oneLine(c.Subject))
	}
	out = append(out, pushRunLines(pv.PushRuns, pv.MorePushRuns, w)...)
	out = append(out, rule("本文 (全文)", w))
	if body := ps.body(); strings.TrimSpace(body.String()) == "" {
		out = append(out, stDim.Render("   (本文なし)"))
	} else {
		// Drawn as GitHub will show it, or raw with m: what is approved is the raw text.
		out = append(out, mdLines(m, body, "   ", w, m.pubRaw)...)
	}
	// The same words approval show prints (readmodel.ApprovalOf).
	notes := readmodel.PublishNotes(pv.Unresolved, pv.Unreviewed)
	if len(notes) > 0 {
		out = append(out, rule("注意", w))
		for _, n := range notes {
			out = append(out, stWarn.Render("   "+n))
		}
	}
	return out
}

// reviewerLines are the section of who to ask to review once the pull request is made
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1), starting on line at of the screen.
func (ps *pubView) reviewerLines(at, w int) []string {
	rows := ps.pv.Reviewers
	n := pickedCount(rows, func(r readmodel.PublishReviewer) bool { return r.Selected })
	out := []string{rule("レビューを頼む ("+itoa(n)+own(") ─ r で選ぶ ─ + で足す"), w)}
	ps.revSel = max(min(ps.revSel, len(rows)-1), 0)
	for i, r := range rows {
		cur := ps.revOn && i == ps.revSel
		if cur {
			ps.revLine = at + len(out)
		}
		out = append(out, reviewerLine(r.Name, r.Source, r.Team, r.Selected, r.CanPick(), r.Why.String(), cur, w))
	}
	if len(rows) == 0 {
		out = append(out, stDim.Render("   (なし。+ で足せます)"))
	}
	if ps.add != nil {
		ps.addLine = at + len(out)
		out = append(out, ps.add.lines(w)...)
	}
	return out
}

// revKey handles a key in the reviewers' section.
func (ps *pubView) revKey(m *Model, s string) tea.Cmd {
	rows := ps.pv.Reviewers
	switch s {
	case "r", "esc":
		ps.revOn = false
	case "j", "down":
		ps.revSel = min(ps.revSel+1, max(len(rows)-1, 0))
	case "k", "up":
		ps.revSel = max(ps.revSel-1, 0)
	case "space", " ":
		if len(rows) == 0 {
			return nil
		}
		r := &rows[ps.revSel]
		if !r.CanPick() {
			m.setStatus("この行は選べません: " + r.Why.String())
			return nil
		}
		r.Selected = !r.Selected
	case "+":
		ps.add = &nameInput{}
	}
	return nil
}

// nameKey handles a key on the + line of the screen to publish.
func (ps *pubView) nameKey(m *Model, s string) tea.Cmd {
	return m.nameKey(&ps.add, s, ps.pv.ChangeID, false, func(n review.ReviewerName) (bool, string) {
		for i := range ps.pv.Reviewers {
			r := &ps.pv.Reviewers[i]
			if r.Team != n.Team || !strings.EqualFold(r.Name.String(), n.Name) {
				continue
			}
			if !r.CanPick() {
				return true, "選べない名前です: " + r.Why.String()
			}
			r.Selected, ps.revSel = true, i
			return true, ""
		}
		return false, ""
	})
}

// pushRunLines are the hooks and git settings that run on push (design.md 3.7・7.5). The
// repository's are marked, a sandboxed agent can change them, and those that run a command
// say so; the usual ones (every clone's remote url and fetch, the user's includes) are
// dimmed at the end so that the marks are not ones the user learns to skip. Only how they
// are shown: all of them are listed and in the approval.
func pushRunLines(runs []readmodel.PushRun, more, w int) []string {
	out := []string{rule("push のときに動くもの (承認の前に確かめてください)", w)}
	if len(runs) == 0 {
		return append(out, stDim.Render("   (なし)"))
	}
	usualShown := false
	for _, r := range runs {
		var line, where string
		if r.Kind == "hook" {
			line = "   フック  " + oneLine(r.Name) + "  (" + oneLine(r.Value) + ")"
		} else {
			v := oneLine(r.Value)
			if r.Hidden {
				v = "(値は隠しています)"
			}
			line = "   設定    " + oneLine(r.Name) + " = " + v
			where = "(" + r.Scope + " " + oneLine(r.Origin) + ")"
		}
		if r.Usual {
			if !usualShown {
				out = append(out, stDim.Render("   ふつうの設定 (どのリポジトリにもあるもの・ほかのファイルの読み込み)"))
				usualShown = true
			}
			out = append(out, stDim.Render(cut(line+"  "+where, w)))
			continue
		}
		if r.InRepo {
			mark := "           ⚠ リポジトリの中"
			if r.Command {
				mark += "・コマンドを動かす"
			}
			out = append(out, stWarn.Render(cut(line, w)))
			out = append(out, stWarn.Render(cut(mark+" "+where, w)))
			continue
		}
		out = append(out, cut(line, w))
		if where != "" {
			out = append(out, stDim.Render(cut("           "+where, w)))
		}
	}
	if more > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(more)+" 件"))
	}
	return out
}

// unreviewedLines are the lines of the unreviewed commits' diff d (from from), or of why
// it is not there.
func unreviewedLines(from string, d *readmodel.Diff, derr string, w int) []string {
	out := []string{rule("未レビューの差分 ("+shortOID(from)+" から)", w)}
	switch {
	case derr != "":
		return append(out, stErr.Render(" "+derr))
	case d == nil:
		return append(out, own(" 読み込み中…"))
	}
	for _, f := range d.Files {
		p := oneLine(f.Path)
		if f.OldPath != "" {
			p = oneLine(f.OldPath) + own(" → ") + p
		}
		out = append(out, stHeader.Render(" "+statusLetter(f.Status)+" "+p))
		if f.Binary {
			out = append(out, stDim.Render("   (バイナリ)"))
		}
		for _, h := range f.Hunks {
			out = append(out, stHunk.Render(cut("   @@ -"+itoa(h.OldStart)+","+itoa(h.OldLines)+" +"+itoa(h.NewStart)+","+itoa(h.NewLines)+" @@", w)))
			for _, l := range h.Lines {
				text := expandTabs(l.Text)
				switch l.Kind {
				case "add":
					out = append(out, stAdd.Render(cut("   +"+text, w)))
				case "del":
					out = append(out, stDel.Render(cut("   -"+text, w)))
				default:
					out = append(out, cut("    "+text, w))
				}
			}
		}
	}
	return out
}

// grabbing: a name is being typed on the + line.
func (ps *pubView) grabbing() bool { return ps.add != nil && !ps.busy }

// grab takes the keys while a name is typed on the + line: its letters are not the keys
// that move (H, L, g, motion.go).
func (ps *pubView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !ps.grabbing() {
		return nil, false
	}
	return ps.key(m, k.String()), true
}

func (ps *pubView) key(m *Model, s string) tea.Cmd {
	if ps.busy {
		return nil // approving: what comes of it closes the screen
	}
	if ps.add != nil {
		return ps.nameKey(m, s)
	}
	if m.confirmHeld(s, "y", "D", "t", "r", "+", "space", " ") {
		return nil // opened from outside a moment ago (remote_keys.go)
	}
	if ps.revOn && !ps.showDiff {
		return ps.revKey(m, s)
	}
	switch s {
	case "esc", "q":
		m.drop(ps)
		m.setStatus("やめました")
	case "j", "down":
		ps.off++
	case "k", "up":
		ps.off = max(ps.off-1, 0)
	case "ctrl+d":
		ps.off += m.room(ps.keys(m)) / 2
	case "ctrl+u":
		ps.off = max(ps.off-m.room(ps.keys(m))/2, 0)
	case "ctrl+f":
		ps.off += m.room(ps.keys(m))
	case "ctrl+b":
		ps.off = max(ps.off-m.room(ps.keys(m)), 0)
	case "D":
		ps.draft = !ps.draft
	case "t":
		if ps.pv.TaskLink != "" {
			ps.taskOff = !ps.taskOff
		}
	case "m":
		// The confirmation keeps its own choice (design-review.md 8 章), not Model.raw.
		m.pubRaw = !m.pubRaw
		m.setStatus(rawWord(m, m.pubRaw))
	case "d":
		if ps.pv.Unreviewed == 0 && !ps.showDiff {
			m.setStatus("レビューしていないコミットはありません")
			return nil
		}
		ps.showDiff, ps.off = !ps.showDiff, 0
		if ps.showDiff && ps.diff == nil {
			id, from, p := ps.pv.ChangeID, ps.pv.UnreviewedOf, m.opt.Publish
			return func() tea.Msg {
				d, err := p.UnreviewedDiff(m.ctx, id, from)
				return pubDiffMsg{d: d, err: err}
			}
		}
	case "r":
		if !ps.showDiff {
			ps.revOn = true
		}
	case "+":
		if !ps.showDiff {
			ps.add = &nameInput{}
		}
	case "e":
		return ps.openDescription(m)
	case "y":
		if ps.reads > 0 {
			m.setStatus(readingAgain)
			return nil
		}
		return ps.approve(m)
	}
	return nil
}

// approve approves what the screen shows, and sends it.
func (ps *pubView) approve(m *Model) tea.Cmd {
	pv := ps.pv
	// What is approved is the values the screen showed, as plain strings of the use case.
	in := app.ApproveInput{Change: pv.ChangeID, Repo: pv.Repo.String(), Head: pv.Head.String(), Base: pv.Base.String(),
		PushURL: pv.PushURL.String(), BaseOID: pv.BaseOID, HeadOID: pv.HeadOID, Title: pv.Title.String(), Body: pv.Body.String(),
		Draft: ps.draft, ViewerID: pv.ViewerID, Viewer: pv.Viewer.String(), RepoID: pv.RepoID,
		PushRuns: pv.PushRunsOf, TaskLink: ps.taskLink(), Again: pv.Reapprove, Reviewers: slices.Clone(pv.Reviewers)}
	ps.busy = true
	m.setStatus(own("承認しています…"))
	p := m.opt.Publish
	return func() tea.Msg {
		_, err := p.Approve(m.ctx, me, in)
		return approvedMsg{id: pv.ChangeID, err: err}
	}
}

func (m *Model) gotApproved(msg approvedMsg) tea.Cmd {
	ps := viewOf[*pubView](m)
	if ps != nil {
		ps.busy = false
	}
	if shownAgain(msg.err) {
		again := ps != nil && ps.pv.Reapprove
		return m.prepare(again, m.keepPub(), againNote(msg.err))
	}
	if ps != nil {
		m.drop(ps)
	}
	if msg.err != nil {
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(own("承認しました。送っています…"))
	return tea.Batch(m.reload(), m.send())
}

// shownAgain reports whether an approval refused with err opens its screen again with
// what is there now, err said (#43): what changed after the screen was confirmed (the
// drafts, git's settings and hooks, the names offered), not a state that stops it.
func shownAgain(err error) bool {
	return errors.Is(err, app.ErrChanged) || errors.Is(err, app.ErrTooManyPushRuns) || errors.Is(err, app.ErrPickedUnknown)
}

// againNote is what the screen opened again says of err.
func againNote(err error) string {
	return termsafe.ErrorText(err).String() + "。新しい内容で出し直しました"
}

// openDescription opens the title and the description in the input ("題\n\n本文"): saving
// writes them through the use case and reads the screen again.
func (ps *pubView) openDescription(m *Model) tea.Cmd {
	pv := ps.pv
	return m.openInput(inputState{kind: inDescription, title: "題と本文を直す (1 行目が題、空行のあとが本文)",
		initial: pv.Title.String() + "\n\n" + pv.Body.String(), change: pv.ChangeID})
}

// splitDescription reads "題\n\n本文" back.
func splitDescription(s string) (title, body string) {
	title, body, _ = strings.Cut(s, "\n")
	body = strings.TrimPrefix(body, "\r")
	body = strings.TrimPrefix(strings.TrimPrefix(body, "\n"), "\r\n")
	return strings.TrimRight(title, "\r"), body
}

// saveDescription writes the description the input holds.
func (m *Model) saveDescription(text string) tea.Cmd {
	title, body := splitDescription(text)
	if err := review.ValidateTitle(title); err != nil {
		m.setErr(err)
		return nil
	}
	if err := review.ValidateDescription(body); err != nil {
		m.setErr(err)
		return nil
	}
	m.input.saving = true
	id, rv, lane := m.input.change, m.opt.Review, m.opt.Lane
	keep := m.keepPub()
	ps := viewOf[*pubView](m)
	again := ps != nil && ps.pv.Reapprove
	return func() tea.Msg {
		_, err := rv.UpdateDescription(m.ctx, me, lane, id, &title, &body)
		return doneMsg{status: "題と本文を直しました", err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then:  func(m *Model) tea.Cmd { return m.prepare(again, keep, "") }}
	}
}

// overviewOutbox are the overview's lines of the latest approval: the progress, and what
// the user can do with a held or failed operation.
func (m *Model) overviewOutbox(w int) []string {
	ov := m.ov
	if len(ov.Outbox) == 0 {
		return nil
	}
	var parts []string
	var notes []string
	of, nth := map[string]int{}, map[string]int{}
	for _, o := range ov.Outbox {
		of[o.Kind]++
	}
	for _, o := range ov.Outbox {
		nth[o.Kind]++
		name := opName(o, nth[o.Kind], of[o.Kind])
		mark, said := "", ""
		switch o.State {
		case "done":
			mark = " ✓"
			if o.PRNumber > 0 {
				mark += " #" + itoa(o.PRNumber) + " " + oneLine(o.PRURL)
			}
		case "pending":
			mark = own(" …")
			if o.Verify {
				said = "送れたか分からないので確かめています"
				mark = " (" + said + ")"
			}
		case "sending":
			mark = " (送っています)"
		case "held":
			mark = " ⏸ 保留"
		case "failed":
			mark = " ✗ 失敗"
		case "discarded":
			mark = " (捨てた)"
		}
		parts = append(parts, name+mark)
		// What the progress line says already, or a note said once, is not said again.
		if msg := o.Message.String(); msg != "" && o.State != "done" && msg != said && !slices.Contains(notes, msg) {
			notes = append(notes, msg)
		}
		if warn := "⚠ " + o.Warning.String(); o.Warning != "" && !slices.Contains(notes, warn) {
			notes = append(notes, warn)
		}
	}
	title, again := "PR を出す", "P"
	switch {
	case m.responding():
		title, again = "返信を送る", "S"
	case m.reviewing():
		title, again = "レビューを送る", "S"
	case m.merging():
		title, again = "merge", "M"
	case m.editing():
		title, again = "題と本文を書き換える (#"+itoa(ov.PRNumber)+")", "E"
	}
	progress := " " + strings.Join(parts, own(" → "))
	if fp := ov.OutboxFingerprint; len(fp) >= 12 {
		// The same digits approval show prints (design-output.md 3 章).
		progress += "  指紋 " + fp[:12]
	}
	if ov.OutboxByWeb {
		// Approved in the browser (openspec/changes/archive/2026-12-07-web-approval design.md 7 章).
		progress += "  Web で承認"
	}
	out := []string{rule(title, w), cut(progress, w)}
	for _, n := range notes {
		out = append(out, wrap(n, "   ", w)...)
	}
	if m.stuck() {
		out = append(out, stWarn.Render(cut("   "+again+" 承認し直す  r もう一度 (失敗したとき)  x 捨てる", w)))
	}
	return out
}

// stuck reports whether the latest approval has a held or failed operation.
func (m *Model) stuck() bool {
	if m.ov == nil {
		return false
	}
	for _, o := range m.ov.Outbox {
		if o.State == "held" || o.State == "failed" {
			return true
		}
	}
	return false
}

func (m *Model) failed() bool {
	if m.ov == nil {
		return false
	}
	for _, o := range m.ov.Outbox {
		if o.State == "failed" {
			return true
		}
	}
	return false
}

// publishOverviewKey handles the overview's keys of making the pull request: P, r, x, o.
func (m *Model) publishOverviewKey(s string) (tea.Cmd, bool) {
	ov := m.ov
	switch s {
	case "P":
		if m.opt.Publish == nil {
			return nil, true
		}
		if ov.State == "published" {
			m.setStatus("この変更は PR を出しました (o でブラウザで開く)")
			return nil, true
		}
		if ov.State != "open" {
			m.setStatus("この変更は開いていません")
			return nil, true
		}
		if m.linkProposed() {
			m.setStatus("取り込みの承認待ちです。B で確かめてください")
			return nil, true
		}
		if ov.Turn == "agent" {
			m.setErr(app.ErrAgentTurnPublish)
			return nil, true
		}
		return m.prepare(m.stuck(), nil, ""), true
	case "S":
		if m.opt.Publish == nil || ov.State != "published" {
			return nil, false
		}
		if ov.Turn == "agent" {
			m.setErr(app.ErrAgentTurnRespond)
			return nil, true
		}
		if m.unfinishedOutbox() && !m.stuck() {
			m.setStatus("送っている途中です。終わってから開いてください")
			return nil, true
		}
		return m.prepareRespond(m.stuckFor(false), ""), true
	case "M":
		if m.opt.Publish == nil || ov.State != "published" {
			return nil, false
		}
		if m.unfinishedOutbox() && !m.stuck() {
			m.setStatus("送っている途中です。終わってから開いてください")
			return nil, true
		}
		return m.prepareMerge(), true
	case "E":
		// The rewrite of the pull request's title and body (openspec/changes/archive/2026-12-15-pr-edit
		// design-ui.md 1.1): one's own published change only.
		if m.opt.Publish == nil {
			return nil, true
		}
		if ov.State != "published" || isTheirs(ov.BoardItem) {
			m.setStatus("PR を出した後の自分の変更だけ書き換えられます")
			return nil, true
		}
		if m.unfinishedOutbox() && !m.stuck() {
			m.setStatus("送っている途中です。終わってから開いてください")
			return nil, true
		}
		return m.prepareEdit(), true
	case "r":
		if m.opt.Publish == nil {
			return nil, true
		}
		if !m.failed() {
			m.setStatus(own("送っています…"))
			return m.send(), true
		}
		id, p := ov.ID, m.opt.Publish
		return m.track(func() tea.Msg {
			if err := p.Retry(m.ctx, me, id); err != nil {
				return doneMsg{err: err}
			}
			return doneMsg{status: own("もう一度送ります…"), then: func(m *Model) tea.Cmd { return m.send() }}
		}), true
	case "x":
		if !m.stuck() {
			return nil, false
		}
		id, p := ov.ID, m.opt.Publish
		m.ask("保留・失敗した送り出しの操作を捨てます。よろしいですか (y/N)", func() tea.Cmd {
			return m.write("捨てました", func(ctx context.Context) error { return p.Discard(ctx, me, id) }, nil)
		})
		return nil, true
	case "o":
		if ov.PRNumber == 0 || ov.PRURL == "" {
			m.setStatus("まだ PR がありません")
			return nil, true
		}
		u := ov.PRURL.String() // checked before it is opened
		if !validPRURL(u, ov.Repo.String(), ov.PRNumber) {
			m.setErr(errors.New("PR の URL が思った形ではないので開きません: " + u))
			return nil, true
		}
		open := m.opt.OpenURL
		return func() tea.Msg {
			if err := open(u); err != nil {
				return doneMsg{err: err}
			}
			return doneMsg{status: "ブラウザで開きました"}
		}, true
	}
	return nil, false
}

// validPRURL reports whether u is exactly https://github.com/<owner>/<name>/pull/<number>
// of the repository repo ("owner/name"): taken apart, each part checked, and compared with
// the URL made again from the repository's names (openspec/changes/archive/2026-12-04-review-response
// design.md 2.3; the names compared without case).
func validPRURL(u, repo string, number int) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && u != "" && review.CheckPullURL(u, owner, name, number) != ""
}
