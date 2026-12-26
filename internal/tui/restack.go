package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Stacking layers again on a lower layer that changed (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 1・7 章): b on the overview and the dashboard opens, as yugao decides, the
// screen to align the base (align_base.go), a line that says to change the base on GitHub,
// or this screen. It only reads: what happened, the layers to stack again, and three ways
// to do it, none of which yugao does itself (ADR 0102): @ asks an agent for the rebases
// (no push), c copies the commands, o opens GitHub (a GitHub stack only).
//
// The commands are app's (Query.Restack): made of names and object ids that passed their
// checks, each quoted. What c copies and what @ sends is made of those commands, the
// change's id and this file's own words only: no title, no comment.

var (
	tBaseNothing = i18n.New("b: することはありません (base は GitHub と合っていて、積み直すものもありません)", "b: nothing to do (the base is GitHub's, and nothing is to be stacked again)")
	// (b is on the dashboard and the diff too, where o does not open the pull request.)
	tBaseFix       = i18n.New("下の段は merge 済みです ・ GitHub で base を %s に変えます ・ 概要の o で開く", "the layer below is merged · change the base to %s on GitHub · o on the overview opens it")
	tBaseFixAny    = i18n.New("下の段は merge 済みです ・ GitHub で base を変えます ・ 概要の o で開く", "the layer below is merged · change the base on GitHub · o on the overview opens it")
	tRestackTitle  = i18n.New("積み直し %s %s PR #%d   %s", "Stack again %s %s PR #%d   %s")
	tRestackTitle0 = i18n.New("積み直し %s %s   %s", "Stack again %s %s   %s")
	tRestackName   = i18n.New("積み直し", "Stack again")
	tRestackRead   = i18n.New("積み直しの材料を読んでいます…", "reading what is to be stacked again…")
	tRestackGone   = i18n.New("積み直すものはありません (読み直したら、もう要りませんでした)", "nothing is to be stacked again (read again, it is not needed any more)")

	tRestackWhat      = i18n.New("何が起きたか", "what happened")
	tRestackAddedN    = i18n.NewN("下の %s に、あとからコミットが %d つ入りました。", "%[2]d commit was added to %[1]s below since.", "%[2]d commits were added to %[1]s below since.")
	tRestackAdded     = i18n.New("下の %s に、あとからコミットが入りました。", "Commits were added to %s below since.")
	tRestackRewritten = i18n.New("下の %s が書き換えられました (rebase・amend)。", "%s below was rewritten (rebase, amend).")
	tRestackLanded    = i18n.New("下の段が %s に入りました。差分に下の段の分が混ざっています。", "The layer below went into %s. Its changes are mixed into the diff.")
	tRestackUnknown   = i18n.New("下の %s の先頭から始まっていません (前の下の段の記録がありません)。", "It does not start at the head of %s below (no lower head was recorded).")
	tRestackTrunk     = i18n.New("土台の %s が進んで、GitHub が積み直しを求めています。", "The trunk %s moved, and GitHub asks to rebase the stack.")
	tRestackStill     = i18n.New("%s は、前の %s の上に載ったままです。", "%s still sit on %s as it was.")
	tRestackAnd       = i18n.New(" と ", " and ")
	tRestackNth       = i18n.New("⚠ 積み直す (%d 番目)", "⚠ stack again (no. %d)")
	tRestackCommits   = i18n.New("%s に入ったコミット (%d)", "commits that came into %s (%d)")
	tRestackMore      = i18n.NewN("  ほか %d 個 (古いもの)", "  %d more (older)", "  %d more (older)")
	tRestackFiles     = i18n.New("ぶつかりそうなファイル", "files that may conflict")
	tRestackFile      = i18n.New("  %s (%s の両方が変えている)", "  %s (changed by both: %s)")

	tRestackWays    = i18n.New("やり方を選ぶ", "pick a way")
	tRestackAsk     = i18n.New("@ agent に頼む  おすすめ", "@ ask an agent  recommended")
	tRestackAskHow  = i18n.NewN("手元の %d つの worktree で、下から順に rebase します。", "It rebases in the %d worktree here, from the bottom up.", "It rebases in the %d worktrees here, from the bottom up.")
	tRestackAskPush = i18n.New("push はしません。終わったら、差分と打つコマンドを出します", "It does not push. When done it shows the diff and the command to run")
	tRestackCopy    = i18n.New("c 自分で打つ  コマンドを写す", "c run them yourself  copy the commands")
	tRestackFetch   = i18n.New("# %d. 載せる先を取ってくる", "# %d. fetch what the layers go on")
	// The lines that begin with # are copied by c and pasted into a shell that may not take
	// # as a comment (zsh, typed at): they hold no name of a branch (the layer's position
	// and number; the name is in the command, quoted) and none of the shell's characters.
	tRestackIn       = i18n.New("# %d. %d 段目のブランチの worktree で", "# %d. in the worktree of the branch of layer %d")
	tRestackInNum    = i18n.New("# %d. %d 段目 #%d のブランチの worktree で", "# %d. in the worktree of the branch of layer %d #%d")
	tRestackNoUnder  = i18n.New("#    前の下の段のコミットも載せ直すことがあります", "#    commits of the earlier lower layer may be put again too")
	tRestackPushStep = i18n.New("# %d. 確かめてから、GitHub に送る", "# %d. after checking, send them to GitHub")
	tRestackAhead    = i18n.New("コマンドを出しません: %s 段目の GitHub の head が、手元のブランチの履歴に入っていません。ほかの人が push したのなら、先に手元へ取り込みます (積み直すと、そのコミットが消えます)。もう積み直したあとなら、残りは push だけです",
		"No commands are given: the head on GitHub of layer %s is not in the history of the branch here. If someone else pushed, bring their commits in first (stacking again would lose them). If you have stacked again already, only the push is left")
	tRestackNoCmds   = i18n.New("コマンドを作れません: ブランチか remote の名前が検査を通らないか、下の段のブランチが手元にも remote にもありません", "No commands can be made: a branch's or the remote's name did not pass its check, or the lower layer's branch is neither here nor on the remote")
	tRestackOpen     = i18n.New("o GitHub で積み直す  ブラウザで Rebase stack を押す", "o rebase on GitHub  press Rebase stack in the browser")
	tRestackOpenThen = i18n.New("そのあと手元が古くなります (b でもう一度案内します)", "The branches here are old after that (b shows the way again)")
	tRestackNever    = i18n.New("yugao は rebase も force push もしません ・ 積み直すと head が変わるので、作ってあった承認待ちは作り直しです",
		"yugao runs no rebase and no force push · stacking again changes the heads, so the approvals waiting are made again")

	tRestackKeys       = i18n.New("@ agent に頼む  c コマンドを写す  d 差分  esc 戻る", "@ ask an agent  c copy the commands  d diff  esc back")
	tRestackKeysGitHub = i18n.New("@ agent に頼む  c コマンドを写す  o GitHub で開く  d 差分  esc 戻る", "@ ask an agent  c copy the commands  o open GitHub  d diff  esc back")
	tRestackHelp       = i18n.New(" 積み直し   @ agent に頼む (rebase まで。push はしない)  c コマンドを写す  o GitHub で開く (GitHub の stack)\n"+
		"            d 差分  j/k 上下  esc 戻る  (yugao は rebase も push もしません)",
		" Stack again  @ ask an agent (the rebases only, no push)  c copy the commands  o open GitHub (a GitHub stack)\n"+
			"            d diff  j/k up/down  esc back  (yugao runs no rebase and no push)")

	tRestackCopied   = i18n.New("コマンドを写しました (push の行は # で止めてあります。確かめてから # を外して打ちます)", "commands copied (the push line is held with #: check, then run it without the #)")
	tRestackNoCopy   = i18n.New("写すコマンドがありません", "there are no commands to copy")
	tRestackHeld     = i18n.New("# 確かめてから、# を外して打つ:", "# after checking, run this without the #:")
	tRestackNoGitHub = i18n.New("GitHub の stack ではないので、GitHub では積み直せません (@ か c)", "not a GitHub stack: GitHub cannot rebase it (@ or c)")
	tRestackAskQ     = i18n.New("agent に積み直しを頼みますか? (rebase まで。push はあなたが打ちます)", "Ask an agent to stack them again? (the rebases only: you push)")
	tRestackAsked    = i18n.New("agent に積み直しを頼みました (rebase まで。push はしません)", "asked an agent to stack them again (the rebases only, no push)")

	// What @ sends: these words, the commands and the change's id only.
	tRestackNote = i18n.New("下の段が変わったので、積み直しを頼みます。次の rebase を、書いてある順 (下の段から) に 1 つずつ、それぞれのブランチの worktree で実行してください。"+
		"push はしないでください (ユーザーが確かめてから打ちます)。ぶつかったら、そこで止めて知らせてください。終わったら、差分と、ユーザーが打つ push のコマンドを知らせてください。",
		"The lower layer changed: please stack the layers again. Run the rebases below one by one, in this order, each in its branch's worktree. "+
			"Do not push (the user pushes after checking). On a conflict, stop there and say so. When done, show the diff and the push command for the user to run.")
	tRestackNotePush = i18n.New("ユーザーが確かめたあとに打つ (あなたは打たない):", "For the user to run after checking (not you):")
	tRestackNoteRef  = i18n.New("同じコマンドは `yugao review restack %s` でも読めます。", "`yugao review restack %s` prints the same commands.")
	tRestackNoteRun  = i18n.New("コマンドは `yugao review restack %s` で読めます (その中の git push は打たないでください)。", "Read the commands with `yugao review restack %s` (do not run the git push among them).")
)

