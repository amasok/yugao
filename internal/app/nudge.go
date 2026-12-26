package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Telling an agent that waits no more (#433, openspec/changes/archive/2026-12-26-agent-nudge): when what the
// user handed over or asked is taken by no wait, one line is put in the input box of the
// agent's terminal. This file is what is decided without a terminal: whether the agent has
// it, and the line. nudge_target.go decides whose terminal, and nudge_desk.go keeps what is
// under way.

// NudgeAlone is whether yugao puts the line by itself when its turn comes, with [agent]
// notify = "paste": the user chose that it does, knowing what is left (design-checked.md 2
// 章). With "submit", which presses Enter too, it never does, whatever this is: the user
// chose to press y each time (NudgeDesk.putAlone). The line arrives as typed
// characters, and a dialog of the agent's that comes up at that very moment may take one of
// them as its answer; nothing is put while the agent is known to wait for one, or its state
// is not known. False: all is decided as if it did, and then the user is told to do it
// (NudgeByHand). This is the one place that turns it on; internal/wire gives it to the desk.
const NudgeAlone = true

// The bounds of design.md 2 章 and design-agents.md 2 章.
const (
	nudgeHold     = 10 * time.Second // how long one that waits is given to take it
	nudgeSoon     = WatchReplying    // how long after its wait one is expected back
	maxNudgeBytes = 300
)

// NudgeKind is what the agent is told of.
type NudgeKind string

const (
	NudgeHandOff NudgeKind = "hand_off" // the review was handed over
	NudgeRequest NudgeKind = "request"  // a request was made
)

// NudgeAsk is one thing to tell an agent: what the user did in the TUI (Query.NudgeHandOff,
// Query.NudgeRequest).
type NudgeAsk struct {
	Kind   NudgeKind
	Scope  string // the repository's Watch.Scope
	Change review.ChangeID
	Lane   review.Lane
	PR     int // 0 before there is one
	// Round is the round handed over, and Request the request's id: of its Kind only.
	Round   int
	Request string
	At      time.Time // when it was handed over or asked
	// Branch is for the screens only: it never goes in the line (another person may have
	// chosen it).
	Branch string
	// Repo is the repository's common directory and Worktree the change's work tree ("":
	// not known), which the caller sets: which folders are the change's.
	Repo, Worktree string
}

// NudgeLook is what became of an ask.
type NudgeLook struct {
	Over   bool // it waits for no agent any more
	Got    bool // an agent took it
	Closed bool // the change is closed
}

// NudgeHandOff is the ask of the change's open round. ErrNoOpenRound when it has none.
func (q *Query) NudgeHandOff(ctx context.Context, changeRef string) (NudgeAsk, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return NudgeAsk{}, err
	}
	var out NudgeAsk
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if out, err = nudgeAsk(tx, id); err != nil {
			return err
		}
		r, ok, err := tx.OpenRound(id)
		if err == nil && !ok {
			err = review.ErrNoOpenRound
		}
		out.Kind, out.Round, out.At = NudgeHandOff, r.Number, r.HandedOffAt
		return err
	})
	return out, err
}

// NudgeRequest is the ask of the request id.
func (q *Query) NudgeRequest(ctx context.Context, id string) (NudgeAsk, error) {
	if !review.ValidID(review.PrefixRequest, id) {
		return NudgeAsk{}, review.ErrNoRequest
	}
	var out NudgeAsk
	err := q.store.View(ctx, func(tx ReadTx) error {
		r, err := tx.Request(id)
		if err != nil {
			return err
		}
		if out, err = nudgeAsk(tx, r.ChangeID); err != nil {
			return err
		}
		out.Kind, out.Request, out.At = NudgeRequest, r.ID, r.CreatedAt
		return nil
	})
	return out, err
}

