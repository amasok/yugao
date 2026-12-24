package review

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// An agent's withdrawing of a line draft it wrote at an earlier head, while it reviews
// another person's pull request again (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md,
// ADR 0121). It is not the user's discarding: it reaches only what CheckWithdrawable lets,
// the text and the agent's reason stay, and the user (alone) puts the draft back.

// MaxWithdrawReason is the most bytes of the reason a draft is withdrawn for.
const MaxWithdrawReason = MaxProposalReason

// MaxWithdrawnListed is the most withdrawn drafts of a change listed with their texts.
const MaxWithdrawnListed = 100

// WithdrawnDraft is a row of withdrawn_drafts: a reply draft an agent withdrew, as it was,
// with why, by whom, when and at which head.
type WithdrawnDraft struct {
	ReplyID   string
	ChangeID  ChangeID
	ThreadID  ThreadID
	Body      string
	WrittenBy actor.Actor
	Version   int
	HeadOID   string // the change's head when the draft was written
	RequestID string // the request the draft was tied to ("" for none)
	CreatedAt time.Time
	UpdatedAt time.Time

	Reason      string // the agent's own word, not checked by yugao
	WithdrawnBy actor.Actor
	Request     string // the request it was withdrawn in
	Head        string // the change's head when it was withdrawn
	WithdrawnAt time.Time
	RestoredAt  time.Time // when the user put it back (zero: not)
	// ByUser: the user withdrew it, as WithdrawnBy suggested (suggestion.go). The count of
	// what went without the user's knowing (app.withdrawnTold) leaves it out; the agent
	// tab's section, its number and restoring do not.
	ByUser bool
}

// Restored reports whether the user put w back (it is never withdrawn again).
func (w WithdrawnDraft) Restored() bool { return !w.RestoredAt.IsZero() }

