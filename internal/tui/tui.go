// Package tui is the user's entry point: the terminal UI where the user reviews a change
// locally (design.md 3 章, spec review-tui). It writes only through the use cases, always
// as actor.UserTUI, and reads through the queries. What it shows comes from readmodel,
// whose strings are terminal-safe already; anything else it shows (an error's text, what
// the editor wrote) goes through termsafe first.
//
// Other processes (the MCP server, the CLI) write the same store. The TUI reads the
// store's data_version every second and reads again when it changed (design.md 3.6).
//
// Where things are (docs/design/tui-views.md):
//   - CrossModel (cross*.go) is the view of the registered repositories, the first screen:
//     the dashboard (dash*.go; of the one repository when started in one), and R's
//     management of the repositories (cross_repos.go). enter goes into a repository's
//     screens (Model), esc comes back.
//   - Model is a repository's screens: views (view.go) on a stack, told apart by their type
//     (onTop, viewOf, which see through the tabs). The review screen is one view with tabs
//     (tabs.go). Whether Markdown is drawn or raw (m) is one choice in the process
//     (Model.raw), but for the confirmations, which keep their own.
//   - ports.go: the use cases as each screen uses them. Put no nil *app.X in one.
//   - The key list (?) shows the keys that work anywhere, the vim motions, then the screen's
//     keys and marks. A screen moved to a keyTable (key_table.go) says its keys once, for the
//     list, the line at the foot and docs/guide/keys.md.
//   - What a reading behind a screen brings is a late.Reply; a new message is put in the
//     table of late_msgs_test.go, with when it is taken.
//
// The tests of drawing and keys run on fakes (fake_test.go, held to the real reads by
// fake_wire_test.go); only a few, of how the store and git are joined, go through wire.
package tui

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// me is who the TUI writes and reads as.
const me = actor.UserTUI

// Options are what the TUI runs on.
type Options struct {
	// Lang is the display language, decided once by cmd/yugao's decideLang
	// (openspec/changes/archive/2026-12-20-i18n/design-mechanism.md 2 章). The zero value is Japanese.
	Lang i18n.Lang
	// AmbiguousWidth is how wide the terminal draws a glyph of ambiguous width
	// (AmbiguousWidth of YUGAO_AMBIGUOUS_WIDTH): 1, 2, or 0 to ask the terminal (#208).
	AmbiguousWidth int
	Review         Threads
	Query          Reads
	// Publish makes the pull request (nil: the TUI opens no confirmation screen).
	Publish Publisher
	// Groups are an agent's groups of approvals (nil: no group's screen, no band on the
	// confirmation screens; group.go).
	Groups Groups
	// Sync reads the pull requests on GitHub (nil: no sync, no L, no N).
	Sync Syncer
	// SyncPoll is how often the TUI looks for syncs to run by itself: 0 is every 10
	// seconds, below 0 never (the tests). Each change is synced every 5 minutes at most.
	SyncPoll time.Duration
	// FastForward takes in the commits only GitHub's branch has (nil: no F).
	FastForward FastForwarder
	// Cleanup removes the worktree and the branch of a pull request merged (nil: the screen
	// to merge offers none; merge_cleanup.go, #258).
	Cleanup Cleaner
	// Seen records the threads opened and the head a review screen was opened on (nil:
	// nothing is recorded; the response screen marks the GitHub comments through Sync).
	Seen SeenMarker
	// OpenURL opens a pull request's page in the browser (cmd/yugao gives it; nil: nothing
	// is opened, and the user is told it cannot be).
	OpenURL func(url string) error
	// DataVersion changes when another process writes the store (wire.Services).
	DataVersion func(ctx context.Context) (int64, error)
	// Poll is how often DataVersion is read: 0 is every second, below 0 never.
	Poll time.Duration
	// RunEditor opens path in the user's editor while the TUI is suspended and reports
	// back with done (production: tea.ExecProcess with $EDITOR). nil: no editor.
	RunEditor func(path string, done func(error) tea.Msg) tea.Cmd
	// EditorRefused is why [ui] editor was not taken (config.toml can be written by someone
	// else; "" none): said on the status line when the editor is opened.
	EditorRefused string
	// TempDir is where the file for the editor is made ("": the system's).
	TempDir string
	// Now is the clock for "5 分前" (nil: time.Now).
	Now func() time.Time
	// Watchers reads the agents watching a change (app.Query.ChangeWatchers; nil: the
	// agent tab says nothing of them; openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.4).
	Watchers func(ctx context.Context, change string) (readmodel.ChangeWatchers, error)
	// Theme is the style Markdown is drawn with (ui.theme).
	Theme mdrender.Theme
	// Colors are the screens' colours (ColorsFor, #209), put in use by Run.
	Colors Colors
	// Markdown draws the Markdown (nil: a new one).
	Markdown *mdrender.Renderer
	// Crumb is put left of every heading when the repository was gone into from the
	// cross-repo view ("acme ›"); esc on the list then goes back to it (cross.go).
	Crumb string
	// BackFromOverview: the repository was gone into from a row of the cross-repo view's
	// screen 2, and its overview opened; esc and q on that overview (with only the list
	// under it) go back to screen 2 without showing the list (cross.go innerKey,
	// openspec/changes/archive/2026-12-15-cross-repo-first design.md 4 章).
	BackFromOverview bool
	// WebKeys is the key screen of the browser's approvals (W, webkeys.go).
	WebKeys WebKeys
	// Layout keeps how wide the overview's left is (nil: in this screen's memory only).
	Layout Layout
	// LocalBase is said once on the status line when the screen opens, and
	// LocalBaseMark is put by the base on the overview: a bare repository without
	// remote-tracking refs, whose base is the local branch (wire.Services.LocalBase,
	// openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 4.4). "" none.
	LocalBase, LocalBaseMark string
	// InputKeys are the keys [keys] sets for the inputs' actions (settings.KeyBindings:
	// only the actions written; nil none), over settings.DefaultInputKeys
	// (openspec/changes/archive/2026-12-18-input-keys design.md 4 章).
	InputKeys map[string][]string
	// StartNotes are said on the status line when the screen opens, after LocalBase
	// (InputKeyNotes; design.md 3.1). Given to the first screen only.
	StartNotes []string
	// Scope is the registration's GitHub owner/name of the repository, set by the cross-repo
	// view when it goes in: y and Y copy the pull request of it (copyref.go). "" none.
	Scope string
	// OpenCommand is the user's command the overview's O hands the pull request to ([open]
	// command, opencmd.go; nil: none, O does nothing). One for all the screens of a TUI.
	OpenCommand *OpenCommand
	// Nudge puts a line in the agents' terminals ([agent] notify, nudge.go; nil: none, and
	// nothing of it is seen), one for all the screens of a TUI, and NudgeRepo what it reads
	// of this repository.
	Nudge     *Nudge
	NudgeRepo *NudgeRepo
	// NudgeAlone: this screen looks at the desk itself, having no view over it that does
	// (Run sets it).
	NudgeAlone bool
	// SendPicks are what the user put in and took out of what there is to send (send.go),
	// kept while the TUI runs: one for all its screens.
	SendPicks *SendPicks
	// codeLexer tells the diff's code apart for its colours (code_lexer.go): one for all the
	// screens of a TUI.
	codeLexer *codeLexer
	// Lane is the TUI's lane (`yugao tui --lane`, #221; "" none): put on what the user's
	// actions make wait for approval, ask, say or accept as a plan when its change has none
	// (approval-lane design.md 3.4, #242, #263).
	Lane review.Lane
}

