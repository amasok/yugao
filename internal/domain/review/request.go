package review

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// What the user asks an agent (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3 章,
// design-store.md 4 章): a reply to threads (@r), a fix (@f) or a review (@v). Only the user
// asks and cancels; an agent connected over MCP (or the CLI) takes one that is queued and
// finishes the one it took. The request's states:
//
//	queued → taken → done | failed | withdrawn
//	queued | taken → canceled (the user's)
//	taken → queued (released by the agent that took it: TakenBy stays as who released it)

// RequestKind is what is asked.
type RequestKind string

const (
	RequestReply  RequestKind = "reply"
	RequestFix    RequestKind = "fix"
	RequestReview RequestKind = "review"
	// RequestAsk is a request in one line (@a, #243; openspec/changes/archive/2026-12-22-agent-watch
	// design-ask.md 5 章): any open change, before a pull request too, no threads, a note.
	RequestAsk RequestKind = "ask"
)

// ValidRequestKind reports whether k is one of the kinds.
func ValidRequestKind(k RequestKind) bool {
	return k == RequestReply || k == RequestFix || k == RequestReview || k == RequestAsk
}

// TakesThreads reports whether a request of kind k names threads (answers and a fix).
func (k RequestKind) TakesThreads() bool { return k == RequestReply || k == RequestFix }

// RequestState is where a request is.
type RequestState string

const (
	RequestQueued    RequestState = "queued"
	RequestTaken     RequestState = "taken"
	RequestDone      RequestState = "done"
	RequestFailed    RequestState = "failed"
	RequestWithdrawn RequestState = "withdrawn"
	RequestCanceled  RequestState = "canceled"
)

// ValidRequestState reports whether s is one of the states.
func ValidRequestState(s RequestState) bool {
	switch s {
	case RequestQueued, RequestTaken, RequestDone, RequestFailed, RequestWithdrawn, RequestCanceled:
		return true
	}
	return false
}

// Open reports whether s is a state not ended (queued or taken).
func (s RequestState) Open() bool { return s == RequestQueued || s == RequestTaken }

// The requests' limits (design-agent.md 3 章, design.md 7.3, design-store.md 4 章).
const (
	MaxRequestNoteBytes   = 2048
	MaxRequestResultBytes = 4096
	MaxRequestThreads     = 50
	// MaxOpenRequests is the most requests a change may have open (queued or taken).
	MaxOpenRequests = 3
	// MaxRequests is the most a store keeps: past it, the oldest ended go.
	MaxRequests = 200
	// RequestStaleAfter is how long a taken request may go without a move before it is
	// shown as maybe stuck.
	RequestStaleAfter = 30 * time.Minute
)

