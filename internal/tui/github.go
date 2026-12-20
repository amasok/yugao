package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The pull request's side (openspec/changes/archive/2026-12-04-review-response design.md 2.1, 5.1, 5.2): the
// syncs in the background and on g, the GitHub part of the list and the overview, L
// (link a pull request) and N (start from one). The sync only reads GitHub.

// How often the TUI syncs a published change by itself (design.md 2.1).
const (
	syncEvery        = 5 * time.Minute
	syncEveryPending = 30 * time.Second // while the head's checks are running
	syncOnOpenGap    = 60 * time.Second // opening the overview syncs only this long after the last (design.md 2.1 の b)
	syncTickEvery    = 10 * time.Second
)

// ghState is the TUI's state of the pull requests.
type ghState struct {
	syncing map[string]bool      // changes being synced
	synced  map[string]time.Time // when this TUI last tried each change
	fail    map[string]syncFail  // the last sync that failed, by change
	lastNew map[string]int       // each change's unseen GitHub comments, as the list last read them
	seen    bool                 // the list was read once (the first read tells of nothing new)
	started bool                 // the syncs at start were run
	paused  time.Time            // GitHub's rate limit: no sync by itself until then

	head     *app.HeadRelation // the open change's heads
	headKey  string
	headBusy string
	headErr  string

	pick *pickState // N's choice of a pull request
}

type syncFail struct {
	text string
	at   time.Time
}

// pickState is a choice among pull requests (N with more than one).
type pickState struct {
	prs    []review.OpenPR
	cursor int
	off    int // the first line shown of the list (#206)
}

type (
	syncMsg struct {
		id     string
		res    readmodel.SyncResult
		err    error
		manual bool
	}
	syncTickMsg struct{}
	headMsg     struct {
		key string
		h   app.HeadRelation
		err error
	}
	findLinkMsg struct {
		cand app.LinkCandidate
		err  error
	}
	candidatesMsg struct {
		prs []review.OpenPR
		err error
	}
	startedMsg struct {
		c   review.Change
		res readmodel.SyncResult
		err error
	}
	// mineStartedMsg is the start from one of the viewer's own pull requests (the cross-repo
	// view's 自分の PR, openspec/changes/archive/2026-12-10-cross-organize design-read.md 8 章).
	mineStartedMsg struct {
		number int
		c      review.Change
		res    readmodel.SyncResult
		err    error
	}
)

func (g *ghState) init() {
	if g.syncing == nil {
		g.syncing, g.synced, g.fail, g.lastNew = map[string]bool{}, map[string]time.Time{}, map[string]syncFail{}, map[string]int{}
	}
}

// syncTick is the clock of the syncs the TUI runs by itself.
func (m *Model) syncTick() tea.Cmd {
	if m.opt.Sync == nil || m.opt.SyncPoll < 0 {
		return nil
	}
	every := m.opt.SyncPoll
	if every == 0 {
		every = syncTickEvery
	}
	return tea.Tick(every, func(time.Time) tea.Msg { return syncTickMsg{} })
}

// syncable reports whether the TUI may sync it: published (another person's pull request:
// open), with a signed link.
func syncable(it readmodel.BoardItem) bool {
	live := it.State == "published" || (isTheirs(it) && it.State == "open")
	return live && it.GH != nil && !it.GH.LinkUnverified
}

// syncChange syncs change id (manual: the user's g, which says what happened).
func (m *Model) syncChange(id string, manual bool) tea.Cmd {
	return m.syncWith(id, manual, app.SyncOptions{Auto: !manual})
}

// syncWith syncs change id with opt.
func (m *Model) syncWith(id string, manual bool, opt app.SyncOptions) tea.Cmd {
	m.gh.init()
	if m.opt.Sync == nil || m.gh.syncing[id] {
		return nil
	}
	m.gh.syncing[id] = true
	m.gh.synced[id] = m.opt.Now()
	s := m.opt.Sync
	return func() tea.Msg {
		res, err := s.SyncPR(m.ctx, me, id, opt)
		return syncMsg{id: id, res: res, err: err, manual: manual}
	}
}