// Model is the TUI's state. It is a pointer, so that the copies Bubble Tea keeps are the
// same model.
type Model struct {
	opt  Options
	lang i18n.Lang // opt.Lang: the language the screens are written in
	// inKeys are the keys of the inputs' actions (opt.InputKeys over the defaults,
	// input_keys.go).
	inKeys inputKeyTable
	ctx    context.Context
	width  int
	height int
	stack  []view   // the screens open, the one on show last (view.go)
	nav    navStack // the places moved to (nav.go)
	// sendKept is the screen to send left for its line on the diff (enter, R6-2): H brings
	// it back as it was (nav.go's navSend).
	sendKept *sendAllView
	// toSendKept is the list of what to send left for its line on the diff (send.go), as
	// sendKept; sendCount what the last list opened counted, and pushSeen the push whose diff
	// was marked seen from the diff's tab.
	toSendKept *sendView
	sendCount  sendCounted
	pushSeen   string
	mo         motionState // a key of two letters begun, or the line after : (motion.go)
	// reqFilter is the request whose results the agent tab shows alone ("" all): the
	// dashboard's preview of a request's row (dash_results.go).
	reqFilter string
	// propPick is, by thread, the kind of proposal tab picked for a, e and x ("plan" or
	// "reply"; none: the first waiting, threadtalk.go's pickOf).
	propPick map[string]string
	// propOpen are the proposals opened whole (propKey), drawn uncut: a on one that is cut
	// only opens it (threadtalk.go's openProp).
	propOpen map[string]bool
	// versions are the versions kept of a thread's proposals (Query.ProposalVersions), read
	// when its screen opens, and verOpen the ones opened with enter (threadcard.go).
	versions map[string][]readmodel.ProposalVersion
	verOpen  map[string]bool
	// afterOv is run once when change afterOvID's overview is read (the dashboard's enter
	// on a request's result, S: dash_results.go), afterAt where it was asked for.
	afterOv   func(*Model) tea.Cmd
	afterOvID string
	afterAt   *asked

	// What was read.
	board    []readmodel.BoardItem
	boardOK  bool
	changeID string
	ov       *readmodel.Overview
	ovGen    int // counts the overviews read, so that the diff's rows are made again
	commits  []readmodel.Commit
	diff     *readmodel.Diff
	gitKey   string // base…head the commits and the diff were read for
	gitBusy  string // base…head being read
	gitErr   string
	fseen    fileSeenState // the files of the diff marked seen (file_seen.go)
	code     codeState     // the colours of the diff's code (diff_color.go)
	// seenHead is the head the user had seen the open change's review screen on before it
	// was opened this time (Seen.MarkHeadSeen; "" none, or the change is another).
	seenHead struct{ change, oid string }
	// waitsAsked: ! was pressed; the cross-repo view goes to what waits (cross_waits.go).
	waitsAsked bool
	// unlooked: opened from outside with no key of the user's since (CrossModel.looked):
	// nothing is marked read or seen meanwhile. headLater is the change whose head is to be
	// marked seen then ("" none).
	unlooked  bool
	headLater string
	// spec is the open change's openspec changes and the file opened (openspec.go).
	spec     specState
	lastTurn map[string]string // change id → turn, to tell when the agent asks for a review
	tookBack map[string]bool   // changes the user took back: their turn coming back is no request
	returned map[string]int    // change id → its round that came back by itself, no request since
	// handedOff is the status the last hand-off (h) put, as it was put: the agent's turn
	// coming back clears it only while it is still that one (never by its words).
	handedOff string
	// nudge is the last news of an agent's terminal said on the status line (nudge.go).
	nudge nudgeNow
	// pasteAsk: the change's line in paste is of a request, not of a hand-off (nudge.go).
	pasteAsk map[string]bool

	// The screens' state (the list's is the bottom of the stack, theList).
	//
	// oview is the open change's overview (overview.go), kept like dview: opening another
	// change clears it in place.
	oview *overviewView
	// dview is the open change's diff screen (diff.go): d and F open this one, so that it
	// is where it was left when it is opened again; opening another change clears it in
	// place (the pointer stays, so that every diff screen on the stack is this one).
	dview *diffView
	// pview is the open change's preview screen (preview.go), kept like dview: p opens it
	// where it was left on the same file.
	pview *previewView

	mdr *mdrender.Renderer
	md  mdState
	// boxes are comments' bodies as drawn in their frames (commentbox.go), kept so that a
	// long comment is not wrapped and padded again on every frame.
	boxes boxCache
	// rewrites are the rows of the rewrites proposed as last drawn (rewritecard.go): what GitHub
	// would not show, and what changes.
	rewrites map[rewriteKey][2][]string
	// raw: the screens show the raw Markdown (m), one choice in the process for every tab
	// and preview (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 8 章). pubRaw is the PR's
	// confirmation's own (a confirmation keeps its own choice).
	raw    bool
	pubRaw bool
	// peeking: this is the screen of the dashboard's preview (peekStart), which takes no m, so
	// that it draws all of a text (hides).
	peeking bool

	gh      ghState           // the pull requests (github.go)
	auto    autoLinks         // the links made without asking (auto_link.go)
	others  *othersPick       // O's list of the others' pull requests (theirs.go)
	paste   map[string]string // change id → the line to paste to the agent after a hand-off
	sending bool              // the outbox is being sent
	// cleaning: the cleanup after a merge runs, and cleanMore: again after that; moveOut:
	// the work tree open is to be removed, and the view leaves it (merge_cleanup.go);
	// holdClean: not run on opening.
	cleaning, cleanMore, moveOut, holdClean bool
	// following: the merges GitHub is at are waited for; followed: that was given up, and
	// they are looked at once a minute, next when followDue's timer ends (merge_stack.go).
	following, followed, followDue bool
	sendAgain                      bool // once the send on its way ends
	// branches: how GitHub's branches of the merges just made went, said with the cleanup.
	branches []readmodel.CleanupChange
	// merged is the merge approved here till it is sent, card its card then, and cleaned what
	// the cleanups did, all for the dashboard to take (dash_merged.go).
	merged *mergeSent
	card   *mergeCard
	// branchWaits: the deletion of a merged stack's topmost branch waits for a sync
	// (readmodel.SendResult.BranchWaits): sent again after each.
	branchWaits bool
	cleaned     []readmodel.CleanupChange
	// inflight counts the writes running (track): going back to the cross-repo view waits
	// for them.
	inflight int
	// refreshing counts the readings again that write (refreshThen). Not in inflight, which
	// decides also whether a place given is gone to: only running looks at it.
	refreshing int
	input      *inputState
	conv       convState // the conversation with the agent and the drafts (agent.go)
	// watch are the agents watching the change watchOf, read each tick (watch.go);
	// watchBusy while a reading runs.
	watch     readmodel.ChangeWatchers
	watchOf   string
	watchBusy bool
	reading   readState // the conversation's read mark on its way (conv_read.go)
	// seenCards are the agents' threads marked seen from the diff (seeCard), by change and
	// thread: each is written once.
	seenCards map[string]bool
	// statOnly: only the overview, the commits and the diff are read (the dashboard's
	// preview on section 3's overview, peekStat): the rest once another tab is shown.
	statOnly bool
	convPane bool // the conversation is shown beside the diff (A, agent.go)
	confirm  *confirmState
	late     *lateAsk // a question waiting till the typing ends (late_ask.go)
	lateNow  bool     // what is asked now came late (askLate, lateDue)
	stay     int      // how many times the screen was left behind the view (leaveHere)
	// The confirmation screens that open once their read ended (late_screen.go): the keys
	// pressed so far, the screen waiting till the typing ends, where what is being asked for
	// was (nil: here), and till when each screen takes no y (zero: not on show yet).
	pressed   int
	lateScr   *lateScreen
	askFrom   *asked
	waits     map[view]time.Time
	failedScr *failedScreen // the screen to close once the name typed on it is done
	outAsk    bool          // the view asks over this screen whether to go to a place given (remoteAsk)
	wk        *webKeys      // the key screen of the browser's approvals (W)
	help      bool
	status    string
	isErr     bool
	banner    string

	// The places given through the socket (remote.go, tui-open design-tui.md 5・6 章): the
	// mark and the y/N the view puts on the line below; what is said before a y/N's text
	// (confirmNote); the band of the confirmation screen to open next from outside
	// (remoteConfirm), the screen so opened, and its band.
	remote        remoteLine
	confirmNote   string
	remoteConfirm string
	remoteView    view
	remoteBand    string
	// outside is where a confirmation screen was last asked for from outside: its change's
	// overview to be read, then the screen itself (outsideDue).
	outside *asked

	moved movedKey // the words typed after a key of before are not keys (moved_keys.go)

	artAsked int // counts the readings of the artifacts asked for, over every list of them (loadArtifacts)

	seq       *atomic.Int64 // numbers the reads of the store as they begin and end (readSpan)
	boardRead readSpan      // the list's read shown
	ovRead    readSpan      // the overview's read shown
	stats     [][2]int

	dv      int64
	dvKnown bool
	dvLost  bool // reading data_version failed: read everything again once it works
}

