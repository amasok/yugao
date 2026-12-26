package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The bounds of waiting for a working agent (openspec/changes/archive/2026-12-26-agent-nudge design-agents.md
// 2 章).
const (
	nudgeLookEvery = 5 * time.Second
	nudgeWaitMax   = 30 * time.Minute
	maxNudgeWaits  = 20
	nudgeFrees     = 2 // how many looks in a row it must be free
	nudgeUnreads   = 3 // how many looks in a row may fail before it is looked for again
	maxNudgePasted = 200
)

// NudgeSee reads what became of an ask (Query.NudgeLook of its repository).
type NudgeSee func(ctx context.Context, ask NudgeAsk) (NudgeLook, error)

// NudgeDeskOptions make a NudgeDesk.
type NudgeDeskOptions struct {
	// Kind is the terminal program's name. Panes is nil when there is none to use, and
	// Missing says why then (NudgeNoTerminal, NudgeTwo): no program is run, and an ask whose
	// turn comes ends with it.
	Kind    string
	Panes   AgentPanes
	Missing NudgeWhy

	Places  NudgePlaces
	Targets NudgeTargets
	Self    NudgeSelf
	// Watches are the agents' waits, as the log keeps them.
	Watches func() []Watch
	Clock   Clock
	// Enter is [agent] notify = "submit": Enter is pressed after the line, which is put by
	// the user's y only, whatever Alone is.
	Enter bool
	// Alone is NudgeAlone.
	Alone bool
}

// NudgeDesk keeps, for one running TUI, what the user handed over or asked until an agent
// has it, and puts the line in a terminal when its turn comes (never with Enter: the user is
// told then) or the user says so. Only the
// TUI is given one (internal/archtest). Nothing of it but the user's choices of screens
// outlives the program: a line is never put for something of an earlier run.
//
// The calls that reach the terminal run one at a time, so a line is never put twice by two
// of them; they may take seconds, so the TUI calls them outside its own turn.
type NudgeDesk struct {
	o    NudgeDeskOptions
	find nudgeFind

	work sync.Mutex // held by the calls that reach the terminal

	mu      sync.Mutex // the fields below
	stopped bool
	items   map[nudgeKey]*nudgeItem
	pasted  map[nudgeKey]nudgePut
	order   []nudgeKey // pasted's, the oldest first

	// looks are the last look at each screen waited for, shared by those that wait for it
	// (work).
	looks map[string]*nudgeLooked
	seq   int
}

// nudgeKey is what one wait is for: a change, and what the agent is told of.
type nudgeKey struct {
	change review.ChangeID
	kind   NudgeKind
}

func keyOf(a NudgeAsk) nudgeKey { return nudgeKey{a.Change, a.Kind} }

// nudgeItem is one ask under way.
type nudgeItem struct {
	ask  NudgeAsk
	see  NudgeSee
	next time.Time // when it is looked at again
	said NudgeWhy  // the last news

	// While a working agent is waited for:
	aim      *nudgeAim // nil: not yet its turn
	since    time.Time // when it was first seen working; kept through a step back
	frees    int
	unreads  int
	needWork bool // it must be seen working before it counts as free: it was blocked, or behind
	behind   bool // needWork for an earlier line on the same screen only
	seen     int  // the last look counted
}

// nudgePut is a line put before.
type nudgePut struct {
	ask      NudgeAsk
	see      NudgeSee
	at       time.Time
	terminal string
	pane     Pane
	busy     bool // the agent has worked since before it was put
	worked   bool // the agent was seen to begin to work since

	// later are the asks of the same change and kind since, which got no line because this
	// one is there: it tells of them too, so it is taken when any of them is.
	later []nudgeLater
}

type nudgeLater struct {
	ask NudgeAsk
	see NudgeSee
}

// maxNudgeLater is how many of a line's later asks are kept, the newest.
const maxNudgeLater = 20

type nudgeLooked struct {
	at   time.Time
	seq  int
	pane Pane
	err  error
}

// NewNudgeDesk makes a desk.
func NewNudgeDesk(o NudgeDeskOptions) *NudgeDesk {
	if o.Watches == nil {
		o.Watches = func() []Watch { return nil }
	}
	return &NudgeDesk{o: o, find: nudgeFind{kind: o.Kind, panes: o.Panes, places: o.Places, self: o.Self},
		items: map[nudgeKey]*nudgeItem{}, pasted: map[nudgeKey]nudgePut{}, looks: map[string]*nudgeLooked{}}
}

// NudgePane is a screen as the TUI shows it.
type NudgePane struct {
	Server, Terminal string // to give back to ChoosePane: not shown
	ID               termsafe.Text
	Agent            termsafe.Text // "": not known to be an agent
	Status           PaneStatus
	Name             termsafe.Text // the screen's, else the agent's, else the tab's
	Title            termsafe.Text // the program on it chooses it: a hint only
	Folder           termsafe.Text
	Near             NudgeNear
	Picked           bool // the user chose it for the change
	InRepo           bool
	InTree           bool              // in the change's own work tree (Choices, outside the terminal)
	Got              bool              // the agent says it took this change's last
	PickedFor        []review.ChangeID // the other changes it is chosen for
}

// NudgeNear is how near a screen is to yugao.
type NudgeNear int

const (
	NudgeSameTab NudgeNear = iota
	NudgeSameWorkspace
	NudgeElsewhere // or yugao's own place is not known
)

// NudgeNews is how an ask under way stands now. Done: nothing more is done about it.
type NudgeNews struct {
	Ask  NudgeAsk
	Why  NudgeWhy
	Pane NudgePane // zero when no screen was decided
	Err  termsafe.Text
	Done bool
	// Many and Near are of NudgeMany: how many agents are as near, and how near.
	Many int
	Near NudgeNear
	// Who is the agent that waits (NudgeHeld): its own word.
	Who termsafe.Text
}

// Usable reports whether there is a terminal program to put the line with. When there is
// none, an ask whose turn comes ends with why.
func (d *NudgeDesk) Usable() bool { return d.o.Panes != nil }

// Terminal is the terminal program's name, and whether yugao runs in it.
func (d *NudgeDesk) Terminal() (kind string, inside bool) { return d.o.Kind, d.o.Self.Inside }

// Submits reports whether Enter is pressed after the line ([agent] notify = "submit"): it is
// then never put but by the user's y, and an ask whose turn comes ends with NudgeByHand.
func (d *NudgeDesk) Submits() bool { return d.o.Enter }

// Untaken reports whether the line put last for the change's kind is not known to be taken.
func (d *NudgeDesk) Untaken(ctx context.Context, change review.ChangeID, kind NudgeKind) bool {
	d.work.Lock()
	defer d.work.Unlock()
	_, ok := d.unanswered(ctx, NudgeAsk{Change: change, Kind: kind})
	return ok
}

// Start keeps ask, just handed over or asked, and follows it from the next Tick; see reads
// what became of it. One of the same change and kind before it is put aside.
func (d *NudgeDesk) Start(ask NudgeAsk, see NudgeSee) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.stopped {
		d.items[keyOf(ask)] = &nudgeItem{ask: ask, see: see}
	}
}

