package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What yugao asks the watching agent by itself (#257, openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 2 章): with the user's setting [agent] auto_request = "reply", the
// threads of the user's own pull request on which a sync brought a new comment of one of
// the repository's people are asked about as the user's @r asks (a request of replies),
// written by actor.UserAuto. What is asked and when is planAutoRequest's; it is written in
// a transaction of its own after the sync's, so that nothing here takes the sync back.

var tAutoFailed = i18n.New("新しいコメントを agent に自動で頼めませんでした (次の取り込みでやり直します): %s",
	"the new comments could not be asked of an agent by themselves (tried again at the next sync): %s")

// AutoRequests is the user's setting [agent] auto_request, read anew at each sync.
type AutoRequests interface {
	// Since is whether replies are asked by themselves (on), and since when: the time the
	// setting was first read on (now, when it is now). Off, that time is forgotten.
	Since(now time.Time) (since time.Time, on bool, err error)
}

// WithAutoRequest lets the syncs ask an agent by themselves as the user's setting a says.
func (s *Sync) WithAutoRequest(a AutoRequests) *Sync {
	mustHave("WithAutoRequest", "the setting", a)
	s.auto = a
	return s
}

// autoOn is the setting as read before a sync.
type autoOn struct {
	on    bool
	since time.Time
	err   error
}

// keepHold reports whether a sync leaves the threads the user holds back held though a new
// comment came: with auto they would be asked about, and shown to an agent, with no word of
// the user's. So too when the setting could not be read.
func (a autoOn) keepHold() bool { return a.on || a.err != nil }

// autoSince reads the setting for a sync of change c (off for another person's).
func (s *Sync) autoSince(c review.Change) autoOn {
	if s.auto == nil || c.IsTheirs() {
		return autoOn{}
	}
	since, on, err := s.auto.Since(s.now())
	return autoOn{on: on, since: since, err: err}
}

// autoState is what planAutoRequest decides on: a change as it is after a sync.
type autoState struct {
	change review.Change
	// open: the pull request is open on GitHub.
	open     bool
	viewer   string
	threads  []review.Thread
	comments map[review.ThreadID][]review.Comment // oldest first
	requests []review.Request                     // the change's, in the order asked
	since    time.Time
	// linkedAt is when the change was linked to its pull request without asking (zero: the
	// user linked it): what GitHub had by then is handed over by the user only (#419,
	// openspec/changes/archive/2026-12-26-send-all design-link.md 3 章).
	linkedAt time.Time
}

// autoPlan is what to ask: Threads (none: nothing), as a new request (Into "") or added to
// Into, a queued one of yugao's own.
type autoPlan struct {
	Threads []review.ThreadID
	Into    string
}

// planAutoRequest is what to ask by itself of st (design-respond.md 2.2). The threads: the
// last word is a new one of the repository's people (review.AutoAsk), and the thread is in
// no open request. New is by this computer's clock only: copied here after the setting was
// turned on, and after the last request with the thread was made, whoever made it and
// however it ended; and the agent was not shown it yet. They are asked in a new request of
// replies when none is open, added to yugao's own that no agent took yet, and else left for
// a later sync, as are those past the bounds.
func planAutoRequest(st autoState) autoPlan {
	c := st.change
	if !st.open || c.IsTheirs() || c.PRNumber <= 0 || c.State != review.StatePublished {
		return autoPlan{}
	}
	var into *review.Request
	busy := map[review.ThreadID]bool{}
	lastAsked := map[review.ThreadID]time.Time{}
	for i, r := range st.requests {
		if r.State.Open() && r.Kind == review.RequestReply {
			if r.State != review.RequestQueued || r.CreatedBy != actor.UserAuto {
				return autoPlan{}
			}
			into = &st.requests[i]
		}
		for _, id := range r.Threads {
			busy[id] = busy[id] || r.State.Open()
			if r.CreatedAt.After(lastAsked[id]) {
				lastAsked[id] = r.CreatedAt
			}
		}
	}
	room := review.MaxRequestThreads
	if into != nil {
		room -= len(into.Threads)
	} else if review.CheckOpenRequests(st.requests, review.RequestReply) != nil {
		return autoPlan{}
	}
	var out autoPlan
	for _, th := range st.threads {
		if len(out.Threads) >= room {
			break
		}
		last, ok := review.AutoAsk(th, st.comments[th.ID], st.viewer)
		if !ok || busy[th.ID] || !last.ImportedAt.After(st.since) || !last.ImportedAt.After(lastAsked[th.ID]) {
			continue
		}
		// The first sync of a link made without asking copies the comments already there: they
		// are told by GitHub's time, as a sync that failed leaves them to a later one.
		if !st.linkedAt.IsZero() && !last.CreatedAt.After(st.linkedAt) {
			continue
		}
		// A comment the agent was shown was asked about, or handed over by the user, already.
		// The times alone do not tell it: a thread added to yugao's own request is newer than
		// the request, and the oldest requests go from the store.
		if last.AgentVisible {
			continue
		}
		out.Threads = append(out.Threads, th.ID)
	}
	if len(out.Threads) > 0 && into != nil {
		out.Into = into.ID
	}
	return out
}

// errAutoSkip is what is to ask gone meanwhile, or refused now: nothing is written, and
// nothing is wrong.
var errAutoSkip = errors.New("sync: nothing to ask by itself")

// autoRequest asks an agent about change id's new comments after a sync, res its result (its
// count of threads not handed over is made anew when something was asked). A failure is a
// warning: the sync stands, and the next one tries again.
func (s *Sync) autoRequest(ctx context.Context, id review.ChangeID, on autoOn, res *readmodel.SyncResult) {
	err := on.err
	if err == nil && on.on {
		err = s.askNew(ctx, id, on.since, res)
	}
	if err != nil {
		res.Warnings = append(res.Warnings, tAutoFailed.F(i18n.Default(), readmodel.MessageText(i18n.Default(), err)))
	}
}

func (s *Sync) askNew(ctx context.Context, id review.ChangeID, since time.Time, res *readmodel.SyncResult) error {
	// Most syncs bring nothing to ask: seen without a write transaction.
	var plan autoPlan
	if err := s.store.View(ctx, func(tx ReadTx) error {
		st, err := readAutoState(tx, id, since)
		plan = planAutoRequest(st)
		return err
	}); err != nil || len(plan.Threads) == 0 {
		return err
	}
	reqID, err := s.newID(review.PrefixRequest)
	if err != nil {
		return err
	}
	msgID, err := s.newID(review.PrefixMessage)
	if err != nil {
		return err
	}
	notHanded := 0
	err = s.store.Update(ctx, func(tx Tx) error {
		now := s.now()
		st, err := readAutoState(tx, id, since)
		if err != nil {
			return err
		}
		if err := writeAutoRequest(tx, st, reqID, msgID, now); err != nil {
			return err
		}
		v, err := loadView(tx, st.change)
		if err != nil {
			return err
		}
		notHanded = v.notHanded()
		return nil
	})
	switch {
	case errors.Is(err, errAutoSkip), errors.Is(err, review.ErrTooManyMessages):
		return nil // left for a later sync
	case err != nil:
		return err
	}
	res.NotHanded = notHanded
	if res.PR != nil {
		res.PR.NotHanded = notHanded
	}
	return nil
}

// readAutoState reads change id as it is now, for planAutoRequest.
func readAutoState(tx ReadTx, id review.ChangeID, since time.Time) (autoState, error) {
	c, err := tx.Change(id)
	if err != nil {
		return autoState{}, err
	}
	st := autoState{change: c, since: since}
	if a, ok, err := tx.AutoLink(id, c.PRNodeID); err != nil {
		return st, err
	} else if ok && !a.Undone() {
		st.linkedAt = a.LinkedAt
	}
	v, err := loadView(tx, c)
	if err != nil {
		return st, err
	}
	st.open, st.viewer, st.threads, st.comments = v.prState == review.PROpen, v.viewer, v.threads, v.comments
	st.requests, err = tx.Requests(id)
	return st, err
}

// writeAutoRequest writes what planAutoRequest says of st: the request reqID with its
// message msgID, or the threads added to the one there; the threads' comments shown to the
// agent; and the event. errAutoSkip when there is nothing to ask, or it may not be now.
func writeAutoRequest(tx Tx, st autoState, reqID, msgID string, now time.Time) error {
	plan := planAutoRequest(st)
	if len(plan.Threads) == 0 {
		return errAutoSkip
	}
	pr, err := prStateOf(tx, st.change)
	if err != nil {
		return err
	}
	if st.change.CheckLocal(pr) != nil {
		return errAutoSkip
	}
	for _, th := range st.threads {
		if !slices.Contains(plan.Threads, th.ID) {
			continue
		}
		// Only the repository's people's and the viewer's: a bot's or an outsider's comment is
		// shown only when the user asks, even on a thread given to the agent (2.6).
		th.Hold = review.HoldAuto
		if err := tx.ShowGitHubComments(th.ID, review.HandedComments(th, st.comments[th.ID], st.viewer)); err != nil {
			return err
		}
	}
	if plan.Into == "" {
		req, err := review.NewAutoRequest(reqID, st.change, actor.UserAuto, plan.Threads, now)
		if err != nil {
			return err
		}
		if err := tx.InsertRequest(req); err != nil {
			return err
		}
		return recordRequest(tx, req, msgID, now)
	}
	i := slices.IndexFunc(st.requests, func(r review.Request) bool { return r.ID == plan.Into })
	req := st.requests[i]
	req.Threads = append(slices.Clone(req.Threads), plan.Threads...)
	ok, err := tx.AddRequestThreads(req.ID, req.Threads, now)
	if err != nil {
		return err
	}
	if !ok {
		return errAutoSkip // an agent took it, or the user canceled it
	}
	return requestEvent(tx, req, now)
}
