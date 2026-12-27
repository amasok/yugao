package tui

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A place to open given to the running TUI through its socket (Issue #217,
// openspec/changes/archive/2026-12-18-tui-open design-tui.md 1・2・4・5 章). internal/tuiopen's server calls
// Remote (its Desk) on its own goroutines; Remote hands the place to the view's loop by a
// channel, and the view decides whether to go there or only to keep it (held).

// The waits of design-tui.md 1・5 章.
const (
	remoteAnswer = 1500 * time.Millisecond // Deliver waits this long for the view, then queued
	remoteLate   = 1500 * time.Millisecond // a place reaching Update later than this is held
	remoteBusy   = 2 * time.Second         // a key this recent: held
	remoteAgain  = time.Second             // gone to a place this recently: held
	remoteSettle = 400 * time.Millisecond  // after going: keys and clicks dropped
	remoteKeep   = 10 * time.Minute        // a place kept is dropped after this
	remoteQuiet  = 400 * time.Millisecond  // the y/N's first keys are dropped
	remoteWaitY  = time.Second             // a confirmation or y/N from outside takes no y
	remoteByMax  = 16                      // the agent's name said
)

// The answers of the view (tuiopen's marks: tui imports nothing of it).
const (
	remoteOpened        = "opened"
	remoteHeld          = "held"
	remoteQueued        = "queued"
	remoteBadRequest    = "bad request"
	remoteBadTarget     = "bad target"
	remoteOtherRepo     = "other repo"
	remoteNotRegistered = "not registered"
	remoteBadTab        = "bad tab"
)

// Why a place was only kept (tuiopen's Why words; openspec/changes/archive/2026-12-23-open-approval-move
// design.md 2.1), in the order they are looked at. An agent's place has none.
const (
	remoteWhyApproval   = "approval"
	remoteWhyUnfinished = "unfinished"
	remoteWhyBusy       = "busy"
	remoteWhyKey        = "recent_key"
	remoteWhyMoved      = "just_moved"
)

// remoteTabAgent is the one tab a place may be opened on (agent-watch design-status.md 12 章).
const remoteTabAgent = "agent"

var (
	tRemoteMark      = i18n.New("↪ 開く先が届きました (ctrl+o)", "↪ a place to open arrived (ctrl+o)")
	tRemoteMarkAgent = i18n.New("↪ 開く先が届きました (agent) (ctrl+o)", "↪ a place to open arrived (agent) (ctrl+o)")
	tRemoteMarkInput = i18n.New("↪ 開く先が届きました (入力欄を閉じてから ctrl+o)",
		"↪ a place to open arrived (close the input, then ctrl+o)")
	tRemoteAsk         = i18n.New("開く先が届いています: %s へ移りますか (y/N)", "a place to open arrived: go to %s? (y/N)")
	tRemoteAskApproval = i18n.New("開く先が届いています: %s の承認の確認画面へ移りますか (y/N)",
		"a place to open arrived: open the approval screen of %s? (y/N)")
	tRemoteCloseFirst = i18n.New("書きかけを閉じてから ctrl+o で移ります", "close what you are writing, then press ctrl+o")
	tRemoteOpenedBy   = i18n.New("%s から: %s", "from %s: %s")
	tRemoteOtherRepo  = i18n.New("%s はこの TUI のリポジトリではありません", "%s is not the repository of this TUI")
	tConfirmWait      = i18n.New("1 秒待ってから y で承認してください", "wait a second, then press y to approve")

	tRemoteOpened   = i18n.New("外から開きました: %s", "opened from outside: %s")
	tRemoteNoSocket = i18n.New("外から開く口を作れません: %s", "cannot make the socket to open places from outside: %s")
	tRemoteRemade   = i18n.New("外から開く口 (レーン %s) が置き換えられていたので作り直しました",
		"the socket to open places (lane %s) had been replaced; it was made again")
	tRemoteGaveUp = i18n.New("外から開く口 (レーン %s) を作れないので、レーンを手放しました。開き直してください",
		"cannot make the socket to open places (lane %s); the lane was let go. Start yugao tui again")
	// Section 4 given from outside (approval-lane design-ui.md 2.1).
	tRemoteApprovals     = i18n.New("承認待ち", "the approvals")
	tRemoteApprovalsLane = i18n.New("承認待ち (%s)", "the approvals (%s)")
)

// RemoteNoSocket is said on top of the view when its socket could not be made (a TUI with
// no name runs on without it): why, already safe.
func RemoteNoSocket(l i18n.Lang, why string) string { return tRemoteNoSocket.F(l, why) }

// Remote is the TUI's side of its socket (CrossOptions.Remote): tuiopen.Serve's Desk.
type Remote struct {
	ch    chan remoteMsg
	notes chan remoteNoteMsg
	wait  time.Duration
	// quits are the requests to close (remote_quit.go), handed over only when the view waits;
	// ending is closed once it decided to.
	quits   chan quitMsg
	ending  chan struct{}
	endOnce sync.Once

	mu     sync.Mutex // the replacing of what waits in ch; and the fields below
	inside bool
	scope  string
	last   time.Time
	trees  map[string]int // the work trees open, by their real path (OpenTree)
	// activity is what the TUI was doing after the last message (remote_activity.go; "" none
	// yet).
	activity string
	// autoMig: the view migrates the stores on opening (cross_automig.go): busy, but a
	// request to close is handed to it, as ctrl+c is taken.
	autoMig bool
}

// OpenTree notes that the TUI has the work tree of the real path top open till the
// function it answers is called (once; again does nothing): what another process asks
// before it removes a merged worktree (#258, pr-followup design-merge.md 3.8). A nil
// Remote notes nothing.
func (r *Remote) OpenTree(top string) (closed func()) {
	if r == nil || top == "" {
		return func() {}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.trees == nil {
		r.trees = map[string]int{}
	}
	r.trees[top]++
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.trees[top]--; r.trees[top] <= 0 {
			delete(r.trees, top)
		}
	})
}

