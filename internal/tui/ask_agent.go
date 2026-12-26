package tui

import (
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
)

// Asking the agents (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3 章, R8): @ on the
// overview (and on the dashboard's row) opens the screen; @r and @v open it with the kind
// picked. One's own pull request takes answers (r), another person's a review of the
// whole (v); one's own also takes a fix (f, @f): asking it makes the worktree the agent
// commits the fix in (design-agent.md 5 章, app's makeFixWorktree), and the screen says to
// put .worktrees/ in .gitignore when it is not. Before the pull request (local-canvas
// design-ask.md) r is a review of the whole change and f a fix of its local threads, which
// the agent commits on the change's own branch: no worktree. The request is queued in the store
// (agent_requests) as the user's; an agent connected over MCP or the CLI takes it. The
// threads asked about are handed to the agent.

var (
	tAskTitle      = i18n.New("agent に頼む", "ask the agent")
	tAskHead       = i18n.New("agent に頼む ・ #%d (%s)", "ask the agent: #%d (%s)")
	tAskMine       = i18n.New("あなたの PR", "your PR")
	tAskTheirs     = i18n.New("他人の PR", "another person's PR")
	tAskWhat       = i18n.New("何を頼むか", "what to ask")
	tAskReply      = i18n.New("r 返信案を作る", "r draft the replies")
	tAskFix        = i18n.New("f 指摘を直す", "f fix what was pointed out")
	tAskFixNote    = i18n.New("worktree で直してコミットします", "fixes and commits in a worktree")
	tAskReview     = i18n.New("v PR 全体のレビュー", "v review the whole PR")
	tAskReplyCount = i18n.New("未返信 %d ・ 新しい返事 %d", "unreplied %d, new replies %d")
	tAskReviewNote = i18n.New("PR の説明と差分と、渡したスレッドだけを見せます", "shows the description, the diff and the threads handed over only")
	tAskThreads    = i18n.New("対象のスレッド (space で入れる / 外す)", "the threads (space puts in / takes out)")
	tAskNoThreads  = i18n.New("  頼めるスレッドはありません (GitHub の、解決していない、渡さない印のないもの)",
		"  no thread to ask about (GitHub's, not resolved, not held back)")
	tAskCut = i18n.NewN("  1 回に頼めるのは %d スレッドまでなので、ほか %d を出していません",
		"  one request takes %d threads at most: %d more is left out", "  one request takes %d threads at most: %d more are left out")
	tAskConv  = i18n.New("PR の会話", "the PR's conversation")
	tAskNote  = i18n.New("一言 (なくてもよい、2 KiB まで)", "a note (may be empty, up to 2 KiB)")
	tAskWhere = i18n.New("結果は 4 承認待ちと agent のタブに出ます。agent は GitHub に送れません。",
		"the result shows in 4 approvals and on the agent tab: the agent cannot send to GitHub.")
	// The keys of one's own PR and of another's (openspec key-hints design-screens.md 2.9):
	// the kinds that work on the change only.
	tAskKeys = i18n.New("tab 欄  i/r/f/a 何を頼むか  space 入れる/外す  %s 頼む  esc やめる",
		"tab field  i/r/f/a what to ask  space put in/out  %s ask  esc cancel")
	tAskKeysTheirs = i18n.New("tab 欄  i/v/a 何を頼むか  space 入れる/外す  %s 頼む  esc やめる",
		"tab field  i/v/a what to ask  space put in/out  %s ask  esc cancel")
	// Before the pull request (local-canvas design-ask.md 1 章): the kinds' names and, in a
	// column after them, what each does.
	tAskLocalReview     = i18n.New("r レビュー", "r review")
	tAskLocalReviewNote = i18n.New("変更全体を見て、気づいたことをスレッドに", "looks at the whole change and starts threads on what it finds")
	tAskLocalFix        = i18n.New("f 直す", "f fix")
	tAskLocalFixNote    = i18n.NewN("未解決のスレッドを直してコミット (%d 件)", "fixes the unresolved threads and commits (%d thread)", "fixes the unresolved threads and commits (%d threads)")
	tAskLocalThreads    = i18n.New("対象のスレッド", "the threads")
	tAskNoneOpen        = i18n.New("未解決のスレッドがありません", "there are no unresolved threads")
	tAskPRMade          = i18n.New("PR とつながりました。何を頼むかを選び直してください", "the change has its pull request now: pick again what to ask")
	tAskGiveDrafts      = i18n.NewN("下書き %d 件も agent に見せて頼みますか (y/N)", "show %d draft to the agent too and ask? (y/N)", "show %d drafts to the agent too and ask? (y/N)")
	tAskBoxLocalReview  = i18n.New("@r レビュー", "@r review")
	tAskBoxLocalFix     = i18n.New("@f 直す", "@f fix")
	tAskBoxLocalFixN    = i18n.NewN("@f 直す (%d 件)", "@f fix (%d thread)", "@f fix (%d threads)")
	tAskBoxLocalAsk     = i18n.New("@a 一言で頼む", "@a ask in one line")
	// A request in one line (a, #243; openspec/changes/archive/2026-12-22-agent-watch design-ask.md 5.2).
	tAskHeadNoPR  = i18n.New("agent に頼む ・ PR の前 (%s)", "ask the agent: before the PR (%s)")
	tAskMineLocal = i18n.New("あなたの変更", "your change")
	tAskOne       = i18n.New("a 一言で頼む", "a ask in one line")
	tAskOneNote   = i18n.New("結果は 4 承認待ちに出ます", "the result shows in 4 approvals")
	tAskNoteOne   = i18n.New("一言 (2 KiB まで)", "the request in one line (up to 2 KiB)")
	tAskOneHint   = i18n.New("頼みたいことは 1 つの一言にまとめます", "put all you ask in the one note")
	tAskBoxAsk    = i18n.New("│ @a 一言で頼む", "│ @a ask in one line")
	tAskLoading   = i18n.New("  読み込み中…", "  reading…")
	tAskClosed    = i18n.New("閉じた変更には頼めません", "a closed change cannot be asked")
	tAskNoWrite   = i18n.New("この画面からは頼めません", "nothing can be asked from here")
	tAskNoneOn    = i18n.New("対象のスレッドを 1 つ以上入れてください", "put in one thread or more")
	tAskTooLong   = i18n.New("一言は 2 KiB までです", "the note is at most 2 KiB")
	tAskSent      = i18n.New("頼みました (agent が受け取ると 4 承認待ちに出ます)", "asked (it shows in 4 approvals when an agent takes it)")
	tAskSending   = i18n.New("頼んでいます…", "asking…")
	tAskBoxTitle  = i18n.New("┌ agent に頼む (@) ", "┌ ask the agent (@) ")
	tAskBoxReply  = i18n.New("│ @r 返信案を作る (未返信 %d・新しい返事 %d)", "│ @r draft the replies (unreplied %d, new %d)")
	tAskBoxFix    = i18n.New("│ @f 指摘を直す (worktree で修正のコミット)", "│ @f fix what was pointed out (a commit in a worktree)")
	tAskBoxReview = i18n.New("│ @v PR 全体のレビュー ・ 一言を添えて", "│ @v review the whole PR, with a note")
	tAskBoxLast   = i18n.New("│ 前回 %s %s → %s", "│ last %s %s → %s")
	tAskBoxStale  = i18n.New("│ 止まっているかもしれません (4 承認待ちの c で取り消す)", "│ maybe stuck (c on 4 approvals cancels it)")

	tReqKindReply  = i18n.New("返信案", "replies")
	tReqKindFix    = i18n.New("修正", "fix")
	tReqKindReview = i18n.New("レビュー", "review")
	tReqKindAsk    = i18n.New("一言", "ask")
	tReqQueued     = i18n.New("待っている", "queued")
	tReqTaken      = i18n.New("agent が作業中", "the agent is on it")
	tReqDone       = i18n.New("終わった", "done")
	tReqFailed     = i18n.New("できなかった", "failed")
	tReqWithdrawn  = i18n.New("取り下げた", "withdrawn")
	tReqCanceled   = i18n.New("取り消した", "canceled")
	tReqStale      = i18n.New("止まっているかもしれません (c で取り消す)", "maybe stuck (c cancels it)")
)