// NudgeLatest is what the change has left for an agent, the later of the review handed over
// and the last request not taken. left is false when there is neither: out is then of the
// change alone, enough to choose a screen for it.
func (q *Query) NudgeLatest(ctx context.Context, changeRef string) (out NudgeAsk, left bool, err error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return NudgeAsk{}, false, err
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if out, err = nudgeAsk(tx, id); err != nil {
			return err
		}
		out.Kind = NudgeHandOff
		c, err := tx.Change(id)
		if err != nil || c.State == review.StateClosed {
			return err
		}
		r, ok, err := tx.OpenRound(id)
		if err != nil {
			return err
		}
		if ok {
			out.Round, out.At, left = r.Number, r.HandedOffAt, true
		}
		reqs, err := tx.Requests(id)
		if err != nil {
			return err
		}
		for _, r := range reqs {
			if r.State == review.RequestQueued && r.TakenBy == "" && (!left || r.CreatedAt.After(out.At)) {
				out.Kind, out.Round, out.Request, out.At, left = NudgeRequest, 0, r.ID, r.CreatedAt, true
			}
		}
		return nil
	})
	return out, left, err
}

func nudgeAsk(tx ReadTx, id review.ChangeID) (NudgeAsk, error) {
	c, err := tx.Change(id)
	if err != nil {
		return NudgeAsk{}, err
	}
	scope, err := repoWatchScope(tx)
	if err != nil {
		return NudgeAsk{}, err
	}
	return NudgeAsk{Scope: scope, Change: c.ID, Lane: review.LaneOf(string(c.Lane)), PR: c.PRNumber, Branch: c.HeadBranch}, nil
}

// NudgeLook reads what became of ask. A round closed by the user taking it back was not
// taken by an agent, nor was a request that ended with no agent on it. It writes nothing.
func (q *Query) NudgeLook(ctx context.Context, ask NudgeAsk) (NudgeLook, error) {
	var out NudgeLook
	err := q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(ask.Change)
		if errors.Is(err, review.ErrNotFound) {
			out.Over, out.Closed = true, true // (the store was made anew)
			return nil
		}
		if err != nil {
			return err
		}
		out.Closed = c.State == review.StateClosed
		if ask.Kind == NudgeRequest {
			r, err := tx.Request(ask.Request)
			if errors.Is(err, review.ErrNotFound) {
				out.Over = true
				return nil
			}
			if err != nil {
				return err
			}
			out.Got = r.TakenBy != ""
			out.Over = out.Closed || out.Got || r.State != review.RequestQueued
			return nil
		}
		open, ok, err := tx.OpenRound(ask.Change)
		if err != nil {
			return err
		}
		if ok && open.Number == ask.Round {
			out.Over = out.Closed
			return nil
		}
		out.Over = true
		last, ok, err := tx.LastClosedRound(ask.Change)
		if err != nil {
			return err
		}
		// (an agent that gave back a later round has read what was handed over before)
		out.Got = ok && last.Number >= ask.Round && last.ClosedBy == review.ClosedByRequest
		return nil
	})
	return out, err
}

// NudgeStep is what is next for an ask.
type NudgeStep int

const (
	NudgeStepOver  NudgeStep = iota // an agent has it, or it is no more: nothing is put
	NudgeStepHold                   // one waits, and is given the time to take it
	NudgeStepSoon                   // one waited just now, and is expected back
	NudgeStepPaste                  // no one takes it: the line's turn
)

// NudgeNext is the next step for ask at now, by what became of it and the agents' waits (the
// log's own, not MergeWatches), and until when a step that waits lasts (design.md 2 章). It
// reaches nothing. The waits are the agents' word: they only hold the line back.
func NudgeNext(ask NudgeAsk, look NudgeLook, ws []Watch, now time.Time) (NudgeStep, time.Time) {
	if look.Over || look.Got || look.Closed || NudgeTaken(ask, ws, now) {
		return NudgeStepOver, time.Time{}
	}
	var hold, soon time.Time
	for _, w := range ws {
		if !nudgeWatch(ask, w) {
			continue
		}
		if WatchState(w, now) == readmodel.WatchStateWatching {
			from := ask.At
			if w.Since.After(from) {
				from = w.Since
			}
			if t := from.Add(nudgeHold); t.After(hold) {
				hold = t
			}
			continue
		}
		if t := w.Ended.Add(nudgeSoon); !w.Ended.IsZero() && !w.Ended.After(now) && t.After(soon) {
			soon = t
		}
	}
	switch {
	case hold.After(now):
		return NudgeStepHold, hold
	case soon.After(now):
		return NudgeStepSoon, soon
	}
	return NudgeStepPaste, time.Time{}
}