// Where are the work trees the TUI has open (tuiopen's where).
func (r *Remote) Where() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(maps.Keys(r.trees))
}

// NewRemote makes the TUI's side of its socket.
func NewRemote() *Remote {
	return &Remote{ch: make(chan remoteMsg, 1), notes: make(chan remoteNoteMsg, 4), wait: remoteAnswer,
		quits: make(chan quitMsg), ending: make(chan struct{})}
}

// RemotePlace is a place given through the socket (tuiopen's Place, which cmd/yugao hands
// over: tui imports nothing of tuiopen): a target (with Approval, its approval's screen),
// or section 4 (Approvals) narrowed to ApprovalsLane when it is not "" (approval-lane
// design-ui.md 2.1). Tab is the tab the target is opened on ("" its overview, or agent:
// agent-watch design-status.md 12.3). The view checks its forms again.
type RemotePlace struct {
	Target        string
	Approval      bool
	Approvals     bool
	ApprovalsLane string
	Tab           string
}

// remoteMsg is a place given to the view, received at at; the view answers on reply.
type remoteMsg struct {
	target   string
	approval bool
	// approvals: section 4 (no target), narrowed to approvalsLane when it is not "".
	approvals     bool
	approvalsLane string
	tab           string // "" or agent
	from          string
	at            time.Time
	reply         chan remoteReply
}

// remoteReply is the view's answer: what it did (why it only kept the place, one of the
// remoteWhy words), or why it refused.
type remoteReply struct{ state, why, refusal string }

// remoteNoteMsg says that the lane's socket was made again, or that the lane was let go.
type remoteNoteMsg struct {
	lane   string
	gaveUp bool
}

// Deliver hands the place to the view and waits for what it did, remoteAnswer at most
// (then queued: the view keeps it when it comes). A place not yet taken by the view is
// replaced: only the last given reaches it. why is why a place was held ("" an agent's).
func (r *Remote) Deliver(p RemotePlace, from string, at time.Time) (state, why, refusal string) {
	reply := make(chan remoteReply, 1)
	r.mu.Lock()
	select {
	case old := <-r.ch:
		old.reply <- remoteReply{state: remoteQueued}
	default:
	}
	r.ch <- remoteMsg{target: p.Target, approval: p.Approval, approvals: p.Approvals, approvalsLane: p.ApprovalsLane,
		tab: p.Tab, from: from, at: at, reply: reply}
	r.mu.Unlock()
	t := time.NewTimer(r.wait)
	defer t.Stop()
	select {
	case a := <-reply:
		return a.state, a.why, a.refusal
	case <-t.C:
		return remoteQueued, "", ""
	}
}

