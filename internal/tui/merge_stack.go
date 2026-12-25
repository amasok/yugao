package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screen to merge the layers of a GitHub stack (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 9 章): from the bottom up to the one J and K choose, approved once. GitHub
// merges in its own time: the screen then says so until it is known (esc closes it), and
// the merges are waited for behind, whatever screen is open (followMerges). A layer that is
// only based on another is merged as one pull request is (merge.go), told which one stays.

var (
	tMergeStackOne  = i18n.New("%s #%d", "%s #%d")
	tMergeStackTwo  = i18n.New("%s #%d と #%d を下から順に", "%s #%d, then #%d")
	tMergeStackMany = i18n.New("%s #%d から #%d までの %d 枚を下から順に", "%s #%d up to #%d, %d from the bottom")
	tMergeStackRead = i18n.New(" ・ 開くときに GitHub から取り込みました", " · read from GitHub on opening")
	tMergeStackKeys = i18n.NewN("y 承認して %d 枚 merge  J/K 入れる段  1-3 方法  esc やめる", "y approve and merge %d  J/K layers  1-3 method  esc cancel", "y approve and merge %d  J/K layers  1-3 method  esc cancel")
	// tMergeStackKeysClean is with a cleanup to choose.
	tMergeStackKeysClean = i18n.NewN("y 承認して %d 枚 merge  J/K 入れる段  1-3 方法  space 片付け  esc やめる", "y approve and merge %d  J/K layers  1-3 method  space cleanup  esc cancel", "y approve and merge %d  J/K layers  1-3 method  space cleanup  esc cancel")

	tMergeStackIn    = i18n.New("入れる段 ─ K 1 段増やす ・ J 1 段減らす", "layers to merge ─ K one more · J one fewer")
	tMergeStackNth   = i18n.New("%d 番目", "no. %d")
	tMergeStackStays = i18n.New("残す", "stays")
	tMergeStackOK    = i18n.New("✓ 承認", "✓ approved")
	tMergeStackHeads = i18n.New("(GitHub と手元が同じ)", "(GitHub and here agree)")
	tMergeStackHead  = i18n.New("#%d %s", "#%d %s")

	tMergeStackSquash = i18n.New("PR ごとに 1 コミット", "one commit a pull request")
	tMergeStackCommit = i18n.New("PR ごとに merge commit", "a merge commit a pull request")
	tMergeStackRebase = i18n.New("PR ごとにコミットを並べ直す", "each pull request's commits rebased")
	tMergeStackAll    = i18n.New("%s。%d 枚とも入るか、1 枚も入らないか", "%s; all %d go in, or none does")

	tMergeLeft       = i18n.New("残る段", "layers that stay")
	tMergeLeftNone   = i18n.New("ありません (全部入ります)", "none (all go in)")
	tMergeLeftOpen   = i18n.New("・ 開いたまま残ります", "· stays open")
	tMergeLeftOpenN  = i18n.New("・ どれも開いたまま残ります", "· they stay open")
	tMergeLeftRebase = i18n.New("・ GitHub が %s の上に積み直し、base を %s に変えます", "· GitHub stacks it again on %s, and changes its base to %s")
	tMergeLeftOld    = i18n.New("・ 手元の %s は古くなります。merge のあとに b で合わせます", "· %s here gets old: align it with b after the merge")
	tMergeLeftOldN   = i18n.New("・ 手元のブランチは古くなります。merge のあとに b で合わせます", "· the branches here get old: align them with b after the merge")

	tMergeStackKeep    = i18n.New("・ worktree とローカルのブランチは残します", "· the worktrees and the local branches stay")
	tMergeStackThreads = i18n.New("・ ローカルのやりとり %d 件は、あとからも読めます", "· the %d local threads can still be read later")
	tMergeStackOpenTh  = i18n.New("・ ローカルのやりとり %d 件は、あとからも読めます (未解決 %d 件)", "· the %d local threads can still be read later (%d not resolved)")
	tMergeStackWarn    = i18n.New("⚠ #%d: %s", "⚠ #%d: %s")
	tMergeStackBottom  = i18n.New("いちばん下の 1 枚より少なくはできません", "the bottom one at least is merged")
	tMergeStackTop     = i18n.New("上の段はありません", "there is no layer above")
	tMergeStackCannot  = i18n.New("#%d は入れられません: %s", "#%d cannot go in: %s")
	tMergeStackNotHere = i18n.New("J/K は、GitHub の stack の merge で入れる段を選ぶキーです", "J/K choose the layers in the merge of a GitHub stack")

	tMergeWaiting     = i18n.New("GitHub が merge しています…", "GitHub is merging…")
	tMergeWaitingEsc  = i18n.New("esc で閉じても、結果は裏で見続けます", "close it with esc: the result is still waited for")
	tMergeWaitingKeys = i18n.New("esc 閉じる (結果は裏で見続けます)", "esc close (the result is still waited for)")
	tMergedNumbers    = i18n.New("%s を merge しました", "merged %s")
	tMergedTwo        = i18n.New("%s と %s", "%s and %s")
	tMergeLeftSays    = i18n.New("%s: %s", "%s: %s")
	tMergeLeftWaits   = i18n.New("%s: GitHub がまだ merge しています。次に開いたときに続きを見ます", "%s: GitHub is still merging. The result is looked at when the repository is opened next")

	// Of a layer another one is only based on.
	tMergeUpperStays = i18n.New("・ 上の #%d は開いたまま残ります", "· #%d above stays open")
	tMergeUpperKeeps = i18n.New("・ #%d の base になっているので、GitHub のブランチ %s は消しません", "· it is the base of #%d, so GitHub's branch %s is not deleted")
	tMergeUpperBase  = i18n.New("・ merge のあと、#%d の base を GitHub で %s に変えます", "· after the merge, change the base of #%d to %s on GitHub")
)