// errNoBrowser is a page opened without a way to open it (Options.OpenURL and
// WebKeysOptions.OpenURL not given): the TUI reads no environment to find a browser
// itself (openspec/changes/archive/2026-12-14-test-env design.md 2 章).
var errNoBrowser = i18n.Errorf(tNoBrowser)

func noBrowser(string) error { return errNoBrowser }

// New makes the TUI on opt.
func New(ctx context.Context, opt Options) *Model {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Poll == 0 {
		opt.Poll = time.Second
	}
	if opt.OpenURL == nil {
		opt.OpenURL = noBrowser
	}
	mdr := opt.Markdown
	if mdr == nil {
		mdr = mdrender.New()
	}
	m := &Model{opt: opt, lang: opt.Lang, ctx: ctx, width: 80, height: 24, stack: []view{&listView{}}, seq: new(atomic.Int64),
		lastTurn: map[string]string{}, tookBack: map[string]bool{}, oview: newOverviewView(), dview: newDiffView(), pview: &previewView{}, mdr: mdr}
	m.inKeys = newInputKeys(opt.InputKeys)
	if s := withStartNotes(opt.Lang, opt.LocalBase, opt.StartNotes); s != "" {
		m.setStatus(s)
	}
	return m
}

// Run runs the TUI on the terminal until the user quits.
func Run(ctx context.Context, opt Options) error {
	useColors(opt.Colors)
	opt.NudgeAlone = true
	m := New(ctx, opt)
	_, err := tea.NewProgram(withGlyphs(m, opt.AmbiguousWidth), tea.WithContext(ctx)).Run()
	m.closeWebKeys()
	return err
}