// reqKindWord is kind in words.
func reqKindWord(l i18n.Lang, kind string) string {
	switch review.RequestKind(kind) {
	case review.RequestReply:
		return tReqKindReply.In(l)
	case review.RequestFix:
		return tReqKindFix.In(l)
	case review.RequestReview:
		return tReqKindReview.In(l)
	case review.RequestAsk:
		return tReqKindAsk.In(l)
	}
	return "?"
}

var tReqReleased = i18n.New("戻されました (agent の申告: %s)", "released (the agent says: %s)")

// reqReleasedWord is what a request queued with the agent's word (released by the agent
// that took it, openspec/changes/archive/2026-12-22-agent-watch design-wait.md 4.2) shows: "" for another.
// The word is the agent's own (termsafe already, made one line here).
func reqReleasedWord(l i18n.Lang, state, resultNote string) string {
	if review.RequestState(state) != review.RequestQueued || resultNote == "" {
		return ""
	}
	return tReqReleased.F(l, oneLine(resultNote))
}

var tReqDoneSaid = i18n.New("終わりました (agent の申告: %s)", "finished (the agent says: %s)")

// crossStateWord is request q's state in words on its row of section 4: one before its pull
// request brings back no result to accept, so that its end has the agent's own word
// (local-canvas design-ask.md 4.4; termsafe already, made one line here).
func crossStateWord(l i18n.Lang, q readmodel.CrossRequest) string {
	if review.RequestState(q.State) == review.RequestDone && q.PR <= 0 && q.ResultNote != "" {
		return tReqDoneSaid.F(l, oneLine(q.ResultNote))
	}
	return reqStateWord(l, q.State)
}

