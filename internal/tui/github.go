package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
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
	// noArt are the changes whose last sync by this TUI read no artifacts (the list's):
	// opening one syncs it again without the 60 seconds' wait. artDue is the change opened
	// while such a sync ran: it is synced once more when that one ends.
	noArt  map[string]bool
	artDue string

	head     *app.HeadRelation // the open change's heads
	headKey  string
	headBusy string
	headErr  string

	pick *pickState // N's choice of a pull request

	follow followState // what yugao aligns with GitHub by itself (auto_follow.go)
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
	headMsg     = late.Reply[keyTicket, headRead]
	headRead    struct {
		h   app.HeadRelation
		err error
	}
	candidatesMsg struct {
		err error
		late.Reply[lateSpot, []review.OpenPR]
	}
	// startedMsg is the end of a start from a pull request: the change started, to be opened
	// where it was asked for (openStarted), and what is said anywhere.
	startedMsg struct {
		number int  // the pull request linked
		made   bool // a review started, even with err (its sync failed)
		err    error
		late.Reply[startPlace, string]
	}
	// mineStartedMsg is the start from one of the viewer's own pull requests (the cross-repo
	// view's 自分の PR, openspec/changes/archive/2026-12-10-cross-organize design-read.md 8 章),
	// number as asked for; the change is the one there already when err says so.
	mineStartedMsg struct {
		number int
		made   bool
		err    error
		late.Reply[startPlace, string]
		// in is what was asked for, and place where: with Auto, the question of one not sure
		// comes there.
		in    app.StartMineInput
		place startPlace
	}
	// startPlace is where the user was when a start began.
	startPlace struct {
		change string
		stay   int
		top    view
		tab    tabKind // the tab of top when it is the review screen
	}
)

// startPlace is the place on show, for a start.
func (m *Model) startPlace() startPlace {
	at := startPlace{change: m.changeID, stay: m.stay, top: m.top()}
	if t, ok := at.top.(*tabsView); ok {
		at.tab = t.cur
	}
	return at
}

// openStarted opens the change a start gave where it was asked for; the user gone to
// another screen stays there (#347), and only the lists are read again. opened tells which.
func (m *Model) openStarted(r late.Reply[startPlace, string]) (cmd tea.Cmd, opened bool) {
	id, ok := r.Take(late.At(m.startPlace()))
	if !ok {
		return m.reload(), false
	}
	return tea.Batch(m.loadBoard(), m.open(id)), true
}

// startedOf is the end of a start asked for at at, of a pull request.
func startedOf(at startPlace, c review.Change, err error) startedMsg {
	return startedMsg{number: c.PRNumber, made: c.ID != "", err: err, Reply: late.Of(at, string(c.ID))}
}

