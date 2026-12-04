package tui

import (
	"context"
	"errors"
	"regexp"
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

// pubState is the confirmation screen's state.
type pubState struct {
	pv       readmodel.PublishPreview
	draft    bool
	off      int  // the scroll
	busy     bool // approving
	showDiff bool // d: the unreviewed commits' diff in place of the body
	diff     *readmodel.Diff
	diffErr  string
}

type (
	prepMsg struct {
		id    string
		again bool
		draft *bool // the draft to keep when the screen is read again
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

// prepare reads the confirmation screen of the open change.
func (m *Model) prepare(again bool, draft *bool, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	m.setStatus("GitHub に問い合わせています…")
	return func() tea.Msg {
		pv, err := p.Prepare(m.ctx, me, id, again)
		return prepMsg{id: id, again: again, draft: draft, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotPrep(msg prepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	if msg.err != nil {
		if m.cur() == scrPublish {
			m.pop()
		}
		m.setErr(msg.err)
		return nil
	}
	ps := &pubState{pv: msg.pv, draft: msg.pv.Draft}
	if msg.draft != nil {
		ps.draft = *msg.draft
	}
	m.pub = ps
	if m.cur() != scrPublish {
		m.push(scrPublish)
	}
	if msg.note != "" {
		m.setErr(errors.New(msg.note))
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
		m.setStatus("PR #" + itoa(msg.res.PRNumber) + did + msg.res.PRURL + " (o でブラウザで開く)")
	case msg.res.Stopped != "":
		m.setErr(errors.New(msg.res.Stopped))
	case msg.res.Busy:
		m.setStatus("別のプロセスが送っています")
	}
	return m.reload()
}

func (m *Model) publishKeys() string {
	if m.pub == nil {
		return "esc やめる"
	}
	if m.pub.showDiff {
		return "d 本文に戻る  j/k スクロール  esc やめる"
	}
	s := "y 承認して送る  e 題と本文を直す  D draft"
	if m.pub.pv.Unreviewed > 0 {
		s += "  d 未レビューの差分"
	}
	return s + "  m 整形 / 生  j/k スクロール  esc やめる"
}

func (m *Model) publishLines(w int) []string {
	ps := m.pub
	pv := ps.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	var out []string
	out = append(out, label("GitHub", "@"+pv.Viewer+" として作る"))
	where := "リモートにブランチがない → 新しく作る"
	if pv.RemoteHas {
		where = "リモートの " + pv.Head + " @ " + shortOID(pv.RemoteOID) + " を進める"
	}
	out = append(out, label("push 先", pv.PushURL+"  "+where))
	base := pv.Base + " @ " + shortOID(pv.BaseOID) + " (" + pv.BaseRef + ")"
	out = append(out, label("base", base))
	for _, wn := range pv.Warnings {
		out = append(out, "            "+stWarn.Render("⚠ "+wn))
	}
	out = append(out, label("head", pv.Head+" @ "+shortOID(pv.HeadOID)))
	box := "[ ]"
	if ps.draft {
		box = "[x]"
	}
	out = append(out, spread(label("種類", box+" draft (既定はしない)"), "(D で切り替え) ", w))
	out = append(out, label("題", pv.Title))
	if pv.Reapprove && len(pv.Changed) > 0 {
		out = append(out, rule("承認したあとに変わった点", w))
		for _, c := range pv.Changed {
			out = append(out, "   "+c)
		}
	}
	if ps.showDiff {
		return append(out, m.pubDiffLines(w)...)
	}
	out = append(out, rule("push するコミット ("+itoa(len(pv.Commits))+")", w))
	for _, c := range pv.Commits {
		if c.Unreviewed {
			out = append(out, stWarn.Render(cut(" ⚠ "+shortOID(c.OID)+"  "+c.Subject, w-30))+stDim.Render("  ← 最後に頼まれたあとのコミット (未レビュー)"))
			continue
		}
		out = append(out, "   "+shortOID(c.OID)+"  "+c.Subject)
	}
	out = append(out, m.pushRunLines(w)...)
	out = append(out, rule("本文 (全文)", w))
	if strings.TrimSpace(pv.Body) == "" {
		out = append(out, stDim.Render("   (本文なし)"))
	} else {
		// Drawn as GitHub will show it, or raw with m: what is approved is the raw text.
		out = append(out, m.mdLines(pv.Body, "   ", w, m.rawMD(scrPublish))...)
	}
	var notes []string
	if pv.Unresolved > 0 {
		notes = append(notes, "未解決のスレッドが "+itoa(pv.Unresolved)+" 件あります (ローカルにだけ残り、PR には載りません)")
	}
	if pv.Unreviewed > 0 {
		notes = append(notes, "レビューしていないコミットが "+itoa(pv.Unreviewed)+" 件あります")
	}
	if len(notes) > 0 {
		out = append(out, rule("注意", w))
		for _, n := range notes {
			out = append(out, stWarn.Render("   "+n))
		}
	}
	return out
}

// pushRunLines are the hooks and git settings that run on push (design.md 3.7・7.5). The
// repository's are marked, a sandboxed agent can change them, and those that run a command
// say so; the usual ones (every clone's remote url and fetch, the user's includes) are
// dimmed at the end so that the marks are not ones the user learns to skip. Only how they
// are shown: all of them are listed and in the approval.
func (m *Model) pushRunLines(w int) []string {
	pv := m.pub.pv
	out := []string{rule("push のときに動くもの (承認の前に確かめてください)", w)}
	if len(pv.PushRuns) == 0 {
		return append(out, stDim.Render("   (なし)"))
	}
	usualShown := false
	for _, r := range pv.PushRuns {
		var line, where string
		if r.Kind == "hook" {
			line = "   フック  " + r.Name + "  (" + r.Value + ")"
		} else {
			v := r.Value
			if r.Hidden {
				v = "(値は隠しています)"
			}
			line = "   設定    " + r.Name + " = " + v
			where = "(" + r.Scope + " " + r.Origin + ")"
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
	if pv.MorePushRuns > 0 {
		out = append(out, stDim.Render("   ほか "+itoa(pv.MorePushRuns)+" 件"))
	}
	return out
}

func (m *Model) pubDiffLines(w int) []string {
	ps := m.pub
	out := []string{rule("未レビューの差分 ("+shortOID(ps.pv.UnreviewedOf)+" から)", w)}
	switch {
	case ps.diffErr != "":
		return append(out, stErr.Render(" "+ps.diffErr))
	case ps.diff == nil:
		return append(out, " 読み込み中…")
	}
	for _, f := range ps.diff.Files {
		p := f.Path
		if f.OldPath != "" {
			p = f.OldPath + " → " + f.Path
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

func (m *Model) renderPublish() string {
	w := max(m.width, 20)
	keys := m.publishKeys()
	if m.pub == nil {
		return m.frame("PR を出す", nil, keys)
	}
	head := "PR を出す ─ " + m.pub.pv.Repo
	if m.pub.pv.Reapprove {
		head = "承認し直す ─ " + m.pub.pv.Repo
	}
	lines := m.publishLines(w)
	room := m.room(keys)
	m.pub.off = max(min(m.pub.off, len(lines)-room), 0)
	return m.frame(head, lines[m.pub.off:], keys)
}

func (m *Model) publishKey(s string) tea.Cmd {
	ps := m.pub
	if ps != nil && ps.busy {
		return nil // approving: what comes of it closes the screen
	}
	switch s {
	case "esc", "q":
		m.pub = nil
		m.pop()
		m.setStatus("やめました")
		return nil
	}
	if ps == nil {
		return nil
	}
	switch s {
	case "j", "down":
		ps.off++
	case "k", "up":
		ps.off = max(ps.off-1, 0)
	case "ctrl+d":
		ps.off += m.room(m.publishKeys()) / 2
	case "ctrl+u":
		ps.off = max(ps.off-m.room(m.publishKeys())/2, 0)
	case "D":
		ps.draft = !ps.draft
	case "m":
		m.toggleRaw(scrPublish)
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
	case "e":
		return m.openDescription()
	case "y":
		return m.approve()
	}
	return nil
}

// approve approves what the screen shows, and sends it.
func (m *Model) approve() tea.Cmd {
	ps := m.pub
	pv := ps.pv
	in := app.ApproveInput{Change: pv.ChangeID, PushURL: pv.PushURL, BaseOID: pv.BaseOID, HeadOID: pv.HeadOID,
		Title: pv.Title, Body: pv.Body, Draft: ps.draft, ViewerID: pv.ViewerID, Viewer: pv.Viewer, RepoID: pv.RepoID,
		PushRuns: pv.PushRunsOf, Again: pv.Reapprove}
	ps.busy = true
	m.setStatus("承認しています…")
	p := m.opt.Publish
	return func() tea.Msg {
		_, err := p.Approve(m.ctx, me, in)
		return approvedMsg{id: pv.ChangeID, err: err}
	}
}

func (m *Model) gotApproved(msg approvedMsg) tea.Cmd {
	if m.pub != nil {
		m.pub.busy = false
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		draft := m.pub != nil && m.pub.draft
		again := m.pub != nil && m.pub.pv.Reapprove
		return m.prepare(again, &draft, app.ErrChanged.Error()+"。新しい内容で出し直しました")
	case msg.err != nil:
		m.pub = nil
		if m.cur() == scrPublish {
			m.pop()
		}
		m.setErr(msg.err)
		return m.reload()
	}
	m.pub = nil
	if m.cur() == scrPublish {
		m.pop()
	}
	m.setStatus("承認しました。送っています…")
	return tea.Batch(m.reload(), m.send())
}

// openDescription opens the title and the description in the input ("題\n\n本文"): saving
// writes them through the use case and reads the screen again.
func (m *Model) openDescription() tea.Cmd {
	pv := m.pub.pv
	return m.openInput(inputState{kind: inDescription, title: "題と本文を直す (1 行目が題、空行のあとが本文)",
		initial: pv.Title + "\n\n" + pv.Body, change: pv.ChangeID})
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
	id, rv := m.input.change, m.opt.Review
	draft := m.pub != nil && m.pub.draft
	again := m.pub != nil && m.pub.pv.Reapprove
	return func() tea.Msg {
		_, err := rv.UpdateDescription(m.ctx, me, id, &title, &body)
		return doneMsg{status: "題と本文を直しました", err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then:  func(m *Model) tea.Cmd { return m.prepare(again, &draft, "") }}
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
	for _, o := range ov.Outbox {
		name := "push"
		if o.Kind == "create_pr" {
			name = "PR の作成"
		}
		mark, said := "", ""
		switch o.State {
		case "done":
			mark = " ✓"
			if o.PRNumber > 0 {
				mark += " #" + itoa(o.PRNumber) + " " + o.PRURL
			}
		case "pending":
			mark = " …"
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
		if o.Message != "" && o.State != "done" && o.Message != said && !slices.Contains(notes, o.Message) {
			notes = append(notes, o.Message)
		}
		if o.Warning != "" && !slices.Contains(notes, "⚠ "+o.Warning) {
			notes = append(notes, "⚠ "+o.Warning)
		}
	}
	out := []string{rule("PR を出す", w), cut(" "+strings.Join(parts, " → "), w)}
	for _, n := range notes {
		out = append(out, wrap(n, "   ", w)...)
	}
	if m.stuck() {
		out = append(out, stWarn.Render(cut("   P 承認し直す  r もう一度 (失敗したとき)  x 捨てる", w)))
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
		if ov.Turn == "agent" {
			m.setErr(app.ErrAgentTurnPublish)
			return nil, true
		}
		return m.prepare(m.stuck(), nil, ""), true
	case "r":
		if m.opt.Publish == nil {
			return nil, true
		}
		if !m.failed() {
			m.setStatus("送っています…")
			return m.send(), true
		}
		id, p := ov.ID, m.opt.Publish
		return func() tea.Msg {
			if err := p.Retry(m.ctx, me, id); err != nil {
				return doneMsg{err: err}
			}
			return doneMsg{status: "もう一度送ります…", then: func(m *Model) tea.Cmd { return m.send() }}
		}, true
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
		u := ov.PRURL
		if !validPRURL(u, ov.PRNumber) {
			m.setErr(errors.New("PR の URL が思った形ではないので開きません: " + termsafe.String(u)))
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

// prURLRE is a pull request's page on github.com: an owner and a repository of GitHub's
// characters, and a number.
var prURLRE = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}/pull/([1-9][0-9]{0,9})$`)

// validPRURL reports whether u is https://github.com/<owner>/<name>/pull/<number>
// (design.md 7.4 の 4). The names are not compared with the repository's: GitHub answers
// with the new name after a rename, and the pull request was matched by the repository's
// node id.
func validPRURL(u string, number int) bool {
	m := prURLRE.FindStringSubmatch(u)
	return m != nil && m[1] == itoa(number) && !strings.Contains(u, "/../") && !strings.Contains(u, "/./")
}