// followTickMsg has the merges GitHub is at looked at again, a minute later.
type followTickMsg struct{}

// followEvery is how often a merge GitHub is at is looked at once waiting for it was given
// up (app.Publish.FollowMerges waits for two minutes).
const followEvery = time.Minute

// followMerges waits for the merges GitHub is at after msg said there are some: closely at
// first, then once a minute. nil: there is none, or they are waited for already.
func (m *Model) followMerges(msg sendMsg) tea.Cmd {
	switch {
	case m.following:
		return nil
	case msg.err != nil:
		if !msg.follow && !m.followed || m.ctx.Err() != nil {
			return nil
		}
		m.followed = true
	case len(msg.res.Waiting) == 0:
		m.followed = false
		return nil
	case msg.follow && len(msg.res.Merged) == 0 && msg.res.Stopped == "":
		m.followed = true
	}
	if m.followed {
		if m.followDue || m.opt.Poll < 0 {
			return nil
		}
		m.followDue = true
		return tea.Tick(followEvery, func(time.Time) tea.Msg { return followTickMsg{} })
	}
	m.following = true
	p := m.opt.Publish
	return func() tea.Msg {
		res, err := p.FollowMerges(m.ctx)
		return sendMsg{res: res, err: err, follow: true}
	}
}

// mergeWaited closes the screen of a merge asked of GitHub that msg says waits no more, or
// that was waited for closely as long as it is, or that failed to be sent or looked at (the
// overview says where it is).
func (m *Model) mergeWaited(msg sendMsg) {
	res := msg.res
	gaveUp := msg.err != nil || msg.follow && len(res.Merged) == 0 && res.Stopped == ""
	for _, v := range slices.Clone(m.stack) {
		ms, ok := v.(*mergeView)
		if !ok || !ms.asked {
			continue
		}
		if in, _ := ms.layers(); gaveUp || len(in) == 0 || !slices.Contains(res.Waiting, in[0].ChangeID) {
			m.drop(ms)
		}
	}
}

// followLeftMsg is what came of the merges waited for after their repository's screen was
// left (followLeft); repo is its owner/name.
type followLeftMsg struct {
	repo string
	res  readmodel.SendResult
	left []layerLeft
	// cleaned is what the cleanup after them did.
	cleaned readmodel.CleanupResult
	err     error
}

// followLeft goes on waiting (two minutes at most, as FollowMerges) for the merges GitHub is
// at when the screen in of a repository gone into is left, cleans up after them, and closes
// its store then. nil: there is none, and closing is the caller's to call.
func (c *CrossModel) followLeft(in *Model, closing func() error) tea.Cmd {
	if !in.following && !in.followed || closing == nil {
		return nil
	}
	ctx, p, cl, sync := c.ctx, in.opt.Publish, in.opt.Cleanup, in.opt.Sync
	msg := followLeftMsg{repo: in.opt.Scope}
	if in.merged != nil {
		msg.left = in.merged.left
	}
	return func() tea.Msg {
		msg.res, msg.err = p.FollowMerges(ctx)
		if len(msg.res.Merged) > 0 {
			// The branches on GitHub are deleted by the next send: the topmost's once the
			// layer left was read to be on the base.
			for _, x := range msg.left {
				if sync != nil && x.change != "" {
					_, _ = sync.SyncPR(ctx, me, x.change, app.SyncOptions{Auto: true, Force: true}) // (read again when it is opened)
				}
			}
			sent, err := p.Send(ctx)
			msg.err = errors.Join(msg.err, err)
			if msg.res.Stopped == "" {
				msg.res.Stopped = sent.Stopped
			}
			if cl != nil {
				cl.Left() // no screen is shown in its work tree
				msg.cleaned, err = cl.Run(ctx, me)
				msg.err = errors.Join(msg.err, err)
			}
			msg.cleaned = msg.cleaned.WithBranches(sent.Branches)
		}
		msg.err = errors.Join(msg.err, closing())
		return msg
	}
}

