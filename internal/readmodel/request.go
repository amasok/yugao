package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// What the user asked the agents (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3・4 章):
// yugao agent wait|requests|take|finish and the MCP tools wait_for_request, take_request and
// finish_request show these.

// Request is one request.
type Request struct {
	ID       string `json:"id"`
	ChangeID string `json:"change_id"`
	PR       int    `json:"pr,omitempty"`
	// Refs are the change's references outside with a value as they are now, by key (#216;
	// none when there are none, nor in finish's answer).
	Refs map[string]string `json:"refs,omitempty"`
	// Kind is reply (answer the threads), fix (fix what the threads ask) or review (review
	// the whole change) or ask (what the note says).
	Kind string `json:"kind"`
	// Origin is who asked: OriginUser, the user, or OriginAuto, yugao by the user's setting
	// [agent] auto_request (#257; the note is empty then).
	Origin string `json:"origin"`
	// State is queued, taken, done, failed, withdrawn or canceled.
	State   string        `json:"state"`
	Note    termsafe.Text `json:"note"`
	Threads []string      `json:"threads"`
	HeadOID string        `json:"head_oid"`
	TakenBy termsafe.Text `json:"taken_by,omitempty"`
	// ReleasedBy is the agent that took it and put it back in the queue (queued only; its
	// note is ResultNote).
	ReleasedBy termsafe.Text `json:"released_by,omitempty"`
	// TakenAt is when it was taken (nil before).
	TakenAt *time.Time `json:"taken_at,omitempty"`
	// Worktree and Branch are where a fix (@f) is made: the worktree yugao made at HeadOID,
	// and its branch. The agent commits there; only the branch's commits are used. A fix
	// asked before the pull request has no worktree: Branch is the change's own branch, which
	// the agent commits on (openspec/changes/local-canvas design-ask.md 4.3; not in
	// finish's answer).
	Worktree termsafe.Text `json:"worktree,omitempty"`
	Branch   string        `json:"branch,omitempty"`
	// ResultOID is a fix's commit yugao checked when it was finished; Accepted: the user
	// accepted it (it is pushed from the confirmation to send).
	ResultOID string `json:"result_oid,omitempty"`
	Accepted  bool   `json:"accepted,omitempty"`
	// Pushed: the accepted commit was pushed.
	Pushed bool `json:"pushed,omitempty"`
	// ResultNote is the agent's own word on how it went: not checked by yugao.
	ResultNote termsafe.Text `json:"result_note,omitempty"`
	// Stale: taken, and nothing moved for 30 minutes (maybe stuck: the user may cancel it).
	Stale     bool      `json:"stale,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// The values of a request's Origin.
const (
	OriginUser = "user"
	OriginAuto = "auto"
)

// originOf is the origin of a request made by a.
func originOf(a actor.Actor) string {
	if a == actor.UserAuto {
		return OriginAuto
	}
	return OriginUser
}

// RequestOf is r as shown at now (pr: its change's pull request's number; branch: its
// change's branch; refs: its change's references, checked again here).
func RequestOf(r review.Request, pr int, branch string, refs review.Refs, now time.Time) Request {
	out := Request{ID: r.ID, ChangeID: string(r.ChangeID), PR: pr, Refs: checkedRefs(refs).Values(), Kind: string(r.Kind), Origin: originOf(r.CreatedBy), State: string(r.State),
		Note: termsafe.TextOf(r.Note), Threads: []string{}, HeadOID: termsafe.Visible(r.HeadOID),
		TakenBy: termsafe.TextOf(string(r.TakenBy)), ResultNote: termsafe.TextOf(r.ResultNote),
		Stale: r.Stale(now), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
	if r.State == review.RequestQueued || (r.State == review.RequestCanceled && r.TakenAt.IsZero()) {
		// Queued with a taker: released by it (design-wait.md 4.2); canceled after it was
		// released, the same.
		out.ReleasedBy, out.TakenBy = out.TakenBy, ""
	}
	for _, id := range r.Threads {
		out.Threads = append(out.Threads, string(id))
	}
	switch {
	case r.Kind != review.RequestFix:
	case r.Worktree != "":
		out.Worktree = termsafe.PathText(r.Worktree)
		if pr > 0 {
			out.Branch = review.FixBranch(pr)
		}
	case pr <= 0 || r.State.Open():
		// Asked before the pull request, which may be out since. (An ended one of a pull
		// request with none had its worktree thrown away.)
		// Only of a branch's form: the row may be written past yugao, and the agent is told
		// to commit there.
		if review.ValidRef(branch) {
			out.Branch = termsafe.Visible(branch)
		}
	}
	if review.ValidOID(r.ResultOID) {
		out.ResultOID = r.ResultOID
		out.Accepted = r.AcceptedOID == r.ResultOID
		out.Pushed = out.Accepted && r.PushedOID == r.ResultOID
	}
	if !r.TakenAt.IsZero() {
		at := r.TakenAt.UTC()
		out.TakenAt = &at
	}
	return out
}

// Requests are requests in the order asked.
type Requests struct {
	SchemaVersion int       `json:"schema_version"`
	Requests      []Request `json:"requests"`
	// More: there are more, left out to keep the answer small.
	More bool `json:"more,omitempty"`
}

// The states of a wait for a request.
const (
	RequestWaitQueued  = "queued"
	RequestWaitTimeout = "timeout"
)

// RequestWait is what waiting for a request found: queued and the requests waiting to be
// taken, or timeout and none.
type RequestWait struct {
	Status   string    `json:"status"`
	Requests []Request `json:"requests"`
	More     bool      `json:"more,omitempty"`
}

// RequestTaken is a request taken, with what it is about: the threads it names, as the
// agent may read them (only the comments handed to it). ThreadsOmitted: they were too many
// to fit; read them with list_threads (yugao thread show).
type RequestTaken struct {
	Request        Request  `json:"request"`
	Threads        []Thread `json:"threads"`
	ThreadsOmitted bool     `json:"threads_omitted,omitempty"`
	// OldDrafts are, of a review of another person's pull request, where the taker's
	// proposals of an earlier head are that it may withdraw (#316), and OldDraftsHint what to
	// do with them. Neither is there when there are none, or they could not be read.
	OldDrafts     []OldDraft `json:"old_drafts,omitempty"`
	OldDraftsHint string     `json:"old_drafts_hint,omitempty"`
}

// CrossRequest is a request to the agents as the dashboard shows it (section 4, design-agent.md
// 4 章), made of a store's reading only to read (review.CrossRequest): its values checked.
type CrossRequest struct {
	ID, ChangeID string
	PR           int
	Title        termsafe.Text // the change's
	// Kind is reply, fix, review or "?"; State queued, taken, done, failed, withdrawn,
	// canceled or "?".
	Kind, State string
	// Note is the user's note, ResultNote the agent's own word (not checked by yugao).
	Note, ResultNote     termsafe.Text
	Threads              int
	CreatedAt, UpdatedAt time.Time
	// Waiting is how many proposals tied to it wait for the user.
	Waiting int
	// Origin is who asked (Request.Origin).
	Origin string
}

// Auto reports whether yugao asked r by the user's setting.
func (r CrossRequest) Auto() bool { return r.Origin == OriginAuto }

// Open reports whether r is not ended (queued or taken).
func (r CrossRequest) Open() bool {
	return review.RequestState(r.State).Open()
}

// Stale reports whether r is taken and nothing moved for review.RequestStaleAfter at now
// (maybe stuck: c cancels it).
func (r CrossRequest) Stale(now time.Time) bool {
	return review.Request{State: review.RequestState(r.State), UpdatedAt: r.UpdatedAt}.Stale(now)
}

// CrossRequestsOf are rs as shown: those of an id or a change not valid are left out.
func CrossRequestsOf(rs []review.CrossRequest) []CrossRequest {
	var out []CrossRequest
	for _, r := range rs {
		if len(out) >= review.MaxCrossRequests {
			break
		}
		id, ch := termsafe.Visible(r.ID), termsafe.Visible(r.ChangeID)
		if !review.ValidID(review.PrefixRequest, id) || !review.ValidID(review.PrefixChange, ch) {
			continue
		}
		out = append(out, CrossRequest{ID: id, ChangeID: ch, PR: prNumber(r.PRNumber),
			Title: termsafe.VisibleText(r.Title).Clip(review.MaxCrossText),
			Kind:  oneOf(r.Kind, false, string(review.RequestReply), string(review.RequestFix), string(review.RequestReview), string(review.RequestAsk)),
			State: oneOf(r.State, false, string(review.RequestQueued), string(review.RequestTaken), string(review.RequestDone),
				string(review.RequestFailed), string(review.RequestWithdrawn), string(review.RequestCanceled)),
			Note:       termsafe.TextOf(r.Note).Clip(review.MaxCrossText),
			ResultNote: termsafe.TextOf(r.ResultNote).Clip(review.MaxCrossText),
			Threads:    count(r.Threads), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Waiting: count(r.Waiting),
			Origin: originOf(actor.Actor(r.CreatedBy))})
	}
	return out
}

// RequestUpdate is a request after it moved (finished or canceled).
type RequestUpdate struct {
	Request Request `json:"request"`
}