// dueSyncs are the syncs the TUI runs by itself now: each published change at start,
// then every 5 minutes (not a closed pull request), every 30 seconds while its overview is
// open and its checks run or its merge state is not known yet; none while GitHub's rate limit is waited out.
func (m *Model) dueSyncs() tea.Cmd {
	m.gh.init()
	now := m.opt.Now()
	if m.opt.Sync == nil || now.Before(m.gh.paused) {
		return nil
	}
	var cmds []tea.Cmd
	for _, it := range m.board {
		if !syncable(it) {
			continue
		}
		last, ok := m.gh.synced[it.ID]
		// A closed pull request is read once at start, then only on g or when its
		// overview opens.
		if ok && (it.GH.State == "CLOSED" || it.GH.State == "MERGED") {
			continue
		}
		every := syncEvery
		// Every 30 seconds only while its overview is open and its checks run, or GitHub is
		// still working out whether it may be merged (design.md 5.5).
		open := m.ov != nil && m.ov.ID == it.ID && onTop[*overviewView](m)
		if open && (it.GH.ChecksState == "PENDING" || it.GH.ChecksState == "EXPECTED" || it.GH.MergeState == "UNKNOWN") {
			every = syncEveryPending
		}
		if ok && now.Sub(last) < every {
			continue
		}
		cmds = append(cmds, m.syncChange(it.ID, false))
	}
	return tea.Batch(cmds...)
}

// syncOnOpen syncs the change whose overview opens, unless it was synced in the last 60
// seconds (by this TUI, or by anyone as the last sync's time says).
func (m *Model) syncOnOpen(id string) tea.Cmd {
	m.gh.init()
	now := m.opt.Now()
	for _, it := range m.board {
		if it.ID != id || !syncable(it) {
			continue
		}
		if last, ok := m.gh.synced[id]; ok && now.Sub(last) < syncOnOpenGap {
			return nil
		}
		if it.GH.SyncedAt != nil && !it.GH.SyncedAt.After(now) && now.Sub(*it.GH.SyncedAt) < syncOnOpenGap {
			return nil
		}
		if m.opt.Now().Before(m.gh.paused) {
			return nil
		}
		return m.syncChange(id, false)
	}
	return nil
}

func (m *Model) gotSync(msg syncMsg) tea.Cmd {
	m.gh.init()
	delete(m.gh.syncing, msg.id)
	if msg.err != nil {
		var bo *app.BackoffError
		if errors.As(msg.err, &bo) {
			m.gh.paused = m.opt.Now().Add(bo.RetryAfter)
		}
		m.gh.fail[msg.id] = syncFail{text: termsafe.ErrorText(msg.err).String(), at: m.opt.Now()}
		if msg.manual || bo != nil {
			m.setErr(msg.err)
		}
		return nil
	}
	delete(m.gh.fail, msg.id)
	res := msg.res
	if msg.manual {
		switch {
		case res.Skipped:
			m.setStatus("取り込んだばかりです")
		case res.Closed:
			m.setStatus("PR は merge されました。変更を閉じました")
		default:
			s := "取り込みました"
			if res.NewThreads+res.NewComments > 0 {
				s += " (新しいスレッド " + itoa(res.NewThreads) + "・コメント " + itoa(res.NewComments) + ")"
			}
			for _, w := range res.Warnings {
				s += " " + gl().Rule + " " + termsafe.String(w)
			}
			m.setStatus(s)
		}
	} else if res.Closed {
		m.setStatus("PR は merge されました。変更を閉じました")
	}
	m.gh.headKey = "" // GitHub's head may have moved
	return m.reload()
}

// syncAll syncs every published change (the list's g).
func (m *Model) syncAll() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, it := range m.board {
		if syncable(it) {
			cmds = append(cmds, m.syncChange(it.ID, true))
		}
	}
	if len(cmds) == 0 {
		m.setStatus("取り込む PR がありません")
		return nil
	}
	return tea.Batch(cmds...)
}

// noticeNew tells of the new GitHub comments the list shows (a sync of this TUI, or of an
// agent's sync_reviews seen through data_version): "PR #12 に新しい指摘が 2 件".
func (m *Model) noticeNew(items []readmodel.BoardItem) {
	m.gh.init()
	for _, it := range items {
		if it.GH == nil {
			continue
		}
		n := it.GH.NewComments
		if before := m.gh.lastNew[it.ID]; m.gh.seen && n > before {
			m.banner = "PR #" + itoa(it.PRNumber) + " に新しい指摘が " + itoa(n-before) + own(" 件 ─ ") + oneLine(it.Head)
		}
		m.gh.lastNew[it.ID] = n
	}
	m.gh.seen = true
}