func (c *CrossModel) gotFollowLeft(msg followLeftMsg) tea.Cmd {
	l, repo := c.lang, oneLine(msg.repo)
	for _, ch := range msg.cleaned.Changes {
		c.noteLeft(ch)
	}
	if line, bad := msg.cleaned.Line(l); line != "" {
		c.moved = append(c.moved, movedLine{tMergeLeftSays.F(l, repo, line), bad})
	}
	if len(msg.res.Merged) > 0 && (msg.err != nil || msg.res.Stopped != "") {
		c.moved = append(c.moved, movedLine{tMergeLeftSays.F(l, repo, mergedLine(l, msg.res, msg.left)), false})
	}
	switch {
	case msg.err != nil:
		c.setErr(msg.err)
	case msg.res.Stopped != "":
		c.setErr(i18n.Errorf(tMergeLeftSays, repo, oneLine(msg.res.Stopped)))
	case len(msg.res.Merged) > 0:
		c.setStatus(tMergeLeftSays.F(l, repo, mergedLine(l, msg.res, msg.left)))
	case len(msg.res.Waiting) > 0:
		c.setStatus(tMergeLeftWaits.F(l, repo))
	}
	return c.loadReg()
}

// mergedLine says what res merged, by their numbers when it is more than one, and what of
// their stack stays.
func mergedLine(l i18n.Lang, res readmodel.SendResult, left []layerLeft) string {
	out := tPubMerged.In(l)
	if len(res.Made) > 1 {
		out = tMergedNumbers.F(l, numbersOf(l, res.Made))
	}
	if len(left) > 0 {
		out += tSep.In(l) + leftLine(l, left)
	}
	return out
}

// numbersOf are the numbers of made: two joined by "and", more in a row.
func numbersOf(l i18n.Lang, made []readmodel.MergeMade) string {
	var ns []string
	for _, x := range made {
		ns = append(ns, "#"+itoa(x.Number))
	}
	if len(ns) == 2 {
		return tMergedTwo.F(l, ns[0], ns[1])
	}
	return strings.Join(ns, tSep.In(l))
}

// leftLine says which layers stay.
func leftLine(l i18n.Lang, left []layerLeft) string {
	var ns []string
	for _, x := range left {
		ns = append(ns, "#"+itoa(x.number))
	}
	return tCardLeft.F(l, len(left), strings.Join(ns, tSep.In(l)))
}

// upperOn is the pull request over the open change that is only based on its branch, when
// the change is merged as one (nil: none).
func (m *Model) upperOn(pv readmodel.MergePreview) *readmodel.StackLayer {
	s := m.stackShown()
	if s == nil || pv.Stack != nil || m.ov.ID != pv.ChangeID {
		return nil
	}
	up := stackLayerAt(s, s.Position+1)
	if up == nil || up.Number == 0 || up.Link != review.StackLinkBase || up.State == readmodel.StackMerged || up.State == readmodel.StackClosed {
		return nil
	}
	return up
}

// upperLines are the part of the screen that tells of upper, the pull request that stays.
func (ms *mergeView) upperLines(l i18n.Lang, w int) []string {
	up := ms.upper
	if up == nil {
		return nil
	}
	out := []string{rule(tMergeLeft.In(l), w), cut("   #"+itoa(up.Number)+" "+oneLine(up.Title), w)}
	for _, s := range []string{tMergeUpperStays.F(l, up.Number), tMergeUpperKeeps.F(l, up.Number, oneLine(ms.pv.Head)),
		tMergeUpperBase.F(l, up.Number, oneLine(ms.pv.Base))} {
		out = append(out, wrap(s, "   ", w)...)
	}
	return out
}

// ---- the screen of a stack ----

