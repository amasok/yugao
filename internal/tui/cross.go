package tui

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 8 章): the registered
// repositories of a folder, read only to read; the other people's open pull requests; the
// sync of the user's own pull requests; and the way into a repository's screen and back.
// It writes only through app.Cross (the registration, the sync) and, after the user said
// yes to it, the migration done by the way in (CrossOptions.Enter).
//
// This file holds the model, its life (reading, syncing, going in and back) and Update.
// The drawing is in cross_render.go, the keys in cross_keys.go, the filters in
// cross_filter.go (#153, docs/design/tui-views.md).

// CrossOptions are what the cross-repo view runs on.
type CrossOptions struct {
	// Lang is the display language, decided once by cmd/yugao's decideLang. The zero
	// value is Japanese. A repository gone into gets its own (Options.Lang, from Enter).
	Lang i18n.Lang
	// AmbiguousWidth is Options.AmbiguousWidth for the view (#208).
	AmbiguousWidth int
	// Colors is Options.Colors for the view (#209), put in use by RunCross.
	Colors Colors
	Cross  CrossRepos
	// Folder is the launched folder's real path (used for folder scan tab and crumb).
	Folder string
	// Home is the user's home folder for shortening disambiguated paths ("": none, nothing
	// is shortened; wire.CrossServices.Home).
	Home string
	// Upper is the repository above the folder that was passed over ("" none).
	Upper string
	// ConfigFile is where the registration is kept, as shown (repos.toml, ~ for home).
	ConfigFile string
	// Version is this build's version of the store (the migration's confirmation).
	Version int
	// Enter builds the screen of the registered repository name, checking it again
	// first: its store opened without migrating it, or with migrate migrating it from
	// version from only (design.md 8.4, 8.5). close closes its store. The error's text is
	// shown as it is.
	Enter func(ctx context.Context, name string, migrate bool, from int) (opt Options, close func() error, err error)
	// Peek opens the registered repository name for the dashboard's preview
	// (dash_peek.go, design-dashboard.md 5 章): its store only when it is there and of this
	// version, never made nor migrated, with Review and Query only (nil: the preview shows
	// the counts only). close closes its store.
	Peek func(ctx context.Context, name string) (opt Options, close func() error, err error)
	// AutoLink looks at the changes ids of the registered repository name, and links those
	// whose pull request is sure to be theirs (app.Sync.AutoLink; its store is opened
	// without migrating it), giving how many it linked: nothing is asked, and what fails is
	// not said (nil: never; cross_auto_link.go).
	AutoLink func(ctx context.Context, by actor.Actor, name string, ids []string) int
	// Stamp is a repository's store's size and time (by Lstat): a store is read again
	// when its stamp changed (nil: never).
	Stamp func(name string) string
	// Poll is how often the stamps are looked at: 0 is every 2 seconds, below 0 never.
	Poll time.Duration
	// Auto is how often the others' pull requests are read and the own synced: 0 is every
	// 5 minutes, below 0 never (nor when the view opens: the tests).
	Auto time.Duration
	// Now is the clock (nil: time.Now).
	Now func() time.Time
	// Watches reads the agents' waits of every repository (wire.CrossServices.Watches; nil:
	// the dashboard says none), each Poll (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.4).
	Watches func() []app.Watch
	// AutoRequest reads whether yugao asks the watching agents about new GitHub comments by
	// itself ([agent] auto_request, wire.CrossServices.AutoRequest; nil: the preview says
	// nothing of it), with Watches.
	AutoRequest func() bool
	// OpenCommand is the user's command the overview's O runs ([open] command, opencmd.go;
	// nil: none): the view waits for its end, and gives it to the screens that have none.
	OpenCommand *OpenCommand
	// Nudge puts a line in the agents' terminals ([agent] notify, nudge.go; nil: none): the
	// view looks at it for all its screens, and gives it to those that have none.
	Nudge *Nudge
	// WebKeys is the key screen of the browser's approvals (W, webkeys.go).
	WebKeys WebKeys
	// StartPlanned builds the screen of the registered repository name to start the
	// review of the planned branch branch of its worktree dir in, checking the worktree
	// and git again first, its store made only when create (the user was shown there was
	// none), else opened without migrating it (openspec/changes/cross-planned design.md
	// 4.2), on base ("" the repository's default branch). The error's text is shown as it is.
	StartPlanned func(ctx context.Context, name, dir, branch, base string, create bool) (opt Options, close func() error, err error)
	// PlannedBases reads what that branch may be stacked on (openspec/changes/archive/2026-12-25-stacked-prs
	// design-local.md 2 章), entries the repository's layers as last read: no store is
	// opened. nil: the review starts on the default branch.
	PlannedBases func(ctx context.Context, name, dir, branch string, entries []readmodel.StackEntry) (readmodel.BaseChoices, error)
	// StartMine builds the screen of the registered repository name, which has no store, to
	// start the review of the user's own pull request number (head into base) in, checking
	// git on that base first and making the store only after the user was shown there was
	// none (openspec/changes/archive/2026-12-10-cross-organize design-read.md 8 章). A repository with a store
	// is gone into by Enter. The error's text is shown as it is.
	StartMine func(ctx context.Context, name string, number int, head, base string) (opt Options, close func() error, err error)
	// PlannedPoll is how often the planned branches are read again: 0 is every 30
	// seconds, below 0 never.
	PlannedPoll time.Duration
	// Repos is the registration screen's GitHub tab and the fetch with ghq get
	// (cross_register.go; nil: the folder tab alone, and no fetch).
	Repos RepoRegistrar
	// RunGet hands the terminal to ghq get of g (Repos.Fetched follows): done is given
	// whether it ran and what running it (or building it, when it did not run) gave.
	RunGet func(ctx context.Context, g app.RepoGet, done func(ran bool, err error) tea.Msg) tea.Cmd
	// Create builds the screen of the registered repository name, which has no store,
	// with its store made, after the user was shown there was none (design-tui.md 2 章).
	// The error's text is shown as it is.
	Create func(ctx context.Context, name string) (opt Options, close func() error, err error)
	// Worktrees reads the worktrees of the bare repository name to choose one of, and its
	// store only to read (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3 章; nil: none is
	// offered).
	Worktrees func(ctx context.Context, name string) (readmodel.RepoWorktrees, error)
	// EnterWorktree builds the screen of the bare repository name in its worktree wt (a
	// WorktreeRow's Open), looking for it again first, its store opened as how says. The
	// error's text is shown as it is.
	EnterWorktree func(ctx context.Context, name, wt string, how WorktreeEnter) (opt Options, close func() error, err error)
	// StartRepo is the key of the repository the TUI started in (a bare repository's,
	// openspec/changes/archive/2026-12-15-cross-repo-first design.md 2.2): the view opens on its screen 2,
	// esc going to screen 1. A key not registered (a bare repository of forms 1 and 2 looked
	// up by this view only) opens screen 1 with its worktrees offered. "" none: screen 1.
	StartRepo string
	// StartNotice is why the view opened instead of what the folder asked for (shown as
	// an error when it opens). "" none.
	StartNotice string
	// InputKeys are the keys [keys] sets for the inputs (Options.InputKeys): given to the
	// screens gone into whose Options have none.
	InputKeys map[string][]string
	// StartNotes are the notes of [keys] (InputKeyNotes), said after StartNotice when the
	// view opens (not as an error), or on the first repository's screen when the view goes
	// into one at once (Start, a bare repository's worktrees; input-keys design.md 3.1).
	StartNotes []string
	// Here is the repository the TUI started in (cross-repo-first design-inrepo.md; nil:
	// none): the view opens on its screen 2, its own screen run behind it (cross_here.go).
	Here *HereRepo
	// Start is what `yugao tui` was pointed at (start.go; the zero value: nothing).
	Start StartAt
	// Remote is the TUI's side of its socket (remote.go; nil: none): the places given
	// through it are taken by the view.
	Remote *Remote
	// Moved is the cleanup the TUI goes on with, opened again after it left a work tree
	// (RunCross's ErrMove; nil: it was not).
	Moved *Moved
	// Lane is the TUI's lane (`yugao tui --lane`, #221; "" none): section 4 starts
	// narrowed to it (approval-lane design-ui.md 1.2), the heading says it, and the
	// screens gone into get it (Options.Lane).
	Lane review.Lane
	// AutoMigrate migrates the store of the registered repository name from version from
	// (the one read) and closes it, with the checks and the copy of Enter's migration but
	// no git run, the user not asked ([store] migrate = "auto", #377,
	// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 3 章; nil: no store is migrated unasked).
	// The view calls it once for every store of an older yugao after its first reading
	// (cross_automig.go).
	AutoMigrate func(ctx context.Context, name string, from int) AutoMigrated
}