// loadHead works out the open change's heads (design.md 5.2 の head) when the heads read
// changed.
func (m *Model) loadHead(force bool) tea.Cmd {
	m.gh.init()
	ov := m.ov
	if m.opt.Sync == nil || ov == nil || ov.PR == nil {
		return nil
	}
	key := ov.ID + ".." + ov.PR.GitHubHeadOID + ".." + ov.HeadOID
	if (!force && key == m.gh.headKey) || key == m.gh.headBusy {
		return nil
	}
	m.gh.headBusy = key
	id, s := ov.ID, m.opt.Sync
	return func() tea.Msg {
		h, err := s.HeadRelation(m.ctx, id)
		return headMsg{key: key, h: h, err: err}
	}
}

func (m *Model) gotHead(msg headMsg) {
	if m.gh.headBusy == msg.key {
		m.gh.headBusy = ""
	}
	m.gh.headKey = msg.key
	if msg.err != nil {
		m.gh.head, m.gh.headErr = nil, termsafe.ErrorText(msg.err).String()
		return
	}
	h := msg.h
	m.gh.head, m.gh.headErr = &h, ""
}

// prClosed reports whether the open change's pull request is closed on GitHub (not merged:
// a merged one closes the change).
func (m *Model) prClosed() bool {
	return m.ov != nil && m.ov.State == "published" && m.ov.GH != nil && (m.ov.GH.State == "CLOSED" || m.ov.GH.State == "MERGED")
}

// ghThreads and localThreads split the overview's threads.
func (m *Model) ghThreads() []readmodel.Thread {
	var out []readmodel.Thread
	for _, th := range m.ov.Threads {
		if th.IsGitHub() {
			out = append(out, th)
		}
	}
	return out
}

func (m *Model) localThreads() []readmodel.Thread {
	var out []readmodel.Thread
	for _, th := range m.ov.Threads {
		if !th.IsGitHub() {
			out = append(out, th)
		}
	}
	return out
}

// selectable are the published overview's threads in the order j/k go through them.
func (m *Model) selectable() []readmodel.Thread {
	if m.ov == nil || m.ov.State != "published" {
		return nil
	}
	return append(m.ghThreads(), m.localThreads()...)
}

// ghLogin is the login of a GitHub comment's writer ("github:octocat" → "octocat").
func ghLogin(c readmodel.Comment) string {
	return strings.TrimPrefix(oneLine(c.Author), "github:")
}

// ghWhere is a GitHub thread's place: "map.go:42", "map.go" (on the file), "会話".
func ghWhere(l i18n.Lang, th readmodel.Thread) string {
	switch {
	case th.GitHub == nil:
		return where(l, th)
	case th.GitHub.Subject == string(review.SubjectConversation):
		return "会話"
	case th.Anchor == nil:
		p := oneLine(th.GitHub.Path)
		if i := strings.LastIndexByte(p, '/'); i >= 0 {
			p = p[i+1:]
		}
		if p == "" {
			return "ファイル"
		}
		return p
	}
	return where(l, th)
}

// ghState is a GitHub thread's state in words.
func ghStateWord(l i18n.Lang, th readmodel.Thread) string {
	g := th.GitHub
	if g == nil {
		return threadState(l, th)
	}
	var parts []string
	switch {
	case g.Gone:
		parts = append(parts, "GitHub で消えた")
	case g.Resolved:
		parts = append(parts, "解決")
	case g.Awaiting && g.Theirs:
		// Another person's pull request: someone answered the viewer's thread
		// (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1).
		parts = append(parts, "返事あり")
	case g.Awaiting:
		parts = append(parts, "返事がまだ")
	}
	if g.NewPush {
		parts = append(parts, "新しい push")
	}
	if g.Outdated {
		parts = append(parts, "outdated")
	} else if g.ChangedLocally {
		parts = append(parts, "手元で変わった")
	}
	return strings.Join(parts, " ・ ")
}

func ghNew(th readmodel.Thread) bool {
	for _, c := range th.Comments {
		if c.New {
			return true
		}
	}
	return false
}

func ghMark(th readmodel.Thread) string {
	switch {
	case th.GitHub != nil && th.GitHub.Gone:
		return "✗"
	case th.State == "resolved":
		return "✓"
	}
	return gl().Other
}