var (
	tRequestNote = i18n.New("一言は 2 KiB までの UTF-8 です", "the note is UTF-8 of at most 2 KiB")
	// ErrRequestNote is a note too long or not UTF-8.
	ErrRequestNote         = i18n.Errorf(tRequestNote)
	tRequestResult         = i18n.New("結果の文は 4 KiB までの UTF-8 です", "the result's note is UTF-8 of at most 4 KiB")
	ErrRequestResult       = i18n.Errorf(tRequestResult)
	tRequestKind           = i18n.New("頼みごとの種類が違います (返信案・修正・レビュー・一言)", "not a kind of request (answers, a fix, a review, a request in one line)")
	ErrRequestKind         = i18n.Errorf(tRequestKind)
	tRequestThreads        = i18n.New("対象のスレッドは 50 までです", "at most 50 threads")
	ErrRequestThreads      = i18n.Errorf(tRequestThreads)
	tRequestNeedsThreads   = i18n.New("返信案・修正は対象のスレッドが要ります", "answers and fixes need threads")
	ErrRequestNeedsThreads = i18n.Errorf(tRequestNeedsThreads)
	tRequestNoThreads      = i18n.New("レビューの頼みごとはスレッドを取りません (変更全体)", "a review request takes no threads (the whole change)")
	ErrRequestNoThreads    = i18n.Errorf(tRequestNoThreads)
	tTooManyRequests       = i18n.New("開いた頼みごとは 1 つの変更に 3 つまでです", "at most 3 open requests a change")
	ErrTooManyRequests     = i18n.Errorf(tTooManyRequests)
	tRequestKindOpen       = i18n.New("前に頼んだものが終わっていません (c で取り消す)", "the one asked before is not finished (c cancels it)")
	ErrRequestKindOpen     = i18n.Errorf(tRequestKindOpen)
	tRequestAutoOpen       = i18n.New("yugao が設定 [agent] auto_request で自動で頼んだものが終わっていません (c で取り消すと、自分で頼めます)",
		"the one yugao asked by itself (the setting [agent] auto_request) is not finished (cancel it with c to ask yourself)")
	// ErrRequestAutoOpen is ErrRequestKindOpen of a request of actor.UserAuto's.
	ErrRequestAutoOpen   = i18n.Errorf(tRequestAutoOpen)
	tNoRequest           = i18n.New("その頼みごとはありません", "no such request")
	ErrNoRequest         = i18n.Errorf(tNoRequest)
	tRequestTaken        = i18n.New("ほかの agent が受け取りました", "another agent took it")
	ErrRequestTaken      = i18n.Errorf(tRequestTaken)
	tRequestCanceled     = i18n.New("取り消された頼みごとです", "the request was canceled")
	ErrRequestCanceled   = i18n.Errorf(tRequestCanceled)
	tRequestNotYours     = i18n.New("あなたが受け取った頼みごとではありません", "you did not take that request")
	ErrRequestNotYours   = i18n.Errorf(tRequestNotYours)
	tRequestEnded        = i18n.New("終わった頼みごとです", "the request has ended")
	ErrRequestEnded      = i18n.Errorf(tRequestEnded)
	tRequestResultKind   = i18n.New("result は done・failed・withdraw・release のどれかです", "result is done, failed, withdraw or release")
	ErrRequestResultKind = i18n.Errorf(tRequestResultKind)
	tRequestCommit       = i18n.New("commit は修正 (fix) の頼みごとだけです", "commit is for a fix request only")
	ErrRequestCommit     = i18n.Errorf(tRequestCommit)
	tRequestCommitHere   = i18n.New("この修正は変更のブランチに直接コミットします。commit なしで終えてください", "this fix is committed directly on the change's branch: finish it without commit")
	// ErrRequestCommitHere is a commit given on finishing a fix with no worktree (asked
	// before the pull request): its commits are linked by their Yugao-Thread lines.
	ErrRequestCommitHere = i18n.Errorf(tRequestCommitHere)
	tRequestNoPR         = i18n.New("返信案は PR を出したあとに頼めます", "replies can be asked for once the pull request is out")
	// ErrRequestNoPR is a request for replies on a change with no pull request.
	ErrRequestNoPR      = i18n.Errorf(tRequestNoPR)
	tRequestKindRole    = i18n.New("自分の PR では返信案・修正、ほかの人の PR ではレビューだけを頼めます", "one's own pull request takes answers and fixes, another person's a review")
	ErrRequestKindRole  = i18n.Errorf(tRequestKindRole)
	tRequestReleaseNote = i18n.New("戻すときは、なぜ戻すかを note に書きます", "releasing takes a note saying why")
	// ErrRequestReleaseNote is a release with no note.
	ErrRequestReleaseNote = i18n.Errorf(tRequestReleaseNote)
	tRequestReleaseMade   = i18n.New("作ったものがある頼みごとは戻せません (done か failed で終える)", "a request something was made for cannot be released (finish it done or failed)")
	// ErrRequestReleaseMade is a release of a request something was tied to after it was
	// taken (a draft, a proposal).
	ErrRequestReleaseMade   = i18n.Errorf(tRequestReleaseMade)
	tRequestReleaseCommit   = i18n.New("戻すときは commit を渡せません", "releasing takes no commit")
	ErrRequestReleaseCommit = i18n.Errorf(tRequestReleaseCommit)
	tRequestNotOpen         = i18n.New("取り消せるのは待っているか作業中の頼みごとだけです", "only a queued or taken request can be canceled")
	ErrRequestNotOpen       = i18n.Errorf(tRequestNotOpen)
	tRequestAskNote         = i18n.New("一言を書いてください", "write the request in one line")
	// ErrRequestAskNote is a request in one line with no note.
	ErrRequestAskNote    = i18n.Errorf(tRequestAskNote)
	tRequestAskThreads   = i18n.New("一言で頼むときはスレッドを取りません", "a request in one line takes no threads")
	ErrRequestAskThreads = i18n.Errorf(tRequestAskThreads)
)