// Cancel stops following the change's ask of kind (the user's n); false when there is none.
func (d *NudgeDesk) Cancel(change review.ChangeID, kind NudgeKind) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := nudgeKey{change, kind}
	_, ok := d.items[k]
	delete(d.items, k)
	return ok
}

// Stop ends it all: nothing is put after.
func (d *NudgeDesk) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	clear(d.items)
}

// Waiting is how the change's ask of kind stands (ok false: none is under way), and until
// when a working agent is waited for (zero: not waiting for one).
func (d *NudgeDesk) Waiting(change review.ChangeID, kind NudgeKind) (why NudgeWhy, until time.Time, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	it := d.items[nudgeKey{change, kind}]
	if it == nil {
		return "", time.Time{}, false
	}
	if it.aim != nil {
		until = it.since.Add(nudgeWaitMax)
	}
	return it.said, until, true
}

// current reports whether it is still followed.
func (d *NudgeDesk) current(it *nudgeItem) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.stopped && d.items[keyOf(it.ask)] == it
}

// Tick looks at the asks whose time has come and gives what changed. The TUI calls it every
// second or so; what is read from the terminal is read every nudgeLookEvery at most.
func (d *NudgeDesk) Tick(ctx context.Context) []NudgeNews {
	d.work.Lock()
	defer d.work.Unlock()
	now := d.o.Clock.Now()
	d.mu.Lock()
	var due []*nudgeItem
	for _, it := range d.items {
		if !it.next.After(now) {
			due = append(due, it)
		}
	}
	d.mu.Unlock()
	slices.SortFunc(due, func(a, b *nudgeItem) int {
		if c := a.ask.At.Compare(b.ask.At); c != 0 {
			return c
		}
		return strings.Compare(string(a.ask.Change)+string(a.ask.Kind), string(b.ask.Change)+string(b.ask.Kind))
	})
	var out []NudgeNews
	for _, it := range due {
		if n, ok := d.step(ctx, it); ok {
			out = append(out, n)
		}
	}
	if d.idle() {
		clear(d.looks)
	}
	return out
}

func (d *NudgeDesk) idle() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.items) == 0
}

// step does what is next for it; false when there is no news.
func (d *NudgeDesk) step(ctx context.Context, it *nudgeItem) (NudgeNews, bool) {
	now := d.o.Clock.Now()
	it.next = now.Add(nudgeLookEvery)
	if it.aim != nil && !now.Before(it.since.Add(nudgeWaitMax)) {
		return d.done(it, NudgeTimedOut, it.aim, nil)
	}
	step, until, ok := d.turn(ctx, it, now)
	if !ok {
		return NudgeNews{}, false // (not known what became of it: nothing is put)
	}
	switch step {
	case NudgeStepOver:
		return d.done(it, NudgeReceived, nil, nil)
	case NudgeStepHold, NudgeStepSoon:
		it.frees = 0
		if until.Before(it.next) {
			it.next = until
		}
		why := NudgeHeld
		if step == NudgeStepSoon {
			why = NudgeSoon
		}
		n, ok := d.say(it, why, nil)
		if step == NudgeStepHold {
			n.Who = nudgeWaiter(it.ask, d.o.Watches(), now)
		}
		return n, ok
	}
	if d.o.Panes == nil {
		return d.done(it, d.o.Missing, nil, nil)
	}
	if put, ok := d.unanswered(ctx, it.ask); ok {
		d.tells(put, it)
		return d.done(it, NudgeUnanswered, &nudgeAim{server: "", pane: put.pane, near: NudgeElsewhere}, nil)
	}
	if it.aim != nil {
		return d.wait(ctx, it, now)
	}
	return d.turnCome(ctx, it, now)
}