// ghThreadLine is one GitHub thread in the overview's list.
func ghThreadLine(l i18n.Lang, th readmodel.Thread, w int) string {
	login := ""
	if len(th.Comments) > 0 {
		login = ghLogin(th.Comments[0])
		if th.Comments[0].GitHub != nil && th.Comments[0].GitHub.AuthorType == "Bot" {
			login += " (bot)"
		}
	}
	line := "   " + ghMark(th) + " " + fit(ghWhere(l, th), 16) + " " + fit(login, 12) + " " + fit(firstLine(th), max(w-84, 12)) +
		" "
	for _, s := range []string{ghResponseWords(th), ghStateWord(l, th)} {
		if s != "" {
			line += " " + s + " ・"
		}
	}
	line = strings.TrimSuffix(line, " ・")
	if ghNew(th) {
		line += "  新"
	}
	return line
}

// ghResponseWords is what is done about a GitHub thread: its reply draft, whether it is
// sent and resolved, or that it waits for the agent or is held back.
func ghResponseWords(th readmodel.Thread) string {
	var parts []string
	if th.Stacked() != nil {
		// openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章.
		parts = append(parts, "GitHub の下書きのレビューに積んだ (未提出)")
	}
	if th.Lost() != nil {
		parts = append(parts, "GitHub の下書きのレビューから消えました")
	}
	if r := th.Draft(); r != nil {
		s := gl().New + " あなたの下書き"
		if r.AuthorKind == "agent" {
			s = gl().Agent + " 返信の下書き"
		}
		if r.Picked {
			s += " ✓送る"
		}
		parts = append(parts, s)
	}
	if g := th.GitHub; g != nil && g.ResolveOnSend {
		parts = append(parts, "解決も")
	}
	if n := len(th.FixCommits); n > 0 {
		parts = append(parts, "修正 "+itoa(n))
	}
	if len(parts) == 0 {
		switch w := ghUserState(th); w {
		case "未対応", "渡さない", "対応済み":
			return w
		}
	}
	return strings.Join(parts, " ・ ")
}

// prStateWord is the pull request's state in words.
func prStateWord(pr *readmodel.PRState) string {
	s := ""
	switch pr.State {
	case "OPEN":
		s = "開いている"
	case "CLOSED":
		s = "閉じられた"
	case "MERGED":
		s = "merge 済み"
	default:
		s = pr.State
	}
	if pr.IsDraft {
		s += " (draft)"
	}
	if d := decisionWord(pr.ReviewDecision); d != "" {
		s += " ・ " + d
	}
	return s
}

func decisionWord(d string) string {
	switch d {
	case "CHANGES_REQUESTED":
		return "変更の依頼"
	case "APPROVED":
		return "承認済み"
	case "REVIEW_REQUIRED":
		return "レビュー待ち"
	}
	return ""
}

func reviewWord(state string) string {
	switch state {
	case "APPROVED":
		return "承認"
	case "CHANGES_REQUESTED":
		return "変更の依頼"
	case "COMMENTED":
		return "コメント"
	case "DISMISSED":
		return "取り下げ"
	}
	return state
}

// ciMark is the head's checks as one mark: ✓, ✗ or … ("" with none).
func ciMark(state string) string {
	switch state {
	case "SUCCESS":
		return "✓"
	case "FAILURE", "ERROR":
		return "✗"
	case "PENDING", "EXPECTED":
		return own("…")
	}
	return ""
}

func ciWords(c readmodel.PRChecks) string {
	switch c.State {
	case "SUCCESS":
		return "✓ 成功"
	case "FAILURE", "ERROR":
		s := "✗ 失敗 " + itoa(len(c.Failing))
		if len(c.Failing) > 0 {
			var names []string
			for _, n := range c.Failing {
				names = append(names, oneLine(n))
			}
			if len(names) > 3 {
				names = append(names[:3:3], own("…"))
			}
			s += ": " + strings.Join(names, "、")
		}
		return s
	case "PENDING", "EXPECTED":
		return own("… 実行中")
	case "":
		return "なし"
	}
	return c.State
}