// tKeyRestack is b on the keys' lines of the overview and the dashboard.
var tKeyRestack = i18n.New("b 積み直す", "b stack again")

// restackHint puts b first on the overview's keys' line items when the open change's layer,
// or one of one's own under it, is to be stacked again and b opens that (baseKey): the
// last item gives its room when the line is full.
func restackHint(ov *readmodel.Overview, items []i18n.Text) []i18n.Text {
	if ov == nil || ov.BaseMoved != nil || ov.Stack == nil || ov.Stack.Restack == nil || ov.Stack.Next.Kind == readmodel.NextFixBase {
		return items
	}
	if len(items) >= hintMax-1 {
		items = items[:hintMax-2]
	}
	return append([]i18n.Text{tKeyRestack}, items...)
}

// restackTwoCols is the width from which the ways stand beside what happened.
const restackTwoCols = 100

// restackView is the screen of stacking layers again (a view, view.go): read once when it
// opens (restackMsg), then only shown.
type restackView struct {
	change string
	r      *readmodel.Restack // nil while it is read
	err    error
	off    int
	busy   bool // the request to the agent is on its way
}

// restackMsg is what Restack read for the screen v.
type restackMsg struct {
	v   *restackView
	r   readmodel.Restack
	err error
}

// restackAskedMsg is the end of the request @ made on the screen v.
type restackAskedMsg struct {
	v   *restackView
	err error
}