// reqStateWord is state in words.
func reqStateWord(l i18n.Lang, state string) string {
	switch review.RequestState(state) {
	case review.RequestQueued:
		return tReqQueued.In(l)
	case review.RequestTaken:
		return tReqTaken.In(l)
	case review.RequestDone:
		return tReqDone.In(l)
	case review.RequestFailed:
		return tReqFailed.In(l)
	case review.RequestWithdrawn:
		return tReqWithdrawn.In(l)
	case review.RequestCanceled:
		return tReqCanceled.In(l)
	}
	return "?"
}

// askField is the field of the screen the keys go to.
type askField int

const (
	askKinds askField = iota
	askThreads
	askNote
)

// askThread is a thread offered to be asked about.
type askThread struct {
	id, place, who, marks string
	on                    bool
}

// askView is the screen of asking the agent about the open change.
type askView struct {
	change string
	kind   review.RequestKind // "" till the overview is read
	want   review.RequestKind // the kind @r or @v asked for ("" none)
	field  askField
	ths    []askThread
	cur    int
	ta     textarea.Model
	busy   bool   // the request is on its way
	cut    int    // the threads left out past review.MaxRequestThreads
	noPR   bool   // filled before the pull request
	made   string // the note yugao wrote, for a request in one line ("": none)
	// spot is what the cursor was on when the screen was opened (ask_question.go); filled:
	// the kind picked first was put in already.
	spot   askSpot
	filled bool
	// notIgnored: .worktrees/ is not ignored by the repository (read once a fix is picked,
	// ignoreRead then).
	notIgnored, ignoreRead, ignoreAsked bool
}

// askDoneMsg is the end of a request.
type askDoneMsg struct {
	v   *askView
	err error
}

// askIgnoredMsg is whether .worktrees/ is not ignored, read for the screen v.
type askIgnoredMsg struct {
	v   *askView
	not bool
}

func (msg askIgnoredMsg) apply(*Model) tea.Cmd {
	msg.v.notIgnored, msg.v.ignoreRead = msg.not, true
	return nil
}

// pick makes kind the request's kind: a fix reads once whether .worktrees/ is ignored.
func (v *askView) pick(m *Model, kind review.RequestKind) tea.Cmd {
	v.kind = kind
	// The note yugao wrote goes with its own kind, unless the user changed it.
	switch note := v.ta.Value(); {
	case v.made == "":
	case kind == review.RequestAsk && note == "":
		v.ta.SetValue(v.made)
	case kind != review.RequestAsk && note == v.made:
		v.ta.SetValue("")
	}
	if v.field == askThreads && !kind.TakesThreads() {
		v.field = askKinds
	}
	if kind != review.RequestFix {
		return nil
	}
	return v.readIgnored(m)
}