// HereRepo is the repository the TUI started in (openspec/changes/archive/2026-12-15-cross-repo-first
// design-inrepo.md).
type HereRepo struct {
	// Key is its key in the view's registration: its entry's, or its temporary entry's
	// while it is not registered.
	Key string
	// Options are its screen's, made in the folder the TUI started in as before: the
	// screen is made once, run behind screen 2 (the outbox sent, its pull requests synced)
	// and gone into from screen 2's rows, never closed by going back.
	Options Options
	// Registered reports whether Key is registered now (nil: never), read with the
	// registration.
	Registered func() bool
	// card is the merge's to show again elsewhere, set as RunCross ends with ErrMove.
	card *mergeCard
	// retry is what X was to remove, for the same (dash_merged.go).
	retry *readmodel.RetryPlan
}

// RunCross runs the cross-repo view on the terminal until the user quits.
// ErrMove: the work tree it started in is to be removed after a merge, and the caller opens
// the TUI again elsewhere.
func RunCross(ctx context.Context, opt CrossOptions) error {
	useColors(opt.Colors)
	// Ended with the view: it may be run again in the process, on the same socket (Remote).
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := NewCross(ctx, opt)
	_, err := tea.NewProgram(withGlyphs(c, opt.AmbiguousWidth), tea.WithContext(ctx)).Run()
	c.Close()
	if err == nil && c.moving {
		return ErrMove
	}
	return err
}

// crossPeekers is how many stores the view reads at once (design.md 9 章).
const crossPeekers = app.CrossPeekers

// CrossModel is the cross-repo view's state, and the repository's screen gone into.
type CrossModel struct {
	opt CrossOptions
	// sendPicks are what was put in and taken out of what to send, for every screen gone
	// into (Options.SendPicks).
	sendPicks SendPicks
	codeLexer *codeLexer // the same (Options.codeLexer)
	lang      i18n.Lang  // opt.Lang
	ctx       context.Context
	home      string
	realHome  string
	width     int
	height    int

	// gen numbers the view's times: it changes on going into a repository and on coming
	// back. The work of the view and of the screen gone into carries the number it was
	// started on, and what comes back on another number is dropped (design.md 8.4).
	gen int
	// bg is the context of the view's own work (the readings, the sync): it is stopped
	// before going into a repository.
	bg       context.Context
	bgCancel context.CancelFunc

	// What was read.
	watches []app.Watch // the agents' waits (watch.go)
	// autoRequest is CrossOptions.AutoRequest as last read, with watches.
	autoRequest bool
	reg         app.Registration
	regOK       bool
	regErr      string
	labels      map[string]string
	labelsFor   []app.RegisteredRepo
	repos       map[string]readmodel.CrossRepo // the last reading of each repository
	stamps      map[string]string
	queue       []string        // repositories to read
	peeking     map[string]bool // repositories being read
	others      *readmodel.Others
	othErr      string
	othBusy     bool
	othWait     bool // the last reading of the others' pull requests met GitHub's limit
	othAgain    bool // the registration changed while the others' pull requests were read
	syncBusy    bool
	linkBusy    bool                 // changes are looked at to link them (cross_auto_link.go)
	linkLooks   map[string]crossLook // the changes looked at, by registration key and id
	// The planned branches (cross_planned.go): nil before the first reading and when the
	// folder has no worktrees' place.
	planned   *readmodel.StatusPlanned
	planBusy  bool
	planAgain bool // asked for while a reading ran: read once more after it

	// The page shown (cross_repos.go): the dashboard or R's screen 1, and each page's state
	// while another is shown. The fields below (cursor … filter) are the page shown's.
	page  crossPage
	pages map[crossPage]pageState
	// Screen 1's rows: their order (registration keys), whether it waits to be sorted
	// again, and whether the repositories with nothing to do were unfolded.
	repoOrder   []string
	sortPending bool
	sortLive    bool // on opening: sorted as the stores come in, till the cursor is moved
	reposOpen   bool
	// regBusy is how many readings of the registration were started and not yet come back.
	regBusy int
	// startPending: the first registration was not read yet (StartRepo is looked for in it).
	startPending bool
	// notesIn: the view goes into a repository at once (opt.Start, or a bare repository's
	// worktrees offered on starting), its line below not seen: opt.StartNotes go to the
	// first screen gone into instead (input-keys design.md 3.1).
	notesIn bool

	// The screen's state.
	cursor    int
	selKey    string
	picked    bool // the user moved the cursor: till then it is on the first row
	off       int
	filter    string
	filtering bool
	status    string
	isErr     bool
	nudge     nudgeNow // the last news of an agent's terminal said in status (nudge.go)
	confirm   *confirmState
	wk        *webKeys   // the key screen of the browser's approvals (W)
	dash      *DashModel // the dashboard (dash.go): nil till d opens it
	// enterTab is the tab the dashboard's enter opens a change on (dash_preview.go).
	enterTab tabKind
	// enterAsk: the change opened next gets the screen of asking the agent (@, ask_agent.go).
	enterAsk bool
	// enterThen is run on the change opened next once its overview is read (dash_results.go).
	enterThen func(*Model) tea.Cmd
	// enterBand is the band of the confirmation screen enterThen asks for from outside
	// (dashSendFrom; "" none).
	enterBand string
	// enterHome: leaving the list enterThen opens comes back to the dashboard (dashSendFrom).
	enterHome bool
	// pressed counts the keys pressed, and enterPressed is it when the change was entered
	// (late_screen.go).
	pressed, enterPressed int

	help      bool
	pick      *regPickState
	mig       *migState
	opening   string    // "api を開いています…" while going in
	migrating bool      // going in migrates: no key is taken, not even q
	waitIn    *enterReq // going in once the view's work stopped
	// The migration on opening (cross_automig.go): auto till it ended or was given up (nil
	// then, and with no CrossOptions.AutoMigrate); autoWhy why a store was left, by
	// repository, till the TUI ends; othRedo: GitHub is read once more when the reading
	// stopped for the migration comes back.
	auto    *autoMig
	autoWhy map[string]string
	othRedo bool
	planAsk *planAsk // the confirmation to start a planned branch
	mineAsk *mineAsk // the confirmation to start one of the viewer's pull requests
	place   *placeInput
	unsaid  unsaid // what the next screen says (cross_tell.go)
	// The screen to choose a bare repository's worktree (cross_worktree.go), and the
	// worktree last gone into of each bare repository in this process.
	wtPick *wtPick
	lastWT map[string]string
	// The registration's GitHub tab and the fetch (cross_register.go).
	ghReg       *ghRegState
	places      *placePick
	getAsk      *getPlan
	getUnmov    error
	fetchQ      []app.RepoGet
	fetchFollow *fetchFollow
	fetchDone   []string

	// The repository's screen gone into.
	inner       *Model
	innerCancel context.CancelFunc
	innerClose  func() error
	leaving     bool // going back once the screen's syncs end
	// The repository's key and, for a bare one, the worktree it was gone into by. back is
	// where ! was pressed (section 4's esc), goWaits it while the screen is being left
	// (cross_waits.go).
	innerRepo, innerWT string
	back, goWaits      *waitsFrom

	// The screen of the repository the TUI started in (opt.Here, cross_here.go): run
	// behind screen 2, its notices shown on top of it (hereNote).
	here        *Model
	hereCancel  context.CancelFunc
	hereReg     bool // opt.Here.Key is registered, as last read
	hereNote    string
	hereNoteErr bool

	// The TUI leaves the work tree a merge's cleanup removes (merge_cleanup.go): the program
	// ends for it; what is said after it.
	moving bool
	moved  []movedLine

	// After a merge (dash_merged.go): card is the one just made; leftWhy how the steps of
	// the cleanups run here went, by change and step; leftSeq which X is waited for (a key
	// ends it); leftBusy while what is left is removed, with leftRun held (Close waits for
	// it, so that a worktree goes whole and is recorded).
	card     *mergeCard
	leftWhy  map[string]readmodel.CleanupDone
	leftSeq  int
	leftBusy bool
	leftRun  sync.Mutex

	// writes counts the view's own writes running (track, remote_activity.go); closed:
	// Close was called.
	writes int
	closed bool

	// peek is the dashboard's preview's screen of the row picked (dash_peek.go).
	peek dashPeek

	// start is what `yugao tui` was pointed at, till it is opened once (start.go).
	start *StartAt

	// The places given through the socket (remote.go): the one kept (held), when a key
	// was last pressed, when the view last went to one (and till when keys are dropped
	// after it), whether $EDITOR runs, and why the name was let go ("" not).
	arrived     *remoteArrived
	lastKey     time.Time
	movedAt     time.Time
	settleUntil time.Time
	editorOpen  bool
	remoteGone  string
	// The closing from outside (remote_quit.go): when the user last did something, and
	// whether the view decided to close (every message after it is dropped).
	lastUse  time.Time
	quitting bool
	// The y/N asked once what was being written closed (design-tui.md 3 章); what is said
	// before a y/N's text (a key refused); a y/N not brought up at once by a key of the
	// user's takes no y till askAfter (guardAsk; 5 章の 7).
	remoteAsk   *remoteAskState
	confirmNote string
	askAfter    time.Time
	// goneNow: the message being handled went to a place given (remoteGo); lateNow: it
	// brought up what waited (lateDue, startDue).
	goneNow, lateNow bool
	// late is the question waiting till the typing ends; lateQ is the one on show that came
	// late, and lateKey the repository it is about (late_ask.go).
	late    *crossLate
	lateQ   any
	lateKey string
	// unlooked: the view went to a place given by itself, and no key was pressed since: the
	// screen gone into marks nothing read (Model.unlooked, #255).
	unlooked bool

	// mu is held by Init, Update, View and Close: Close may be called on another goroutine
	// than the program's, which may still be drawing the screen gone into (#97).
	mu sync.Mutex
}