// baseKey is b on the overview (and on the dashboard's row, once its change is open): what
// it opens is yugao's to decide (design-tui.md 1 章), the first of these that holds:
// GitHub changed the base (the screen align_base); the base is a merged layer's branch (a
// line: the base is changed on GitHub); the layer or one of one's own under it is to be
// stacked again (this screen); the change has no pull request yet (the screen that changes
// its base, set_base.go); else nothing to do.
func (m *Model) baseKey() tea.Cmd {
	ov := m.ov
	if ov == nil {
		return nil
	}
	if ov.BaseMoved != nil {
		return m.alignKey()
	}
	s := ov.Stack
	switch {
	case s != nil && s.Next.Kind == readmodel.NextFixBase:
		m.setStatus(baseFixLine(m.lang, s))
		return nil
	case s != nil && s.Restack != nil:
		return m.openRestack()
	case canSetBase(ov):
		return m.openSetBase()
	}
	m.setStatus(tBaseNothing.In(m.lang))
	return nil
}

// baseFixLine says to change the base on GitHub to the trunk of s.
func baseFixLine(l i18n.Lang, s *readmodel.Stack) string {
	if t := cut(oneLine(s.Trunk), 24); t != "" {
		return tBaseFix.F(l, t)
	}
	return tBaseFixAny.In(l)
}

// openRestack opens the screen on the open change and reads it.
func (m *Model) openRestack() tea.Cmd {
	if m.opt.Query == nil || m.ov == nil {
		return nil
	}
	v := &restackView{change: m.ov.ID}
	m.pushView(v)
	q, ctx, id := m.opt.Query, m.ctx, v.change
	return func() tea.Msg {
		r, err := q.Restack(ctx, me, id)
		return restackMsg{v: v, r: r, err: err}
	}
}

// apply puts what was read on its screen, on show or not.
func (msg restackMsg) apply(*Model) tea.Cmd {
	if msg.err != nil {
		msg.v.err = msg.err
		return nil
	}
	msg.v.r = &msg.r
	return nil
}