// layers are those that go in and those that stay, from the bottom.
func (ms *mergeView) layers() (in, stay []readmodel.MergeStackLayer) {
	s := ms.pv.Stack
	n := min(max(s.Merging, 0), len(s.Layers))
	return s.Layers[:n], s.Layers[n:]
}

func (ms *mergeView) stackTitle(m *Model) string {
	l, pv := m.lang, ms.pv
	in, _ := ms.layers()
	head := own("merge ─ ")
	if slices.ContainsFunc(in, func(x readmodel.MergeStackLayer) bool { return x.Reapprove }) {
		head = tMergeTitleAgain.In(l)
	}
	repo := pv.Repo.String()
	switch n := len(in); n {
	case 0:
		head += repo
	case 1:
		head += tMergeStackOne.F(l, repo, in[0].Number)
	case 2:
		head += tMergeStackTwo.F(l, repo, in[0].Number, in[1].Number)
	default:
		head += tMergeStackMany.F(l, repo, in[0].Number, in[n-1].Number, n)
	}
	what := own("  → ") + pv.Base.String()
	if whole := what + tMergeStackRead.In(l); cellWidth(m.laneTitle(ms, head+whole))+2 <= m.width {
		what = whole
	}
	return head + stDim.Render(what)
}

// stackLines are the screen's lines: what stays and what to know beside the rest when
// there is room, under it otherwise; and the line of the cleanup's row under the cursor (-1
// none).
func (ms *mergeView) stackLines(l i18n.Lang, w int) ([]string, int) {
	var out []string
	if ms.asked {
		out = append(wrap(stWarn.Render(tMergeWaiting.In(l))+own("  ")+stDim.Render(tMergeWaitingEsc.In(l)), " ", w), "")
	}
	head := len(out)
	left := func(w int) ([]string, int) {
		ls := ms.stackLeft(l, w)
		clean, at := ms.cleanLines(l, w)
		if at >= 0 {
			at += head + len(ls)
		}
		return append(ls, clean...), at
	}
	if w < navWide {
		ls, at := left(w)
		return append(append(out, ls...), ms.stackRight(l, w)...), at
	}
	lw := w * 58 / 100
	rw := w - lw - 3
	ls, at := left(lw)
	right := ms.stackRight(l, rw)
	return append(out, sideBySide(ls, right, lw, rw, max(len(ls), len(right)))...), at
}

func (ms *mergeView) stackLeft(l i18n.Lang, w int) []string {
	pv := ms.pv
	in, _ := ms.layers()
	numW, nthW := 0, cellWidth(tMergeStackStays.In(l))
	for i, x := range pv.Stack.Layers {
		numW, nthW = max(numW, cellWidth("#"+itoa(x.Number))), max(nthW, cellWidth(tMergeStackNth.F(l, i+1)))
	}
	out := []string{cut(rule(tMergeStackIn.In(l), w), w)}
	for i, x := range slices.Backward(pv.Stack.Layers) {
		goes := i < len(in)
		mark, nth := "  ", stDim.Render(fit(tMergeStackStays.In(l), nthW))
		if goes {
			mark, nth = stTreeFocus.Render(gl().Bar)+" ", fit(tMergeStackNth.F(l, i+1), nthW)
		}
		judge := ""
		if x.Why == "" {
			judge = layerJudge(l, x)
		}
		num := fit("#"+itoa(x.Number), numW)
		titleW := max(w-3-numW-nthW-cellWidth(judge)-5, 8)
		out = append(out, cut(" "+mark+num+" "+fit(oneLine(x.Title), titleW)+"  "+nth+"  "+judge, w))
		if x.Why != "" {
			out = append(out, wrap(stWarn.Render(oneLine(x.Why)), strings.Repeat(" ", 4+numW), w)...)
		}
	}
	out = append(out, cut("   "+stDim.Render(oneLine(pv.Base)), w))
	out = append(out, ms.baseWarnLines(l, w)...)
	label := func(k, v string) []string {
		ls := wrap(v, strings.Repeat(" ", 12), w)
		if len(ls) > 0 {
			ls[0] = " " + stDim.Render(fit(k, 10)) + " " + strings.TrimLeft(ls[0], " ")
		}
		return ls
	}
	var heads []string
	for _, x := range slices.Backward(in) {
		heads = append(heads, tMergeStackHead.F(l, x.Number, shortOID(x.HeadOID)))
	}
	out = append(out, label("GitHub", tMergeAs.F(l, pv.Viewer))...)
	out = append(out, label("head", strings.Join(heads, tSep.In(l))+" "+stDim.Render(tMergeStackHeads.In(l)))...)
	out = append(out, label(tMergeMethod.In(l), ms.methodLine(l))...)
	how := tMergeStackSquash
	switch pv.Method {
	case outbox.MethodMerge:
		how = tMergeStackCommit
	case outbox.MethodRebase:
		how = tMergeStackRebase
	}
	line := how.In(l)
	if len(in) > 1 {
		line = tMergeStackAll.F(l, line, len(in))
	}
	return append(out, label("", stDim.Render(line))...)
}