// enterReq is a repository to go into: change's overview opened when it is not "".
type enterReq struct {
	name, change string
	migrate      bool
	from         int
	// pr is another person's pull request to start reviewing once in (label: how the
	// confirmation named it).
	pr     int
	label  string
	expect string // the registration's owner/name the pull request was read of
	// plan is the planned branch to start once in (create: the store is made).
	// It is put on planBase ("" the default branch), the layers planLower under it (the
	// bottom one first) started before it.
	plan      *readmodel.PlannedRow
	planBase  termsafe.Text
	planLower []readmodel.BaseCandidate
	create    bool
	// mine is the number of the viewer's own pull request (head into base) to start once
	// in; expect is the registration's owner/name it was read of.
	mine       int
	head, base string
	// auto: the user was not asked about it (app.StartMineInput.Auto).
	auto bool
	// fresh: the repository has no store; it is made (CrossOptions.Create).
	fresh bool
	// wt is the worktree of a bare repository to go in by (CrossOptions.EnterWorktree):
	// "" for a repository with a work tree of its own.
	wt string
	// stay: the store is only migrated, and the view stays on screen 2 (the state row,
	// cross-repo-first design.md 3.2).
	stay bool
	// at: back to the screens ! was pressed on (cross_waits.go).
	at *screenPlace
}

// NewCross makes the cross-repo view on opt.
func NewCross(ctx context.Context, opt CrossOptions) *CrossModel {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Poll == 0 {
		opt.Poll = 2 * time.Second
	}
	if opt.Auto == 0 {
		opt.Auto = 5 * time.Minute
	}
	if opt.PlannedPoll == 0 {
		opt.PlannedPoll = 30 * time.Second
	}
	home := opt.Home // "": no home folder (it is not read here, design.md 2.1)
	if home != "" {
		home = filepath.Clean(home)
	}
	var realHome string
	if home != "" {
		if r, err := filepath.EvalSymlinks(home); err == nil {
			realHome = r
		}
	}
	c := &CrossModel{opt: opt, lang: opt.Lang, ctx: ctx, home: home, realHome: realHome, width: 80, height: 24, repos: map[string]readmodel.CrossRepo{},
		stamps: map[string]string{}, peeking: map[string]bool{}, lastWT: map[string]string{},
		pages: map[crossPage]pageState{}, sortPending: true, sortLive: true}
	// The first screen is the dashboard (tui-redesign stage 7b); screen 1 is R's
	// management of the repositories.
	c.page, c.dash = pageDash, newDash()
	if opt.StartRepo != "" {
		// Started in a bare repository: the dashboard of it alone (design.md 2.2).
		c.dash.setRepoAll(opt.StartRepo)
		c.startPending = true
	}
	if opt.Here != nil {
		// Started inside a repository: the dashboard of it alone, its own screen behind
		// it (design-inrepo.md 1 章): repo:<it> in each section, which f, / and F change.
		hctx, cancel := context.WithCancel(ctx)
		c.here, c.hereCancel = New(hctx, c.watchEditor(opt.Here.Options)), cancel
		c.here.holdClean = opt.Moved != nil // after the one gone on with (gotMoved)
		c.dash.setRepoAll(opt.Here.Key)
		c.startPending = false
	}
	if opt.Lane != "" {
		// A TUI of a lane: section 4 narrowed to it at first (approval-lane design-ui.md
		// 1.2).
		f := c.dash.filters[readmodel.DashApprovals].clone()
		f.lane = string(opt.Lane)
		c.dash.filters[readmodel.DashApprovals] = f
	}
	switch {
	case opt.Start.Approvals:
		// --approvals: section 4 (external-tools design-tui.md 1.2).
		c.dash.sec = readmodel.DashApprovals
	case opt.Start.pointed():
		s := opt.Start
		c.start = &s
		c.notesIn = len(opt.StartNotes) > 0
	}
	if opt.AutoMigrate != nil {
		// Pointed at something: not in this run (design.md 3 章).
		c.auto = &autoMig{skip: opt.Start.pointed()}
	}
	c.bg, c.bgCancel = context.WithCancel(ctx)
	return c
}