// NudgeTaken reports whether a wait gave an agent the review ask handed over, by the waits'
// own record: one on the change itself that ended with something, after it was handed over.
// A request is known by its own state (NudgeLook).
func NudgeTaken(ask NudgeAsk, ws []Watch, now time.Time) bool {
	if ask.Kind != NudgeHandOff {
		return false
	}
	for _, w := range ws {
		if !nudgeWatch(ask, w) || w.Change != ask.Change {
			continue
		}
		got := w.Got
		if !w.Ended.IsZero() && !w.Idle && w.Ended.After(got) {
			got = w.Ended
		}
		if !got.IsZero() && !got.Before(ask.At) && !got.After(now) {
			return true
		}
	}
	return false
}

// nudgeWatch reports whether the wait w may give an agent what ask tells of: a hand-off is
// given by wait_for_review alone (list_messages does not answer to it).
func nudgeWatch(ask NudgeAsk, w Watch) bool {
	return SameScope(w.Scope, ask.Scope) && WatchCovers(w, ask.Change, ask.Lane) &&
		(ask.Kind == NudgeRequest || w.Via == WatchViaReview)
}

// nudgeWaiter is the writer of the newest wait that may give an agent what ask tells of ("":
// none): its own word, to be shown only.
func nudgeWaiter(ask NudgeAsk, ws []Watch, now time.Time) termsafe.Text {
	var on Watch
	for _, w := range ws {
		if nudgeWatch(ask, w) && WatchState(w, now) == readmodel.WatchStateWatching && !w.Since.Before(on.Since) {
			on = w
		}
	}
	return termsafe.VisibleText(termsafe.Clip(on.Writer, 80))
}

// ErrNudgeText is an ask no line can be made of: nothing is put.
var ErrNudgeText = errors.New("app: no line to put in a terminal can be made of this")

// NudgeText is the line for ask in the language l (design.md 3 章). Only the change's id and
// the pull request's number are in it: no branch, title or text of anyone's. When Enter is
// not pressed after it (enter false), it ends in a space, so that what is typed next does
// not run into it.
func NudgeText(l i18n.Lang, ask NudgeAsk, enter bool) (string, error) {
	id, err := review.ParseChangeID(string(ask.Change))
	if err != nil {
		return "", ErrNudgeText
	}
	bare, withPR := tNudgeReview, tNudgeReviewPR
	switch ask.Kind {
	case NudgeHandOff:
	case NudgeRequest:
		bare, withPR = tNudgeRequest, tNudgeRequestPR
	default:
		return "", ErrNudgeText
	}
	var s string
	switch {
	case ask.PR == 0:
		s = bare.F(l, id)
	case review.ValidPRNumber(ask.PR):
		s = withPR.F(l, id, ask.PR)
	default:
		return "", ErrNudgeText
	}
	if !enter {
		s += " "
	}
	if !nudgeSafe(s) {
		return "", ErrNudgeText
	}
	return s, nil
}

// nudgeSafe reports whether s may be put in a terminal: one line of at most maxNudgeBytes
// with nothing a shell reads as more than words.
func nudgeSafe(s string) bool {
	return s != "" && len(s) <= maxNudgeBytes && utf8.ValidString(s) && termsafe.String(s) == s &&
		!strings.ContainsAny(s, "\r\n\t'\"`$;|&<>()#\\") && s[0] != '-'
}