// turn is NudgeNext for it now; false when what became of it cannot be read. A change that
// is closed has its choice of screen forgotten.
func (d *NudgeDesk) turn(ctx context.Context, it *nudgeItem, now time.Time) (NudgeStep, time.Time, bool) {
	look, err := it.see(ctx, it.ask)
	if err != nil {
		return 0, time.Time{}, false
	}
	if look.Closed {
		_ = d.o.Targets.Forget(it.ask.Change)
	}
	ws := d.o.Watches()
	step, until := NudgeNext(it.ask, look, ws, now)
	if look.Got || look.Closed || NudgeTaken(it.ask, ws, now) {
		d.drop(keyOf(it.ask), nil) // (what an earlier line told of went with it)
	}
	return step, until, true
}

// drop forgets the line put for k: any (at nil), or the one put at at.
func (d *NudgeDesk) drop(k nudgeKey, at *time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p, ok := d.pasted[k]; !ok || at != nil && !p.at.Equal(*at) {
		return
	}
	delete(d.pasted, k)
	d.order = slices.DeleteFunc(d.order, func(o nudgeKey) bool { return o == k })
}

// tells notes that the line p stands for it too.
func (d *NudgeDesk) tells(p nudgePut, it *nudgeItem) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := keyOf(it.ask)
	now, ok := d.pasted[k]
	if !ok || !now.at.Equal(p.at) {
		return
	}
	now.later = append(slices.Clone(now.later), nudgeLater{it.ask, it.see})
	now.later = now.later[max(0, len(now.later)-maxNudgeLater):]
	d.pasted[k] = now
}

// turnCome is the line's turn, first come: the screen is decided, and the line put, or its
// agent waited for while it works.
func (d *NudgeDesk) turnCome(ctx context.Context, it *nudgeItem, now time.Time) (NudgeNews, bool) {
	t, err := d.target(it.ask.Change)
	if err != nil {
		return d.done(it, NudgeFailed, nil, err)
	}
	list, err := d.o.Panes.List(ctx, false)
	if err != nil {
		return d.done(it, NudgeWhyOf(err), nil, err)
	}
	a, _, why, err := d.find.aim(ctx, it.ask, t, list)
	if why != NudgeReady {
		return d.done(it, why, aimed(a), err)
	}
	why = d.find.gate(it.ask, a, t, false)
	d.saw(a.pane.Terminal, a.pane.Status)
	queued := why == NudgeReady && d.queued(ctx, it.ask, a.pane.Terminal)
	if queued {
		why = NudgeWorking
	}
	if why != NudgeWorking {
		return d.putAlone(ctx, it, a, t, why)
	}
	if it.since.IsZero() {
		d.mu.Lock()
		it.since = now
		d.mu.Unlock()
	}
	if !now.Before(it.since.Add(nudgeWaitMax)) {
		return d.done(it, NudgeTimedOut, &a, nil)
	}
	if d.waits(it) >= maxNudgeWaits {
		return d.done(it, NudgeFull, &a, nil)
	}
	d.mu.Lock()
	it.aim = &a
	d.mu.Unlock()
	it.frees, it.unreads, it.needWork, it.behind = 0, 0, queued, queued
	if l := d.looks[a.server+"\n"+a.pane.Terminal]; l != nil {
		it.seen = l.seq // (what was seen before it waited is not counted)
	}
	if queued {
		return d.say(it, NudgeQueued, &a)
	}
	return d.say(it, NudgeWorking, &a)
}

// waits is how many others wait for a working agent.
func (d *NudgeDesk) waits(it *nudgeItem) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, o := range d.items {
		if o != it && o.aim != nil {
			n++
		}
	}
	return n
}