// Info is where the TUI started and when the user last used it (tuiopen's info).
func (r *Remote) Info() (inside bool, scope string, lastInput time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inside, r.scope, r.last
}

// Remade says on the line below, once, that the lane's socket was made again.
func (r *Remote) Remade(lane string) { r.note(remoteNoteMsg{lane: lane}) }

// GaveUp says on the line below, till the TUI ends, that the lane was let go.
func (r *Remote) GaveUp(lane string) { r.note(remoteNoteMsg{lane: lane, gaveUp: true}) }

func (r *Remote) note(n remoteNoteMsg) {
	select {
	case r.notes <- n:
	default:
	}
}

// setPlace is written by the view each time it read the registration.
func (r *Remote) setPlace(inside bool, scope string) {
	r.mu.Lock()
	r.inside, r.scope = inside, scope
	r.mu.Unlock()
}

// input notes a key, a click or the terminal's focus at t (once a second at most).
func (r *Remote) input(t time.Time) {
	r.mu.Lock()
	if t.Unix() != r.last.Unix() {
		r.last = t
	}
	r.mu.Unlock()
}

// next waits for the next place, request to close or note (nil when ctx ends).
func (r *Remote) next(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		select {
		case m := <-r.ch:
			return m
		case q := <-r.quits:
			return q
		case n := <-r.notes:
			return n
		case <-ctx.Done():
			return nil
		}
	}
}

// remoteArrived is the place kept when the view did not go to it (held).
// ask: the y/N is asked once what is being written closes (design-tui.md 3 章).
type remoteArrived struct {
	at   StartAt
	from string
	when time.Time
	ask  bool
}

// remoteAskState is the y/N asked of the place a (design-tui.md 3 章), since when.
type remoteAskState struct {
	a     remoteArrived
	text  string
	since time.Time
}

// givenPlace is what the view knows of the places given through the socket.
type givenPlace struct {
	// kept is the place not gone to: till a place is gone to, it is found not to open
	// (goArrived), remoteKeep passed (held), or another is given.
	kept *remoteArrived
	// ask is the y/N asked of the one kept: from remoteAfter till it is answered, or a place
	// is gone to.
	ask *remoteAskState
	// movedAt is when the view last went to a place (zero: not yet), and settleUntil till
	// when keys, clicks and the wheel are dropped after it. Neither is cleared.
	movedAt, settleUntil time.Time
	// unlooked: the view went to a place by itself, and no key was pressed since (looked):
	// the screen gone into marks nothing read (Model.unlooked, #255).
	unlooked bool
}

// gone notes that the view goes to a place at now: what was kept and asked is over.
func (g *givenPlace) gone(now time.Time) {
	g.movedAt, g.settleUntil = now, now.Add(remoteSettle)
	g.kept, g.ask = nil, nil
}

// remoteLine is what the view puts on the line below the screen gone into: the mark of a
// place kept, and the y/N asked of it.
type remoteLine struct{ mark, ask string }

// remoteWait waits for the next place given (nil without a socket).
func (c *CrossModel) remoteWait() tea.Cmd {
	if c.opt.Remote == nil {
		return nil
	}
	return c.opt.Remote.next(c.ctx)
}