// closeWebKeys closes the key screen, stopping a registration still running.
func (m *Model) closeWebKeys() {
	if m.wk != nil {
		m.wk.close()
		m.wk = nil
	}
}

// openWebKeys opens the key screen (W), or says why it does not open.
func (m *Model) openWebKeys() tea.Cmd {
	w, cmd, why := openWebKeys(m.ctx, m.lang, m.opt.WebKeys, m.opt.Now)
	if w == nil {
		m.status, m.isErr = why, true
		return nil
	}
	m.wk = w
	return cmd
}

func (m *Model) pop() {
	if len(m.stack) > 1 {
		m.stack = m.stack[:len(m.stack)-1]
	}
	if onTop[*listView](m) {
		m.changeID, m.ov = "", nil
	}
}

// Messages.
type (
	// readSpan is when a read of the store ran, in the numbers Model.seq gives as reads
	// begin (seq) and end (end): not when it was asked for, as a command may start late.
	readSpan struct{ seq, end int64 }
	// boardMsg and overviewRead carry the span of the read, so that an older read that
	// comes back after a newer one does not put the screen back.
	boardMsg struct {
		readSpan
		items []readmodel.BoardItem
		err   error
	}
	overviewMsg  = late.Reply[changeTicket, overviewRead]
	overviewRead struct {
		readSpan
		ov   readmodel.Overview
		seen map[[32]byte][32]byte // the files marked seen (readSeen)
		err  error
	}
	gitMsg  = late.Reply[keyTicket, gitRead]
	gitRead struct {
		commits []readmodel.Commit
		diff    readmodel.Diff
		err     error
	}
	tickMsg struct{}
	dvMsg   struct {
		v   int64
		err error
	}
	// doneMsg is the end of a write: status to show, or err.
	doneMsg struct {
		status string
		err    error
		after  func(*Model)         // what to do once it worked (on the UI's goroutine)
		saved  bool                 // the end of saving the input (which stays open on an error)
		then   func(*Model) tea.Cmd // what to run next once it worked
	}
)

// Init starts watching the store and reads the list. data_version is read first, so
// that a write between the two is seen as a change on the next tick.
// The approved operations not sent yet are sent too (design.md 7.4 の 3).
func (m *Model) Init() tea.Cmd {
	m.gh.init()
	var clean tea.Cmd
	if !m.holdClean {
		clean = m.clean() // what a process that stopped left to clean up
	}
	clean = tea.Batch(clean, m.cleanTick())
	if m.opt.NudgeAlone {
		clean = tea.Batch(clean, m.opt.Nudge.tick(m.ctx))
	}
	if m.opt.Poll < 0 || m.opt.DataVersion == nil {
		return tea.Batch(m.loadBoard(), m.send(), m.syncTick(), clean)
	}
	return tea.Batch(tea.Sequence(m.readDV(), m.loadBoard()), m.send(), m.syncTick(), clean)
}