// Request is one request of a change.
type Request struct {
	ID        string
	ChangeID  ChangeID
	Kind      RequestKind
	Note      string
	Threads   []ThreadID
	HeadOID   string
	State     RequestState
	TakenBy   actor.Actor
	TakenAt   time.Time
	Worktree  string
	ResultOID string
	// AcceptedOID is the fix's commit the user accepted ("" none; only ResultOID).
	AcceptedOID string
	// PushedOID is the accepted commit once pushed ("" not yet; only AcceptedOID).
	PushedOID string
	// ResultNote is the agent's own word on how it went (not checked by yugao).
	ResultNote string
	CreatedBy  actor.Actor
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ValidateRequestNote checks a request's note: up to MaxRequestNoteBytes of UTF-8 ("" is
// none).
func ValidateRequestNote(s string) error {
	if len(s) > MaxRequestNoteBytes || !utf8.ValidString(s) {
		return ErrRequestNote
	}
	return nil
}

// ValidateRequestResult checks an agent's note on finishing: up to MaxRequestResultBytes
// of UTF-8.
func ValidateRequestResult(s string) error {
	if len(s) > MaxRequestResultBytes || !utf8.ValidString(s) {
		return ErrRequestResult
	}
	return nil
}

// NewRequest is the user's request of kind on change c, queued: by must be the user; the
// kind must fit the change (reply and fix on one's own pull request, review on another
// person's; before one's own pull request, review and fix: local-canvas design-ask.md 2 章)
// and its threads (none for a review, 1 to 50 else).
// A request in one line (ask) fits any open change, takes no threads and needs a note.
func NewRequest(id string, c Change, by actor.Actor, kind RequestKind, threads []ThreadID, note string, now time.Time) (Request, error) {
	if !by.IsUser() {
		return Request{}, actor.ErrUserOnly
	}
	return newRequest(id, c, by, kind, threads, note, now)
}

// NewAutoRequest is yugao's own request of replies to threads on change c, by the user's
// setting [agent] auto_request (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.3):
// by must be actor.UserAuto; the kind is reply and the note empty, whatever wrote the
// comments. On one's own pull request only.
func NewAutoRequest(id string, c Change, by actor.Actor, threads []ThreadID, now time.Time) (Request, error) {
	if err := actor.Check(by, actor.OpAutoRequest); err != nil {
		return Request{}, err
	}
	if err := c.CheckOp(actor.OpAutoRequest); err != nil {
		return Request{}, err
	}
	return newRequest(id, c, by, RequestReply, threads, "", now)
}

func newRequest(id string, c Change, by actor.Actor, kind RequestKind, threads []ThreadID, note string, now time.Time) (Request, error) {
	if !ValidRequestKind(kind) {
		return Request{}, ErrRequestKind
	}
	if c.State == StateClosed {
		return Request{}, ErrChangeClosed
	}
	if kind == RequestAsk {
		switch {
		case len(threads) > 0:
			return Request{}, ErrRequestAskThreads
		case strings.TrimSpace(note) == "":
			return Request{}, ErrRequestAskNote
		}
		if err := ValidateRequestNote(note); err != nil {
			return Request{}, err
		}
		return Request{ID: id, ChangeID: c.ID, Kind: kind, Note: note, HeadOID: c.HeadOID,
			State: RequestQueued, CreatedBy: by, CreatedAt: now, UpdatedAt: now}, nil
	}
	if c.PRNumber <= 0 && !c.IsTheirs() {
		if kind == RequestReply {
			return Request{}, ErrRequestNoPR
		}
	} else if (kind == RequestReview) != c.IsTheirs() {
		return Request{}, ErrRequestKindRole
	}
	switch {
	case kind == RequestReview && len(threads) > 0:
		return Request{}, ErrRequestNoThreads
	case kind != RequestReview && len(threads) == 0:
		return Request{}, ErrRequestNeedsThreads
	case len(threads) > MaxRequestThreads:
		return Request{}, ErrRequestThreads
	}
	if err := ValidateRequestNote(note); err != nil {
		return Request{}, err
	}
	return Request{ID: id, ChangeID: c.ID, Kind: kind, Note: note, Threads: threads, HeadOID: c.HeadOID,
		State: RequestQueued, CreatedBy: by, CreatedAt: now, UpdatedAt: now}, nil
}

// CheckOpenRequests refuses a new request of kind when the change has MaxOpenRequests open
// or one of the same kind open (open are the change's open requests).
func CheckOpenRequests(open []Request, kind RequestKind) error {
	n := 0
	for _, r := range open {
		if !r.State.Open() {
			continue
		}
		if r.Kind == kind {
			if r.CreatedBy == actor.UserAuto {
				return ErrRequestAutoOpen // not one the user remembers asking
			}
			return ErrRequestKindOpen
		}
		n++
	}
	if n >= MaxOpenRequests {
		return ErrTooManyRequests
	}
	return nil
}

// Released reports whether r was taken and put back in the queue (queued, TakenBy kept as
// who released it).
func (r Request) Released() bool { return r.State == RequestQueued && r.TakenBy != "" }

// Made reports whether something was tied to r after it was taken (a draft or a proposal
// moved UpdatedAt past TakenAt): it may not be released then.
func (r Request) Made() bool { return r.UpdatedAt.After(r.TakenAt) }

// Stale reports whether r is taken and has not moved for RequestStaleAfter at now.
func (r Request) Stale(now time.Time) bool {
	return r.State == RequestTaken && now.Sub(r.UpdatedAt) >= RequestStaleAfter
}

// FinishResult is what an agent says of a request it took.
type FinishResult string

const (
	FinishDone     FinishResult = "done"
	FinishFailed   FinishResult = "failed"
	FinishWithdraw FinishResult = "withdraw"
	// FinishRelease puts the request back in the queue for another agent (TakenBy stays, as
	// who released it; openspec/changes/archive/2026-12-22-agent-watch design-wait.md 4 章).
	FinishRelease FinishResult = "release"
)

// State is the request's state after result ("" for none of the results).
func (f FinishResult) State() RequestState {
	switch f {
	case FinishDone:
		return RequestDone
	case FinishFailed:
		return RequestFailed
	case FinishWithdraw:
		return RequestWithdrawn
	case FinishRelease:
		return RequestQueued
	}
	return ""
}

// CheckFinish is nil when by may finish r: by took it and it is still taken. A canceled
// one is ErrRequestCanceled, another ended one ErrRequestEnded.
func (r Request) CheckFinish(by actor.Actor) error {
	switch {
	case r.State == RequestCanceled:
		return ErrRequestCanceled
	case r.State == RequestQueued:
		return ErrRequestNotYours
	case r.State != RequestTaken:
		return ErrRequestEnded
	case r.TakenBy != by:
		return ErrRequestNotYours
	}
	return nil
}

// CheckLink is nil when by may tie a draft of change c to r: r is of c, taken by by.
func (r Request) CheckLink(by actor.Actor, c ChangeID) error {
	if r.ChangeID != c {
		return ErrNoRequest
	}
	return r.CheckFinish(by)
}