// readIgnored reads once whether .worktrees/ is ignored (for a fix of a pull request:
// before it no worktree is made).
func (v *askView) readIgnored(m *Model) tea.Cmd {
	if v.ignoreAsked || m.opt.Review == nil || (m.ov != nil && askNoPR(m.ov)) {
		return nil
	}
	v.ignoreAsked = true
	rv, ctx := m.opt.Review, m.ctx
	return func() tea.Msg { return askIgnoredMsg{v: v, not: rv.FixNotIgnored(ctx)} }
}

// askable is "" when change ov can be asked about, else why not: any open change, before
// a pull request too.
func askable(l i18n.Lang, ov *readmodel.Overview) string {
	if ov.State == string(review.StateClosed) {
		return tAskClosed.In(l)
	}
	return ""
}

// askNoPR reports whether ov has no pull request yet: it takes a review, a fix on its own
// branch and a request in one line.
func askNoPR(ov *readmodel.Overview) bool { return ov.PRNumber <= 0 }

// openAsk opens the screen of asking the agent about the open change, want the kind
// picked first ("" none).
func (m *Model) openAsk(want review.RequestKind) tea.Cmd { return m.openAskOn(want, askSpot{}) }

// openAskOn is openAsk on spot, what the cursor is on: with no want the question about it is
// picked first, the cursor in its text.
func (m *Model) openAskOn(want review.RequestKind, spot askSpot) tea.Cmd {
	if m.opt.Review == nil {
		m.setStatus(tAskNoWrite.In(m.lang))
		return nil
	}
	if m.ov != nil {
		if why := askable(m.lang, m.ov); why != "" {
			m.setStatus(why)
			return nil
		}
	}
	ta := newTextarea()
	ta.SetHeight(3)
	ta.SetWidth(max(m.width-4, 10))
	ta.Blur()
	v := &askView{change: m.changeID, want: want, ta: ta, spot: spot}
	v.fill(m)
	m.pushView(v)
	return nil
}

// fill makes the kinds and the threads of the change once its overview is read.
func (v *askView) fill(m *Model) {
	if v.kind != "" || m.ov == nil || m.ov.ID != v.change {
		return
	}
	v.fillKinds(m)
	if !v.filled && v.want == "" && v.spot.on() {
		v.kind, v.field = askQuestion, askNote
		v.ta.Focus()
	}
	v.filled = true
}

// fillKinds makes the kind picked first, the question aside, and the threads.
func (v *askView) fillKinds(m *Model) {
	v.kind, v.noPR = review.RequestReply, askNoPR(m.ov)
	if v.want == "" && !askNoPR(m.ov) && !isTheirs(m.ov.BoardItem) && m.headApart() && v.ta.Value() == "" {
		// Diverged from GitHub's: stacking it again is what there is to ask first
		// (openspec/changes/archive/2026-12-26-send-all design-follow.md 3.4). It is the user who asks. With a
		// thread or a line to ask about, it is put in when a is picked.
		v.made = tAskStackAgain.F(m.lang, shortOID(m.ov.PR.GitHubHeadOID))
		if !v.spot.on() {
			v.want = review.RequestAsk
			v.ta.SetValue(v.made)
		}
	}
	switch {
	case askNoPR(m.ov):
		v.kind = review.RequestAsk
		v.ths = m.askLocalThreads()
		v.cutThreads()
		if v.want == review.RequestReview || (v.want == review.RequestFix && len(v.ths) > 0) {
			v.kind = v.want
		}
		return
	case isTheirs(m.ov.BoardItem):
		v.kind = review.RequestReview
		if v.want == review.RequestAsk {
			v.kind = review.RequestAsk
		}
		return
	}
	if v.want == review.RequestFix || v.want == review.RequestAsk {
		v.kind = v.want
	}
	for _, th := range m.ov.Threads {
		gh := th.GitHub
		if th.Origin != "github" || gh == nil || gh.Resolved || gh.Gone || gh.Hold == string(review.HoldHold) {
			continue
		}
		place := tAskConv.In(m.lang)
		switch {
		case th.Anchor != nil:
			place = oneLine(th.Anchor.Path) + ":" + itoa(th.Anchor.Line)
		case gh.Path != "":
			place = oneLine(gh.Path)
		}
		who := ""
		if len(th.Comments) > 0 {
			who = oneLine(th.Comments[0].Author)
		}
		v.ths = append(v.ths, askThread{id: th.ID, place: place, who: who, marks: statusMarks(th),
			on: slices.Contains(th.Status, "unreplied")})
	}
	v.cutThreads()
}