// headWords is the head line (design.md 5.2) and, when GitHub has commits that are not
// here, what to do.
func (m *Model) headWords() (string, string) {
	h := m.gh.head
	if m.gh.headErr != "" {
		return "head を読めません: " + m.gh.headErr, ""
	}
	if h == nil || !h.Known {
		return "", ""
	}
	s := "GitHub " + shortOID(h.GitHubOID) + " ・ 手元 " + shortOID(h.LocalOID)
	// Where to run git: the work tree with the branch (checked to point back), else the
	// branch's name.
	where := oneLine(m.ov.Head) + " を取り出した作業ツリー"
	if h.Worktree != "" {
		where = termsafe.Visible(h.Worktree)
	}
	switch {
	case h.Same():
		return s + " (同じ)", ""
	case h.GitHubOnly() && h.Ahead > 0:
		return s + " (分かれた)", "手元にも GitHub にも、相手にないコミットがあります。git pull --rebase を次の場所で (手元の修正コミットは trailer で結び直されます):\n  " + where
	case h.GitHubOnly():
		// The count is known only when GitHub's head is already here; otherwise the
		// fast-forward's screen lists the commits.
		n := ""
		if !h.BehindUnknown {
			n = " " + itoa(h.Behind) + " つ"
		}
		if m.opt.FastForward != nil {
			// When F cannot fast-forward, its screen says why and what to do by hand
			// (design.md 5.2).
			return s + " (GitHub が先)", "GitHub に手元にないコミットが" + n + "あります (F で取り込む)"
		}
		return s + " (GitHub が先)", "GitHub に手元にないコミットが" + n + "あります。git pull --ff-only を次の場所で:\n  " + where
	}
	return s + " (" + itoa(h.Ahead) + " コミット先、未 push)", ""
}

// ghLines are the published overview's GitHub part: the pull request's state, CI, the
// reviewers and the head (its thread lists are ghThreadLines).
func (m *Model) ghLines(w int) []string {
	ov := m.ov
	var body []string
	now := m.opt.Now()
	m.gh.init()
	title := "GitHub"
	if ov.PR != nil && !ov.PR.SyncedAt.IsZero() {
		title += " " + gl().Rule + " 取り込んだ " + ago(m.lang, now, ov.PR.SyncedAt)
	}
	if m.gh.syncing[ov.ID] {
		title += " " + gl().Rule + " 取り込み中" + gl().Ellipsis
	}
	body = append(body, rule(title, w))
	if line := m.paste[ov.ID]; line != "" {
		body = append(body, stWarn.Render(cut("   エージェントに貼る 1 行 (c で写す):", w)))
		body = append(body, wrap(line, "     ", w)...)
	}
	if ov.GH != nil && ov.GH.LinkUnverified {
		body = append(body, stWarn.Render(cut("   PR の結び付きが確かめられません。B で結び直してください", w)))
	}
	if f, ok := m.gh.fail[ov.ID]; ok {
		s := "   取り込めませんでした"
		if ov.PR != nil && !ov.PR.SyncedAt.IsZero() {
			s += " (前回 " + ago(m.lang, now, ov.PR.SyncedAt) + ")"
		}
		body = append(body, stErr.Render(cut(s+": "+f.text, w)))
	}
	if ov.PR == nil {
		body = append(body, "   まだ取り込んでいません (ctrl+r で取り込む)")
	} else {
		pr := ov.PR
		state := "   状態     " + prStateWord(pr)
		for _, r := range pr.Reviewers {
			if r.State != "" {
				state += " ・ " + reviewWord(r.State) + own(" (○ github:") + oneLine(r.Login) + ")"
			} else if r.Requested {
				state += own(" ・ 依頼中 (○ github:") + oneLine(r.Login) + ")"
			}
		}
		body = append(body, cut(state, w), cut("   CI       "+ciWords(pr.Checks), w))
		if hl, todo := m.headWords(); hl != "" {
			body = append(body, cut("   head     "+hl, w))
			if todo != "" {
				for _, l := range strings.Split(todo, "\n") {
					body = append(body, stWarn.Render(cut("   "+l, w)))
				}
			}
		}
		if !pr.Complete {
			body = append(body, stWarn.Render(cut("   大きいので一部だけ取り込みました", w)))
		}
		if m.prClosed() {
			body = append(body, stWarn.Render(cut("   PR は閉じられています (X で変更を閉じる)", w)))
		}
	}
	return body
}