// layerJudge is what GitHub says of layer x: its review and its checks. Green is what is as
// it should be, and nothing else.
func layerJudge(l i18n.Lang, x readmodel.MergeStackLayer) string {
	rev := decisionWord(l, x.ReviewDecision)
	switch {
	case x.ReviewDecision == "APPROVED":
		rev = stAdd.Render(tMergeStackOK.In(l))
	case rev == "":
		rev = tMergeNoDecision.In(l)
	}
	if x.ChecksState == "SUCCESS" {
		return rev + " CI " + stAdd.Render("✓")
	}
	return rev + " CI " + ciWords(l, readmodel.PRChecks{State: x.ChecksState, Failing: x.FailedChecks})
}

func (ms *mergeView) stackRight(l i18n.Lang, w int) []string {
	pv := ms.pv
	in, stay := ms.layers()
	out := []string{rule(tMergeLeft.In(l), w)}
	mark := strings.TrimSuffix(tCleanNote.In(l), " %s")
	say := func(s string) {
		// (the mark stays with the words after it: Japanese breaks at a space only)
		for _, x := range wrap(strings.Replace(s, mark+" ", mark+"\u00a0", 1), " ", w) {
			out = append(out, strings.ReplaceAll(x, "\u00a0", " "))
		}
	}
	if len(stay) == 0 {
		say(stDim.Render(tMergeLeftNone.In(l)))
	} else {
		for _, x := range slices.Backward(stay) {
			out = append(out, cut(" #"+itoa(x.Number)+" "+oneLine(x.Title), w))
		}
		open, old := tMergeLeftOpen.In(l), tMergeLeftOld.F(l, oneLine(stay[0].Head))
		if len(stay) > 1 {
			open, old = tMergeLeftOpenN.In(l), tMergeLeftOldN.In(l)
		}
		say(open)
		say(tMergeLeftRebase.F(l, oneLine(pv.Base), oneLine(pv.Base)))
		say(old)
	}
	out = append(out, rule(tPubNotesRule.In(l), w))
	threads, unresolved := 0, 0
	for _, x := range in {
		threads, unresolved = threads+x.Threads, unresolved+x.Open
		for _, s := range x.Warnings {
			say(stWarn.Render(tMergeStackWarn.F(l, x.Number, oneLine(s))))
		}
	}
	for _, s := range ms.cleanNotes(l) {
		say(stDim.Render(s))
	}
	if !ms.cleansHere() {
		say(stDim.Render(tMergeStackKeep.In(l)))
	}
	switch {
	case unresolved > 0:
		say(stDim.Render(tMergeStackOpenTh.F(l, threads, unresolved)))
	case threads > 0:
		say(stDim.Render(tMergeStackThreads.F(l, threads)))
	}
	return out
}

// cleansHere reports whether a worktree or a branch here is chosen to go.
func (ms *mergeView) cleansHere() bool {
	p := ms.pv.Cleanup
	for i := 0; p != nil && i < len(p.Items); i++ {
		if s := p.Items[i].Step; p.Chosen(i) && s != review.CleanupGHBranch && s != review.CleanupBase {
			return true
		}
	}
	return false
}

// chooseLayers is J (d -1) and K (d 1): one layer fewer or more goes in. GitHub is not read
// again.
func (ms *mergeView) chooseLayers(m *Model, d int) {
	if ms.pv.Stack == nil {
		m.setStatus(tMergeStackNotHere.In(m.lang))
		return
	}
	s := *ms.pv.Stack
	n := s.Merging + d
	switch {
	case n < 1:
		m.setStatus(tMergeStackBottom.In(m.lang))
	case n > len(s.Layers):
		m.setStatus(tMergeStackTop.In(m.lang))
	case n > s.Max:
		x := s.Layers[n-1]
		m.setStatus(tMergeStackCannot.F(m.lang, x.Number, oneLine(x.Why)))
	default:
		ms.pv.SetMerging(n) // (the cleanup's rows are of what goes in)
		if _, ok := ms.cleanAt(); !ok {
			ms.firstClean()
		}
	}
}