// remote decides what a place given does (design-tui.md 1 章): refused, kept
// (remoteHeldFor) or gone to; the server is answered.
func (c *CrossModel) remote(msg remoteMsg) tea.Cmd {
	now := c.opt.Now()
	reply := func(r remoteReply) {
		select {
		case msg.reply <- r:
		default:
		}
	}
	answer := func(state, refusal string) { reply(remoteReply{state: state, refusal: refusal}) }
	var s StartAt
	switch {
	case msg.tab != "" && (msg.approvals || msg.approval):
		// A tab goes with a target only (agent-watch design-status.md 12.2); refused as the
		// socket's server refuses it (tuiopen's placeOf).
		answer("", remoteBadRequest)
		return nil
	case msg.tab != "" && msg.tab != remoteTabAgent:
		answer("", remoteBadTab)
		return nil
	case msg.approvals:
		// Section 4 (approval-lane design-ui.md 2.1): it names no repository, so neither
		// other repo nor not registered; its lane checked again.
		if msg.target != "" || msg.approval || (msg.approvalsLane != "" && !review.ValidLane(msg.approvalsLane)) {
			answer("", remoteBadTarget)
			return nil
		}
		s = StartAt{Approvals: true, ApprovalsLane: review.Lane(msg.approvalsLane)}
		s.Typed = c.approvalsWord(s.ApprovalsLane)
	case msg.approvalsLane != "":
		answer("", remoteBadTarget)
		return nil
	default:
		t, err := readmodel.ParseRemoteTarget(msg.target)
		if err != nil {
			answer("", remoteBadTarget)
			return nil
		}
		if c.startedInside() && !strings.EqualFold(t.Scope, c.ownScope()) {
			answer("", remoteOtherRepo)
			return nil
		}
		s = StartAtOf(t)
		s.Approval = msg.approval
		s.agentTab = msg.tab == remoteTabAgent
	}
	s.remote = true
	agent := msg.byAgent()
	if agent {
		s.by = termsafe.Clip(strings.TrimPrefix(msg.from, "mcp:"), remoteByMax)
	}
	if !s.Approvals && c.reg.ok && c.startKey(s) == "" {
		answer("", remoteNotRegistered)
		return nil
	}
	if why, held := c.remoteHeldFor(msg, now); held {
		// Only kept: the mark and ctrl+o; and once what is being written closes, the y/N
		// (not of an agent's, nor of one kept for another reason; a place given while it is
		// asked replaces the mark only).
		ask := !agent && c.given.ask == nil && c.typing()
		c.given.kept = &remoteArrived{at: s, from: msg.from, when: now, ask: ask}
		reply(remoteReply{state: remoteHeld, why: why})
		return nil
	}
	answer(remoteOpened, "")
	c.given.unlooked = true
	return c.remoteGo(s, now)
}

// byAgent reports whether an agent gave the place (from mcp:<name>).
func (msg remoteMsg) byAgent() bool { return strings.HasPrefix(msg.from, "mcp:") }

// remoteHeldFor decides whether a place given is only kept, and why
// (openspec/changes/archive/2026-12-23-open-approval-move design.md 2.1: the first that holds, in this order).
func (c *CrossModel) remoteHeldFor(msg remoteMsg, now time.Time) (why string, held bool) {
	in := c.inner
	list := msg.approval && c.approvalsOnShow()
	switch {
	case msg.byAgent():
		return "", true
	case in != nil && in.approvalOpen():
		return remoteWhyApproval, true
	case c.unfinished(), in != nil && in.asking(), list && c.help:
		return remoteWhyUnfinished, true
	case c.onTheWay(), in != nil && in.working(), list && c.peek.m != nil && c.peek.m.working(), c.approvalDue(),
		in != nil && in.outsideDue(),
		now.Sub(msg.at) > remoteLate: // (late: the server answered queued already)
		return remoteWhyBusy, true
	case justAt(c.used.key, now, remoteBusy):
		return remoteWhyKey, true
	case justAt(c.given.movedAt, now, remoteAgain):
		return remoteWhyMoved, true
	}
	return "", false
}

// approvalDue reports whether an approval's screen asked for from outside waits for the
// dashboard's reading to open (startDue).
func (c *CrossModel) approvalDue() bool {
	return c.start != nil && c.start.remote && c.start.Approval
}

// outsideDue reports whether a confirmation screen asked for from outside is on its way:
// its change's overview is to be read, or the screen itself, or it waits for what is typed
// or asked over its place to end. (Read, failed or not to open: no longer.)
func (m *Model) outsideDue() bool {
	a := m.outside
	switch l := m.lateScr; {
	case l != nil && (l.at.band != "" || a != nil && l.at == a):
		return true
	case a == nil:
		return false
	case a == m.afterAt:
		return m.afterOvID == m.changeID
	}
	return a.band != "" // (outsideRead ends it)
}

// outsideRead ends the wait for the confirmation screen asked for at at, whose reading came
// in: it opens now, waits (lateScr) or does not open.
func (m *Model) outsideRead(at *asked) {
	if at != nil && at == m.outside {
		m.outside = nil
	}
}