// Close closes the repository gone into, if any, and stops the screen of the repository
// started in (its store is the caller's to close).
func (c *CrossModel) Close() {
	defer func() {
		c.leftRun.Lock()
		defer c.leftRun.Unlock()
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.noteActivity()
	c.peekCloseNow()
	if c.inner != nil && c.inner != c.here {
		c.innerCancel()
		if c.innerClose != nil {
			c.innerClose()
		}
	}
	c.inner = nil
	if c.here != nil {
		c.hereCancel()
		c.here.closeWebKeys()
	}
	if c.wk != nil {
		c.wk.close()
		c.wk = nil
	}
	c.bgCancel()
}

// crossTicket is the view's time (CrossModel.gen) something was asked for at.
type crossTicket int

func (c *CrossModel) ticket() crossTicket { return crossTicket(c.gen) }

// slot takes what was asked for at the view's time now, while no repository is gone into.
func (c *CrossModel) slot() late.Slot[crossTicket] { return c.genSlot().If(c.inner == nil) }

// genSlot is slot that does not look at the repository gone into.
func (c *CrossModel) genSlot() late.Slot[crossTicket] { return late.At(c.ticket()) }

// Messages of the view. Each carries the view's time it was started on (its ticket); what
// is outside of the Reply is looked at whether it is taken or not.
type (
	regMsg  = late.Reply[crossTicket, regRead]
	regRead struct {
		reg app.Registration
		err error
		// hereReg: the repository started in is registered (opt.Here.Registered).
		hereReg bool
	}
	peekMsg struct {
		name string
		late.Reply[crossTicket, repoPeek]
	}
	repoPeek struct {
		stamp string
		repo  readmodel.CrossRepo
	}
	othersMsg  = late.Reply[crossTicket, othersRead]
	othersRead struct {
		others readmodel.Others
		err    error
		manual bool
	}
	crossSyncMsg = late.Reply[crossTicket, ownSynced]
	ownSynced    struct {
		res    readmodel.CrossSync
		err    error
		manual bool
	}
	crossWriteMsg struct {
		closePick bool  // the registration of the screen to choose
		err       error // told wherever the user is by then (cross_tell.go)
		late.Reply[crossTicket, crossWritten]
	}
	crossWritten struct {
		status string
		gone   string // the key of the repository unregistered ("" none)
	}
	pickMsg  = late.Reply[crossTicket, pickRead]
	pickRead struct {
		cs  app.Candidates
		err error
	}
	migPeekMsg struct {
		at   *crossSpot
		name string
		late.Reply[crossTicket, readmodel.CrossRepo]
	}
	enteredMsg  = late.Reply[crossTicket, enteredRepo]
	enteredRepo struct {
		req   enterReq
		opt   Options
		close func() error
		err   error
	}
	crossTickMsg struct{}
	crossAutoMsg struct{}
	// innerMsg is a message of the screen gone into on the view's time.
	innerMsg = late.Reply[crossTicket, tea.Msg]
)

// Init reads the registration, then the stores, the others' pull requests and syncs.
func (c *CrossModel) Init() tea.Cmd {
	c.mu.Lock()
	defer c.mu.Unlock()
	cmds := []tea.Cmd{c.loadReg(), c.tick(), c.plannedTick(), c.remoteWait(), c.readWatches(), c.goOn(), c.openWait(), c.opt.Nudge.tick(c.ctx)}
	c.notePlace()
	if c.here != nil {
		// Its screen's sending and syncs run behind screen 2 (design-inrepo.md 2 章).
		cmds = append(cmds, c.wrapHere(c.here.Init()))
	}
	if c.opt.StartNotice != "" {
		c.status, c.isErr = c.opt.StartNotice, true
	}
	if len(c.opt.StartNotes) > 0 {
		c.status = withStartNotes(c.lang, c.status, c.opt.StartNotes)
	}
	if c.opt.Auto > 0 {
		cmds = append(cmds, c.readOthers(false), c.syncOwn(false), c.autoTick())
	}
	return tea.Batch(cmds...)
}

func (c *CrossModel) tick() tea.Cmd {
	if c.opt.Poll < 0 || c.opt.Stamp == nil {
		return nil
	}
	return tea.Tick(c.opt.Poll, func(time.Time) tea.Msg { return crossTickMsg{} })
}

func (c *CrossModel) autoTick() tea.Cmd {
	if c.opt.Auto < 0 {
		return nil
	}
	return tea.Tick(c.opt.Auto, func(time.Time) tea.Msg { return crossAutoMsg{} })
}

func (c *CrossModel) loadReg() tea.Cmd {
	at, ctx, cross := c.ticket(), c.bg, c.opt.Cross
	var registered func() bool
	if c.opt.Here != nil {
		registered = c.opt.Here.Registered
	}
	c.regBusy++
	return func() tea.Msg {
		reg, err := cross.Registration(ctx)
		r := regRead{reg: reg, err: err}
		if registered != nil {
			r.hereReg = registered()
		}
		return late.Of(at, r)
	}
}

// readAll reads every registered repository again.
func (c *CrossModel) readAll() tea.Cmd {
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		if r.Form == app.FormMissing {
			delete(c.peeking, rk)
			c.repos[rk] = readmodel.CrossRepo{
				Key:       rk,
				Name:      r.Name,
				GitHub:    r.GitHub,
				Status:    readmodel.CrossMissing,
				Reason:    termsafe.TextOf(tCrossMissing.In(c.lang)),
				ReadAt:    c.opt.Now(),
				Worktrees: -1,
			}
			continue
		}
		c.enqueue(rk)
	}
	return c.startPeeks()
}

func (c *CrossModel) enqueue(name string) {
	for _, q := range c.queue {
		if q == name {
			return
		}
	}
	c.queue = append(c.queue, name)
}

// startPeeks starts the queued readings, crossPeekers at once; a repository being read is
// not read twice at once (it is read again after).
func (c *CrossModel) startPeeks() tea.Cmd {
	if c.inner != nil || c.waitIn != nil || c.opening != "" {
		return nil
	}
	var cmds []tea.Cmd
	var rest []string
	for _, name := range c.queue {
		if c.peeking[name] || len(c.peeking) >= crossPeekers {
			rest = append(rest, name)
			continue
		}
		c.peeking[name] = true
		stamp := ""
		if c.opt.Stamp != nil {
			stamp = c.opt.Stamp(name)
		}
		at, ctx, cross := c.ticket(), c.bg, c.opt.Cross
		cmds = append(cmds, func() tea.Msg {
			return peekMsg{name: name, Reply: late.Of(at, repoPeek{stamp: stamp, repo: cross.Peek(ctx, name)})}
		})
	}
	c.queue = rest
	return tea.Batch(cmds...)
}