// Reply is the draft w was, to put back as it was: a proposal waiting.
func (w WithdrawnDraft) Reply() GHReply {
	return GHReply{ID: w.ReplyID, ChangeID: w.ChangeID, ThreadID: w.ThreadID, Body: w.Body, WrittenBy: w.WrittenBy,
		State: ReplyDraft, Version: w.Version, HeadOID: w.HeadOID, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
}

// Valid reports whether w is of a withdrawn draft's form (a row read back may not be: it
// can be written from the sandbox), its texts apart (ValidateReplyBody,
// ValidateWithdrawReason).
func (w WithdrawnDraft) Valid() bool {
	return ValidID(PrefixReply, w.ReplyID) && w.WrittenBy.IsAgent() && w.WithdrawnBy.IsAgent() && w.Version >= 1 &&
		ValidOID(w.HeadOID) && ValidOID(w.Head) && (w.RequestID == "" || ValidID(PrefixRequest, w.RequestID)) &&
		ValidID(PrefixRequest, w.Request) && !w.CreatedAt.IsZero() && !w.UpdatedAt.IsZero() && !w.WithdrawnAt.IsZero()
}

// ToldAfter reports whether w is not put back and was withdrawn after the last approval of a
// review (zero: none approved): what the overview and the screen to send tell. One withdrawn
// at that very time is told.
func (w WithdrawnDraft) ToldAfter(approvedAt time.Time) bool {
	return !w.Restored() && !w.WithdrawnAt.Before(approvedAt)
}

// WithdrawnSince is how many of ws ToldAfter approvedAt is true of.
func WithdrawnSince(ws []WithdrawnDraft, approvedAt time.Time) int {
	n := 0
	for _, w := range ws {
		if w.ToldAfter(approvedAt) {
			n++
		}
	}
	return n
}

var (
	tWithdrawReason = i18n.New("取り下げる理由は 1〜1,024 バイトの UTF-8 です (空白だけは不可)",
		"the reason for withdrawing is 1 to 1,024 bytes of UTF-8 (not only white space)")
	tWithdrawNotLine = i18n.New("取り下げられるのは、ほかの人の PR の行のコメントの案だけです",
		"only a line comment's proposal on another person's pull request can be withdrawn")
	tWithdrawNoRequest = i18n.New("取り下げるには、受け取っているレビューの頼みごとの request が要ります",
		"withdrawing needs the request of the review you took")
	tWithdrawNotReview = i18n.New("取り下げられるのは、レビューの頼みごとの中だけです",
		"a proposal can be withdrawn only while working on a review request")
	tWithdrawNone   = i18n.New("受け入れ待ちの案がありません", "no proposal is waiting")
	tWithdrawPicked = i18n.New("ユーザーが書いた・直した下書きは取り下げられません (要らないと思うなら会話で伝えます)",
		"a draft the user wrote or edited cannot be withdrawn (say so in the conversation if it is not needed)")
	tWithdrawOther = i18n.New("ほかの書き手の案は取り下げられません (ユーザーが x で捨てます)",
		"another writer's proposal cannot be withdrawn (the user discards it with x)")
	tWithdrawNoHead = i18n.New("どの版で書いたか分からない案は取り下げられません (ユーザーが x で捨てます)",
		"a proposal whose head is not known cannot be withdrawn (the user discards it with x)")
	tWithdrawSameHead = i18n.New("今の版で書いた案は取り下げられません。直すなら書き直してください",
		"a proposal written at the current head cannot be withdrawn; rewrite it to change it")
	tWithdrawSameRequest = i18n.New("今の頼みごとより前に書いた案だけを取り下げられます",
		"only a proposal written before the current request can be withdrawn")
	tWithdrawRestored = i18n.New("ユーザーが戻した案は取り下げられません", "a proposal the user restored cannot be withdrawn")
	tDraftWithdrawn   = i18n.New("エージェントがこの案を取り下げました。agent タブの u で戻せます",
		"the agent withdrew this draft. u on the agent tab restores it")
	tNoWithdrawn        = i18n.New("取り下げた案がありません", "no such withdrawn draft")
	tAlreadyRestored    = i18n.New("もう戻しました", "it is restored already")
	tRestoreHasDraft    = i18n.New("このスレッドには新しい下書きがあるので戻せません", "the thread has a new draft: this one cannot be restored")
	tRestoreResolved    = i18n.New("解決済みのスレッドの案は戻せません", "the thread is resolved: its draft cannot be restored")
	tRestoreNotReadable = i18n.New("取り下げた案の記録が読めないので戻せません", "the record of the withdrawn draft cannot be read: it cannot be restored")

	// ErrWithdrawReason is a reason empty, too long, not UTF-8 or with a NUL.
	ErrWithdrawReason = i18n.Errorf(tWithdrawReason)
	// ErrWithdrawNotLine is a thread that holds no line draft (condition 3).
	ErrWithdrawNotLine = i18n.Errorf(tWithdrawNotLine)
	// ErrWithdrawNoRequest is withdrawing with no request, ErrWithdrawNotReview in one of
	// another kind than a review (condition 4).
	ErrWithdrawNoRequest = i18n.Errorf(tWithdrawNoRequest)
	ErrWithdrawNotReview = i18n.Errorf(tWithdrawNotReview)
	// ErrWithdrawNone is a thread with no draft, ErrWithdrawPicked a draft of the user's
	// (condition 5; of one the user took, the withdrawing is suggested: suggestion.go).
	ErrWithdrawNone   = i18n.Errorf(tWithdrawNone)
	ErrWithdrawPicked = i18n.Errorf(tWithdrawPicked)
	// ErrWithdrawOther is another writer's proposal (condition 6).
	ErrWithdrawOther = i18n.Errorf(tWithdrawOther)
	// ErrWithdrawNoHead is a proposal whose head is not known, ErrWithdrawSameHead one of the
	// change's head now (condition 7).
	ErrWithdrawNoHead   = i18n.Errorf(tWithdrawNoHead)
	ErrWithdrawSameHead = i18n.Errorf(tWithdrawSameHead)
	// ErrWithdrawSameRequest is a proposal not written before the request (condition 8).
	ErrWithdrawSameRequest = i18n.Errorf(tWithdrawSameRequest)
	// ErrWithdrawRestored is a proposal the user put back (condition 9).
	ErrWithdrawRestored = i18n.Errorf(tWithdrawRestored)

	// ErrDraftWithdrawn is the user's acting on a proposal the agent withdrew meanwhile.
	ErrDraftWithdrawn = i18n.Errorf(tDraftWithdrawn)

	// Why a withdrawn draft is not put back.
	ErrNoWithdrawn        = i18n.Errorf(tNoWithdrawn)
	ErrAlreadyRestored    = i18n.Errorf(tAlreadyRestored)
	ErrRestoreHasDraft    = i18n.Errorf(tRestoreHasDraft)
	ErrRestoreResolved    = i18n.Errorf(tRestoreResolved)
	ErrRestoreNotReadable = i18n.Errorf(tRestoreNotReadable)
)

// ValidateWithdrawReason checks the reason of withdrawing: 1 to MaxWithdrawReason bytes of
// valid UTF-8 without NUL, not only white space and characters not seen. A terminal's
// control characters are kept; they are taken away where it is shown (termsafe).
func ValidateWithdrawReason(s string) error {
	if len(s) > MaxWithdrawReason || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || blankText(s) {
		return ErrWithdrawReason
	}
	return nil
}

// Withdrawal is what CheckWithdrawable decides on: the thread's draft (nil: none) of change
// c, the request it is tied to, the request by works on, and whether the user put the draft
// back before and it is being sent.
type Withdrawal struct {
	Reply        *GHReply
	ReplyRequest string
	Thread       Thread
	Change       Change
	Request      Request
	By           actor.Actor
	Restored     bool
	InFlight     bool
	// Of an accepted draft (CheckSuggestable), told by rows of any form: withdrawn_drafts
	// has one of it, a suggestion was made of it before, and the user decided to keep it.
	HasWithdrawn, Suggested, Kept bool
}

// checkPlace is nil when w is a line draft's thread and the review request w.By works on:
// conditions 3 and 4.
func (w Withdrawal) checkPlace() error {
	if !w.Thread.IsLineDraftThread(w.Change) {
		return ErrWithdrawNotLine
	}
	if err := w.Request.CheckLink(w.By, w.Change.ID); err != nil {
		return err
	}
	if w.Request.Kind != RequestReview {
		return ErrWithdrawNotReview
	}
	return nil
}

// checkWritten is nil when w's draft is not being sent, is w.By's own, and was written at a
// head known that is not the change's now: the end of condition 5, 6 and 7.
func (w Withdrawal) checkWritten() error {
	switch r := w.Reply; {
	case w.InFlight:
		return ErrReplySending
	case r.WrittenBy != w.By:
		return ErrWithdrawOther
	case !ValidOID(r.HeadOID):
		return ErrWithdrawNoHead
	case !r.OfOldHead(w.Change):
		return ErrWithdrawSameHead
	}
	return nil
}

// CheckWithdrawable is nil when the agent w.By may withdraw the draft w.Reply: conditions 3
// to 9 of design.md 2 章, in their order (the writer's kind and the change are the use
// case's: actor.Check, Change.CheckOp, CheckLocal). The one place they are decided, for the
// withdrawing and for the drafts told when a review is taken.
func CheckWithdrawable(w Withdrawal) error {
	if err := w.checkPlace(); err != nil {
		return err
	}
	r := w.Reply
	if r == nil || r.State != ReplyDraft {
		return ErrWithdrawNone
	}
	if !r.IsProposal() || !r.WrittenBy.IsAgent() {
		return ErrWithdrawPicked
	}
	if err := w.checkWritten(); err != nil {
		return err
	}
	// Both the time and the request: the clocks of the sandbox and the host may differ.
	if r.UpdatedAt.IsZero() || !r.UpdatedAt.Before(w.Request.CreatedAt) || w.ReplyRequest == w.Request.ID {
		return ErrWithdrawSameRequest
	}
	if w.Restored {
		return ErrWithdrawRestored
	}
	return nil
}

// NewWithdrawn is w's draft as withdrawn now for reason (CheckWithdrawable passed).
func NewWithdrawn(w Withdrawal, reason string, now time.Time) WithdrawnDraft {
	r := w.Reply
	return WithdrawnDraft{ReplyID: r.ID, ChangeID: r.ChangeID, ThreadID: r.ThreadID, Body: r.Body, WrittenBy: r.WrittenBy,
		Version: max(r.Version, 1), HeadOID: r.HeadOID, RequestID: w.ReplyRequest, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Reason: reason, WithdrawnBy: w.By, Request: w.Request.ID, Head: w.Change.HeadOID, WithdrawnAt: now}
}

// CheckRestorable is nil when the user may put w back on thread t of change c (open,
// checked by the use case): not put back yet, t still takes a line draft and has none
// (hasDraft).
func (w WithdrawnDraft) CheckRestorable(t Thread, c Change, hasDraft bool) error {
	switch {
	case w.Restored():
		return ErrAlreadyRestored
	case t.ID != w.ThreadID || c.ID != w.ChangeID || !t.IsLineDraftThread(c):
		return ErrNoWithdrawn
	case t.State == ThreadResolved:
		return ErrRestoreResolved
	case hasDraft:
		return ErrRestoreHasDraft
	case ValidateReplyBody(w.Body) != nil:
		return ErrRestoreNotReadable
	}
	return nil
}