func (g *ghState) init() {
	if g.syncing == nil {
		g.syncing, g.synced, g.fail, g.lastNew = map[string]bool{}, map[string]time.Time{}, map[string]syncFail{}, map[string]int{}
	}
	if g.noArt == nil {
		g.noArt = map[string]bool{}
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
	// The artifacts are read only with the sync of the change open (openspec/changes/archive/
	// 2026-12-25-pr-artifacts design.md 2 章): the list's syncs of every published change read none.
	opt.NoArtifacts = id != m.changeID
	m.gh.noArt[id] = opt.NoArtifacts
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
		// The list's sync of it read no artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md
		// 2 章): it is synced again now, whenever that was, or as soon as that sync ends.
		if m.gh.noArt[id] && id == m.changeID {
			switch {
			case now.Before(m.gh.paused):
				return nil
			case m.gh.syncing[id]:
				m.gh.artDue = id
				return nil
			}
			return m.syncWith(id, false, app.SyncOptions{Auto: true, Force: true})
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

func (syncTickMsg) apply(m *Model) tea.Cmd { return tea.Batch(m.dueSyncs(), m.syncTick()) }

func (msg syncMsg) apply(m *Model) tea.Cmd { return m.gotSync(msg) }

func (m *Model) gotSync(msg syncMsg) tea.Cmd {
	m.gh.init()
	delete(m.gh.syncing, msg.id)
	due := m.gh.artDue == msg.id
	if due {
		m.gh.artDue = ""
	}
	if msg.err != nil {
		delete(m.gh.follow.heads, msg.id)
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
	if !res.Skipped {
		m.followDueFor(msg.id, res.BaseMoved, true)
	}
	if msg.manual {
		switch {
		case res.Skipped:
			m.setStatus(tSyncJust.In(m.lang))
		case res.Closed:
			m.setStatus(tSyncMerged.In(m.lang))
		case res.BaseMoved != nil:
			m.setStatus(tGhSyncBaseMoved.F(m.lang, oneLine(res.BaseMoved.To)))
		default:
			s := tSyncDone.In(m.lang)
			if res.NewThreads+res.NewComments > 0 {
				s = tSyncNew.F(m.lang, res.NewThreads, res.NewComments)
			}
			for _, w := range res.Warnings {
				s += " " + gl().Rule + " " + termsafe.String(w)
			}
			m.setStatus(s)
		}
	} else if res.Closed {
		m.setStatus(tSyncMerged.In(m.lang))
	}
	m.gh.headKey = "" // GitHub's head may have moved
	var branch tea.Cmd
	switch {
	case m.branchWaits && m.sending:
		m.sendAgain = true // (that send may have looked before this sync)
	case m.branchWaits:
		branch = m.send()
	}
	if due && msg.id == m.changeID && m.gh.noArt[msg.id] && !res.Closed && !m.opt.Now().Before(m.gh.paused) {
		// The change was opened while the list's sync of it ran: its artifacts are read now.
		return tea.Batch(m.reload(), branch, m.syncWith(msg.id, false, app.SyncOptions{Auto: true, Force: true}))
	}
	if branch != nil {
		return tea.Batch(m.reload(), branch)
	}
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
		m.setStatus(tSyncNone.In(m.lang))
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
			m.banner = tSyncNewComments.N(m.lang, n-before, it.PRNumber, n-before, oneLine(it.Head))
		}
		m.gh.lastNew[it.ID] = n
	}
	m.gh.seen = true
}

// headWant is the key of the heads of the overview shown ("": none are read).
func (m *Model) headWant() string {
	ov := m.ov
	if m.opt.Sync == nil || ov == nil || ov.PR == nil {
		return ""
	}
	return ov.ID + ".." + ov.PR.GitHubHeadOID + ".." + ov.HeadOID
}

// loadHead works out the open change's heads (design.md 5.2 の head) when the heads read
// changed.
func (m *Model) loadHead(force bool) tea.Cmd {
	m.gh.init()
	key := m.headWant()
	if key == "" || (!force && key == m.gh.headKey) || key == m.gh.headBusy {
		return nil
	}
	m.gh.headBusy = key
	id, s := m.ov.ID, m.opt.Sync
	return func() tea.Msg {
		h, err := s.HeadRelation(m.ctx, id)
		return late.Of(keyTicket(key), headRead{h: h, err: err})
	}
}

// gotHead shows the heads read for the overview shown; those of another are read again.
func (m *Model) gotHead(msg headMsg) tea.Cmd {
	readEnded(&m.gh.headBusy, msg)
	key := m.headWant()
	read, ok := msg.Take(keySlot(key))
	if !ok {
		return m.loadHead(false)
	}
	m.gh.headKey = key
	if read.err != nil {
		m.gh.head, m.gh.headErr = nil, termsafe.ErrorText(read.err).String()
		return nil
	}
	m.gh.head, m.gh.headErr = &read.h, ""
	return nil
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

// ghListed are GitHub's threads the overview lists: the conversation of another person's
// pull request with nothing in it, made for the review's body (#41), is left out.
func (m *Model) ghListed() []readmodel.Thread {
	ths := m.ghThreads()
	if isTheirs(m.ov.BoardItem) {
		ths = slices.DeleteFunc(ths, emptyConversation)
	}
	return ths
}

// emptyConversation reports whether th is the conversation with no comment and no draft.
func emptyConversation(th readmodel.Thread) bool {
	return th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) && len(th.Comments) == 0 && th.ReplyDraft == nil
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

// selectable are the threads the overview lists (listsThreads) in the order j/k go through
// them.
func (m *Model) selectable() []readmodel.Thread {
	if !listsThreads(m.ov) {
		return nil
	}
	return append(m.ghListed(), m.localThreads()...)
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
		return tGhConversation.In(l)
	case th.Anchor == nil:
		p := oneLine(th.GitHub.Path)
		if i := strings.LastIndexByte(p, '/'); i >= 0 {
			p = p[i+1:]
		}
		if p == "" {
			return tGhFile.In(l)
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
		parts = append(parts, tGhGone.In(l))
	case g.Resolved:
		parts = append(parts, ghResolvedWord(l, g))
	case g.Theirs:
		// Another person's pull request: someone answered the viewer's thread
		// (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1), or the
		// viewer spoke last. By the marks of the comments' tab, so that a thread the viewer
		// has no part in has neither (openspec/changes/archive/2026-12-23-review-parity design.md 3.3).
		switch {
		case hasMark(th, review.StatusUnreplied):
			parts = append(parts, stThread.Render(tGhAnswered.In(l)))
		case hasMark(th, review.StatusWaiting):
			parts = append(parts, tGhWaitsThem.In(l))
		}
	case g.Awaiting:
		parts = append(parts, turnStyle(th).Render(tGhAwaiting.In(l)))
	}
	if g.NewPush {
		parts = append(parts, tGhNewPush.In(l))
	}
	if g.Outdated {
		parts = append(parts, "outdated")
	} else if g.ChangedLocally {
		parts = append(parts, tGhChangedHere.In(l))
	}
	return strings.Join(parts, tSep.In(l))
}

// turnStyle is the color of the words that a GitHub thread is not answered: the user's turn,
// none while an agent is awaited on it.
func turnStyle(th readmodel.Thread) lipgloss.Style {
	if th.AgentWorking || !th.AskedAt.IsZero() {
		return lipgloss.NewStyle()
	}
	return stThread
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

// ghThreadLine is one GitHub thread in the overview's list, in w cells. With no room for all
// its words, the plan and then what the agent does are told by their marks alone, then the
// comment's text gives way, and last the words are cut: the mark of a new one always stays.
func ghThreadLine(l i18n.Lang, th readmodel.Thread, w int) string {
	login, mark, who := "", ghMark(th), lipgloss.NewStyle()
	if len(th.Comments) > 0 {
		login, who = ghLogin(th.Comments[0]), writerStyle(th.Comments[0])
		if mark == gl().Other {
			mark = who.Render(mark)
		}
		if th.Comments[0].GitHub != nil && th.Comments[0].GitHub.AuthorType == "Bot" {
			login += " (bot)"
		}
	}
	line := "   " + mark + " " + fit(ghWhere(l, th), 16) + " " + who.Render(fit(login, 12)) + " "
	text, isNew := max(w-84, 12), ""
	if ghNew(th) {
		isNew = stNew.Render(tGhNewMark.In(l))
	}
	join := func(words ...string) string {
		return strings.Join(slices.DeleteFunc(words, func(s string) bool { return s == "" }), tSep.In(l))
	}
	resp, plan, talk, state := ghResponseWords(l, th), ghPlanWord(l, th), ghTalkWord(l, th), ghStateWord(l, th)
	planMark, talkMark := "", ""
	if plan != "" {
		planMark = "✓"
		if th.Plan.State == "waiting" {
			planMark = stProposal.Render(gl().Agent)
		}
	}
	if talk != "" {
		talkMark = gl().Waiting
	}
	room := w - cellWidth(line) - cellWidth(isNew) - 2 // (the two spaces before the words)
	words := join(resp, plan, talk, state)
	for _, shorter := range []string{join(planMark, resp, talk, state), join(strings.TrimSpace(planMark+" "+talkMark), resp, state)} {
		if cellWidth(words) <= room-text {
			break
		}
		words = shorter
	}
	text = max(min(text, room-cellWidth(words)), min(text, 4))
	out := line + fit(firstLine(th), text) + " "
	if words != "" {
		out += " " + cut(words, room-text)
	}
	return out + isNew
}

// ghPlanWord is a GitHub thread's plan in the overview's list (openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 4.3): waiting for the user, accepted, or "".
func ghPlanWord(l i18n.Lang, th readmodel.Thread) string {
	switch {
	case th.Plan == nil:
		return ""
	case th.Plan.State == "waiting":
		return stProposal.Render(tCardPlan.In(l))
	}
	return tGhPlanAccepted.In(l)
}

// ghTalkWord is what the agent does on a GitHub thread: it took a request that names it, or
// the user's last word on it is not answered ("" neither).
func ghTalkWord(l i18n.Lang, th readmodel.Thread) string {
	switch {
	case th.AgentWorking:
		return tGhAgentWorking.F(l, gl().Waiting)
	case !th.AskedAt.IsZero():
		return tGhAwaitsAgent.F(l, gl().Waiting)
	}
	return ""
}

// ghResponseWords is what is done about a GitHub thread: its reply draft, whether it is
// sent and resolved, or that it waits for the agent or is held back.
func ghResponseWords(l i18n.Lang, th readmodel.Thread) string {
	var parts []string
	if th.Stacked() != nil {
		// openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章.
		parts = append(parts, tGhStacked.In(l))
	}
	if th.Lost() != nil {
		parts = append(parts, tGhLost.In(l))
	}
	if r := th.Draft(); r != nil {
		s := tGhYourDraft.F(l, gl().New)
		if r.AuthorKind == "agent" {
			s = tGhAgentDraft.F(l, gl().Agent)
		}
		s = draftStyle(r).Render(s)
		if r.Picked {
			s += tGhToSend.In(l)
		}
		parts = append(parts, s)
	}
	if g := th.GitHub; g != nil && g.ResolveOnSend {
		parts = append(parts, tGhResolveToo.In(l))
	}
	if n := len(th.FixCommits); n > 0 {
		parts = append(parts, tGhFixes.F(l, n))
	}
	if len(parts) == 0 {
		if g := th.GitHub; g != nil && g.Theirs {
			// Another person's pull request: whose turn it is is told by ghStateWord. Only
			// the user's own choice of not handing it is told (every thread of the viewer's
			// alone is kept from the agent by itself).
			if g.Hold == string(review.HoldHold) && ghUserKind(th) == ghHeld {
				return ghUserWord(l, ghHeld)
			}
			return ""
		}
		switch k := ghUserKind(th); k {
		case ghNeedsAgent:
			return turnStyle(th).Render(ghUserWord(l, k))
		case ghHeld, ghAddressed:
			return ghUserWord(l, k)
		}
	}
	return strings.Join(parts, tSep.In(l))
}

// prStateWord is the pull request's state in words.
func prStateWord(l i18n.Lang, pr *readmodel.PRState) string {
	s := ""
	switch pr.State {
	case "OPEN":
		s = tGhOpen.In(l)
	case "CLOSED":
		s = tPRClosed.In(l)
	case "MERGED":
		s = tPRMerged.In(l)
	default:
		s = pr.State
	}
	if pr.IsDraft {
		s += " (draft)"
	}
	if d := decisionWord(l, pr.ReviewDecision); d != "" {
		s += tSep.In(l) + d
	}
	return s
}

func decisionWord(l i18n.Lang, d string) string {
	switch d {
	case "CHANGES_REQUESTED":
		return tDecChanges.In(l)
	case "APPROVED":
		return tDecApproved.In(l)
	case "REVIEW_REQUIRED":
		return tDecRequired.In(l)
	}
	return ""
}

func reviewWord(l i18n.Lang, state string) string {
	switch state {
	case "APPROVED":
		return tRevApproved.In(l)
	case "CHANGES_REQUESTED":
		return tDecChanges.In(l)
	case "COMMENTED":
		return tRevCommented.In(l)
	case "DISMISSED":
		return tRevDismissed.In(l)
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

// ciWords is the head's checks in words, with how many succeeded when that is known.
func ciWords(l i18n.Lang, c readmodel.PRChecks) string {
	too := ""
	if c.Passed > 0 {
		too = tCIPassedToo.F(l, c.Passed)
	}
	switch c.State {
	case "SUCCESS":
		if c.Passed > 0 {
			return tCISuccess.In(l) + tCIPassedN.F(l, c.Passed)
		}
		return tCISuccess.In(l)
	case "FAILURE", "ERROR":
		s := tCIFailed.F(l, len(c.Failing))
		if len(c.Failing) > 0 {
			var names []string
			for _, n := range c.Failing {
				names = append(names, oneLine(n))
			}
			if len(names) > 3 {
				names = append(names[:3:3], own("…"))
			}
			s += ": " + strings.Join(names, tCIListSep.In(l))
		}
		return s + too
	case "PENDING", "EXPECTED":
		return tCIRunning.In(l) + too
	case "":
		return tCINone.In(l)
	}
	return c.State
}

// headWords is the head line (design.md 5.2) and, when GitHub has commits that are not
// here, what to do.
func (m *Model) headWords() (string, string) {
	h, l := m.gh.head, m.lang
	if m.gh.headErr != "" {
		return tHeadErr.F(l, m.gh.headErr), ""
	}
	if h == nil || !h.Known {
		return "", ""
	}
	s := tHeadBoth.F(l, shortOID(h.GitHubOID), shortOID(h.LocalOID))
	// Where to run git: the work tree with the branch (checked to point back), else the
	// branch's name.
	where := tHeadWhere.F(l, oneLine(m.ov.Head))
	if h.Worktree != "" {
		where = termsafe.Visible(h.Worktree)
	}
	// Why the branch was not brought to GitHub's by itself (follow_head.go), and git's own
	// command for one that diverged. (With nothing more to say than F, the words below.)
	if x, ok := m.headStays(); ok && x.Stay != app.StayLook {
		if x.Stay == app.StayDiverged {
			return tHeadSplit.F(l, s), headStayWords(l, x) + "\n" + tHeadSplitTodo.F(l, where)
		}
		return tHeadAhead.F(l, s), headStayWords(l, x)
	}
	switch {
	case h.Same():
		return tHeadSame.F(l, s), ""
	case h.GitHubOnly() && h.Ahead > 0:
		return tHeadSplit.F(l, s), tHeadSplitTodo.F(l, where)
	case h.GitHubOnly():
		// The count is known only when GitHub's head is already here; otherwise the
		// fast-forward's screen lists the commits.
		if m.opt.FastForward != nil {
			// When F cannot fast-forward, its screen says why and what to do by hand
			// (design.md 5.2).
			if h.BehindUnknown {
				return tHeadAhead.F(l, s), tHeadBehindFU.In(l)
			}
			return tHeadAhead.F(l, s), tHeadBehindF.N(l, h.Behind, h.Behind)
		}
		if h.BehindUnknown {
			return tHeadAhead.F(l, s), tHeadBehindPullU.F(l, where)
		}
		return tHeadAhead.F(l, s), tHeadBehindPull.N(l, h.Behind, h.Behind, where)
	}
	return tHeadUnpushed.N(l, h.Ahead, s, h.Ahead), ""
}

// ghLines are the published overview's GitHub part: the pull request's state, CI, the
// reviewers, the head, what was sent last and whether it can be merged (its thread lists are ghThreadLines).
func (m *Model) ghLines(w int) []string {
	ov, l := m.ov, m.lang
	var body []string
	now := m.opt.Now()
	m.gh.init()
	title := "GitHub"
	if ov.PR != nil && !ov.PR.SyncedAt.IsZero() {
		title += tGhSynced.F(l, gl().Rule, ago(l, now, ov.PR.SyncedAt))
	}
	if m.gh.syncing[ov.ID] {
		title += tGhSyncing.F(l, gl().Rule, gl().Ellipsis)
	}
	body = append(body, rule(title, w))
	if line := m.paste[ov.ID]; line != "" {
		body = append(body, stWarn.Render(cut(tGhPaste.In(l), w)))
		body = append(body, wrap(line, "     ", w)...)
	}
	if ov.GH != nil && ov.GH.LinkUnverified {
		body = append(body, stWarn.Render(cut(tGhUnverified.In(l), w)))
	}
	if bm := ov.BaseMoved; bm != nil {
		body = append(body, stWarn.Render(cut(tGhBaseMoved.F(l, oneLine(bm.To), oneLine(bm.From)), w)))
		body = append(body, wrap(tGhBaseMovedHow.In(l), "     ", w)...)
	}
	if f, ok := m.gh.fail[ov.ID]; ok {
		s := tGhSyncFail.F(l, f.text)
		if ov.PR != nil && !ov.PR.SyncedAt.IsZero() {
			s = tGhSyncFailLast.F(l, ago(l, now, ov.PR.SyncedAt), f.text)
		}
		body = append(body, stErr.Render(cut(s, w)))
	}
	if ov.PR == nil {
		body = append(append(body, tGhNotYet.In(l)), m.sentLines(w)...)
		body = append(body, m.ghLocalLines(w)...)
	} else {
		pr := ov.PR
		state := tGhState.F(l, prStateWord(l, pr))
		for _, r := range pr.Reviewers {
			if r.State != "" {
				state += tGhReviewer.F(l, reviewWord(l, r.State), oneLine(r.Login))
			} else if r.Requested {
				state += tGhRequested.F(l, oneLine(r.Login))
			}
		}
		body = append(append(body, cut(state, w)), withdrawnLines(l, pr, w)...)
		body = append(body, cut("   CI       "+ciWords(l, pr.Checks), w))
		body = append(body, m.artifactsLine(w)...)
		if hl, todo := m.headWords(); hl != "" {
			body = append(body, cut("   head     "+hl, w))
			if todo != "" {
				for _, t := range strings.Split(todo, "\n") {
					body = append(body, stWarn.Render(cut("   "+t, w)))
				}
			}
		}
		body = append(append(body, m.sentLines(w)...), m.mergeLines(w)...)
		body = append(body, m.ghLocalLines(w)...)
		if !pr.Complete {
			body = append(body, stWarn.Render(cut(tGhPartial.In(l), w)))
		}
		if m.prClosed() {
			body = append(body, stWarn.Render(cut(tGhClosedX.In(l), w)))
		}
	}
	return body
}

// ghLocalLines are how many of one's own change's local threads are resolved or not, which
// stay off its pull request (local-canvas design-publish.md 2 章), counted as the screen to
// publish counted them: none without local threads.
func (m *Model) ghLocalLines(w int) []string {
	if isTheirs(m.ov.BoardItem) {
		return nil
	}
	l := m.lang
	unresolved, resolved := 0, 0
	for _, th := range m.localThreads() {
		if th.State == string(review.ThreadResolved) {
			resolved++
		} else {
			unresolved++
		}
	}
	var parts []string
	switch {
	case unresolved > 0:
		parts = append(parts, tGhLocalOpen.F(l, unresolved))
		if resolved > 0 {
			parts = append(parts, tGhLocalResolved.F(l, resolved))
		}
	case resolved > 0:
		parts = append(parts, tGhLocalOnlyDone.F(l, resolved))
	default:
		return nil
	}
	head := tGhLocal.In(l)
	var out []string
	pad := strings.Repeat(" ", cellWidth(head))
	for _, s := range joinWrapped(parts, tSep.In(l), max(w-cellWidth(head), 1)) {
		out = append(out, wrap(s, pad, w)...)
	}
	out[0] = head + strings.TrimPrefix(out[0], pad)
	return out
}

// publishSent reports whether the last thing sent of one's own published change is the
// approval that made its pull request, all of it done.
func (m *Model) publishSent() bool {
	ov := m.ov
	if ov == nil || ov.State != string(review.StatePublished) || isTheirs(ov.BoardItem) || len(ov.Outbox) == 0 {
		return false
	}
	for _, o := range ov.Outbox {
		if o.Approval != string(outbox.ApprovalPublish) && o.Approval != string(outbox.ApprovalPublishStack) || o.State != string(outbox.Done) {
			return false
		}
	}
	return true
}

// nextLines are what happens next once the pull request is made (local-canvas
// design-publish.md 2 章): while it is open, nothing came of it from GitHub and nothing
// else was sent.
func (m *Model) nextLines(w int) []string {
	if !m.publishSent() || m.prClosed() || len(m.ghThreads()) > 0 {
		return nil
	}
	if pr := m.ov.PR; pr != nil && (pr.State == "CLOSED" || pr.State == "MERGED") {
		return nil
	}
	out := []string{rule(tNextRule.In(m.lang), w)}
	for _, t := range []i18n.Text{tNextDash, tNextComment, tNextReply} {
		out = append(out, wrap(t.In(m.lang), "   ", w)...)
	}
	return out
}

// ghThreadsTitle is the heading of the overview's list of GitHub's threads gh, with how many
// there are of each state: on another person's pull request, the states the viewer sees
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.3).
func (m *Model) ghThreadsTitle(gh []readmodel.Thread) string {
	needs, picked, addressed, held, newN, resolved := 0, 0, 0, 0, 0, 0
	answered, waiting := 0, 0
	for _, th := range gh {
		if hasMark(th, review.StatusUnreplied) {
			answered++
		}
		if hasMark(th, review.StatusWaiting) {
			waiting++
		}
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
	if isTheirs(m.ov.BoardItem) {
		return tGhTheirsRule.F(m.lang, answered, waiting, newN, resolved)
	}
	return tGhThreadsRule.F(m.lang, needs, picked, addressed, held, newN, resolved)
}

// ghThreadLines are the overview's two thread lists (listsThreads), GitHub's and the local
// ones, o's selected thread marked: selLine is its line in what is returned, rowAt every
// row's. On another person's pull request overviewView.lines marks it, once it knows
// whether the row is on the screen.
func (m *Model) ghThreadLines(o *overviewView, w int) []string {
	var body []string
	o.selLine, o.rowAt = -1, nil
	theirs := isTheirs(m.ov.BoardItem)
	gh := m.ghListed()
	stripe := false // every second row of a list is on the other ground (rowlist.go)
	row := func(line string) {
		sel := len(o.rowAt) == o.sel
		if sel {
			o.selLine = len(body)
		}
		switch {
		case sel && !theirs:
			line = selLine(line, w, true)
		case stripe:
			line = th().onStripe(line, w)
		}
		stripe = !stripe
		o.rowAt = append(o.rowAt, len(body))
		body = append(body, line)
	}
	body = append(body, rule(m.stackThreadsTitle(m.ghThreadsTitle(gh)), w))
	for _, th := range gh {
		row(cut(ghThreadLine(m.lang, th, w), w))
	}
	if len(gh) == 0 {
		body = append(body, stDim.Render(tPubNone.In(m.lang)))
	}
	local := m.localThreads()
	unresolved := 0
	for _, th := range local {
		if th.State == "open" && !onlyDrafts(th) {
			unresolved++
		}
	}
	body = append(body, rule(tGhLocalRule.F(m.lang, unresolved), w))
	stripe = false
	place := 14 // (wider for the lines of the body: their numbers are at the end)
	for _, th := range local {
		if th.About != nil {
			place = max(place, min(cellWidth(where(m.lang, th)), 24))
		}
	}
	for _, th := range local {
		row(cut("   "+threadStyle(th).Render(threadMark(th))+" "+short(th.ID)+" "+fit(where(m.lang, th), place)+" "+fit(firstLine(th), 16)+" "+
			paint(threadStyle(th), threadState(m.lang, th)), w))
	}
	if len(local) == 0 {
		body = append(body, stDim.Render(tPubNone.In(m.lang)))
	}
	followed, more := m.followLines(w)
	body = append(body, followed...)
	if more != "" {
		stripe = false
		row(cut(more, w))
	}
	return body
}

// ghOverviewKey handles the keys of the pull request's side in the overview o. ok is false
// for a key it does not take.
func (m *Model) ghOverviewKey(o *overviewView, s string) (tea.Cmd, bool) {
	ov := m.ov
	published := ov.State == "published"
	theirs := isTheirs(ov.BoardItem) && listsThreads(ov) // (closed, it lists none)
	switch s {
	case "j", "down", "k", "up":
		n := m.overviewRows()
		down := s == "j" || s == "down"
		if theirs {
			return nil, o.pickSeen(down, n)
		}
		// Past the last row (or before the first), the keys scroll the overview.
		if n == 0 || (down && o.sel >= n-1) || (!down && o.sel == 0) {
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
		if _, more := m.followRows(); more && o.sel == len(rows) && (!theirs || o.selOn) {
			m.gh.follow.showAll = !m.gh.follow.showAll
			o.selMoved = true
			return nil, true
		}
		if o.sel >= len(rows) || theirs && !o.selOn {
			return nil, listsThreads(ov)
		}
		return m.openThread(rows[o.sel].ID), true
	case "n":
		rows := m.selectable()
		if o.sel >= len(rows) || !rows[o.sel].IsGitHub() || theirs && !o.selOn {
			return nil, false
		}
		th := rows[o.sel]
		id, next := th.ID, review.Hold(th.GitHub.Hold).Next()
		return m.write(tGhHandWhether.F(m.lang, holdWord(m.lang, &readmodel.ThreadGitHub{Hold: string(next)})), func(ctx context.Context) error {
			_, err := m.opt.Review.SetHold(ctx, me, id, next)
			return err
		}, nil), true
	case "c":
		// Before the pull request: its title and body to be, to write on (body-threads
		// design-screens.md 3 章). After it, the line to paste.
		if beforePR(ov) {
			if line := m.paste[ov.ID]; line != "" {
				// There is no terminal to paste it in (nudge.go): once copied, c writes again.
				delete(m.paste, ov.ID)
				m.setStatus(tGhCopied.In(m.lang))
				return tea.SetClipboard(line), true
			}
			m.openBody("")
			return nil, true
		}
		line := m.paste[ov.ID]
		if line == "" {
			if published && !isTheirs(ov.BoardItem) && !m.prClosed() {
				m.setStatus(tBodyFromE.In(m.lang))
				return nil, true
			}
			return nil, false
		}
		m.setStatus(tGhCopied.In(m.lang))
		return tea.SetClipboard(line), true
	case "b":
		return m.baseKey(), true // (restack.go: the base to align, or the layers to stack again)
	case "B":
		return m.linkKey(), true // (link_pick.go)
	case "X":
		if !published {
			return nil, false
		}
		// A link that does not check out is not synced, so its pull request's state is never
		// known: such a change (one merged before migration 3, say) is closed by the user
		// (#16).
		// One whose base GitHub changed is closed with its pull request open: nothing can be
		// sent for it, and the way out is to start again on the new base (#367,
		// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章).
		unverified := ov.GH != nil && ov.GH.LinkUnverified
		moved := ov.BaseMoved != nil
		if !m.prClosed() && !unverified && !moved {
			m.setStatus(tGhCloseOnly.In(m.lang))
			return nil, true
		}
		id, l := ov.ID, m.lang
		what := tGhClosedWhat.In(l)
		switch {
		case m.prClosed():
		case unverified:
			what = tGhUnknownWhat.In(l)
		case moved:
			what = tGhBaseMovedWhat.In(l)
		}
		if n, _ := m.artifactsStuck(); n > 0 {
			// (An artifact on its way is waited for as the rest; one held or failed does not
			// keep the change open, and stays as a record: pr-artifacts design-write.md 4 章.)
			m.setStatus(tGhSendingX.In(l))
			return nil, true
		}
		if m.unfinishedOutbox() {
			// What was approved can no longer reach the pull request: it is put aside first
			// (#16). One being sent is waited for.
			if !m.stuck() || m.opt.Publish == nil {
				m.setStatus(tGhSendingX.In(l))
				return nil, true
			}
			if ov.GH != nil && ov.GH.State == "MERGED" {
				what = tGhMergedWhat.In(l)
			}
			p := m.opt.Publish
			m.ask(tGhCloseDiscard.F(l, what), func() tea.Cmd {
				return m.write(tGhClosed.In(l), func(ctx context.Context) error {
					if err := p.Discard(ctx, me, id); err != nil {
						return err
					}
					return m.opt.Review.Close(ctx, me, id)
				}, nil)
			})
			return nil, true
		}
		m.ask(tGhCloseAsk.F(l, what), func() tea.Cmd {
			return m.write(tGhClosed.In(l), func(ctx context.Context) error {
				return m.opt.Review.Close(ctx, me, id)
			}, nil)
		})
		return nil, true
	}
	return nil, false
}

// startFromPR is N: the open pull requests to start from.
func (m *Model) startFromPR() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	m.setStatus(tGhSearching.In(m.lang))
	sy, at := m.opt.Sync, m.spot()
	return func() tea.Msg {
		prs, err := sy.StartCandidates(m.ctx, me)
		return candidatesMsg{err: err, Reply: late.Of(at, prs)}
	}
}

func (msg candidatesMsg) apply(m *Model) tea.Cmd {
	return askRead(m, msg.err, msg.Reply, m.gotCandidates)
}

func (m *Model) gotCandidates(prs []review.OpenPR) tea.Cmd {
	m.status = ""
	switch len(prs) {
	case 0:
		m.setStatus(tGhNoCandidates.In(m.lang))
		return nil
	case 1:
		m.askStart(prs[0])
		return nil
	}
	m.gh.init()
	m.gh.pick = &pickState{prs: prs}
	return nil
}

func (m *Model) askStart(pr review.OpenPR) {
	sy := m.opt.Sync
	m.ask(tGhStartAsk.F(m.lang, pr.Number, termsafe.String(pr.Title), pr.Head, pr.Base), func() tea.Cmd {
		at := m.startPlace()
		return m.track(func() tea.Msg {
			c, _, err := sy.StartFromPR(m.ctx, me, pr)
			return startedOf(at, c, err)
		})
	})
}

func (msg startedMsg) apply(m *Model) tea.Cmd { return m.gotStarted(msg) }

func (m *Model) gotStarted(msg startedMsg) tea.Cmd {
	if !msg.made {
		m.setErr(msg.err)
		return m.reload()
	}
	cmd, opened := m.openStarted(msg.Reply)
	said := tGhStarted.F(m.lang, msg.number)
	switch {
	case msg.err == nil:
		m.setStatus(said)
	case opened:
		m.setErr(msg.err) // started and linked; the sync failed
	default:
		m.setErr(msg.err)
		m.status = tPubNoteJoin.F(m.lang, said, m.status)
	}
	return cmd
}

// startMine starts the review of the viewer's own pull request number (head into base),
// read again from GitHub by its head and base, in the screen gone into: it is started
// only when it is still open, the viewer's, linked to no change and its branch is here
// (app.Sync.StartMine, user:tui). expect is the registration's owner/name. With Auto the
// user was not asked: mineStartedMsg asks when it is not sure to be the branch's.
func (m *Model) startMine(in app.StartMineInput) tea.Cmd {
	sy := m.opt.Sync
	if sy == nil {
		m.setErr(app.ErrNoTheirs)
		return nil
	}
	m.setStatus(tMineChecking.F(m.lang, in.Number))
	at := m.startPlace()
	return m.track(func() tea.Msg {
		c, _, err := sy.StartMine(m.ctx, me, in)
		var miss *app.AutoLinkMissError
		if in.Auto && errors.As(err, &miss) && slices.Contains(miss.Misses, review.MissLinkedElsewhere) {
			// A change has it: which one is said without the question.
			in.Auto = false
			c, _, err = sy.StartMine(m.ctx, me, in)
		}
		s := startedOf(at, c, err)
		msg := mineStartedMsg{number: in.Number, made: s.made, err: s.err, Reply: s.Reply, in: in, place: at}
		var ms *app.MineStartError
		var ex *app.ExistsError
		switch {
		case errors.As(err, &ms) && ms.Reason == app.MineLinked && ms.ID != "":
			msg.Reply = late.Of(at, ms.ID)
		case errors.As(err, &ex):
			msg.Reply = late.Of(at, ex.ID)
		}
		return msg
	})
}

func (msg mineStartedMsg) apply(m *Model) tea.Cmd {
	var ms *app.MineStartError
	var ex *app.ExistsError
	var miss *app.AutoLinkMissError
	switch {
	case msg.in.Auto && errors.As(msg.err, &miss):
		if m.startPlace() != msg.place {
			m.setErr(msg.err)
			return nil
		}
		in := msg.in
		in.Auto = false
		m.status = ""
		return m.askLate(func() tea.Cmd {
			m.ask(tMineAutoAsk.F(m.lang, in.Number, missWords(m.lang, miss.Misses)), func() tea.Cmd { return m.startMine(in) })
			return nil
		})
	case errors.As(msg.err, &ms) && ms.Reason == app.MineLinked && ms.ID != "":
		// Linked meanwhile: that change is opened.
		m.setStatus(tMineLinkedOpen.F(m.lang, msg.number))
		cmd, _ := m.openStarted(msg.Reply)
		return cmd
	case errors.As(msg.err, &ms):
		m.status, m.isErr = termsafe.String(ms.Localize(m.lang)), true
		return m.reload()
	case errors.As(msg.err, &ex):
		m.setStatus(tMineExists.F(m.lang, msg.number))
		cmd, _ := m.openStarted(msg.Reply)
		return cmd
	}
	return m.gotStarted(startedMsg{number: msg.number, made: msg.made, err: msg.err, Reply: msg.Reply})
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
		m.setStatus(tCancelled.In(m.lang))
	}
	return nil
}

func (m *Model) renderPick() string {
	keys := tGhPickKeys.In(m.lang)
	// The pull requests in a panel titled with what to do (#209).
	body := inPanel(tGhPickTitle.In(m.lang), max(m.width, 20), m.frameRoom(keys), true, func(w, room int) []string {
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
	return m.frame(tGhPickFrame.In(m.lang), body, keys)
}

// listGH is the pull request's part of a list row: "PR #12  変更の依頼  返事がまだ 2  CI ✗".
func listGH(l i18n.Lang, it readmodel.BoardItem) string {
	s := "PR #" + itoa(it.PRNumber)
	g := it.GH
	if g == nil {
		return s
	}
	if g.LinkUnverified {
		return s + tGhListUnverified.In(l)
	}
	if it.BaseMoved != nil {
		s += "  " + tGhListBaseMoved.In(l)
	}
	if d := decisionWord(l, g.ReviewDecision); d != "" {
		s += "  " + d
	}
	if it.State == "published" {
		s += tGhListNeeds.F(l, g.NeedsAgent)
		if g.Picked > 0 {
			s += tGhListPicked.F(l, g.Picked)
		}
	}
	if mark := ciMark(g.ChecksState); mark != "" {
		s += "  CI " + mark
	}
	return s
}