// readOthers reads the other people's open pull requests (manual: the user's g, whose
// refusal is told).
func (c *CrossModel) readOthers(manual bool) tea.Cmd {
	if c.othBusy {
		return nil
	}
	c.othBusy = true
	at, ctx, cross := c.ticket(), c.bg, c.opt.Cross
	return func() tea.Msg {
		var o readmodel.Others
		var err error
		if manual {
			o, err = cross.OthersTryOrg(ctx)
		} else {
			o, err = cross.Others(ctx)
		}
		return late.Of(at, othersRead{others: o, err: err, manual: manual})
	}
}

// readOthersAgain reads the others' pull requests after the registration changed; one
// reading already running is followed by another (it may have read the registration before).
func (c *CrossModel) readOthersAgain() tea.Cmd {
	if c.opt.Here != nil {
		return nil // inside a repository: on opening and g only (design-inrepo.md 3 章)
	}
	if c.othBusy {
		c.othAgain = true
		return nil
	}
	return c.readOthers(false)
}

// githubSet is the GitHub owner/name of every registered repository, lower case and sorted.
func githubSet(r app.Registration) string {
	var s []string
	for _, x := range r.Repos {
		if x.GitHub != "" {
			s = append(s, strings.ToLower(x.GitHub))
		}
	}
	slices.Sort(s)
	return strings.Join(slices.Compact(s), "\n")
}

// syncOwn syncs the user's own pull requests (force: the user's g).
func (c *CrossModel) syncOwn(force bool) tea.Cmd {
	if c.syncBusy {
		return nil
	}
	c.syncBusy = true
	at, ctx, cross := c.ticket(), c.bg, c.opt.Cross
	return func() tea.Msg {
		res, err := cross.SyncOwn(ctx, me, force)
		return late.Of(at, ownSynced{res: res, err: err, manual: force})
	}
}

// idle reports whether none of the view's work that opens a store runs.
func (c *CrossModel) idle() bool {
	return len(c.peeking) == 0 && !c.syncBusy && !c.planBusy && !c.linkBusy
}

func (c *CrossModel) setStatus(s string) { c.status, c.isErr = s, false }

func (c *CrossModel) setErr(err error) { c.status, c.isErr = termsafe.ErrorText(err).String(), true }

// Update handles a message: the screen gone into gets its own.
func (c *CrossModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.noteActivity() // on every way out (before the unlock)
	if c.quitting {
		return c, nil
	}
	if q, ok := msg.(quitMsg); ok {
		// Before all else: startDue or moveDue would begin something in the same message.
		return c, c.quit(q)
	}
	if _, key := msg.(tea.KeyPressMsg); key {
		// Also one dropped or taken before the screen gone into sees it.
		c.pressed++
		if c.inner != nil {
			c.inner.pressed++
		}
	}
	if c.inner != nil {
		c.inner.outAsk = c.remoteAsk != nil
	}
	if c.noteInput(msg) {
		// Just gone to a place given (remote.go): the keys typed meanwhile are dropped.
		return c, nil
	}
	c.goneNow, c.lateNow = false, false
	q0 := c.question()
	seen := c.looked(msg)
	cmd := tea.Batch(seen, c.update(msg))
	c.afterUpdate()
	_, tick := msg.(crossTickMsg)
	// (autoDue before startDue: it says so when the place pointed at keeps it from running)
	cmd = tea.Batch(cmd, c.autoDue(), c.peekSync(tick), c.dashResSync(tick), c.startDue(), c.lateDue(), c.moveDue(), c.cardDue())
	// (after startDue and lateDue: a y/N they bring up is guarded at once)
	c.guardAsk(msg, q0)
	c.remoteAfter()
	c.notePlace()
	return c, cmd
}

func (c *CrossModel) update(msg tea.Msg) tea.Cmd {
	_, cmd := c.updateMsg(msg)
	return cmd
}