// cutThreads leaves out the threads past review.MaxRequestThreads, the most one request
// takes (the screen says so). Opened on a thread that can be asked about, that one alone is
// put in at first, and it is never left out.
func (v *askView) cutThreads() {
	at := slices.IndexFunc(v.ths, func(t askThread) bool { return t.id == v.spot.thread })
	if v.spot.thread != "" && at >= 0 {
		for i := range v.ths {
			v.ths[i].on = i == at
		}
		if at >= review.MaxRequestThreads {
			t := v.ths[at]
			v.ths = slices.Insert(slices.Delete(v.ths, at, at+1), 0, t)
			at = 0
		}
		v.cur = at
	}
	if n := len(v.ths) - review.MaxRequestThreads; n > 0 {
		v.cut, v.ths = n, v.ths[:review.MaxRequestThreads]
	}
}

// askLocalThreads are the threads a fix before the pull request can be asked on
// (local-canvas design-ask.md 4.2): the local ones not resolved, the oldest first, those of
// drafts alone left out (the agent sees none of them). One whose plan waits to be accepted
// is not put in at first: the user decides on the plan before. Those about the title and
// the body are left out: no commit fixes them (body-threads design-screens.md 6 章).
func (m *Model) askLocalThreads() []askThread {
	l := m.lang
	var out []askThread
	for _, th := range m.ov.Threads {
		if th.About != nil {
			continue
		}
		if th.Talk == nil || th.Talk.State == string(review.TalkResolved) || (onlyDrafts(th) && th.Talk.Says == 0) {
			continue
		}
		place := tComNoLine.In(l)
		if th.Anchor != nil {
			place = placeText(placeOfThread(th), askPlaceW)
		}
		who := ""
		if len(th.Comments) > 0 {
			who = writerName(l, th.Comments[0])
		} else if f := firstSay(th); f != nil {
			who = sayWriter(l, *f)
		}
		t := askThread{id: th.ID, place: place, who: who, on: true}
		switch review.TalkState(th.Talk.State) {
		case review.TalkAwaitingAgent:
			t.marks = gl().Waiting + " " + tTalkAwaiting.In(l)
		case review.TalkPlanWaiting:
			t.marks, t.on = gl().Agent+" "+tTalkPlan.In(l), false
		default:
			t.marks = tTalkOpen.In(l)
		}
		out = append(out, t)
	}
	return out
}

// askPlaceW is the width of a thread's place on the screen.
const askPlaceW = 28

// picked are the ids of the threads put in.
func (v *askView) picked() []string {
	var out []string
	for _, t := range v.ths {
		if t.on {
			out = append(out, t.id)
		}
	}
	return out
}

// counts are the unreplied and new threads of the change open.
func (m *Model) askCounts() (unreplied, fresh int) {
	if m.ov == nil {
		return 0, 0
	}
	for _, th := range m.ov.Threads {
		if slices.Contains(th.Status, "unreplied") {
			unreplied++
		}
		if slices.Contains(th.Status, "new") {
			fresh++
		}
	}
	return unreplied, fresh
}

func (*askView) title(m *Model) string { return tAskTitle.In(m.lang) }

// keys has input_save's key ([keys], input_keys.go) as the key that asks.
func (v *askView) keys(m *Model) string {
	if v.kind == askQuestion {
		return tAskQuestionKeys.F(m.lang, m.inKeys.shown(settings.InputSave))
	}
	if m.ov != nil && isTheirs(m.ov.BoardItem) {
		return tAskKeysTheirs.F(m.lang, m.inKeys.shown(settings.InputSave))
	}
	return tAskKeys.F(m.lang, m.inKeys.shown(settings.InputSave))
}

func (v *askView) help(m *Model) []string { return []string{" " + v.keys(m)} }

