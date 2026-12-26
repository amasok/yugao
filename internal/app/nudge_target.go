package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Whose terminal the line of nudge.go goes to (#433, openspec/changes/archive/2026-12-26-agent-nudge
// design-agents.md 1 章), and whether it may be put there as it is now (design.md 4.3).

// Pane is one screen of a terminal program with several, as it tells. Everything in it is
// from outside: the ids are of a checked form (the adapter's), the rest is made safe where
// it is shown.
type Pane struct {
	ID       string // where it is now
	Terminal string // stays when it is moved
	Tab      string
	TabName  string // only of a list asked with the names
	// Workspace holds the tab.
	Workspace string
	Agent     string // the kind of agent on it ("": not known to be one)
	Status    PaneStatus
	Focused   bool   // the person is on it
	Cwd       string // the folders of the screen and of what runs in front ("": not known)
	FrontCwd  string
	Label     string
	Name      string
	Title     string
}

// PaneStatus is the state of the agent on a screen.
type PaneStatus string

const (
	PaneIdle    PaneStatus = "idle"
	PaneDone    PaneStatus = "done"
	PaneWorking PaneStatus = "working"
	PaneBlocked PaneStatus = "blocked" // it waits for the person's answer
	PaneUnknown PaneStatus = "unknown" // or any other
)

// free reports whether the agent waits for the person's next words.
func (s PaneStatus) free() bool { return s == PaneIdle || s == PaneDone }

// PaneList is the screens of one server. Whole is false when some may be left out.
type PaneList struct {
	Server string
	// Socket is the server as the programs on its screens are told of it (Watch.Socket);
	// "" when that is Server itself.
	Socket string
	Panes  []Pane
	Whole  bool
}

// PaneFront is what runs in front of a screen: its process group (0: not known), and
// whether it is the screen's own shell.
type PaneFront struct {
	Group int
	Shell bool
}

// AgentPanes is a terminal program with the agents' screens (design.md 5 章). No call is
// made again by itself, and Paste and Submit must not be by who calls them either.
type AgentPanes interface {
	// List is the screens of the server the program is on now; names has the tabs' names
	// read too.
	List(ctx context.Context, names bool) (PaneList, error)
	// Look is the agent's screen as it is now, without its Label.
	Look(ctx context.Context, server, pane string) (Pane, error)
	Front(ctx context.Context, server, pane string) (PaneFront, error)
	// Paste puts text in the screen as if typed, without Enter; Submit presses it too.
	Paste(ctx context.Context, server, pane, text string) error
	Submit(ctx context.Context, server, pane, text string) error
}

// Why a call of AgentPanes failed; any other failure is shown in its own words.
var (
	ErrNoPaneProgram = errors.New("app: the terminal's program is not there")
	ErrNoPaneServer  = errors.New("app: the terminal's server is not running")
	ErrPaneGone      = errors.New("app: the screen or its agent is not there")
	ErrPaneBlocked   = errors.New("app: the agent waits for an answer")
	// ErrPaneUnsure: whether the text was put in the screen is not known.
	ErrPaneUnsure = errors.New("app: it is not known whether the text was put in the screen")
)

// NudgePlaces tells folders apart, without running anything.
type NudgePlaces interface {
	// InRepo reports whether folder is in the repository of the common directory repo or a
	// work tree of its: the innermost repository folder is in counts.
	InRepo(repo, folder string) (bool, error)
	// Within reports whether folder is dir or in it.
	Within(dir, folder string) bool
}

// NudgeTarget is the screen the user chose for a change, as it was then.
type NudgeTarget struct {
	Change   review.ChangeID
	Kind     string // the terminal program
	Server   string
	Terminal string
	Pane     string
	Agent    string
	Folder   string
	Group    int
	At       time.Time
}

// NudgeTargets keeps the user's choices.
type NudgeTargets interface {
	// Target is the change's; an error: whether there is one is not known, and the nearest
	// is not to be taken instead.
	Target(change review.ChangeID) (NudgeTarget, bool, error)
	All() []NudgeTarget
	Set(t NudgeTarget) error
	Forget(change review.ChangeID) error
}

// NudgeSelf is where yugao itself runs: in the terminal program (Inside), on the screen it
// was told at its start, with its own process group (0: not known). Group is given outside
// too: the screen it is in front of is yugao's own, whatever its id, and nothing is put there.
type NudgeSelf struct {
	Inside bool
	Pane   string
	Group  int
}

// NudgeWhy is how an ask stands: why the line was not put, or that it was.
type NudgeWhy string

const (
	NudgeReady      NudgeWhy = "ready"       // it may be put now
	NudgePasted     NudgeWhy = "pasted"      // put, Enter not pressed
	NudgeSent       NudgeWhy = "sent"        // put, and Enter pressed
	NudgeMaybe      NudgeWhy = "maybe"       // not known whether it was put
	NudgeByHand     NudgeWhy = "by_hand"     // its turn came, and it is the user's to put ("submit", or not NudgeAlone)
	NudgeHeld       NudgeWhy = "held"        // an agent waits, and may take it
	NudgeSoon       NudgeWhy = "soon"        // an agent waited just now
	NudgeReceived   NudgeWhy = "received"    // an agent has it, or it is no more
	NudgeWorking    NudgeWhy = "working"     // the agent works: put when it is free
	NudgeQueued     NudgeWhy = "queued"      // an earlier line on the same screen is not taken yet
	NudgeBlocked    NudgeWhy = "blocked"     // the agent waits for an answer
	NudgeUnknown    NudgeWhy = "unknown"     // not known to be an agent, or its state is not
	NudgeShell      NudgeWhy = "shell"       // a shell is in front, or what is is not known
	NudgeFocused    NudgeWhy = "focused"     // the person is on the screen
	NudgeFolderOut  NudgeWhy = "folder_out"  // the agent is in another folder now
	NudgeGone       NudgeWhy = "gone"        // the screen, or the agent on it, is another or no more
	NudgeMany       NudgeWhy = "many"        // two or more are as near
	NudgeNobody     NudgeWhy = "nobody"      // no agent of the repository is near
	NudgeUnread     NudgeWhy = "unread"      // the folder of an agent near is not known
	NudgeNotWhole   NudgeWhy = "not_whole"   // the list may leave some out
	NudgeNoPlace    NudgeWhy = "no_place"    // where yugao itself runs is not known
	NudgeUnpicked   NudgeWhy = "unpicked"    // yugao runs outside the terminal: the user chooses first
	NudgeChanged    NudgeWhy = "changed"     // not as it was shown when the user pressed y
	NudgeUnanswered NudgeWhy = "unanswered"  // the line put before for the same is not taken yet
	NudgeTimedOut   NudgeWhy = "timed_out"   // the agent was not free in time
	NudgeFull       NudgeWhy = "full"        // too many wait already
	NudgeNoTerminal NudgeWhy = "no_terminal" // no terminal program to look in
	NudgeTwo        NudgeWhy = "two"         // in two terminal programs at once
	NudgeNoProgram  NudgeWhy = "no_program"
	NudgeNoServer   NudgeWhy = "no_server"
	NudgeFailed     NudgeWhy = "failed" // Err says why
)

// NudgeWhyOf is the reason of a failure of AgentPanes.
func NudgeWhyOf(err error) NudgeWhy {
	switch {
	case errors.Is(err, ErrNoPaneProgram):
		return NudgeNoProgram
	case errors.Is(err, ErrNoPaneServer):
		return NudgeNoServer
	case errors.Is(err, ErrPaneGone):
		return NudgeGone
	case errors.Is(err, ErrPaneBlocked):
		return NudgeBlocked
	case errors.Is(err, ErrPaneUnsure):
		return NudgeMaybe
	}
	return NudgeFailed
}

// nudgeAim is the screen an ask's line would go to.
type nudgeAim struct {
	server string
	pane   Pane
	front  PaneFront
	picked bool // the user's choice, not the nearest
	near   NudgeNear
	many   int // how many are as near, with no pane then
}

// same reports whether b is on the same agent's screen as a.
func (a nudgeAim) same(b nudgeAim) bool {
	return a.server == b.server && a.pane.Terminal == b.pane.Terminal && a.pane.Agent == b.pane.Agent && a.front.Group == b.front.Group
}

// nudgeFind is what decides the screen.
type nudgeFind struct {
	kind   string
	panes  AgentPanes
	places NudgePlaces
	self   NudgeSelf
}

// aim decides the screen of ask from list: the user's choice t (nil: none) or else the one
// agent nearest to yugao (design-agents.md 1 章). When there is none it says why, with the
// screens to choose from (NudgeMany). It never falls back from the choice to the nearest,
// nor from a nearer agent that cannot be written to to one farther.
func (f nudgeFind) aim(ctx context.Context, ask NudgeAsk, t *NudgeTarget, list PaneList) (nudgeAim, []Pane, NudgeWhy, error) {
	if t != nil {
		return f.picked(ctx, ask, *t, list)
	}
	if !f.self.Inside {
		return nudgeAim{}, nil, NudgeUnpicked, nil
	}
	if !list.Whole {
		return nudgeAim{}, nil, NudgeNotWhole, nil
	}
	me, why, err := f.me(ctx, list)
	if why != NudgeReady {
		return nudgeAim{}, nil, why, err
	}
	for i, near := range []func(Pane) bool{
		NudgeSameTab:       func(p Pane) bool { return p.Workspace == me.Workspace && p.Tab == me.Tab },
		NudgeSameWorkspace: func(p Pane) bool { return p.Workspace == me.Workspace && p.Tab != me.Tab },
	} {
		var found []Pane
		for _, p := range list.Panes {
			if p.Agent == "" || p.Terminal == me.Terminal || !near(p) {
				continue
			}
			in, known := f.ofRepo(ask.Repo, p)
			if in {
				found = append(found, p)
			} else if !known {
				return nudgeAim{}, nil, NudgeUnread, nil
			}
		}
		switch len(found) {
		case 0:
			continue
		case 1:
			a := nudgeAim{server: list.Server, pane: found[0], near: NudgeNear(i)}
			a.front, err = f.panes.Front(ctx, a.server, a.pane.ID)
			if err != nil {
				return a, nil, NudgeWhyOf(err), err
			}
			return a, nil, NudgeReady, nil
		}
		return nudgeAim{near: NudgeNear(i), many: len(found)}, found, NudgeMany, nil
	}
	return nudgeAim{}, nil, NudgeNobody, nil
}

// me is yugao's own screen: the one it was told at its start, when its own process group is
// in front of it (an id may be another screen's by now, or yugao in a terminal inside it).
func (f nudgeFind) me(ctx context.Context, list PaneList) (Pane, NudgeWhy, error) {
	for _, p := range list.Panes {
		if p.ID != f.self.Pane || f.self.Pane == "" || f.self.Group <= 0 {
			continue
		}
		front, err := f.panes.Front(ctx, list.Server, p.ID)
		if err != nil && !errors.Is(err, ErrPaneGone) {
			return Pane{}, NudgeWhyOf(err), err
		}
		if err == nil && front.Group == f.self.Group {
			return p, NudgeReady, nil
		}
		break
	}
	return Pane{}, NudgeNoPlace, nil
}

// ofRepo reports whether p is in the repository repo by either of its folders; known is
// false when it is by neither and one could not be told.
func (f nudgeFind) ofRepo(repo string, p Pane) (in, known bool) {
	known = p.FrontCwd != "" || p.Cwd != ""
	for _, d := range []string{p.FrontCwd, p.Cwd} {
		if d == "" {
			continue
		}
		ok, err := f.places.InRepo(repo, d)
		if ok && err == nil {
			return true, true
		}
		known = known && err == nil
	}
	return false, known
}

// picked is the screen the user chose, when it is still the same agent's: on the same
// server, the same kind, and the same process group in front (one started again on the same
// screen has another).
func (f nudgeFind) picked(ctx context.Context, ask NudgeAsk, t NudgeTarget, list PaneList) (nudgeAim, []Pane, NudgeWhy, error) {
	a := nudgeAim{server: list.Server, picked: true, near: NudgeElsewhere}
	if t.Kind != f.kind || t.Server != list.Server {
		return a, nil, NudgeGone, nil
	}
	found := false
	for _, p := range list.Panes {
		if p.Terminal == t.Terminal {
			a.pane, found = p, true
			break
		}
	}
	if !found {
		if !list.Whole {
			return a, nil, NudgeNotWhole, nil
		}
		return a, nil, NudgeGone, nil
	}
	if a.pane.Agent != t.Agent {
		return a, nil, NudgeGone, nil
	}
	front, err := f.panes.Front(ctx, a.server, a.pane.ID)
	if err != nil {
		return a, nil, NudgeWhyOf(err), err
	}
	a.front = front
	if front.Group == 0 {
		return a, nil, NudgeShell, nil
	}
	if front.Group != t.Group || front.Group == f.self.Group {
		return a, nil, NudgeGone, nil
	}
	return a, nil, NudgeReady, nil
}

// folder checks the folder of a, right before the line is put (it may be another for a
// while when the agent works): of the user's choice, the folder it was in then or one of the
// repository's; of the nearest, one of the repository's.
func (f nudgeFind) folder(ask NudgeAsk, a nudgeAim, t *NudgeTarget) NudgeWhy {
	d := a.pane.FrontCwd
	if d == "" {
		d = a.pane.Cwd
	}
	if t != nil && d == t.Folder {
		return NudgeReady
	}
	if d != "" {
		if in, err := f.places.InRepo(ask.Repo, d); err == nil && in {
			return NudgeReady
		}
	}
	if t != nil {
		return NudgeGone
	}
	return NudgeFolderOut
}

// nudgeGate is whether the line may be put on a as it is (design.md 4.3): NudgeReady, or
// why not. byHand is the user's y, who sees the screen's state and may put it on one that
// works or is not known; no one may on one that waits for an answer.
func (f nudgeFind) gate(ask NudgeAsk, a nudgeAim, t *NudgeTarget, byHand bool) NudgeWhy {
	unknown := a.pane.Agent == "" || a.pane.Status != PaneWorking && !a.pane.Status.free()
	switch {
	case a.front.Group <= 0 || a.front.Shell:
		return NudgeShell
	case a.pane.Status == PaneBlocked:
		return NudgeBlocked
	case byHand && t != nil:
		return f.folder(ask, a, t)
	case byHand:
		return NudgeReady
	case unknown:
		return NudgeUnknown
	case a.pane.Status == PaneWorking:
		return NudgeWorking
	}
	if why := f.folder(ask, a, t); why != NudgeReady {
		return why
	}
	if a.pane.Focused {
		return NudgeFocused
	}
	return NudgeReady
}