func (c *CrossModel) updateMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case crossTrackedMsg:
		c.writes-- // (before its gen is looked at)
		return c.updateMsg(msg.msg)
	case tea.WindowSizeMsg:
		c.width, c.height = msg.Width, msg.Height
		var behind tea.Cmd
		if c.here != nil && c.inner != c.here {
			behind = c.forwardHere(msg)
		}
		if c.inner != nil {
			return c, tea.Batch(behind, c.forward(msg))
		}
		return c, behind
	case innerMsg:
		return c, c.gotInner(msg)
	case remoteMsg:
		return c, tea.Batch(c.remote(msg), c.remoteWait())
	case remoteNoteMsg:
		c.remoteNote(msg)
		return c, c.remoteWait()
	case editorClosedMsg:
		c.editorOpen = false
		return c.updateMsg(msg.msg)
	case openDoneMsg:
		c.gotOpenDone(msg)
		return c, c.openWait()
	case nudgeTickMsg:
		return c, c.gotNudge()
	case prevMsg:
		return c, c.gotPeek(msg)
	case peekTickMsg:
		return c, c.peekTick(msg)
	case peekOpenedMsg:
		return c, c.peekOpened(msg)
	case dashCanceledMsg:
		return c, c.dashCanceled(msg)
	case dashResMsg:
		c.gotDashRes(msg)
		return c, nil
	case hereMsg:
		return c, c.gotHere(msg)
	case movedMsg:
		return c, c.gotMoved(msg)
	case leftAskMsg:
		return c, c.gotLeftAsk(msg)
	case leftDoneMsg:
		return c, c.gotLeftDone(msg)
	case followLeftMsg:
		return c, c.gotFollowLeft(msg)
	case crossTickMsg:
		return c, tea.Batch(c.watch(), c.readWatches(), c.tick())
	case crossWatchMsg:
		c.watches, c.autoRequest = msg.ws, msg.auto
		return c, nil
	case crossAutoMsg:
		var cmd tea.Cmd
		if c.inner == nil && c.waitIn == nil && c.opening == "" {
			cmd = c.syncOwn(false)
			if c.opt.Here == nil {
				// Inside a repository, GitHub's list is read on opening and g only
				// (design-inrepo.md 3 章).
				cmd = tea.Batch(c.readOthers(false), cmd)
			}
		}
		return c, tea.Batch(cmd, c.autoTick())
	case regMsg:
		c.regBusy = max(c.regBusy-1, 0)
		read, ok := msg.Take(c.slot())
		if !ok {
			return c, nil
		}
		if read.err != nil {
			c.regErr = termsafe.ErrorText(read.err).String()
			return c, nil
		}
		// A repository registered (or removed) since: the others' pull requests are read
		// again at once (#42), not at the next automatic reading.
		var again tea.Cmd
		if c.regOK && c.opt.Auto >= 0 && githubSet(c.reg) != githubSet(read.reg) {
			again = c.readOthersAgain()
		}
		// Preserve any previously known label for the gone filter before replacing c.reg.
		goneDash := map[string]string{}
		if c.dash != nil {
			for _, k := range c.dash.filterRepos() {
				goneDash[k] = c.repoLabel(k, "")
			}
		}
		c.reg, c.regOK, c.regErr = read.reg, true, ""
		c.hereReg = read.hereReg
		c.labels = c.computeRepoLabels()
		c.labelsFor = slices.Clone(c.reg.Repos)
		keys := map[string]bool{}
		for _, r := range read.reg.Repos {
			keys[r.RepoKey()] = true
		}
		for k := range c.repos {
			if !keys[k] {
				delete(c.repos, k)
				delete(c.stamps, k)
			}
		}
		var startWT tea.Cmd
		if c.startPending {
			c.startPending = false
			if c.dash != nil && c.opt.StartRepo != "" && !keys[c.opt.StartRepo] {
				// A bare repository not registered (forms 1 and 2): the dashboard of every
				// repository, with its worktrees offered as before (design-tui.md 3.1).
				c.dash.dropRepos(func(k string) bool { return k != c.opt.StartRepo })
				startWT = c.toWorktree(c.opt.StartRepo, wtFollow{})
				c.notesIn = c.notesIn || len(c.opt.StartNotes) > 0
			}
		}
		if d := c.dash; d != nil {
			if gone := d.dropRepos(func(k string) bool { return keys[k] || c.isHere(k) }); gone != "" {
				// The registration of the repositories a section was narrowed to is gone:
				// every repository's.
				c.setStatus(tDashRepoGone.F(c.lang, goneDash[gone]))
			}
		}
		c.clamp()
		return c, tea.Batch(c.readAll(), again, c.readPlanned(), startWT)
	case dashGMsg:
		return c, c.dashGDone(msg)
	case peekMsg:
		delete(c.peeking, msg.name)
		var plan tea.Cmd
		if read, ok := msg.Take(c.slot()); ok {
			// A store read again because it changed: its planned branches may have too.
			if prev, ok := c.stamps[msg.name]; ok && prev != read.stamp {
				plan = c.readPlanned()
			}
			c.repos[msg.name] = read.repo
			c.stamps[msg.name] = read.stamp
			c.clamp()
		}
		return c, tea.Batch(plan, c.next())
	case plannedMsg:
		return c, c.gotPlanned(msg)
	case planBasesMsg:
		c.gotPlanBases(msg)
		return c, nil
	case placeCheckedMsg:
		return c, c.gotPlaceChecked(msg)
	case plannedTickMsg:
		return c, tea.Batch(c.readPlanned(), c.plannedTick())
	case othersMsg:
		c.othBusy = false
		read, ok := msg.Take(c.slot())
		if !ok {
			if c.othRedo && c.inner == nil {
				// Stopped for the migration on opening: read now (cross_automig.go).
				c.othRedo = false
				var again tea.Cmd
				if c.others == nil {
					again = c.readOthers(false)
				}
				return c, tea.Batch(again, c.next())
			}
			return c, c.next()
		}
		c.othRedo = false
		if c.othAgain {
			// The registration changed while this reading ran: what it read shows (it may have
			// read the new registration already, and then the next is refused), and read once
			// more.
			c.othAgain = false
			if read.err == nil {
				o := read.others
				c.others, c.othErr = &o, ""
				c.clamp()
			}
			return c, tea.Batch(c.readOthers(false), c.next())
		}
		var w *app.WaitError
		c.othWait = errors.As(read.err, &w)
		switch {
		case errors.As(read.err, &w) && c.opt.Here != nil:
			// Inside a repository it is read on opening and g only: when it may be read
			// again is said either way (design-inrepo.md 3 章).
			c.setStatus(hereWait(c.lang, w))
		case errors.As(read.err, &w):
			if read.manual {
				c.setStatus(termsafe.ErrorText(w).String())
			}
		case errors.Is(read.err, context.Canceled):
		case read.err != nil:
			c.othErr = termsafe.ErrorText(read.err).String()
		default:
			o := read.others
			c.others, c.othErr = &o, ""
			c.clamp()
		}
		return c, c.next()
	case crossLinkMsg:
		return c, c.gotCrossLinked(msg)
	case crossSyncMsg:
		c.syncBusy = false
		done, ok := msg.Take(c.slot())
		if !ok {
			return c, c.next()
		}
		var w *app.WaitError
		switch {
		case errors.As(done.err, &w):
			if done.manual {
				c.setStatus(termsafe.ErrorText(w).String())
			}
		case errors.Is(done.err, app.ErrCrossSyncRunning), errors.Is(done.err, context.Canceled):
		case done.err != nil:
			c.setErr(done.err)
		case done.res.Synced > 0:
			// What the sync wrote shows (the stamps would show it too, a moment later).
			for _, r := range c.reg.Repos {
				c.enqueue(r.RepoKey())
			}
		}
		return c, c.next()
	case ghOwnerMsg:
		c.gotOwner(msg)
		return c, nil
	case ghSearchMsg:
		c.gotSearch(msg)
		return c, nil
	case regLookMsg:
		return c, c.gotRegLook(msg)
	case regPlanMsg:
		if p, ok := msg.Take(c.genSlot().If(c.ghReg != nil)); ok {
			c.ghReg.busy = false
			c.askGet(p.plan, p.unmov)
		}
		return c, nil
	case regWrittenMsg:
		return c, c.gotRegWritten(msg)
	case rowLookMsg:
		return c, c.askLate(msg.key, msg.at, func() tea.Cmd { return c.gotRowLook(msg) })
	case getRanMsg:
		return c, c.gotGetRan(msg)
	case fetchedMsg:
		return c, c.gotFetched(msg)
	case fetchPeekMsg:
		return c, c.askLate(msg.key, msg.at, func() tea.Cmd { return c.gotFetchPeek(msg) })
	case crossWriteMsg:
		switch {
		case msg.closePick && c.ghReg != nil && len(c.ghReg.chosen) > 0:
			// Registered from the folder tab: what the GitHub tab chose stays (design-tui.md 1.1).
			c.pick, c.ghReg.away = nil, false
		case msg.closePick:
			c.closeRegister()
		}
		done, ok := msg.Take(c.slot())
		if !ok {
			// Gone into a repository meanwhile: coming back reads the registration again.
			if msg.err != nil {
				c.tellErr(msg.err)
			}
			return c, nil
		}
		if msg.err != nil {
			c.setErr(msg.err)
		} else {
			if done.gone != "" && c.isHere(done.gone) {
				// x on R's row of the repository started in: it is read by the temporary
				// entry alone now, back on its dashboard (a registers it again).
				c.toPage(pageDash)
			}
			c.setStatus(done.status)
		}
		return c, c.loadReg()
	case pickMsg:
		return c, c.gotPick(msg)
	case migPeekMsg:
		delete(c.peeking, msg.name)
		return c, tea.Batch(c.askLate(msg.name, msg.at, func() tea.Cmd { return c.gotMigPeek(msg) }), c.next())
	case enteredMsg:
		return c, c.entered(msg)
	case autoMigMsg:
		return c, c.gotAutoMig(msg)
	case wtListMsg:
		return c, c.askLate(msg.key, msg.at, func() tea.Cmd { return c.gotWorktrees(msg) })
	case wkMsg:
		if c.wk == nil || msg.owner() != c.wk {
			if c.inner != nil {
				return c, c.forward(msg)
			}
			return c, nil
		}
		return c, c.wk.update(msg)
	case tea.PasteMsg:
		if c.inner == nil {
			return c, c.pasted(msg)
		}
	case tea.KeyPressMsg:
		if cmd, took := c.remoteKey(msg); took {
			return c, cmd
		}
		if c.inner != nil {
			return c, c.innerKey(msg)
		}
		return c, c.key(msg)
	}
	if c.inner != nil {
		return c, c.forward(msg)
	}
	return c, nil
}