func (m *Model) tick() tea.Cmd {
	if m.opt.Poll < 0 || m.opt.DataVersion == nil {
		return nil
	}
	return tea.Tick(m.opt.Poll, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) readDV() tea.Cmd {
	return func() tea.Msg {
		v, err := m.opt.DataVersion(m.ctx)
		return dvMsg{v: v, err: err}
	}
}

// after reports whether the read r began once the read shown had ended: what it read is as
// new or newer.
func (r readSpan) after(shown readSpan) bool { return r.seq >= shown.end }

// overlaps reports whether r and the read shown ran at the same time: which of them read
// the store last is not known, so the store is read again instead of showing r. That read
// begins after the one shown ended.
func (r readSpan) overlaps(shown readSpan) bool { return !r.after(shown) && r.end > shown.seq }

func (m *Model) loadBoard() tea.Cmd {
	q := m.opt.Query
	return func() tea.Msg {
		seq := m.seq.Add(1)
		items, err := q.Board(m.ctx, me)
		return boardMsg{readSpan: readSpan{seq, m.seq.Add(1)}, items: items, err: err}
	}
}

func (m *Model) loadOverview() tea.Cmd {
	id, q := m.changeID, m.opt.Query
	if id == "" {
		return nil
	}
	return func() tea.Msg {
		seq := m.seq.Add(1)
		ov, err := q.Overview(m.ctx, me, id)
		var seen map[[32]byte][32]byte
		if err == nil {
			seen = readSeen(m.ctx, q, id)
		}
		return late.Of(changeTicket(id), overviewRead{readSpan: readSpan{seq, m.seq.Add(1)}, ov: ov, seen: seen, err: err})
	}
}

// readRest reads what the screens show of the overview just read besides its commits and
// diff (loadGit): each only when what it is read for moved.
func (m *Model) readRest() tea.Cmd {
	return tea.Batch(m.loadRange(false), m.loadHead(false), m.responseReads(), m.loadSpec(), m.loadConv(), m.loadVersions())
}

// gitWant is what the commits and the diff are read for: the base and head of the overview
// shown ("": none is).
func (m *Model) gitWant() string {
	if m.ov == nil {
		return ""
	}
	return m.ov.BaseOID + ".." + m.ov.HeadOID
}

// loadGit reads the commits and the diff of the open change when its base or head moved
// since they were read: reading again on another process's write runs no git otherwise.
func (m *Model) loadGit(force bool) tea.Cmd {
	key := m.gitWant()
	if key == "" || (!force && key == m.gitKey) || key == m.gitBusy {
		return nil
	}
	m.gitBusy = key
	id, q := m.changeID, m.opt.Query
	return func() tea.Msg {
		cs, err := q.Commits(m.ctx, id)
		if err != nil {
			return late.Of(keyTicket(key), gitRead{err: err})
		}
		d, err := q.Diff(m.ctx, id, "")
		return late.Of(keyTicket(key), gitRead{commits: cs, diff: d, err: err})
	}
}

// reload reads again what the screens show.
func (m *Model) reload() tea.Cmd {
	return tea.Batch(m.loadBoard(), m.loadOverview(), m.loadArtifacts())
}

// open opens the change id's review screen (tabs.go) on its overview's tab.
func (m *Model) open(id string) tea.Cmd {
	cmd := m.enter(id)
	m.touch(id)
	m.pushView(m.newTabs(tabOverview))
	return tea.Batch(cmd, m.markHeadSeen(id))
}

// markHeadSeen records the head the user opened change id's review screen on, keeping the
// one seen before for the tabs' heading (design-review.md 3.3). Opened from outside, it
// waits for the user's first key (markShown).
func (m *Model) markHeadSeen(id string) tea.Cmd {
	m.headLater = ""
	if m.opt.Seen == nil {
		return nil
	}
	if m.unlooked {
		m.headLater = id
		return nil
	}
	sn := m.opt.Seen
	var prev string
	return m.write("", func(ctx context.Context) error {
		var err error
		prev, err = sn.MarkHeadSeen(ctx, me, id)
		return err
	}, func(m *Model) { m.seenHead.change, m.seenHead.oid = id, prev })
}

// enter makes id the open change and reads it, the screens of another change cleared (the
// stack is the caller's: open puts the overview on it, restore the place gone back to).
func (m *Model) enter(id string) tea.Cmd {
	if m.changeID != id {
		m.ov, m.commits, m.diff, m.stats, m.gitKey, m.gitBusy, m.gitErr = nil, nil, nil, nil, "", "", ""
		// In place: a diff screen still on the stack (opened while a start was on its way) is
		// the open change's one all the same.
		*m.dview = *newDiffView()
		m.oview.off, m.oview.sel, m.oview.side, m.oview.kept, m.oview.back = 0, 0, ovBoth, nil, nil
		m.pview.clear()
		m.spec = specState{}
		m.fseen = fileSeenState{}
	}
	if m.changeID != id {
		m.gh.head, m.gh.headKey, m.gh.headErr = nil, "", ""
		m.gh.follow.showAll = false
	}
	m.changeID = id
	delete(m.auto.asked, id) // (opened: looked at once more, autoDue)
	return tea.Batch(m.loadOverview(), m.syncOnOpen(id))
}

func (m *Model) setStatus(s string) { m.status, m.isErr = s, false }

func (m *Model) setErr(err error) {
	// The domain's words for linking say "the TUI's B": on the TUI, the screen B is on is named.
	switch {
	case errors.Is(err, review.ErrLinkUnverified):
		m.status, m.isErr = tErrLinkUnverified.In(m.lang), true
	case errors.Is(err, review.ErrLinkAwaiting):
		m.status, m.isErr = tErrLinkAwaiting.In(m.lang), true
	case errors.Is(err, review.ErrLinkHeadLinked):
		m.status, m.isErr = tErrLinkHeadLinked.In(m.lang), true
	default:
		m.status, m.isErr = termsafe.String(i18n.Message(m.lang, err)), true
	}
}

// Update handles a message, then starts drawing the Markdown the screen wants.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.update(msg)
	m.failedDue()
	m.saySeenChanged()
	if lc := m.lateDue(); lc != nil {
		cmd = tea.Batch(cmd, lc)
	}
	if lc := m.lateScreenDue(); lc != nil {
		cmd = tea.Batch(cmd, lc)
	}
	m.holdDue()
	if rc := m.rereadCmd(); rc != nil {
		cmd = tea.Batch(cmd, rc)
	}
	if md := m.mdCmd(); md != nil {
		cmd = tea.Batch(cmd, md)
	}
	if cc := m.diffCodeCmd(); cc != nil {
		cmd = tea.Batch(cmd, cc)
	}
	if mc := m.marksCmd(); mc != nil {
		cmd = tea.Batch(cmd, mc)
	}
	if cc := m.codeCmd(); cc != nil {
		cmd = tea.Batch(cmd, cc)
	}
	if cc := m.codePieceCmd(); cc != nil {
		cmd = tea.Batch(cmd, cc)
	}
	if sc := m.spaceCmd(); sc != nil {
		cmd = tea.Batch(cmd, sc)
	}
	if sc := m.markShown(); sc != nil {
		cmd = tea.Batch(cmd, sc)
	}
	if sc := m.toSendDue(); sc != nil {
		cmd = tea.Batch(cmd, sc)
	}
	if sc := m.markPushSeen(); sc != nil {
		cmd = tea.Batch(cmd, sc)
	}
	if ac := m.autoDue(); ac != nil {
		cmd = tea.Batch(cmd, ac)
	}
	if fc := m.followCmd(); fc != nil {
		cmd = tea.Batch(cmd, fc)
	}
	return m, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case trackedMsg:
		m.inflight--
		return m.update(msg.msg)
	case withdrewMsg:
		return m, m.withdrewOnSend(msg.change, msg.told, msg.err)
	case sendListMsg:
		m.outsideRead(msg.at)
		return m, m.gotSendList(msg)
	case sendViewMsg:
		v := m.toSendView()
		if f, ok := msg.Take(late.At(v).If(v != nil)); ok {
			return m, f(m)
		}
		return m, nil
	case sendAllMsg:
		return m, m.gotSendAll(msg)
	case mdDoneMsg:
		return m, m.mdDone(msg)
	case mdRetryMsg:
		m.md.busy = false
		return m, nil
	case previewMsg:
		return m, m.gotPreview(msg)
	case motionExpiredMsg:
		m.expired(msg)
		return m, nil
	case nudgeTickMsg:
		return m, m.gotNudge()
	case nudgeWinMsg:
		return m, m.gotNudgeWin(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.input != nil {
			m.input.resize(m.width, m.height)
		}
		return m, nil
	case boardMsg:
		if msg.overlaps(m.boardRead) {
			return m, m.loadBoard()
		}
		if !msg.after(m.boardRead) {
			return m, nil
		}
		m.boardRead = msg.readSpan
		if msg.err != nil {
			m.setErr(msg.err)
			return m, nil
		}
		m.gotBoard(msg.items)
		if !m.gh.started {
			// The syncs at start (design.md 2.1), once the list says what is published.
			m.gh.started = true
			return m, m.dueSyncs()
		}
		return m, nil
	case overviewMsg:
		read, ok := msg.Take(m.changeSlot())
		if !ok {
			return m, nil
		}
		// With no overview shown (the change just opened) any read of it is shown: the last
		// one was of another change.
		if m.ov != nil && read.overlaps(m.ovRead) {
			return m, m.loadOverview()
		}
		if m.ov != nil && !read.after(m.ovRead) {
			return m, nil
		}
		m.ovRead = read.readSpan
		if read.err != nil {
			// What was to be done once it is read is dropped: a later reading of it is no
			// longer what the dashboard asked for.
			m.afterOv, m.afterOvID, m.afterAt = nil, "", nil
			m.setErr(read.err)
			return m, nil
		}
		m.ov = &read.ov
		m.ovGen++
		m.gotSeen(read.seen, read.seq)
		m.fillFixSubjects()
		m.dview.placeMade(m)
		// Every overview on the stack: the Model's one (oview), and a test's own.
		m.followDueFor(m.ov.ID, m.ov.BaseMoved, false)
		n := m.overviewRows()
		m.oview.clampSel(n)
		for _, v := range m.stack {
			if o, ok := v.(*overviewView); ok {
				o.clampSel(n)
			}
		}
		var then tea.Cmd
		if f := m.afterOv; f != nil && m.afterOvID == m.changeID {
			at := m.afterAt
			m.afterOv, m.afterOvID, m.afterAt = nil, "", nil
			then = m.openLate(at, func(at *asked) tea.Cmd { return m.askedFrom(at, f) })
		}
		if m.statOnly {
			return m, tea.Batch(m.loadGit(false), then)
		}
		return m, tea.Batch(m.loadGit(false), m.readRest(), then)
	case fileSeenMsg:
		return m, m.gotFileSeen(msg)
	case versionsMsg:
		m.gotVersions(msg)
		return m, m.versionDiffs(msg.thread)
	case verDiffMsg:
		m.gotVersionDiff(msg)
		return m, nil
	case specMsg:
		return m, m.gotSpec(msg)
	case specFileMsg:
		m.gotSpecFile(msg)
		return m, nil
	case artifactsMsg:
		return m, m.gotArtifacts(msg)
	case artifactEditMsg:
		return m, m.gotArtifactEdit(msg)
	case syncMsg:
		return m, m.gotSync(msg)
	case followedMsg:
		return m, m.gotFollowed(msg)
	case syncTickMsg:
		return m, tea.Batch(m.dueSyncs(), m.syncTick())
	case headMsg:
		return m, m.gotHead(msg)
	case findLinkMsg:
		return m, m.gotFindLink(msg)
	case linkedPRMsg:
		return m, m.gotLinkedPR(msg)
	case autoLinkMsg:
		return m, m.gotAutoLink(msg)
	case candidatesMsg:
		return m, askRead(m, msg.err, msg.Reply, m.gotCandidates)
	case startedMsg:
		return m, m.gotStarted(msg)
	case plannedStartedMsg:
		return m, m.gotPlannedStarted(msg)
	case mineStartedMsg:
		return m, m.gotMineStarted(msg)
	case othersReadMsg:
		return m, askRead(m, msg.err, msg.Reply, m.gotOthers)
	case theirsSettingsMsg:
		return m, askRead(m, msg.err, msg.Reply, m.gotTheirsSettings)
	case rangeMsg:
		return m, m.gotRange(msg)
	case marksMsg:
		m.gotMarks(msg)
		return m, nil
	case codeSpansMsg:
		m.gotCodeSpans(msg)
		return m, nil
	case codePiecesMsg:
		m.gotCodePieces(msg)
		return m, nil
	case spaceMsg:
		return m, m.gotSpaces(msg)
	case refreshedMsg:
		return m, m.refreshed(msg)
	case gitMsg:
		readEnded(&m.gitBusy, msg)
		key := m.gitWant()
		read, ok := msg.Take(keySlot(key))
		if !ok {
			return m, m.loadGit(false)
		}
		if read.err != nil {
			m.gitErr = termsafe.ErrorText(read.err).String()
			m.gitKey = key
			return m, nil
		}
		d := read.diff
		// Stay on the same file when the new diff has it at another place (another range
		// on the screen keeps its own files).
		if f := m.diffFile(); f != nil && !m.inRange() {
			for i := range d.Files {
				if d.Files[i].Path == f.Path {
					m.dview.file = i
					break
				}
			}
		}
		m.commits, m.diff, m.gitKey, m.gitErr = read.commits, &d, key, ""
		m.tellChanged()
		m.fillFixSubjects()
		// The rows of another range show the fix commits' subjects just filled in.
		m.ovGen++
		m.stats = make([][2]int, len(d.Files))
		for i, f := range d.Files {
			add, del := fileStats(f)
			m.stats[i] = [2]int{add, del}
		}
		m.applyDiffWant()
		m.dview.clamp(m)
		return m, m.previewHeadMoved()
	case tickMsg:
		return m, m.readDV()
	case dvMsg:
		var cmd tea.Cmd
		switch {
		case msg.err != nil:
			// The store reconnects, and data_version counts per connection: the next
			// value is no change to compare, so read everything again then.
			m.dvKnown = false
		case !m.dvKnown || msg.v != m.dv:
			if m.dvKnown || m.dvLost {
				cmd = m.reload()
				m.dview.marks.seen++ // and a layer's marks (the layer over may have a new head)
			}
			m.dv, m.dvKnown, m.dvLost = msg.v, true, false
		}
		if msg.err != nil {
			m.dvLost = true
		}
		// The agents watching are read each tick (watch.go): their file changes out of the store.
		return m, tea.Batch(cmd, m.loadWatch(), m.toSendTick(), m.tick())
	case doneMsg:
		if msg.saved && m.input != nil {
			m.input.saving = false
		}
		if msg.err != nil {
			// A take-back that failed must not hide the agent's next request. The user
			// writes one thing at a time, so a failed write clears the marks.
			clear(m.tookBack)
			m.setErr(msg.err)
			for _, gone := range []error{review.ErrProposalMoved, review.ErrProposalChanged, review.ErrNotProposal, review.ErrPlanDecided, review.ErrNoPlan, review.ErrNoReply, review.ErrDraftWithdrawn, review.ErrSuggestionMoved, review.ErrReplySending, app.ErrRoundMoved, app.ErrArtifactMoved, app.ErrArtifactGone, review.ErrArtifactDraftMoved, review.ErrNoArtifactDraft, app.ErrNothingToRetry, app.ErrNothingToDiscard} {
				if errors.Is(msg.err, gone) {
					return m, m.reload() // (the proposal or the turn as it is now, to choose on again)
				}
			}
			return m, nil
		}
		// A write that tells nothing (marking a thread seen) ends behind the user's back:
		// it keeps what a key pressed meanwhile showed ("ここが端です", #22).
		if msg.status != "" {
			m.setStatus(msg.status)
		}
		if msg.after != nil {
			msg.after(m)
		}
		if msg.then != nil {
			return m, tea.Batch(m.reload(), msg.then(m))
		}
		return m, m.reload()
	case confirmReadMsg:
		return m, m.gotConfirmRead(msg)
	case confirmDoneMsg:
		return m, m.gotConfirmDone(msg)
	case sendMsg:
		return m, tea.Batch(m.gotSend(msg), m.toSendTick())
	case followTickMsg:
		m.followDue = false
		return m, m.send()
	case cleanedMsg:
		return m, m.gotCleaned(msg)
	case cleanTickMsg:
		return m, tea.Batch(m.clean(), m.cleanTick())
	case respPrepMsg:
		m.outsideRead(msg.at)
		return m, m.gotRespPrep(msg)
	case revLookupMsg:
		m.gotLookup(msg)
		return m, nil
	case reviewPrepMsg:
		m.outsideRead(msg.at)
		return m, m.gotReviewPrep(msg)
	case respDiffMsg:
		m.gotRespDiff(msg)
		return m, nil
	case ffPrepMsg:
		return m, m.gotFFPrep(msg)
	case fixDiffMsg:
		return m, m.gotFixDiff(msg)
	case originMsg:
		return m, m.gotOrigin(msg)
	case codeMsg:
		m.dview.gotCode(m, msg)
		return m, nil
	case touchedMsg:
		return m, m.gotTouched(msg)
	case ffDoneMsg:
		return m, m.gotFFDone(msg)
	case pubDiffMsg:
		m.gotPubDiff(msg)
		return m, nil
	case editorDoneMsg:
		return m, m.editorDone(msg)
	case convMsg:
		return m, tea.Batch(m.gotConv(msg), m.loadWatch())
	case watchMsg:
		m.gotWatch(msg)
		return m, nil
	case readMsg:
		return m, m.gotRead(msg)
	case layoutMsg:
		m.setErr(i18n.Errorf(tOvSplitUnkept, msg.err))
		return m, nil
	case refsDoneMsg:
		return m, m.gotRefs(msg)
	case askDoneMsg:
		return m, m.gotAsk(msg)
	case askSaidMsg:
		return m, m.gotAskSaid(msg)
	case askIgnoredMsg:
		msg.v.notIgnored, msg.v.ignoreRead = msg.not, true
		return m, nil
	case restackMsg:
		m.gotRestack(msg)
		return m, nil
	case baseChoicesMsg:
		m.gotBaseChoices(msg)
		return m, nil
	case baseSetMsg:
		return m, m.gotBaseSet(msg)
	case restackAskedMsg:
		return m, m.gotRestackAsked(msg)
	case wkMsg:
		if m.wk == nil || msg.owner() != m.wk {
			return m, nil
		}
		return m, m.wk.update(msg)
	case tea.PasteMsg:
		return m, m.pasted(msg)
	case tea.KeyPressMsg:
		m.pressed++
		return m, m.key(msg)
	}
	if m.input != nil {
		return m, m.input.update(msg)
	}
	return m, nil
}