// looked ends unlooked at the user's first key since the view went to a place given by
// itself (#255): what the screen gone into has on show is marked read before the key is
// handled (esc would leave it unread), and all that comes after as ever. A key that
// may go to the place kept (ctrl+o, the answer of its y/N) starts no write: it would hold
// the move, or meet the store closed. The screen, if it stays, marks it after.
func (c *CrossModel) looked(msg tea.Msg) tea.Cmd {
	k, key := msg.(tea.KeyPressMsg)
	if !key || !c.given.unlooked {
		return nil
	}
	c.given.unlooked = false
	in := c.inner
	if in == nil {
		return nil
	}
	in.unlooked = false
	if c.given.ask != nil || k.String() == "ctrl+o" && c.given.held(c.opt.Now()) != nil {
		return nil
	}
	cmd := in.markShown()
	if in == c.here {
		return c.wrapHere(cmd)
	}
	return c.wrap(c.gen, cmd)
}

// remoteGo goes to s (design-tui.md 5 章): out of the repository's screen as esc goes, to
// the dashboard's page, and s opened there as `yugao tui <where>` opens it.
func (c *CrossModel) remoteGo(s StartAt, now time.Time) tea.Cmd {
	c.given.gone(now)
	c.asks.goneNow = true
	var cmd tea.Cmd
	if c.inner != nil {
		cmd = c.leave()
	}
	c.help, c.helpAt = false, helpPlace{}
	if c.page != pageDash {
		c.toPage(pageDash)
	}
	if s.Approvals {
		// Section 4, narrowed to the lane alone when one was given (the other words off),
		// else as it was (approval-lane design-ui.md 2.1).
		c.dashTo(readmodel.DashApprovals)
		if s.ApprovalsLane != "" {
			c.dashSetFilter(dashFilter{lane: string(s.ApprovalsLane)})
		}
		c.start, c.notesIn = nil, false
		c.setStatus(c.remotePrefix(s, s.Typed))
		return cmd
	}
	c.start, c.notesIn = &s, false
	return cmd
}

// approvalsWord is section 4 narrowed to lane ("" not narrowed) as the line below says it.
func (c *CrossModel) approvalsWord(lane review.Lane) string {
	if lane == "" {
		return tRemoteApprovals.In(c.lang)
	}
	return tRemoteApprovalsLane.F(c.lang, string(lane))
}

// remoteNote says what the socket's server said.
func (c *CrossModel) remoteNote(n remoteNoteMsg) {
	if n.gaveUp {
		c.remoteGone = tRemoteGaveUp.F(c.lang, n.lane)
		return
	}
	c.setStatus(tRemoteRemade.F(c.lang, n.lane))
}

// startedInside reports whether the TUI started inside a repository (or a bare one).
func (c *CrossModel) startedInside() bool { return c.opt.Here != nil || c.opt.StartRepo != "" }

// ownScope is the owner/name of the repository the TUI started in, as last read ("" not
// known).
func (c *CrossModel) ownScope() string {
	key := c.opt.StartRepo
	if c.opt.Here != nil {
		key = c.opt.Here.Key
	}
	if key == "" {
		return ""
	}
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key && r.GitHub != "" {
			return r.GitHub
		}
	}
	if cr, ok := c.repos[key]; ok {
		return cr.GitHub
	}
	return ""
}

// notePlace gives the socket where the TUI started, as read.
func (c *CrossModel) notePlace() {
	if r := c.opt.Remote; r != nil {
		r.setPlace(c.startedInside(), c.ownScope())
	}
}

// noteInput notes the user's use of the TUI: a key (also for 1 の 7), a click, the focus.
// It reports whether msg is to be dropped: a key or a click in remoteSettle after going to
// a place given.
func (c *CrossModel) noteInput(msg tea.Msg) (drop bool) {
	c.noteUse(msg)
	switch msg.(type) {
	case tea.KeyPressMsg:
		now := c.opt.Now()
		c.used.key = now
		if r := c.opt.Remote; r != nil {
			r.input(now)
		}
		return now.Before(c.given.settleUntil)
	case tea.MouseClickMsg, tea.FocusMsg:
		now := c.opt.Now()
		if r := c.opt.Remote; r != nil {
			r.input(now)
		}
		_, focus := msg.(tea.FocusMsg)
		return !focus && now.Before(c.given.settleUntil)
	case tea.MouseWheelMsg:
		return c.opt.Now().Before(c.given.settleUntil)
	}
	return false
}