func (v *restackView) title(m *Model) string {
	l := m.lang
	if v.r == nil {
		return tRestackName.In(l)
	}
	r := v.r
	branches := oneLine(r.Head) + " " + gl().RightArrow + " " + oneLine(r.Base)
	if r.Number > 0 {
		return tRestackTitle.F(l, gl().Rule, oneLine(r.Repo), r.Number, branches)
	}
	return tRestackTitle0.F(l, gl().Rule, oneLine(r.Repo), branches)
}

func (v *restackView) keys(m *Model) string {
	if v.r != nil && v.r.GitHub != 0 {
		return tRestackKeysGitHub.In(m.lang)
	}
	return tRestackKeys.In(m.lang)
}

func (*restackView) help(m *Model) []string { return helpOf(m, tRestackHelp) }

func (v *restackView) lines(m *Model, w, room int) []string {
	return scrolled(v.all(m, w), &v.off, room)
}

// all are the screen's lines, unscrolled: the ways beside what happened when there is
// room, under it otherwise.
func (v *restackView) all(m *Model, w int) []string {
	l := m.lang
	switch {
	case v.err != nil:
		return wrap(i18n.Message(l, v.err), " ", w)
	case v.r == nil:
		return []string{" " + tRestackRead.In(l)}
	case v.r.Reason == "":
		return []string{" " + tRestackGone.In(l)}
	}
	var out []string
	if pos := m.stackPos(w, false); pos != "" && m.ov != nil && m.ov.ID == v.change {
		out = append(out, pos)
	}
	if w < restackTwoCols {
		out = append(append(append(out, v.left(m, w)...), ""), v.right(m, w)...)
	} else {
		lw := w * 50 / 100
		rw := w - lw - 3
		left, right := v.left(m, lw), v.right(m, rw)
		out = append(out, sideBySide(left, right, lw, rw, max(len(left), len(right)))...)
	}
	return append(out, foldWords(tRestackNever.In(l), " ", w)...)
}

// restackRef names a layer of the screen in a line: its pull request's number, or its
// branch.
func restackRef(number int, head string) string {
	if number > 0 {
		return "#" + itoa(number)
	}
	return cut(oneLine(head), 24)
}

// why is what happened, in a sentence or two.
func (v *restackView) why(l i18n.Lang) []string {
	r := v.r
	lower, trunk := "", ""
	if lo := r.Lower; lo != nil {
		lower = restackRef(lo.Number, lo.Head.String())
	}
	if r.Stack != nil {
		trunk = cut(oneLine(r.Stack.Trunk), 24)
	}
	var first string
	switch r.Reason {
	case review.StaleLowerRewritten:
		first = tRestackRewritten.F(l, lower)
	case review.StaleLowerLanded:
		return []string{tRestackLanded.F(l, trunk)}
	case review.StaleUnknownLower:
		first = tRestackUnknown.F(l, lower)
	case review.StaleTrunkMoved:
		return []string{tRestackTrunk.F(l, trunk)}
	default:
		if n := len(r.Commits) + r.MoreCommits; n > 0 {
			first = tRestackAddedN.N(l, n, lower, n)
		} else {
			first = tRestackAdded.F(l, lower)
		}
	}
	if lower == "" || len(r.Steps) == 0 {
		return []string{first}
	}
	names := make([]string, 0, len(r.Steps))
	for _, s := range r.Steps {
		names = append(names, restackRef(s.Number, s.Head.String()))
	}
	return []string{first, tRestackStill.F(l, strings.Join(names, tRestackAnd.In(l)), lower)}
}