// gotBoard keeps the list and tells when the agent gave a change back to the user.
func (m *Model) gotBoard(items []readmodel.BoardItem) {
	m.board, m.boardOK = items, true
	m.noticeNew(items)
	for _, it := range items {
		before, seen := m.lastTurn[it.ID]
		if it.Turn == "user" && before == "agent" {
			delete(m.paste, it.ID) // the agent took it: the line is pasted
		}
		if seen && before == "agent" && it.Turn == "user" && (it.State == "open" || it.State == "published") {
			if m.tookBack[it.ID] {
				delete(m.tookBack, it.ID)
			} else {
				text := tBannerAsked
				if it.Returned {
					text = tBannerReturned
				}
				m.banner = text.F(m.lang, it.Round, oneLine(it.Head))
				// The hand-off the status told of is over; anything else it says (an
				// error, another change's news) stays.
				if !m.isErr && m.handedOff != "" && m.status == m.handedOff {
					m.status = ""
				}
				m.handedOff = ""
			}
		}
		m.lastTurn[it.ID] = it.Turn
		if it.Returned {
			if m.returned == nil {
				m.returned = map[string]int{}
			}
			m.returned[it.ID] = it.Round
		} else if n, ok := m.returned[it.ID]; ok {
			delete(m.returned, it.ID)
			if n == it.Round && it.Turn == "user" && it.State == "open" {
				// The request came after the turn did.
				m.banner = tBannerAsked.F(m.lang, it.Round, oneLine(it.Head))
			}
		}
	}
	if l := m.theList(); l != nil {
		l.clamp(m)
	}
}

