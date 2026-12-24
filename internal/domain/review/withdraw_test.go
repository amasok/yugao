package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
)

const (
	wdChange = ChangeID("chg_01J00000000000000000000001")
	wdThread = ThreadID("th_01J00000000000000000000001")
	wdReply  = "rp_01J00000000000000000000001"
	wdOldReq = "req_01J00000000000000000000001"
	wdReq    = "req_01J00000000000000000000002"
)

var wdAt = time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)

// withdrawable is a draft every condition of design.md 2 章 lets withdraw.
func withdrawable() Withdrawal {
	by := actor.AgentMCP("claude-code")
	old, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	return Withdrawal{
		Reply: &GHReply{ID: wdReply, ChangeID: wdChange, ThreadID: wdThread, Body: "名前が分かりにくい", WrittenBy: by,
			State: ReplyDraft, Version: 2, HeadOID: old, CreatedAt: wdAt, UpdatedAt: wdAt},
		ReplyRequest: wdOldReq,
		Thread: Thread{ID: wdThread, ChangeID: wdChange, State: ThreadOpen,
			Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 3, Line: 3, CommitOID: old}},
		Change: Change{ID: wdChange, Role: RoleTheirs, State: StateOpen, HeadOID: head},
		Request: Request{ID: wdReq, ChangeID: wdChange, Kind: RequestReview, State: RequestTaken, TakenBy: by,
			CreatedAt: wdAt.Add(time.Hour), TakenAt: wdAt.Add(2 * time.Hour)},
		By: by,
	}
}