// wait looks once at the agent it waits for (design-agents.md 2 章), and when it was free
// twice in a row decides anew, on the same screen and process only, whether to put the line.
func (d *NudgeDesk) wait(ctx context.Context, it *nudgeItem, now time.Time) (NudgeNews, bool) {
	a := it.aim
	l := d.look(ctx, *a, now)
	if l.seq == it.seen {
		return NudgeNews{}, false
	}
	it.seen = l.seq
	if l.err != nil || l.pane.Terminal != a.pane.Terminal {
		it.frees = 0
		if it.unreads++; it.unreads < nudgeUnreads {
			return NudgeNews{}, false
		}
		it.unreads = 0
		return d.again(ctx, it) // (moved, its id is another)
	}
	it.unreads = 0
	if l.pane.Agent != a.pane.Agent {
		return d.done(it, NudgeGone, a, nil)
	}
	if it.behind && !d.queued(ctx, it.ask, a.pane.Terminal) {
		it.needWork, it.behind = false, false // (the earlier line was taken)
	}
	switch s := l.pane.Status; {
	case s == PaneWorking:
		it.frees, it.needWork, it.behind = 0, false, false
		return d.say(it, NudgeWorking, a)
	case s == PaneBlocked:
		it.frees, it.needWork, it.behind = 0, true, false
		return d.say(it, NudgeBlocked, a)
	case !s.free() || l.pane.Focused || it.needWork:
		it.frees = 0
		return NudgeNews{}, false
	}
	if it.frees++; it.frees < nudgeFrees {
		return NudgeNews{}, false
	}
	it.frees = 0
	t, err := d.target(it.ask.Change)
	if err != nil {
		return NudgeNews{}, false // (not read this time)
	}
	b, why, err := d.refind(ctx, it, t)
	switch why {
	case NudgeReady:
	case NudgeGone, NudgeShell:
		return d.done(it, why, a, err)
	default:
		return NudgeNews{}, false // (not read this time)
	}
	why = d.find.gate(it.ask, b, t, false)
	d.saw(b.pane.Terminal, b.pane.Status)
	if why == NudgeReady && d.queued(ctx, it.ask, b.pane.Terminal) {
		it.needWork, it.behind = true, true
		return d.say(it, NudgeQueued, a)
	}
	switch why {
	case NudgeWorking, NudgeFocused, NudgeUnknown:
		return NudgeNews{}, false
	case NudgeBlocked:
		it.needWork, it.behind = true, false
		return d.say(it, NudgeBlocked, a)
	}
	return d.putAlone(ctx, it, b, t, why)
}

// again finds the screen waited for in the list, after looks that failed.
func (d *NudgeDesk) again(ctx context.Context, it *nudgeItem) (NudgeNews, bool) {
	t, err := d.target(it.ask.Change)
	if err != nil {
		return NudgeNews{}, false
	}
	b, why, err := d.refind(ctx, it, t)
	switch why {
	case NudgeReady:
		d.mu.Lock()
		it.aim = &b
		d.mu.Unlock()
		return NudgeNews{}, false
	case NudgeGone:
		return d.done(it, NudgeGone, it.aim, err)
	}
	return NudgeNews{}, false // (the list cannot be read either: it goes on, until its time)
}

// refind is the screen it waits for as it is in the list now: NudgeGone when it is not
// there, or another agent or process is on it.
func (d *NudgeDesk) refind(ctx context.Context, it *nudgeItem, t *NudgeTarget) (nudgeAim, NudgeWhy, error) {
	list, err := d.o.Panes.List(ctx, false)
	if err != nil {
		return *it.aim, NudgeWhyOf(err), err
	}
	if t == nil && it.aim.picked {
		return *it.aim, NudgeGone, nil // (the choice was forgotten)
	}
	as := NudgeTarget{Kind: d.o.Kind, Server: it.aim.server, Terminal: it.aim.pane.Terminal, Agent: it.aim.pane.Agent, Group: it.aim.front.Group}
	b, _, why, err := d.find.picked(ctx, it.ask, as, list)
	b.picked, b.near = it.aim.picked, it.aim.near
	return b, why, err
}

// look is the last look at a's screen, made anew when it is nudgeLookEvery old: however
// many wait for the same screen, it is looked at once.
func (d *NudgeDesk) look(ctx context.Context, a nudgeAim, now time.Time) *nudgeLooked {
	k := a.server + "\n" + a.pane.Terminal
	if l := d.looks[k]; l != nil && now.Sub(l.at) < nudgeLookEvery && !now.Before(l.at) {
		return l
	}
	d.seq++
	l := &nudgeLooked{at: now, seq: d.seq}
	l.pane, l.err = d.o.Panes.Look(ctx, a.server, a.pane.ID)
	d.looks[k] = l
	if l.err == nil && l.pane.Terminal == a.pane.Terminal {
		d.saw(a.pane.Terminal, l.pane.Status)
	}
	return l
}