// ghThreadLines are the published overview's two thread lists, GitHub's and the local
// ones, o's selected thread marked (selLine is its line in what is returned). They stay on
// the overview until the comments' tab has them (tasks.md 3.5, stage 4).
func (m *Model) ghThreadLines(o *overviewView, w int) []string {
	var body []string
	sel := o.sel
	o.selLine = -1
	gh := m.ghThreads()
	needs, picked, addressed, held, newN, resolved := 0, 0, 0, 0, 0, 0
	for _, th := range gh {
		switch {
		case th.State == "resolved" || (th.GitHub != nil && th.GitHub.Gone):
			resolved++
		case th.NeedsAgent:
			needs++
		case th.GitHub != nil && th.GitHub.Held:
			held++
		case th.State == "addressed":
			addressed++
		}
		if th.ReplyDraft != nil && th.ReplyDraft.Picked {
			picked++
		}
		if ghNew(th) {
			newN++
		}
	}
	body = append(body, rule("GitHub のスレッド (未対応 "+itoa(needs)+" / 送る "+itoa(picked)+" / 対応済み "+itoa(addressed)+
		" / 渡さない "+itoa(held)+" / 新 "+itoa(newN)+" / 解決 "+itoa(resolved)+")", w))
	for i, th := range gh {
		line := cut(ghThreadLine(m.lang, th, w), w)
		if i == sel {
			o.selLine = len(body)
			line = selLine(line, w, true)
		}
		body = append(body, line)
	}
	if len(gh) == 0 {
		body = append(body, stDim.Render("   (なし)"))
	}
	local := m.localThreads()
	unresolved := 0
	for _, th := range local {
		if th.State == "open" && !onlyDrafts(th) {
			unresolved++
		}
	}
	body = append(body, rule("ローカルのスレッド (未解決 "+itoa(unresolved)+")", w))
	for i, th := range local {
		line := cut("   "+threadMark(th)+" "+short(th.ID)+" "+fit(where(m.lang, th), 14)+" "+fit(firstLine(th), 16)+" "+threadState(m.lang, th), w)
		if len(gh)+i == sel {
			o.selLine = len(body)
			line = selLine(line, w, true)
		}
		body = append(body, line)
	}
	if len(local) == 0 {
		body = append(body, stDim.Render("   (なし)"))
	}
	return body
}

// ghOverviewKey handles the keys of the pull request's side in the overview o. ok is false
// for a key it does not take.
func (m *Model) ghOverviewKey(o *overviewView, s string) (tea.Cmd, bool) {
	ov := m.ov
	published := ov.State == "published"
	switch s {
	case "j", "down", "k", "up":
		rows := m.selectable()
		down := s == "j" || s == "down"
		// Past the last thread (or before the first), the keys scroll the overview.
		if len(rows) == 0 || (down && o.sel >= len(rows)-1) || (!down && o.sel == 0) {
			return nil, false
		}
		if down {
			o.sel++
		} else {
			o.sel = max(o.sel-1, 0)
		}
		o.selMoved = true
		return nil, true
	case "enter":
		rows := m.selectable()
		if o.sel >= len(rows) {
			return nil, published
		}
		return m.openThread(rows[o.sel].ID), true
	case "n":
		rows := m.selectable()
		if !published || o.sel >= len(rows) || !rows[o.sel].IsGitHub() {
			return nil, false
		}
		th := rows[o.sel]
		id, next := th.ID, review.Hold(th.GitHub.Hold).Next()
		return m.write("エージェントに渡すかどうか: "+holdWord(&readmodel.ThreadGitHub{Hold: string(next)}), func(ctx context.Context) error {
			_, err := m.opt.Review.SetHold(ctx, me, id, next)
			return err
		}, nil), true
	case "c":
		line := m.paste[ov.ID]
		if line == "" {
			return nil, false
		}
		m.setStatus("貼る 1 行を写しました")
		return tea.SetClipboard(line), true
	case "B":
		if m.opt.Sync == nil {
			return nil, true
		}
		// An agent's proposal waits: B is its confirmation screen (link_pr), not the
		// search of the head's pull request (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1.1).
		if m.linkProposed() {
			return m.prepareLink(), true
		}
		if !(ov.State == "open" || (published && ov.GH != nil && ov.GH.LinkUnverified)) {
			m.setStatus("PR を結べるのは、開いた変更と、結び付きの確かめられない PR を出した変更だけです")
			return nil, true
		}
		m.setStatus(own("PR を探しています…"))
		id, sy := ov.ID, m.opt.Sync
		return func() tea.Msg {
			cand, err := sy.FindLink(m.ctx, me, id)
			return findLinkMsg{cand: cand, err: err}
		}, true
	case "X":
		if !published {
			return nil, false
		}
		// A link that does not check out is not synced, so its pull request's state is never
		// known: such a change (one merged before migration 3, say) is closed by the user
		// (#16).
		unverified := ov.GH != nil && ov.GH.LinkUnverified
		if !m.prClosed() && !unverified {
			m.setStatus("PR を出した変更は、PR が閉じられたときだけ閉じられます")
			return nil, true
		}
		id := ov.ID
		what := "PR は閉じられています"
		if unverified && !m.prClosed() {
			what = "PR の状態を確かめられません (結び付きを確かめられないため)"
		}
		if m.unfinishedOutbox() {
			// What was approved can no longer reach the pull request: it is put aside first
			// (#16). One being sent is waited for.
			if !m.stuck() || m.opt.Publish == nil {
				m.setStatus("送り出しの途中です。終わってから X で閉じられます")
				return nil, true
			}
			if ov.GH != nil && ov.GH.State == "MERGED" {
				what = "PR は merge されました"
			}
			p := m.opt.Publish
			m.ask(what+"。送れていない操作を捨てて、この変更を閉じます (y/N)", func() tea.Cmd {
				return m.write("閉じました", func(ctx context.Context) error {
					if err := p.Discard(ctx, me, id); err != nil {
						return err
					}
					return m.opt.Review.Close(ctx, me, id)
				}, nil)
			})
			return nil, true
		}
		m.ask(what+"。この変更を閉じます (y/N)", func() tea.Cmd {
			return m.write("閉じました", func(ctx context.Context) error {
				return m.opt.Review.Close(ctx, me, id)
			}, nil)
		})
		return nil, true
	}
	return nil, false
}