// Each of conditions 3 to 9 broken alone refuses the withdrawing, with its own error.
func TestCheckWithdrawable(t *testing.T) {
	if err := CheckWithdrawable(withdrawable()); err != nil {
		t.Fatalf("a withdrawable draft: %v", err)
	}
	for _, tc := range []struct {
		name  string
		spoil func(w *Withdrawal)
		want  error
	}{
		{"3 one's own change", func(w *Withdrawal) { w.Change.Role = RoleMine }, ErrWithdrawNotLine},
		{"3 a GitHub thread", func(w *Withdrawal) { w.Thread.Origin = OriginGitHub }, ErrWithdrawNotLine},
		{"3 a question", func(w *Withdrawal) { w.Thread.Question = true }, ErrWithdrawNotLine},
		{"3 no line", func(w *Withdrawal) { w.Thread.Anchor = nil }, ErrWithdrawNotLine},
		{"4 another change's request", func(w *Withdrawal) { w.Request.ChangeID = "chg_01J00000000000000000000009" }, ErrNoRequest},
		{"4 another's request", func(w *Withdrawal) { w.Request.TakenBy = actor.AgentCLI }, nil},
		{"4 queued", func(w *Withdrawal) { w.Request.State = RequestQueued }, nil},
		{"4 done", func(w *Withdrawal) { w.Request.State = RequestDone }, nil},
		{"4 canceled", func(w *Withdrawal) { w.Request.State = RequestCanceled }, ErrRequestCanceled},
		{"4 an ask", func(w *Withdrawal) { w.Request.Kind = RequestAsk }, ErrWithdrawNotReview},
		{"4 a reply", func(w *Withdrawal) { w.Request.Kind = RequestReply }, ErrWithdrawNotReview},
		{"5 no draft", func(w *Withdrawal) { w.Reply = nil }, ErrWithdrawNone},
		{"5 sent", func(w *Withdrawal) { w.Reply.State = ReplyPosted }, ErrWithdrawNone},
		{"5 the user's", func(w *Withdrawal) { w.Reply.WrittenBy = actor.UserTUI }, ErrWithdrawPicked},
		{"5 accepted", func(w *Withdrawal) { w.Reply.AcceptedAt = wdAt }, ErrWithdrawPicked},
		{"5 picked", func(w *Withdrawal) { w.Reply.Picked = true }, ErrWithdrawPicked},
		{"5 a memo", func(w *Withdrawal) { w.Reply.Memo = true }, ErrWithdrawPicked},
		{"5 being sent", func(w *Withdrawal) { w.InFlight = true }, ErrReplySending},
		{"5 a writer of no kind", func(w *Withdrawal) { w.Reply.WrittenBy = "agent" }, ErrWithdrawPicked},
		{"6 another writer", func(w *Withdrawal) { w.Reply.WrittenBy = actor.AgentCLI }, ErrWithdrawOther},
		{"7 no head", func(w *Withdrawal) { w.Reply.HeadOID = "" }, ErrWithdrawNoHead},
		{"7 the head now", func(w *Withdrawal) { w.Reply.HeadOID = w.Change.HeadOID }, ErrWithdrawSameHead},
		{"8 the same time", func(w *Withdrawal) { w.Reply.UpdatedAt = w.Request.CreatedAt }, ErrWithdrawSameRequest},
		{"8 later", func(w *Withdrawal) { w.Reply.UpdatedAt = w.Request.CreatedAt.Add(1) }, ErrWithdrawSameRequest},
		{"8 no time", func(w *Withdrawal) { w.Reply.UpdatedAt = time.Time{} }, ErrWithdrawSameRequest},
		{"8 the same request, earlier", func(w *Withdrawal) { w.ReplyRequest = w.Request.ID }, ErrWithdrawSameRequest},
		{"9 restored", func(w *Withdrawal) { w.Restored = true }, ErrWithdrawRestored},
	} {
		w := withdrawable()
		tc.spoil(&w)
		if err := CheckWithdrawable(w); err == nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	// A draft tied to no request is one before this one by its time.
	w := withdrawable()
	w.ReplyRequest = ""
	if err := CheckWithdrawable(w); err != nil {
		t.Errorf("tied to no request: %v", err)
	}
}

func TestValidateWithdrawReason(t *testing.T) {
	for _, tc := range []struct {
		s  string
		ok bool
	}{
		{"直った", true}, {strings.Repeat("x", 1024), true}, {"a\x1b[2Jb", true}, {"1 行目\n2 行目", true},
		{"", false}, {" \n\t", false}, {"\u200b", false}, {strings.Repeat("x", 1025), false}, {strings.Repeat("あ", 342), false},
		{"a\x00b", false}, {"\xff", false},
	} {
		if err := ValidateWithdrawReason(tc.s); (err == nil) != tc.ok {
			t.Errorf("%.20q: %v", tc.s, err)
		}
	}
}

// What is put back is the draft as it was, a proposal waiting; each state that stops it has
// its own error.
func TestCheckRestorable(t *testing.T) {
	src := withdrawable()
	w := NewWithdrawn(src, "直った", wdAt.Add(3*time.Hour))
	if !w.Valid() || w.Request != wdReq || w.RequestID != wdOldReq || w.Head != src.Change.HeadOID {
		t.Fatalf("withdrawn = %+v", w)
	}
	if got := w.Reply(); got != *src.Reply || !got.IsProposal() {
		t.Errorf("put back = %+v, was %+v", got, *src.Reply)
	}
	if err := w.CheckRestorable(src.Thread, src.Change, false); err != nil {
		t.Errorf("restorable: %v", err)
	}
	back := w
	back.RestoredAt = wdAt.Add(4 * time.Hour)
	if err := back.CheckRestorable(src.Thread, src.Change, true); !errors.Is(err, ErrAlreadyRestored) {
		t.Errorf("restored: %v", err)
	}
	if err := w.CheckRestorable(src.Thread, src.Change, true); !errors.Is(err, ErrRestoreHasDraft) {
		t.Errorf("a new draft: %v", err)
	}
	done := src.Thread
	done.State = ThreadResolved
	if err := w.CheckRestorable(done, src.Change, false); !errors.Is(err, ErrRestoreResolved) {
		t.Errorf("resolved: %v", err)
	}
	other := src.Thread
	other.ID = "th_01J00000000000000000000009"
	if err := w.CheckRestorable(other, src.Change, false); !errors.Is(err, ErrNoWithdrawn) {
		t.Errorf("another thread: %v", err)
	}
	// Counted until a review is approved after it; the same time stays counted.
	ws := []WithdrawnDraft{w, back}
	if n := WithdrawnSince(ws, time.Time{}); n != 1 {
		t.Errorf("never approved: %d", n)
	}
	if n := WithdrawnSince(ws, w.WithdrawnAt); n != 1 {
		t.Errorf("approved at the same time: %d", n)
	}
	if n := WithdrawnSince(ws, w.WithdrawnAt.Add(1)); n != 0 {
		t.Errorf("approved after: %d", n)
	}
}