// putAlone puts the line without the user, when why is NudgeReady and Alone, on a; else it
// ends with why. What became of the ask, and the screen's state, are read once more right
// before. Enter is never pressed here: a dialog the terminal takes for a free agent would be
// answered by it, with what is selected ("allow"), so with "submit" the user is told instead.
func (d *NudgeDesk) putAlone(ctx context.Context, it *nudgeItem, a nudgeAim, t *NudgeTarget, why NudgeWhy) (NudgeNews, bool) {
	if why != NudgeReady {
		return d.done(it, why, &a, nil)
	}
	if !d.o.Alone || d.o.Enter {
		return d.done(it, NudgeByHand, &a, nil)
	}
	text, err := NudgeText(i18n.Default(), it.ask, false)
	if err != nil {
		return d.done(it, NudgeFailed, &a, err)
	}
	step, _, ok := d.turn(ctx, it, d.o.Clock.Now())
	if !ok || step == NudgeStepHold || step == NudgeStepSoon {
		return NudgeNews{}, false // (looked at again)
	}
	if step == NudgeStepOver {
		return d.done(it, NudgeReceived, nil, nil)
	}
	last, err := d.o.Panes.Look(ctx, a.server, a.pane.ID)
	if err != nil {
		return d.done(it, NudgeWhyOf(err), &a, err)
	}
	if last.Terminal != a.pane.Terminal || last.Agent != a.pane.Agent {
		return d.done(it, NudgeGone, &a, nil)
	}
	a.pane = seenNow(a.pane, last)
	if why := d.find.gate(it.ask, a, t, false); why != NudgeReady {
		if why == NudgeWorking || it.aim != nil && (why == NudgeFocused || why == NudgeUnknown) {
			return NudgeNews{}, false // (it was free for a moment: looked at again)
		}
		return d.done(it, why, &a, nil)
	}
	if !d.current(it) {
		return NudgeNews{}, false
	}
	why, err = d.put(ctx, it.ask, it.see, a, text, false)
	return d.done(it, why, &a, err)
}

// seenNow is p with what Look reads of it.
func seenNow(p, last Pane) Pane {
	last.Label, last.TabName = p.Label, p.TabName
	return last
}