// next goes on once some of the view's work ended: into the repository waited for, or
// the next readings.
func (c *CrossModel) next() tea.Cmd {
	if c.waitIn != nil && c.idle() {
		req := *c.waitIn
		c.waitIn = nil
		cmd := c.doEnter(req)
		if c.opening == "" { // it cannot be gone into
			c.sayUnsaid()
		}
		return cmd
	}
	if a := c.auto; a != nil && a.running && a.waiting && c.idle() {
		return c.autoNext()
	}
	return tea.Batch(c.startPeeks(), c.autoLinkMine())
}

// watch reads again the repositories whose stores' stamps changed (design.md 8.3).
func (c *CrossModel) watch() tea.Cmd {
	if c.inner != nil || c.waitIn != nil || c.opening != "" || c.opt.Stamp == nil || !c.regOK {
		return nil
	}
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		if c.peeking[rk] {
			continue
		}
		if s, ok := c.stamps[rk]; ok && s != c.opt.Stamp(rk) {
			c.enqueue(rk)
		}
	}
	return c.startPeeks()
}

// enter goes into the registered repository of req, once the view's work stopped
// (design.md 5.4 の「同じプロセス」): the readings and the sync are stopped first, and
// waited for.
func (c *CrossModel) enter(req enterReq) tea.Cmd {
	c.enterPressed, c.unsaid = c.pressed, unsaid{}
	if c.goWaits = nil; !c.onWaits() {
		c.back = nil // (from elsewhere than what waits: the place of the ! before is left)
	}
	// The preview's screen is closed first: the screen gone into opens its own store.
	c.peekCloseNow()
	if c.isHere(req.name) {
		// Its screen is there already: gone into at once (design-inrepo.md 1 章).
		c.bgCancel()
		c.gen++
		c.queue = nil
		return c.enterHere(req)
	}
	c.bgCancel()
	// What the stopped work brings back is dropped: the rows stay as they were read.
	c.gen++
	c.queue = nil
	c.migrating = req.migrate
	label := c.repoLabel(req.name, "")
	if req.migrate {
		c.opening = tCrossMigrating.F(c.lang, label)
	} else {
		c.opening = tCrossOpening.F(c.lang, label)
	}
	if !c.idle() {
		c.waitIn = &req
		return nil
	}
	return c.doEnter(req)
}

func (c *CrossModel) doEnter(req enterReq) tea.Cmd {
	at, ctx, enter := c.ticket(), c.ctx, c.opt.Enter
	if req.plan != nil {
		start := c.opt.StartPlanned
		if start == nil {
			c.opening = ""
			c.resumeBG()
			c.setStatus(tCrossNoPlanned.In(c.lang))
			return nil
		}
		row, create := *req.plan, req.create
		return func() tea.Msg {
			opt, closeFn, err := start(ctx, req.name, row.OpenDir().String(), row.Head.String(), req.planBase.String(), create)
			return late.Of(at, enteredRepo{req: req, opt: opt, close: closeFn, err: err})
		}
	}
	if req.wt != "" {
		// A bare repository, by one of its worktrees (design-tui.md 3 章).
		in := c.opt.EnterWorktree
		if in == nil {
			c.opening = ""
			c.resumeBG()
			c.setStatus(tWtNoWay.In(c.lang))
			return nil
		}
		how := WorktreeEnter{Migrate: req.migrate, From: req.from, Create: req.fresh}
		if req.mine > 0 && req.create {
			how.Create, how.Mine, how.Head, how.Base = true, req.mine, req.head, req.base
		}
		return func() tea.Msg {
			opt, closeFn, err := in(ctx, req.name, req.wt, how)
			return late.Of(at, enteredRepo{req: req, opt: opt, close: closeFn, err: err})
		}
	}
	if req.mine > 0 && req.create {
		start := c.opt.StartMine
		if start == nil {
			c.opening = ""
			c.resumeBG()
			c.setStatus(tMineNoStart.In(c.lang))
			return nil
		}
		return func() tea.Msg {
			opt, closeFn, err := start(ctx, req.name, req.mine, req.head, req.base)
			return late.Of(at, enteredRepo{req: req, opt: opt, close: closeFn, err: err})
		}
	}
	if req.fresh {
		create := c.opt.Create
		if create == nil {
			c.opening = ""
			c.resumeBG()
			c.setStatus(tRowNoCreate.In(c.lang))
			return nil
		}
		return func() tea.Msg {
			opt, closeFn, err := create(ctx, req.name)
			return late.Of(at, enteredRepo{req: req, opt: opt, close: closeFn, err: err})
		}
	}
	if enter == nil {
		c.opening = ""
		c.resumeBG()
		c.setStatus(tCrossNoEnter.In(c.lang))
		return nil
	}
	return func() tea.Msg {
		opt, closeFn, err := enter(ctx, req.name, req.migrate, req.from)
		return late.Of(at, enteredRepo{req: req, opt: opt, close: closeFn, err: err})
	}
}

// resumeBG starts the view's work again on a new context.
func (c *CrossModel) resumeBG() {
	c.bg, c.bgCancel = context.WithCancel(c.ctx)
}