func (m *Model) gotFindLink(msg findLinkMsg) tea.Cmd {
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.status = ""
	c := msg.cand
	// The repository first: its names come from the store, which a sandbox can write
	// (design.md 2.5).
	text := termsafe.Visible(c.Repo) + " の PR #" + itoa(c.PR.Number) + "「" + termsafe.String(c.PR.Title) + "」(" + c.PR.Head + own(" → ") + c.PR.Base + ")"
	if c.PR.AuthorLogin != "" {
		text += " ・ 作った人 " + c.PR.AuthorLogin
	}
	sy := m.opt.Sync
	m.ask(text+" と結び、取り込みます (y/N)", func() tea.Cmd {
		return m.track(func() tea.Msg {
			res, err := sy.LinkPR(m.ctx, me, c)
			return syncMsg{id: string(c.ChangeID), res: res, err: err, manual: true}
		})
	})
	return nil
}

// startFromPR is N: the open pull requests to start from.
func (m *Model) startFromPR() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(own("PR を探しています…"))
	sy := m.opt.Sync
	return func() tea.Msg {
		prs, err := sy.StartCandidates(m.ctx, me)
		return candidatesMsg{prs: prs, err: err}
	}
}

func (m *Model) gotCandidates(msg candidatesMsg) tea.Cmd {
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.status = ""
	switch len(msg.prs) {
	case 0:
		m.setStatus("始められる PR がありません (あなたが作った、このリポジトリのブランチの、まだ結んでいない開いた PR)")
		return nil
	case 1:
		m.askStart(msg.prs[0])
		return nil
	}
	m.gh.init()
	m.gh.pick = &pickState{prs: msg.prs}
	return nil
}

func (m *Model) askStart(pr review.OpenPR) {
	sy := m.opt.Sync
	m.ask("PR #"+itoa(pr.Number)+"「"+termsafe.String(pr.Title)+"」("+pr.Head+own(" → ")+pr.Base+") のレビューを始めて取り込みます (y/N)", func() tea.Cmd {
		return m.track(func() tea.Msg {
			c, res, err := sy.StartFromPR(m.ctx, me, pr)
			return startedMsg{c: c, res: res, err: err}
		})
	})
}