// put runs the one command that puts text on a, once. A line that may have been put counts
// as put.
func (d *NudgeDesk) put(ctx context.Context, ask NudgeAsk, see NudgeSee, a nudgeAim, text string, enter bool) (NudgeWhy, error) {
	why, run := NudgePasted, d.o.Panes.Paste
	if enter {
		why, run = NudgeSent, d.o.Panes.Submit
	}
	err := run(ctx, a.server, a.pane.ID, text)
	if err != nil {
		if why = NudgeWhyOf(err); why != NudgeMaybe {
			return why, err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := keyOf(ask)
	d.order = append(slices.DeleteFunc(d.order, func(o nudgeKey) bool { return o == k }), k)
	d.pasted[k] = nudgePut{ask: ask, see: see, at: d.o.Clock.Now(), terminal: a.pane.Terminal, pane: a.pane, busy: a.pane.Status == PaneWorking}
	if len(d.order) > maxNudgePasted {
		delete(d.pasted, d.order[0])
		d.order = d.order[1:]
	}
	return why, err
}

// saw notes on the lines put on the screen terminal that its agent was seen in state s: one
// that works, and did not all along, has begun on something since.
func (d *NudgeDesk) saw(terminal string, s PaneStatus) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, p := range d.pasted {
		if p.terminal != terminal {
			continue
		}
		if s != PaneWorking {
			p.busy = false
		} else if !p.busy {
			p.worked = true
		}
		d.pasted[k] = p
	}
}

// unanswered is the line put before for the same change and kind as ask, when no agent has
// taken what it told of.
func (d *NudgeDesk) unanswered(ctx context.Context, ask NudgeAsk) (nudgePut, bool) {
	d.mu.Lock()
	p, ok := d.pasted[keyOf(ask)]
	d.mu.Unlock()
	if !ok || d.taken(ctx, p) {
		return nudgePut{}, false
	}
	return p, true
}

// queued reports whether an earlier line, for something else than ask, is on the screen
// terminal and neither taken nor followed by work there.
func (d *NudgeDesk) queued(ctx context.Context, ask NudgeAsk, terminal string) bool {
	d.mu.Lock()
	var before []nudgePut
	for k, p := range d.pasted {
		if k != keyOf(ask) && p.terminal == terminal && !p.worked {
			before = append(before, p)
		}
	}
	d.mu.Unlock()
	return slices.ContainsFunc(before, func(p nudgePut) bool { return !d.taken(ctx, p) })
}

// taken reports whether an agent has what the line p told of (or the change is closed), and
// drops p then.
func (d *NudgeDesk) taken(ctx context.Context, p nudgePut) bool {
	ws, now := d.o.Watches(), d.o.Clock.Now()
	for _, a := range append([]nudgeLater{{p.ask, p.see}}, p.later...) {
		got := NudgeTaken(a.ask, ws, now)
		if !got && a.see != nil {
			look, err := a.see(ctx, a.ask)
			got = err == nil && (look.Got || look.Closed)
		}
		if got {
			d.drop(keyOf(p.ask), &p.at)
			return true
		}
	}
	return false
}

// target is the user's choice for the change (nil: none).
func (d *NudgeDesk) target(change review.ChangeID) (*NudgeTarget, error) {
	t, ok, err := d.o.Targets.Target(change)
	if err != nil || !ok {
		return nil, err
	}
	return &t, nil
}

// say is news of it that goes on, when it is not what was said last.
func (d *NudgeDesk) say(it *nudgeItem, why NudgeWhy, a *nudgeAim) (NudgeNews, bool) {
	d.mu.Lock()
	was := it.said
	it.said = why
	d.mu.Unlock()
	if was == why || !d.current(it) {
		return NudgeNews{}, false
	}
	return d.news(it.ask, why, a, nil), true
}

// done ends it, with news unless it was put aside meanwhile and nothing was put.
func (d *NudgeDesk) done(it *nudgeItem, why NudgeWhy, a *nudgeAim, err error) (NudgeNews, bool) {
	d.mu.Lock()
	k := keyOf(it.ask)
	cur := !d.stopped && d.items[k] == it
	if cur {
		delete(d.items, k)
	}
	d.mu.Unlock()
	n := d.news(it.ask, why, a, err)
	n.Done = true
	return n, cur || why == NudgePasted || why == NudgeSent || why == NudgeMaybe
}

func (d *NudgeDesk) news(ask NudgeAsk, why NudgeWhy, a *nudgeAim, err error) NudgeNews {
	n := NudgeNews{Ask: ask, Why: why}
	if a != nil && a.pane.ID != "" {
		n.Pane = d.shown(ask, a.server, a.pane, Pane{})
		n.Pane.Near, n.Pane.Picked = a.near, a.picked
	} else if a != nil {
		n.Many, n.Near = a.many, a.near
	}
	if why == NudgeFailed && err != nil {
		n.Err = termsafe.VisibleText(termsafe.Clip(i18n.Message(i18n.Default(), err), 200))
	}
	return n
}

// aimed is a as an aim, nil when it names no screen nor how many there are.
func aimed(a nudgeAim) *nudgeAim {
	if a.pane.ID == "" && a.many == 0 {
		return nil
	}
	return &a
}

// NudgeView is what the user is shown before pressing y: Why is NudgeReady when y may put
// Text on Pane, else why not (NudgeMany and NudgeUnpicked: choose first).
type NudgeView struct {
	Ask   NudgeAsk
	Why   NudgeWhy
	Pane  NudgePane
	Err   termsafe.Text
	Text  string // the line, as it is put
	Enter bool   // Enter is pressed after it
	// Unsure: it is not known that the screen's agent has its input box out: a dialog would
	// take the line as its answer.
	Unsure bool
	// Before: the line put before for the same is not taken yet.
	Before bool

	aim    nudgeAim
	target *NudgeTarget
}

// View decides anew where ask's line would go. It puts nothing.
func (d *NudgeDesk) View(ctx context.Context, ask NudgeAsk) NudgeView {
	d.work.Lock()
	defer d.work.Unlock()
	return d.view(ctx, ask)
}

func (d *NudgeDesk) view(ctx context.Context, ask NudgeAsk) NudgeView {
	v := NudgeView{Ask: ask}
	fail := func(why NudgeWhy, err error) NudgeView { return d.viewed(v, why, err) }
	if d.o.Panes == nil {
		return fail(d.o.Missing, nil)
	}
	_, v.Before = d.unanswered(ctx, ask)
	list, err := d.o.Panes.List(ctx, false)
	if err != nil {
		return fail(NudgeWhyOf(err), err)
	}
	t, err := d.target(ask.Change)
	if err != nil {
		return fail(NudgeFailed, err)
	}
	a, _, why, err := d.find.aim(ctx, ask, t, list)
	v.aim, v.target = a, t
	if why != NudgeReady {
		return fail(why, err)
	}
	return d.viewOn(v)
}

// viewed is v with why, and its screen as it is shown.
func (d *NudgeDesk) viewed(v NudgeView, why NudgeWhy, err error) NudgeView {
	n := d.news(v.Ask, why, aimed(v.aim), err)
	v.Why, v.Pane, v.Err = why, n.Pane, n.Err
	if why == NudgeGone && v.target != nil {
		// What was chosen, not what is there now.
		v.Pane = d.shown(v.Ask, v.target.Server, Pane{ID: v.target.Pane, Terminal: v.target.Terminal, Agent: v.target.Agent,
			Status: PaneUnknown, Cwd: v.target.Folder}, Pane{})
		v.Pane.Picked = true
	}
	return v
}

// viewOn is v by the screen of its aim as it is.
func (d *NudgeDesk) viewOn(v NudgeView) NudgeView {
	v.Unsure = v.aim.pane.Agent == "" || v.aim.pane.Status == PaneUnknown
	v.Enter = d.o.Enter && !v.Unsure
	var err error
	if v.Text, err = NudgeText(i18n.Default(), v.Ask, v.Enter); err != nil {
		return d.viewed(v, NudgeFailed, err)
	}
	// (the round stays open while the agent works on it: only the waits' record says it has it)
	if v.Ask.Round != 0 && NudgeTaken(v.Ask, d.o.Watches(), d.o.Clock.Now()) {
		return d.viewed(v, NudgeReceived, nil)
	}
	return d.viewed(v, d.find.gate(v.Ask, v.aim, v.target, true), nil)
}

// Paste puts the line of shown, a View the user pressed y on. All is decided anew: when the
// screen or its state is not what was shown, nothing is put, and the news is NudgeChanged
// with the view to show instead. see reads what became of the ask later.
func (d *NudgeDesk) Paste(ctx context.Context, shown NudgeView, see NudgeSee) (NudgeNews, NudgeView) {
	d.work.Lock()
	defer d.work.Unlock()
	now := d.view(ctx, shown.Ask)
	end := func(why NudgeWhy, err error) (NudgeNews, NudgeView) {
		n := d.news(shown.Ask, why, aimed(now.aim), err)
		n.Done = true
		return n, now
	}
	if shown.Why != NudgeReady {
		return end(NudgeChanged, nil)
	}
	if now.Why != NudgeReady {
		return end(now.Why, nil)
	}
	a := now.aim
	if !a.same(shown.aim) || a.pane.Status != shown.aim.pane.Status || now.Text != shown.Text || now.Enter != shown.Enter || now.Before != shown.Before {
		return end(NudgeChanged, nil)
	}
	// It may have been taken, or taken back, since it was shown.
	stop := func(why NudgeWhy, err error) (NudgeNews, NudgeView) {
		now = d.viewed(now, why, err)
		return end(why, err)
	}
	if see != nil {
		look, err := see(ctx, shown.Ask)
		if err != nil {
			return stop(NudgeFailed, err)
		}
		if look.Over || look.Got || look.Closed {
			return stop(NudgeReceived, nil)
		}
	}
	if a.pane.Agent != "" { // (a screen with no agent has no state to look at)
		last, err := d.o.Panes.Look(ctx, a.server, a.pane.ID)
		if err != nil {
			return stop(NudgeWhyOf(err), err)
		}
		if last.Terminal != a.pane.Terminal || last.Agent != a.pane.Agent {
			return stop(NudgeGone, nil)
		}
		was := a.pane.Status
		now.aim.pane = seenNow(a.pane, last)
		now = d.viewOn(now)
		if now.Why != NudgeReady {
			return end(now.Why, nil)
		}
		if last.Status != was {
			return end(NudgeChanged, nil)
		}
	}
	d.mu.Lock()
	stopped := d.stopped
	d.mu.Unlock()
	if stopped {
		return end(NudgeChanged, nil)
	}
	why, err := d.put(ctx, shown.Ask, see, a, now.Text, now.Enter)
	if why == NudgePasted || why == NudgeSent || why == NudgeMaybe {
		d.mu.Lock()
		// (one begun while it was put is for something else, and goes on)
		if it := d.items[keyOf(shown.Ask)]; it != nil && it.ask.Round == shown.Ask.Round && it.ask.Request == shown.Ask.Request {
			delete(d.items, keyOf(shown.Ask))
		}
		d.mu.Unlock()
	}
	return end(why, err)
}

// NudgeChoices are the screens to choose from.
type NudgeChoices struct {
	Panes []NudgePane
	// Near: only the agents that are equally near are given, not all (wide false).
	Near bool
	More int // the screens left out of Panes
	// Whole is false when the terminal may have more.
	Whole bool
	Why   NudgeWhy // NudgeReady, or why none could be read
	Err   termsafe.Text
}

// Choices are the screens the user may choose for ask: the agents that are equally near when
// there are two or more, else every agent, the nearest first; wide gives every screen, those
// not known to be an agent's too. yugao's own is left out.
func (d *NudgeDesk) Choices(ctx context.Context, ask NudgeAsk, wide bool) NudgeChoices {
	d.work.Lock()
	defer d.work.Unlock()
	if d.o.Panes == nil {
		return NudgeChoices{Why: d.o.Missing}
	}
	list, err := d.o.Panes.List(ctx, true)
	if err != nil {
		n := d.news(ask, NudgeWhyOf(err), nil, err)
		return NudgeChoices{Why: n.Why, Err: n.Err}
	}
	out := NudgeChoices{Why: NudgeReady, Whole: list.Whole}
	var me Pane
	if d.o.Self.Inside {
		if p, why, _ := d.find.me(ctx, list); why == NudgeReady {
			me = p
		}
	}
	_, near, why, _ := d.find.aim(ctx, ask, nil, list)
	out.Near = !wide && why == NudgeMany && !d.Picked(ask.Change)
	got, picked := d.gotOn(ask, list), d.o.Targets.All()
	for _, p := range list.Panes {
		if p.Terminal == me.Terminal {
			continue
		}
		if out.Near && !slices.ContainsFunc(near, func(n Pane) bool { return n.Terminal == p.Terminal }) || !wide && p.Agent == "" {
			out.More++
			continue
		}
		s := d.shown(ask, list.Server, p, me)
		s.Got = got != "" && p.Terminal == got
		for _, t := range picked {
			if t.Change != ask.Change && t.Kind == d.o.Kind && t.Server == list.Server && t.Terminal == p.Terminal {
				s.PickedFor = append(s.PickedFor, t.Change)
			}
		}
		out.Panes = append(out.Panes, s)
	}
	rank := func(p NudgePane) int {
		r := int(p.Near) * 4
		if !p.InRepo {
			r += 2
		}
		if p.Agent == "" {
			r += 100
		}
		if p.Got {
			r = -1
		}
		return r
	}
	slices.SortStableFunc(out.Panes, func(a, b NudgePane) int { return rank(a) - rank(b) })
	if ask.Worktree != "" && me.ID == "" {
		// Outside, those in the change's own work tree come first.
		for i, p := range out.Panes {
			out.Panes[i].InTree = p.InRepo && d.o.Places.Within(ask.Worktree, folderOf(list, p.Terminal))
		}
		own := func(p NudgePane) int {
			if p.Got || p.InTree {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(out.Panes, func(a, b NudgePane) int { return own(a) - own(b) })
	}
	return out
}

func folderOf(list PaneList, terminal string) string {
	for _, p := range list.Panes {
		if p.Terminal == terminal {
			if p.FrontCwd != "" {
				return p.FrontCwd
			}
			return p.Cwd
		}
	}
	return ""
}

// gotOn is the screen in list whose agent says it was last given ask's change ("" for none).
// The agents' word: a mark and an order on the screen, never where the line goes.
func (d *NudgeDesk) gotOn(ask NudgeAsk, list PaneList) string {
	var at time.Time
	terminal, socket := "", list.Socket
	if socket == "" {
		socket = list.Server
	}
	for _, w := range d.o.Watches() {
		if w.Pane == "" || w.Socket != socket || w.Change != ask.Change || !SameScope(w.Scope, ask.Scope) || !w.Got.After(at) {
			continue
		}
		for _, p := range list.Panes {
			if p.ID == w.Pane {
				at, terminal = w.Got, p.Terminal
			}
		}
	}
	return terminal
}

// shown is p as the screens show it; me is yugao's own (zero: not known).
func (d *NudgeDesk) shown(ask NudgeAsk, server string, p, me Pane) NudgePane {
	name := p.Label
	if name == "" {
		name = p.Name
	}
	if name == "" {
		name = p.TabName
	}
	folder := p.FrontCwd
	if folder == "" {
		folder = p.Cwd
	}
	clip := func(s string) termsafe.Text { return termsafe.VisibleText(termsafe.Clip(s, 200)) }
	out := NudgePane{Server: server, Terminal: p.Terminal, ID: clip(p.ID), Agent: clip(p.Agent), Status: p.Status,
		Name: clip(name), Title: clip(p.Title), Folder: termsafe.PathText(folder), Near: NudgeElsewhere}
	if me.ID != "" && p.Workspace == me.Workspace {
		out.Near = NudgeSameWorkspace
		if p.Tab == me.Tab {
			out.Near = NudgeSameTab
		}
	}
	out.InRepo, _ = d.find.ofRepo(ask.Repo, p)
	return out
}

// ErrNudgeNoPick is a screen that cannot be chosen: it is no more there, or what runs in it
// is not known.
var ErrNudgeNoPick = errors.New("app: the screen cannot be chosen")

// ChoosePane makes p, a screen of Choices, the one the lines for ask's change go to from now on.
// What waits for another is ended. before is the screen a line for it is still on, when it is
// another (zero: none).
func (d *NudgeDesk) ChoosePane(ctx context.Context, ask NudgeAsk, p NudgePane) (before NudgePane, err error) {
	d.work.Lock()
	defer d.work.Unlock()
	if d.o.Panes == nil {
		return NudgePane{}, ErrNudgeNoPick
	}
	list, err := d.o.Panes.List(ctx, false)
	if err != nil {
		return NudgePane{}, err
	}
	i := slices.IndexFunc(list.Panes, func(o Pane) bool { return o.Terminal == p.Terminal })
	if i < 0 || list.Server != p.Server || list.Panes[i].Agent != p.Agent.String() {
		return NudgePane{}, ErrNudgeNoPick
	}
	pane := list.Panes[i]
	if d.o.Self.Inside && pane.ID == d.o.Self.Pane {
		return NudgePane{}, ErrNudgeNoPick
	}
	front, err := d.o.Panes.Front(ctx, list.Server, pane.ID)
	if err != nil {
		return NudgePane{}, err
	}
	if front.Group <= 0 || front.Group == d.o.Self.Group { // (yugao's own, moved since its start)
		return NudgePane{}, ErrNudgeNoPick
	}
	if err := d.o.Targets.Set(NudgeTarget{Change: ask.Change, Kind: d.o.Kind, Server: list.Server, Terminal: pane.Terminal,
		Pane: pane.ID, Agent: pane.Agent, Folder: folderOf(list, pane.Terminal), Group: front.Group, At: d.o.Clock.Now()}); err != nil {
		return NudgePane{}, err
	}
	for _, k := range []NudgeKind{NudgeHandOff, NudgeRequest} {
		d.Cancel(ask.Change, k)
	}
	if put, ok := d.unanswered(ctx, ask); ok && put.terminal != pane.Terminal {
		before = d.shown(ask, list.Server, put.pane, Pane{})
	}
	return before, nil
}

// Picked reports whether the user chose a screen for the change.
func (d *NudgeDesk) Picked(change review.ChangeID) bool {
	t, err := d.target(change)
	return err == nil && t != nil
}

// Forget drops the user's choice for the change (it is closed, or the user goes back to the
// nearest).
func (d *NudgeDesk) Forget(change review.ChangeID) error { return d.o.Targets.Forget(change) }