// approvalsOnShow reports whether the dashboard's section 4 is on show.
func (c *CrossModel) approvalsOnShow() bool {
	return c.inner == nil && c.page == pageDash && c.dash != nil && c.dash.sec == readmodel.DashApprovals
}

// approvalOpen reports whether a screen that approves is on the stack: the list of what to
// send (it keeps what was chosen), a confirmation screen, or the fast-forward's.
func (m *Model) approvalOpen() bool {
	return slices.ContainsFunc(m.stack, func(v view) bool { _, ok := v.(busyView); return ok })
}

// editorClosedMsg is the end of $EDITOR run for a screen of the view (msg: the screen's
// own): c.editorOpen is put down, then msg goes on as before.
type editorClosedMsg struct{ msg tea.Msg }

// watchEditor marks the view as writing while opt's editor runs (c.editorOpen, design-tui.md
// 4 章): set when the editor is handed the terminal, put down by its end's message (its
// error's too).
//
// Every screen of the view is made through it, so it also gives the screen the view's
// lane when it has none (approval-lane design.md 3.4).
func (c *CrossModel) watchEditor(opt Options) Options {
	if opt.Lane == "" {
		opt.Lane = c.opt.Lane
	}
	if opt.OpenCommand == nil {
		opt.OpenCommand = c.opt.OpenCommand // (one for the whole TUI, opencmd.go)
	}
	if opt.Nudge == nil {
		opt.Nudge = c.opt.Nudge // (one for the whole TUI, nudge.go)
	}
	if opt.SendPicks == nil {
		opt.SendPicks = &c.sendPicks // (one for the whole TUI, send.go)
	}
	if c.codeLexer == nil {
		c.codeLexer = newCodeLexer()
	}
	if opt.codeLexer == nil {
		opt.codeLexer = c.codeLexer // (one for the whole TUI, code_lexer.go)
	}
	run := opt.RunEditor
	if run == nil {
		return opt
	}
	opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		cmd := run(path, func(err error) tea.Msg { return editorClosedMsg{msg: done(err)} })
		if cmd != nil {
			c.editorOpen = true
		}
		return cmd
	}
	return opt
}

// typing reports whether something is being written, asked or done on the view or the
// screen gone into (design-tui.md 4 章): a place given is then only kept.
func (c *CrossModel) typing() bool {
	return c.asking() || c.inner != nil && c.inner.typing()
}

// asking is typing of the view itself.
func (c *CrossModel) asking() bool { return c.unfinished() || c.onTheWay() }

// onTheWay reports whether the view is going into a repository's screen or out of it.
func (c *CrossModel) onTheWay() bool { return c.way.on() || c.into.leaving }

// unfinished reports whether something the user has to close is open on the view: an
// input, a question or a choice.
func (c *CrossModel) unfinished() bool {
	return c.windowOpen() || c.ghReg != nil && !c.ghReg.away || c.editorOpen || c.given.ask != nil ||
		c.dash != nil && (c.dash.typing || c.dash.pick != nil)
}

// windowOpen reports whether a question, a choice, a screen or an input that takes the keys
// before the page does is open on the view. A new one is added here, for unfinished,
// helpReachable and lettersTaken; what they do not agree on (the key list, the
// registration's GitHub tab while it is away, a place given, the editor, the dashboard's
// own) each says itself.
func (c *CrossModel) windowOpen() bool {
	return c.confirm != nil || c.mig != nil || c.wk != nil || c.planAsk != nil || c.mineAsk != nil ||
		c.getAsk != nil || c.wtPick != nil || c.place != nil || c.places != nil || c.pick != nil ||
		c.filtering || c.peekTyping()
}

// typing reports whether the screen takes letters as input, asks, or is in the middle of
// something (design-tui.md 4 章): an input, a y/N, a screen that takes the keys, the
// choices of N and O, a confirmation screen on the stack, a sending, a sync or a write.
func (m *Model) typing() bool { return m.asking() || m.working() }

// working reports whether a sending, a sync or a write runs.
func (m *Model) working() bool { return m.sendingNow() || m.syncingNow() || m.inflight > 0 }

// asking is typing without the work going on by itself.
func (m *Model) asking() bool { return m.stopped(stopsOutside) }