// left is what happened: why, the layers, the commits that came in and the files that may
// conflict.
func (v *restackView) left(m *Model, w int) []string {
	r, l := v.r, m.lang
	out := []string{rule(tRestackWhat.In(l), w)}
	for _, s := range v.why(l) {
		out = append(out, foldWords(s, " ", w)...)
	}
	nth := map[int]int{}
	for i, s := range r.Steps {
		nth[s.Position] = i + 1
	}
	if s := r.Stack; s != nil {
		tw := max(w-36, 10)
		for _, x := range s.Layers {
			mark := ""
			switch {
			case nth[x.Position] > 0:
				mark = stWarn.Render(tRestackNth.F(l, nth[x.Position]))
			case r.Lower != nil && x.Position == r.Lower.Position:
				mark = shortOID(r.Lower.To)
				if r.Lower.From != "" {
					mark = shortOID(r.Lower.From) + own(" → ") + shortOID(r.Lower.To)
				}
			}
			line := "   " + fit(stackLayerRef(&x), 6) + " " + fit(cut(oneLine(x.Title), tw), tw) + " " + mark
			if x.Here {
				line = " " + gl().Here + line[2:]
			}
			out = append(out, cut(line, w))
		}
		out = append(out, stDim.Render(cut("          "+oneLine(s.Trunk), w)))
	}
	if n := len(r.Commits) + r.MoreCommits; n > 0 && r.Lower != nil {
		out = append(out, rule(tRestackCommits.F(l, restackRef(r.Lower.Number, r.Lower.Head.String()), n), w))
		if r.MoreCommits > 0 {
			out = append(out, stDim.Render(cut(tRestackMore.N(l, r.MoreCommits, r.MoreCommits), w)))
		}
		for _, c := range r.Commits {
			out = append(out, cut("   "+shortOID(c.OID)+"  "+oneLine(c.Subject), w))
		}
	}
	if len(r.Conflicts) > 0 && r.Lower != nil {
		out = append(out, rule(tRestackFiles.In(l), w))
		lower := restackRef(r.Lower.Number, r.Lower.Head.String())
		for _, c := range r.Conflicts {
			names := []string{lower}
			for _, pos := range c.Layers {
				for _, s := range r.Steps {
					if s.Position == pos {
						names = append(names, restackRef(s.Number, s.Head.String()))
					}
				}
			}
			out = append(out, cut(tRestackFile.F(l, oneLine(c.Path), strings.Join(names, tRestackAnd.In(l))), w))
		}
	}
	return out
}

// script are the commands with a line over each that says where to run it: what the
// screen shows, and (held: the push behind a #) what c copies.
func (v *restackView) script(l i18n.Lang, held bool) []string {
	r := v.r
	if len(r.Commands) == 0 {
		return nil
	}
	var out []string
	n := 0
	if r.Fetch {
		n++
		out = append(out, tRestackFetch.F(l, n), r.Commands[0])
	}
	for _, s := range r.Steps {
		n++
		if s.Number > 0 {
			out = append(out, tRestackInNum.F(l, n, s.Position, s.Number))
		} else {
			out = append(out, tRestackIn.F(l, n, s.Position))
		}
		if s.UnderOID == "" {
			out = append(out, tRestackNoUnder.In(l))
		}
		out = append(out, s.Command)
	}
	if r.Push != "" {
		n++
		out = append(out, tRestackPushStep.F(l, n))
		if held {
			out = append(out, tRestackHeld.In(l), "# "+r.Push)
		} else {
			out = append(out, r.Push)
		}
	}
	return out
}

// right are the ways: the agent, the commands, GitHub (a GitHub stack only; first when
// GitHub asks for the rebase).
func (v *restackView) right(m *Model, w int) []string {
	r, l := v.r, m.lang
	out := []string{rule(tRestackWays.In(l), w)}
	github := func() {
		if r.GitHub == 0 {
			return
		}
		out = append(out, stHeader.Render(cut(" "+tRestackOpen.In(l), w)))
		out = append(out, foldWords(tRestackOpenThen.In(l), "   ", w)...)
	}
	if r.Reason == review.StaleTrunkMoved {
		github()
	}
	out = append(out, stHeader.Render(cut(" "+tRestackAsk.In(l), w)))
	out = append(out, foldWords(tRestackAskHow.N(l, len(r.Steps), len(r.Steps)), "   ", w)...)
	out = append(out, foldWords(tRestackAskPush.In(l), "   ", w)...)
	out = append(out, stHeader.Render(cut(" "+tRestackCopy.In(l), w)))
	script := v.script(l, false)
	switch {
	case len(r.GitHubAhead) > 0:
		ps := make([]string, len(r.GitHubAhead))
		for i, p := range r.GitHubAhead {
			ps[i] = itoa(p)
		}
		out = append(out, warnLines(foldWords(tRestackAhead.F(l, strings.Join(ps, ", ")), "   ", w))...)
	case len(script) == 0:
		out = append(out, warnLines(foldWords(tRestackNoCmds.In(l), "   ", w))...)
	}
	for _, s := range script {
		if strings.HasPrefix(s, "#") {
			out = append(out, stDim.Render(cut("   "+s, w)))
			continue
		}
		// (Folded, not cut: the whole command is what is typed.)
		out = append(out, foldCommand(s, "   ", w)...)
	}
	if r.Reason != review.StaleTrunkMoved {
		github()
	}
	return out
}