// key handles a key: the dialog on top first, then the screen's keys.
func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if s == "ctrl+c" && m.input == nil { // with the input open, it asks first
		if v, ok := m.top().(*askView); ok && v.written() {
			if m.confirm != nil {
				return m.confirmKey(s) // (no, as on the input)
			}
			m.ask(tInputAskQuit.In(m.lang), func() tea.Cmd { return tea.Quit })
			return nil
		}
		return tea.Quit
	}
	if m.stopped(stopsScreen) {
		// A dialog takes the key: a first letter begun under it does not wait past it.
		m.mo.prefix, m.mo.colon, m.mo.slash = "", false, false
	}
	if m.wk != nil {
		cmd, closed := m.wk.key(s)
		if closed {
			m.wk = nil
		}
		return cmd
	}
	if m.confirm != nil {
		return m.confirmKey(s)
	}
	if m.input != nil {
		return m.inputKey(k)
	}
	if m.help {
		m.help = false
		return nil
	}
	if m.gh.pick != nil {
		return m.pickKey(s)
	}
	if m.others != nil {
		return m.othersKey(s)
	}
	if v, ok := m.top().(grabView); ok {
		if cmd, took := v.grab(m, k); took {
			return cmd
		}
	}
	if m.movedHeld(s) {
		return nil
	}
	m.banner = ""
	m.status = ""
	if s == "!" && m.canWaits() {
		// What waits for the user is the dashboard's: the cross-repo view goes there
		// (cross_waits.go).
		m.mo.prefix = ""
		if m.opt.Crumb == "" {
			m.setStatus(tWaitsNoDash.In(m.lang))
			return nil
		}
		m.waitsAsked = true
		return nil
	}
	// The keys that move (motion.go): two letters, :<line>, and the history's H・L.
	if cmd, took := m.motion(k); took {
		return cmd
	}
	switch s {
	case "?":
		m.help = true
		return nil
	case "ctrl+r":
		if onTop[*sendView](m) || onTop[*sendItemView](m) {
			return m.screenKey(s) // (its own reading of GitHub)
		}
		if onTop[*nudgeWin](m) {
			return m.screenKey(s) // (the terminal's screens)
		}
		if ms, ok := m.top().(*mergeView); ok && ms.blocked != nil {
			return m.screenKey(s)
		}
		// The approved operations are sent after the change is read again (design.md 7.3).
		// A published change's pull request is read again too.
		// It pulls the pull request in as g did (g begins gg now, design.md 3.2), once the
		// change is read again: what the pull says comes after "読み直しました".
		pull := m.ov != nil && !onTop[*listView](m) && (isTheirs(m.ov.BoardItem) || (m.ov.State == "published" && m.ov.GH != nil))
		id := ""
		if pull {
			id = m.ov.ID
		}
		return m.refreshThen(func(m *Model) tea.Cmd {
			if !pull || m.ov == nil || m.ov.ID != id {
				if m.opt.Sync != nil && m.ov != nil && linkableAlone(m.ov.ChangeSummary) && !onTop[*listView](m) {
					return tea.Batch(m.send(), m.autoLook(autoLinkMsg{id: m.ov.ID}, true))
				}
				return m.send()
			}
			if !isTheirs(m.ov.BoardItem) && m.ov.GH != nil && m.ov.GH.LinkUnverified {
				m.setErr(review.ErrLinkUnverified)
				return m.send()
			}
			if !m.isErr { // (a warning of the read stays)
				m.setStatus(tPulling.In(m.lang))
			}
			m.touch(id)
			return tea.Batch(m.send(), m.syncChange(id, true))
		})
	}
	return m.screenKey(s)
}