func (m *Model) gotStarted(msg startedMsg) tea.Cmd {
	if msg.c.ID == "" {
		m.setErr(msg.err)
		return m.reload()
	}
	if msg.err != nil {
		m.setErr(msg.err) // started and linked; the sync failed
	} else {
		m.setStatus("PR #" + itoa(msg.c.PRNumber) + " から始めました")
	}
	return tea.Batch(m.loadBoard(), m.open(string(msg.c.ID)))
}

// startMine starts the review of the viewer's own pull request number (head into base),
// read again from GitHub by its head and base, in the screen gone into: it is started
// only when it is still open, the viewer's, linked to no change and its branch is here
// (app.Sync.StartMine, user:tui). expect is the registration's owner/name.
func (m *Model) startMine(number int, head, base, expect string) tea.Cmd {
	sy := m.opt.Sync
	if sy == nil {
		m.setErr(app.ErrNoTheirs)
		return nil
	}
	m.setStatus(tMineChecking.F(m.lang, number))
	in := app.StartMineInput{Number: number, Head: head, Base: base, Expect: expect}
	return m.track(func() tea.Msg {
		c, res, err := sy.StartMine(m.ctx, me, in)
		return mineStartedMsg{number: number, c: c, res: res, err: err}
	})
}

func (m *Model) gotMineStarted(msg mineStartedMsg) tea.Cmd {
	var ms *app.MineStartError
	var ex *app.ExistsError
	switch {
	case errors.As(msg.err, &ms) && ms.Reason == app.MineLinked && ms.ID != "":
		// Linked meanwhile: that change is opened.
		m.setStatus(tMineLinkedOpen.F(m.lang, msg.number))
		return tea.Batch(m.loadBoard(), m.open(ms.ID))
	case errors.As(msg.err, &ms):
		m.status, m.isErr = termsafe.String(ms.Localize(m.lang)), true
		return m.reload()
	case errors.As(msg.err, &ex):
		m.setStatus(tMineExists.F(m.lang, msg.number))
		return tea.Batch(m.loadBoard(), m.open(ex.ID))
	}
	return m.gotStarted(startedMsg{c: msg.c, res: msg.res, err: msg.err})
}

// pickKey handles N's choice.
func (m *Model) pickKey(s string) tea.Cmd {
	p := m.gh.pick
	switch s {
	case "j", "down":
		p.cursor = min(p.cursor+1, len(p.prs)-1)
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
	case "enter":
		m.gh.pick = nil
		m.askStart(p.prs[p.cursor])
	case "esc", "q":
		m.gh.pick = nil
		m.setStatus("やめました")
	}
	return nil
}

func (m *Model) renderPick() string {
	keys := "j/k 選ぶ  enter 始める  esc やめる"
	// The pull requests in a panel titled with what to do (#209).
	body := inPanel("始める PR を選んでください", max(m.width, 20), m.frameRoom(keys), true, func(w, room int) []string {
		// On a screen with room, a pull request takes 2 lines (#206): its number and title,
		// then dim its branches.
		tall := tallRows(room)
		var items itemLines
		for _, pr := range m.gh.pick.prs {
			if tall {
				items.add(cut("   #"+itoa(pr.Number)+"  "+termsafe.String(pr.Title), w), metaLine("     ", w, oneLine(pr.Head)+own(" → ")+oneLine(pr.Base)))
				continue
			}
			items.add(cut("   #"+itoa(pr.Number)+"  "+fit(termsafe.String(pr.Title), max(w/2, 20))+"  "+pr.Head+own(" → ")+pr.Base, w))
		}
		return items.view(&m.gh.pick.off, m.gh.pick.cursor, room, w)
	})
	return m.frame("PR から始める", body, keys)
}

// listGH is the pull request's part of a list row: "PR #12  変更の依頼  返事がまだ 2  CI ✗".
func listGH(it readmodel.BoardItem) string {
	s := "PR #" + itoa(it.PRNumber)
	g := it.GH
	if g == nil {
		return s
	}
	if g.LinkUnverified {
		return s + "  結び付きを確かめられません (B)"
	}
	if d := decisionWord(g.ReviewDecision); d != "" {
		s += "  " + d
	}
	if it.State == "published" {
		s += "  未対応 " + itoa(g.NeedsAgent)
		if g.Picked > 0 {
			s += "  送る " + itoa(g.Picked)
		}
	}
	if mark := ciMark(g.ChecksState); mark != "" {
		s += "  CI " + mark
	}
	return s
}