func (v *askView) lines(m *Model, w, room int) []string {
	v.fill(m)
	l := m.lang
	if v.kind == "" {
		return []string{stDim.Render(tAskLoading.In(l))}
	}
	if m.ov == nil || m.ov.ID != v.change {
		return []string{stDim.Render(tAskLoading.In(l))}
	}
	if why := askable(l, m.ov); why != "" {
		return []string{stWarn.Render(cut(" "+why, w))}
	}
	whose := tAskMine.In(l)
	if isTheirs(m.ov.BoardItem) {
		whose = tAskTheirs.In(l)
	}
	headline := tAskHead.F(l, m.ov.PRNumber, whose)
	if askNoPR(m.ov) {
		headline = tAskHeadNoPR.F(l, tAskMineLocal.In(l))
	}
	out := []string{stHeader.Render(cut(" "+headline+tSep.In(l)+oneLine(m.ov.Title), w))}
	if v.kind == askQuestion {
		out = append(out, cut(" "+v.spotLine(m), w))
	}
	out = append(out, "")
	head := func(t i18n.Text, f askField) {
		s := " " + t.In(l)
		if v.field == f {
			out = append(out, stSectionOn.Render(cut(s+" ", w)))
			return
		}
		out = append(out, stHeader.Render(cut(s, w)))
	}
	head(tAskWhat, askKinds)
	out = append(out, v.rowsOfKinds(m, w)...)
	if v.kind.TakesThreads() {
		out = append(out, "")
		if askNoPR(m.ov) {
			head(tAskLocalThreads, askThreads)
		} else {
			head(tAskThreads, askThreads)
		}
		if len(v.ths) == 0 {
			out = append(out, stDim.Render(cut(tAskNoThreads.In(l), w)))
		}
		if v.cut > 0 {
			out = append(out, stWarn.Render(cut(tAskCut.N(l, v.cut, review.MaxRequestThreads, v.cut), w)))
		}
		v.cur = max(min(v.cur, len(v.ths)-1), 0)
		// The threads take what is left above the note (5 lines) and the line below (2).
		rows := max(room-len(out)-8, 3)
		var items itemLines
		for _, t := range v.ths {
			box := "[ ]"
			if t.on {
				box = "[✓]"
			}
			items.add(cut("   "+box+" "+fit(t.place, askPlaceW)+" "+fit(t.who, 12)+" "+t.marks, w))
		}
		off := 0
		out = append(out, items.viewMarked(&off, v.cur, rows, w, v.field == askThreads)...)
	}
	out = append(out, "")
	switch v.kind {
	case review.RequestAsk:
		head(tAskNoteOne, askNote)
	case askQuestion:
		head(tAskAbout, askNote)
	default:
		head(tAskNote, askNote)
	}
	v.ta.SetWidth(max(w-4, 10))
	out = append(out, strings.Split(taView(&v.ta), "\n")...)
	if v.kind == askQuestion {
		return append(out, "", stDim.Render(cut(" "+tAskNothingSent.In(l), w)))
	}
	if v.kind == review.RequestAsk {
		out = append(out, stDim.Render(cut(" "+tAskOneHint.In(l), w)))
	}
	return append(out, "", stDim.Render(cut(" "+tAskWhere.In(l), w)))
}

// grabbing: the screen takes every key while it is on show.
func (v *askView) grabbing() bool { return true }

// grab takes every key while the screen is on show: the note is typed in it.
func (v *askView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	return v.press(m, k), true
}

func (v *askView) key(m *Model, s string) tea.Cmd { return nil }