// entered opens the repository's screen made for got, or says why it could not.
func (c *CrossModel) entered(got enteredMsg) tea.Cmd {
	c.opening, c.migrating = "", false
	defer c.sayUnsaid() // (a write that failed on the way in)
	msg, ok := got.TakeOr(c.slot(), func(e enteredRepo) {
		if e.err == nil && e.close != nil {
			e.close()
		}
	})
	if !ok {
		return nil
	}
	if msg.err != nil {
		c.resumeBG()
		// Not opened: what the dashboard asked of the change opened is dropped (@, the tab).
		c.enterTab, c.enterAsk, c.enterThen, c.enterBand, c.enterHome = tabOverview, false, nil, "", false
		c.status, c.isErr = termsafe.ErrorText(msg.err).String(), true
		// The readings stopped for going in are dropped: every repository is read again.
		return tea.Batch(c.readAll(), c.othersIfUnread(), c.readPlanned())
	}
	if msg.req.stay {
		// Migrated from screen 2's state row: its store closed again, and screen 2 read again.
		c.resumeBG()
		if msg.close != nil {
			if err := msg.close(); err != nil {
				c.setErr(err)
			} else {
				c.setStatus(tRepoMigrated.F(c.lang, c.repoLabel(msg.req.name, "")))
			}
		}
		return tea.Batch(c.readAll(), c.othersIfUnread(), c.readPlanned())
	}
	c.gen++
	if msg.req.wt != "" {
		c.lastWT[msg.req.name] = msg.req.wt
	}
	ictx, cancel := context.WithCancel(c.ctx)
	opt := msg.opt
	opt.Crumb = termsafe.Visible(baseName(c.opt.Folder)) + " ›"
	opt.Scope = c.scopeOf(msg.req.name)
	// From a row of the dashboard that opens an overview, its esc comes back here
	// (design.md 4 章).
	req := msg.req
	opt.BackFromOverview = c.page == pageDash && (req.change != "" || req.pr > 0 || req.plan != nil || req.mine > 0)
	if req.at != nil {
		opt.BackFromOverview = req.at.home
	}
	if opt.InputKeys == nil {
		opt.InputKeys = c.opt.InputKeys
	}
	opt.StartNotes = nil
	if c.notesIn {
		// Gone into at once on starting: the notes the view's line had (design.md 3.1).
		opt.StartNotes, c.notesIn = c.opt.StartNotes, false
	}
	in := New(ictx, c.watchEditor(opt))
	in.width, in.height, in.unlooked = c.width, c.height, c.unlooked
	c.inner, c.innerCancel, c.innerClose, c.leaving = in, cancel, msg.close, false
	c.innerRepo, c.innerWT = req.name, req.wt
	c.status, c.moved = "", nil
	cmds := []tea.Cmd{in.Init()}
	switch {
	case req.at != nil:
		cmds = append(cmds, in.putBack(req.at))
	case msg.req.change != "":
		cmds = append(cmds, c.openAt(in, msg.req.change))
	case msg.req.pr > 0:
		cmds = append(cmds, in.startTheirs(msg.req.pr, msg.req.label, msg.req.expect))
	case msg.req.plan != nil:
		cmds = append(cmds, in.startPlannedOn(msg.req.plan.Head, msg.req.planBase, msg.req.planLower))
	case msg.req.mine > 0:
		cmds = append(cmds, in.startMine(msg.req.startMine()))
	}
	return c.wrap(c.gen, tea.Batch(cmds...))
}

// leave closes the repository's screen and goes back to the view, read again.
func (c *CrossModel) leave() tea.Cmd {
	defer c.waitsDue() // (last: ! goes to section 4, whatever else is shown after leaving)
	if c.takeCard(c.inner) {
		defer c.toDashMine() // the merge just sent from it (dash_merged.go)
	}
	if c.inner == c.here {
		return c.leaveHere()
	}
	follow := c.followLeft(c.inner, c.innerClose)
	c.innerCancel()
	if c.unsaid.text != "" {
		c.setStatus("") // (of before it was gone into)
	}
	if c.innerClose != nil && follow == nil {
		if err := c.innerClose(); err != nil {
			c.setErr(err)
		}
	}
	c.inner, c.innerClose, c.leaving = nil, nil, false
	c.sayUnsaid()
	c.gen++
	c.resumeBG()
	return tea.Batch(c.loadReg(), c.othersIfUnread(), follow)
}

// othersIfUnread reads the others' pull requests when their first reading was stopped by
// going into a repository (the next would be 5 minutes later).
func (c *CrossModel) othersIfUnread() tea.Cmd {
	if c.others != nil || c.othErr != "" || c.opt.Auto < 0 || c.opt.Here != nil {
		return nil
	}
	return c.readOthers(false)
}

// forward gives msg to the screen gone into, and goes back once it may when waiting to.
func (c *CrossModel) forward(msg tea.Msg) tea.Cmd {
	if c.inner == c.here {
		return c.forwardHere(msg)
	}
	_, cmd := c.inner.Update(msg)
	cmd = c.wrap(c.gen, cmd)
	if c.inner.moveOut {
		c.leaving = false // moveDue goes back, and cleans up before the store is closed
	}
	if c.leaving {
		c.saidLeaving(msg)
	}
	if c.leaving && !c.inner.syncingNow() && !c.inner.sendingNow() && c.inner.inflight == 0 {
		return tea.Batch(cmd, c.leave())
	}
	return cmd
}

// teaPkg is Bubble Tea's package: its messages (quitting, running the editor, …) are for
// the program, not the screens.
var teaPkg = reflect.TypeOf(tea.QuitMsg{}).PkgPath()

var cmdType = reflect.TypeOf((tea.Cmd)(nil))

// wrap makes cmd's message one of the screen gone into on the view's time gen.
func (c *CrossModel) wrap(gen int, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg { return late.Of(crossTicket(gen), cmd()) }
}

// gotInner handles a message of the screen gone into: one of another time is dropped
// (design.md 8.4); a batch or a sequence of commands is run with each wrapped; Bubble
// Tea's own go back to the program.
func (c *CrossModel) gotInner(got innerMsg) tea.Cmd {
	msg, ok := got.Take(c.genSlot().If(c.inner != nil))
	if !ok || msg == nil {
		return nil
	}
	if _, ok := msg.(navOutMsg); ok {
		return c.backOut()
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		cmds := make([]tea.Cmd, len(b))
		for i, cmd := range b {
			cmds[i] = c.wrap(c.gen, cmd)
		}
		return tea.Batch(cmds...)
	}
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Slice && v.Type().Elem() == cmdType { // tea.Sequence
		cmds := make([]tea.Cmd, v.Len())
		for i := range cmds {
			cmds[i] = c.wrap(c.gen, v.Index(i).Interface().(tea.Cmd))
		}
		return tea.Sequence(cmds...)
	}
	if t := reflect.TypeOf(msg); t.PkgPath() == teaPkg || (t.Kind() == reflect.Pointer && t.Elem().PkgPath() == teaPkg) {
		return func() tea.Msg { return msg }
	}
	return c.forward(msg)
}

// atTop reports whether the screen is the list with nothing on top of it and no filter:
// esc there goes back to the cross-repo view.
func (m *Model) atTop() bool {
	l, ok := m.top().(*listView)
	return ok && !m.stopped(stopsScreen) && l.atTop()
}

// atOverview reports whether the list and the review screen are the only screens, with
// nothing over it (cross-repo-first design.md 4 章): on its overview's tab, or on its diff's
// where esc and q leave the review screen (no range begun, not the fix commits' diff).
func (m *Model) atOverview() bool {
	if len(m.stack) != 2 {
		return false
	}
	_, list := m.stack[0].(*listView)
	ov := false
	switch v := m.stack[1].(type) {
	case *overviewView:
		ov = true
	case *tabsView:
		d := v.diff
		ov = v.cur == tabOverview || v.cur == tabComments || (v.cur == tabDiff && d.anchor < 0 && d.rng.mode != app.RangeThread)
	}
	return list && ov && !m.stopped(stopsScreen)
}

// sendingNow reports whether something is being sent to GitHub (the outbox, a merge, an
// approval, the fast-forward).
func (m *Model) sendingNow() bool {
	ff, mrg := viewOf[*ffView](m), viewOf[*mergeView](m)
	snd, pub := viewOf[*sendAllView](m), viewOf[*pubView](m)
	ed := viewOf[*editView](m)
	lst := m.toSendView()
	return (lst != nil && lst.busy) || m.sending || m.cleaning || (ff != nil && ff.busy) || (mrg != nil && mrg.busy) || (pub != nil && pub.busy) ||
		(snd != nil && snd.busy) || (ed != nil && ed.busy)
}

// syncingNow reports whether a pull request is being synced.
func (m *Model) syncingNow() bool { return len(m.gh.syncing) > 0 }