// screenKey hands s to the screen on show, and records in the history the place it moved to.
func (m *Model) screenKey(s string) tea.Cmd {
	before, had := m.here()
	jump := jumpKeys[s] && onTop[*diffView](m)
	cmd := m.top().key(m, s)
	if jump {
		m.noteJump(before, had)
	} else {
		m.noteNav(before, had)
	}
	return cmd
}

// confirmState is a yes/no question in the footer.
type confirmState struct {
	text string
	yes  func() tea.Cmd
	// keys are other keys than y that do something (the cross-repo view's p: e).
	keys map[string]func() tea.Cmd
	// no is what n does (nil: nothing, as the other keys).
	no func() tea.Cmd
	// late: it came once work behind the screen ended (late_ask.go).
	late bool
	// after is when a late one of the screen takes a y (zero: at once).
	after time.Time
}

func (m *Model) ask(text string, yes func() tea.Cmd) {
	m.confirm = &confirmState{text: text, yes: yes, late: m.lateNow}
	if m.lateNow {
		m.confirm.after = m.opt.Now().Add(remoteWaitY)
	}
}

func (m *Model) confirmKey(s string) tea.Cmd {
	c := m.confirm
	m.confirmNote = ""
	if (s == "y" || s == "Y") && !c.after.IsZero() && m.opt.Now().Before(c.after) {
		m.confirmNote = tConfirmWait.In(m.lang)
		return nil
	}
	m.confirm = nil
	if s == "y" || s == "Y" {
		return c.yes()
	}
	if (s == "n" || s == "N") && c.no != nil {
		return c.no()
	}
	m.setStatus(tCancelled.In(m.lang))
	return nil
}

// write runs fn (a use case) off the UI's goroutine and reports with status.
func (m *Model) write(status string, fn func(ctx context.Context) error, after func(*Model)) tea.Cmd {
	return m.track(func() tea.Msg {
		return doneMsg{status: status, err: fn(m.ctx), after: after}
	})
}

// trackedMsg is the message of a write that track counted.
type trackedMsg struct{ msg tea.Msg }

// track counts cmd as a write running until its message comes back.
func (m *Model) track(cmd tea.Cmd) tea.Cmd {
	m.inflight++
	return func() tea.Msg { return trackedMsg{cmd()} }
}

// View draws the screen.
func (m *Model) View() tea.View {
	return screenView(m.render())
}