// press handles a key of the screen.
func (v *askView) press(m *Model, k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if v.busy {
		return nil // (as the input being saved: one refused leaves what was written)
	}
	m.status, m.isErr = "", false
	if s == "esc" || s == "q" && v.field != askNote {
		if v.written() {
			m.ask(tInputAskDrop.In(m.lang), func() tea.Cmd {
				m.drop(v)
				return nil
			})
			return nil
		}
		m.drop(v)
		return nil
	}
	// input_save's keys ask ([keys]): before tab and shift+tab, so that shift+tab written
	// there asks (openspec/changes/archive/2026-12-18-input-keys design.md 4 章).
	if m.inputAction(s) == settings.InputSave {
		return v.submit(m)
	}
	switch s {
	case "tab", "shift+tab":
		v.step(s == "tab")
		return nil
	}
	if v.field == askNote {
		var cmd tea.Cmd
		v.ta, cmd = v.ta.Update(k)
		return cmd
	}
	switch s {
	case "i":
		if v.kind == "" || m.ov == nil || m.ov.ID != v.change {
			return nil
		}
		if v.spot.refuse != "" {
			m.setStatus(v.spot.refuse)
			return nil
		}
		return v.pick(m, askQuestion)
	case "r", "f", "v", "a":
		if v.kind == "" || m.ov == nil || m.ov.ID != v.change {
			return nil
		}
		k := map[string]review.RequestKind{"r": review.RequestReply, "f": review.RequestFix,
			"v": review.RequestReview, "a": review.RequestAsk}[s]
		switch {
		case k == review.RequestAsk:
		case askNoPR(m.ov):
			// r is the review here, there being no reply to draft; v, another person's pull
			// request's, is taken too.
			if s == "r" {
				k = review.RequestReview
			}
			if k == review.RequestFix && len(v.ths) == 0 {
				m.setStatus(tAskNoneOpen.In(m.lang))
				return nil
			}
		case (k == review.RequestReview) != isTheirs(m.ov.BoardItem):
			m.setStatus(i18n.Message(m.lang, review.ErrRequestKindRole))
			return nil
		}
		return v.pick(m, k)
	case "j", "down":
		if v.field == askThreads {
			v.cur = min(v.cur+1, max(len(v.ths)-1, 0))
		}
	case "k", "up":
		if v.field == askThreads {
			v.cur = max(v.cur-1, 0)
		}
	case "space", " ":
		if v.field == askThreads && v.cur < len(v.ths) {
			v.ths[v.cur].on = !v.ths[v.cur].on
		}
	case "enter":
		v.step(true)
	}
	return nil
}

// written reports whether the note is the user's own, which leaving asks about first.
func (v *askView) written() bool {
	note := v.ta.Value()
	return strings.TrimSpace(note) != "" && note != v.made
}

// step moves to the next field (or the previous): the threads only for answers.
func (v *askView) step(next bool) {
	fields := []askField{askKinds, askNote}
	if v.kind.TakesThreads() {
		fields = []askField{askKinds, askThreads, askNote}
	}
	i := slices.Index(fields, v.field)
	if next {
		i = (i + 1) % len(fields)
	} else {
		i = (i + len(fields) - 1) % len(fields)
	}
	v.field = fields[i]
	if v.field == askNote {
		v.ta.Focus()
	} else {
		v.ta.Blur()
	}
}

// submit queues the request as the user's.
func (v *askView) submit(m *Model) tea.Cmd {
	if v.busy || v.kind == "" || m.opt.Review == nil || m.ov == nil || m.ov.ID != v.change {
		return nil
	}
	if why := askable(m.lang, m.ov); why != "" {
		m.setStatus(why)
		return nil
	}
	if v.kind == askQuestion {
		return v.submitQuestion(m)
	}
	// The TUI's lane goes on a change with none (design-wait.md 3.3, Q5).
	in := app.RequestInput{Change: v.change, Kind: string(v.kind), Note: v.ta.Value(), Lane: m.opt.Lane}
	if len(in.Note) > review.MaxRequestNoteBytes {
		m.setStatus(tAskTooLong.In(m.lang))
		return nil
	}
	if v.kind == review.RequestAsk && strings.TrimSpace(in.Note) == "" {
		m.setStatus(i18n.Message(m.lang, review.ErrRequestAskNote))
		return nil
	}
	if v.kind.TakesThreads() {
		if in.Threads = v.picked(); len(in.Threads) == 0 {
			m.setStatus(tAskNoneOn.In(m.lang))
			return nil
		}
	}
	if v.kind == review.RequestFix && askNoPR(m.ov) {
		// The user's drafts on the threads are handed with the request, on the user's yes
		// (design-ask.md 4.1).
		n := 0
		for _, id := range in.Threads {
			if th := m.findThread(id); th != nil {
				n += userDrafts(*th)
			}
		}
		if n > 0 {
			m.ask(tAskGiveDrafts.N(m.lang, n, n), func() tea.Cmd {
				in.Show = true
				return v.send(m, in)
			})
			return nil
		}
	}
	return v.send(m, in)
}