// note is what @ sends to the agent: this file's words, the commands and the change's id.
// The commands are left out when the note would be longer than a request takes: the agent
// reads them with the CLI.
func (v *restackView) note(l i18n.Lang) string {
	r := v.r
	var b strings.Builder
	b.WriteString(tRestackNote.In(l))
	b.WriteString("\n\n")
	for _, c := range r.Commands {
		b.WriteString(c + "\n")
	}
	if r.Push != "" {
		b.WriteString("\n" + tRestackNotePush.In(l) + "\n" + r.Push + "\n")
	}
	b.WriteString("\n" + tRestackNoteRef.F(l, r.ChangeID))
	if b.Len() <= review.MaxRequestNoteBytes {
		return b.String()
	}
	return tRestackNote.In(l) + "\n\n" + tRestackNoteRun.F(l, r.ChangeID)
}

func (v *restackView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		v.off++
		return nil
	case "k", "up":
		v.off = max(v.off-1, 0)
		return nil
	case "d":
		// The diff's tab of the review screen under this one.
		m.pop()
		if t, ok := m.top().(*tabsView); ok {
			return t.switchTo(m, tabDiff)
		}
		return nil
	}
	if v.r == nil || v.r.Reason == "" || v.busy {
		return nil
	}
	switch s {
	case "c":
		script := v.script(m.lang, true)
		if len(script) == 0 {
			m.setStatus(tRestackNoCopy.In(m.lang))
			return nil
		}
		m.setStatus(tRestackCopied.In(m.lang))
		return tea.SetClipboard(strings.Join(script, "\n") + "\n")
	case "@":
		return v.askAgent(m)
	case "o":
		return v.openGitHub(m)
	}
	return nil
}

// askAgent is @: after the user's yes, the request in a line (as @ on the overview makes
// one) with the note made here.
func (v *restackView) askAgent(m *Model) tea.Cmd {
	if m.opt.Review == nil {
		m.setStatus(tAskNoWrite.In(m.lang))
		return nil
	}
	if m.ov == nil || m.ov.ID != v.change {
		return nil
	}
	if why := askable(m.lang, m.ov); why != "" {
		m.setStatus(why)
		return nil
	}
	if len(v.r.Commands) == 0 {
		m.setStatus(tRestackNoCopy.In(m.lang))
		return nil
	}
	in := app.RequestInput{Change: v.change, Kind: string(review.RequestAsk), Note: v.note(m.lang), Lane: m.opt.Lane}
	m.ask(tRestackAskQ.In(m.lang), func() tea.Cmd {
		v.busy = true
		m.setStatus(tAskSending.In(m.lang))
		rv, ctx := m.opt.Review, m.ctx
		return m.track(func() tea.Msg {
			// (told to no agent's terminal by itself: agent-nudge design.md 2 章. gn does it)
			_, err := rv.Request(ctx, me, in)
			return restackAskedMsg{v: v, err: err}
		})
	})
	return nil
}

func (msg restackAskedMsg) apply(m *Model) tea.Cmd { return m.gotRestackAsked(msg) }

// gotRestackAsked ends the request: the screen closes when it was queued.
func (m *Model) gotRestackAsked(msg restackAskedMsg) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tRestackAsked.In(m.lang))
	return m.reload()
}

// openGitHub is o: the pull request's page, where GitHub rebases its stack. Only of a
// GitHub stack: a stack joined by its bases has no such button.
func (v *restackView) openGitHub(m *Model) tea.Cmd {
	l := m.lang
	if v.r.GitHub == 0 {
		m.setStatus(tRestackNoGitHub.In(l))
		return nil
	}
	ov := m.ov
	if ov == nil || ov.ID != v.change || ov.PRNumber == 0 || ov.PRURL == "" {
		m.setStatus(tNoPRYet.In(l))
		return nil
	}
	u := ov.PRURL.String() // checked before it is opened
	if !validPRURL(u, ov.Repo.String(), ov.PRNumber) {
		m.setErr(i18n.Errorf(tBadPRURL, u))
		return nil
	}
	open, opened := m.opt.OpenURL, tOpenedBrowser.In(l)
	return func() tea.Msg {
		if err := open(u); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{status: opened}
	}
}