// send queues request in as the user's.
func (v *askView) send(m *Model, in app.RequestInput) tea.Cmd {
	if m.ov != nil && v.noPR != askNoPR(m.ov) {
		// The pull request was made while the screen was open: the kinds and the threads
		// are others now. They are put in anew, the note kept, and nothing is asked.
		v.kind, v.ths, v.cut, v.cur, v.field = "", nil, 0, 0, askKinds
		v.ta.Blur()
		v.fill(m)
		m.setStatus(tAskPRMade.In(m.lang))
		return nil
	}
	v.busy = true
	m.setStatus(tAskSending.In(m.lang))
	rv, ctx, tell := m.opt.Review, m.ctx, m.nudgeStarter()
	return m.track(func() tea.Msg {
		r, err := rv.Request(ctx, me, in)
		if err == nil {
			tell(ctx, r.ID)
		}
		return askDoneMsg{v: v, err: err}
	})
}

// apply ends a request: the screen closes when it was queued, and stays to be changed
// when it was refused.
func (msg askDoneMsg) apply(m *Model) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tAskSent.In(m.lang))
	m.nudgeAgain(msg.v.change)
	return m.reload()
}

// askBox is the overview's field of asking the agent (design-review.md 2 章): the kind the
// change takes and the last request, w cells wide (nil when it cannot be asked).
func (m *Model) askBox(w int, now time.Time) []string {
	ov := m.ov
	if ov == nil || askable(m.lang, ov) != "" || m.opt.Review == nil {
		return nil
	}
	l := m.lang
	out := []string{stHeader.Render(cut(tAskBoxTitle.In(l)+strings.Repeat(gl().Square.Top, 8), w))}
	switch {
	case askNoPR(ov):
		fix := tAskBoxLocalFix.In(l)
		n := 0
		for _, t := range m.askLocalThreads() {
			if t.on {
				n++
			}
		}
		if n = min(n, review.MaxRequestThreads); n > 0 { // (as many as the screen lists)
			fix = tAskBoxLocalFixN.N(l, n, n)
		}
		out = append(out, askBoxLocal(l, fix, w)...)
	case isTheirs(ov.BoardItem):
		out = append(out, cut(tAskBoxReview.In(l), w), cut(tAskBoxAsk.In(l), w))
	default:
		u, n := m.askCounts()
		out = append(out, cut(tAskBoxReply.F(l, u, n), w), cut(tAskBoxFix.In(l), w), cut(tAskBoxAsk.In(l), w))
	}
	if m.convHere() && len(m.conv.reqs) > 0 {
		r := m.conv.reqs[len(m.conv.reqs)-1]
		kind := crossKindWord(l, readmodel.CrossRequest{Kind: r.Kind, Origin: r.Origin})
		out = append(out, cut(tAskBoxLast.F(l, ago(l, now, r.CreatedAt), kind, reqStateWord(l, r.State)), w))
		if rel := reqReleasedWord(l, r.State, r.ResultNote.String()); rel != "" {
			out = append(out, cut(gl().Square.Left+" "+rel, w))
		}
		if r.Stale {
			out = append(out, stWarn.Render(cut(tAskBoxStale.In(l), w)))
		}
	}
	return append(out, stDim.Render(cut(gl().Square.BottomLeft+strings.Repeat(gl().Square.Bottom, 20), w)))
}

// askBoxLocal are the lines of the field of asking of a change before its pull request, w
// cells wide: what it takes on one line, or more where they do not fit.
func askBoxLocal(l i18n.Lang, fix string, w int) []string {
	side := gl().Square.Left + " "
	parts := []string{tAskBoxLocalReview.In(l), fix, tAskBoxLocalAsk.In(l)}
	out := joinWrapped(parts, tSep.In(l), max(w-cellWidth(side), 1))
	for i, s := range out {
		out[i] = cut(side+s, w)
	}
	return out
}

// askPicked is the mark of the kind picked on the ask screen.
func askPicked() string { return " " + gl().Here + " (" + gl().New + ") " }
