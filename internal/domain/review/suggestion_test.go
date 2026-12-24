package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// suggestable is a draft the user accepted after the request was made: every condition of
// withdraw-accepted design.md 2 章 lets an agent suggest withdrawing it.
func suggestable() Withdrawal {
	w := withdrawable()
	w.Reply.Picked, w.Reply.AcceptedAt, w.Reply.UpdatedAt = true, wdAt.Add(3*time.Hour), wdAt.Add(3*time.Hour)
	return w
}

// Each condition broken alone refuses the suggestion, with its own error; the time the user
// accepted the draft at is no matter.
func TestCheckSuggestable(t *testing.T) {
	w := suggestable()
	if !w.Suggests() || CheckSuggestable(w) != nil {
		t.Fatalf("a suggestable draft: %v, %v", w.Suggests(), CheckSuggestable(w))
	}
	w.Reply.Picked, w.Reply.Memo = false, true
	if !w.Suggests() || CheckSuggestable(w) != nil {
		t.Errorf("a memo: %v, %v", w.Suggests(), CheckSuggestable(w))
	}
	if waiting := withdrawable(); waiting.Suggests() || CheckSuggestable(waiting) == nil {
		t.Error("a proposal waiting is only suggested")
	}
	for _, tc := range []struct {
		name  string
		spoil func(w *Withdrawal)
		want  error
	}{
		{"one's own change", func(w *Withdrawal) { w.Change.Role = RoleMine }, ErrWithdrawNotLine},
		{"no line", func(w *Withdrawal) { w.Thread.Anchor = nil }, ErrWithdrawNotLine},
		{"a question", func(w *Withdrawal) { w.Thread.Question = true }, ErrWithdrawNotLine},
		{"resolved", func(w *Withdrawal) { w.Thread.State = ThreadResolved }, ErrSuggestResolved},
		{"another's request", func(w *Withdrawal) { w.Request.TakenBy = actor.AgentCLI }, nil},
		{"done", func(w *Withdrawal) { w.Request.State = RequestDone }, nil},
		{"an ask", func(w *Withdrawal) { w.Request.Kind = RequestAsk }, ErrWithdrawNotReview},
		{"no draft", func(w *Withdrawal) { w.Reply = nil }, ErrWithdrawNone},
		{"sent", func(w *Withdrawal) { w.Reply.State = ReplyPosted }, ErrWithdrawNone},
		{"the user's text", func(w *Withdrawal) { w.Reply.WrittenBy = actor.UserTUI }, ErrWithdrawPicked},
		{"being sent", func(w *Withdrawal) { w.InFlight = true }, ErrReplySending},
		{"another writer", func(w *Withdrawal) { w.Reply.WrittenBy = actor.AgentCLI }, ErrWithdrawOther},
		{"no head", func(w *Withdrawal) { w.Reply.HeadOID = "" }, ErrWithdrawNoHead},
		{"the head now", func(w *Withdrawal) { w.Reply.HeadOID = w.Change.HeadOID }, ErrWithdrawSameHead},
		{"the same request", func(w *Withdrawal) { w.ReplyRequest = w.Request.ID }, ErrWithdrawSameRequest},
		{"put back", func(w *Withdrawal) { w.HasWithdrawn = true }, ErrWithdrawRestored},
		{"suggested", func(w *Withdrawal) { w.Suggested = true }, ErrSuggested},
		{"kept", func(w *Withdrawal) { w.Suggested, w.Kept = true, true }, ErrSuggestionKept},
	} {
		w := suggestable()
		tc.spoil(&w)
		if err := CheckSuggestable(w); err == nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}

// A suggestion stands on the very draft it was made of, accepted and still the agent's, and
// only while nobody answered.
func TestSuggestionStands(t *testing.T) {
	src := suggestable()
	s := NewSuggestion(src, "直った", wdAt.Add(4*time.Hour))
	if !s.Valid() || s.Version != 2 || s.Head != src.Change.HeadOID || s.Request != wdReq || !s.Same(s.Seen()) {
		t.Fatalf("suggestion = %+v", s)
	}
	type on struct {
		s    WithdrawSuggestion
		r    GHReply
		t    Thread
		c    Change
		gone bool
	}
	now := func() on { return on{s: s, r: *suggestable().Reply, t: suggestable().Thread, c: suggestable().Change} }
	stands := func(o on) bool { return SuggestionStands(o.s, o.r, o.t, o.c, o.gone) }
	if !stands(now()) {
		t.Fatal("does not stand")
	}
	pushed := now()
	pushed.c.HeadOID = strings.Repeat("c", 40)
	if !stands(pushed) {
		t.Error("gone once the author pushed")
	}
	for name, spoil := range map[string]func(o *on){
		"answered":          func(o *on) { o.s.Decided = true },
		"withdrawn once":    func(o *on) { o.gone = true },
		"another version":   func(o *on) { o.r.Version++ },
		"another draft":     func(o *on) { o.r.ID = "rp_01J00000000000000000000009" },
		"the user's text":   func(o *on) { o.r.WrittenBy = actor.UserTUI },
		"another writer":    func(o *on) { o.r.WrittenBy = actor.AgentCLI },
		"waiting":           func(o *on) { o.r.Picked, o.r.AcceptedAt = false, time.Time{} },
		"sent":              func(o *on) { o.r.State = ReplyPosted },
		"resolved":          func(o *on) { o.t.State = ThreadResolved },
		"another thread":    func(o *on) { o.t.ID = "th_01J00000000000000000000009" },
		"one's own change":  func(o *on) { o.c.Role = RoleMine },
		"another change":    func(o *on) { o.s.ChangeID = "chg_01J00000000000000000000009" },
		"no reason":         func(o *on) { o.s.Reason = " " },
		"no head":           func(o *on) { o.s.Head = "main" },
		"a user's":          func(o *on) { o.s.SuggestedBy = actor.UserTUI },
		"a draft of no use": func(o *on) { o.r.HeadOID = "main" },
	} {
		o := now()
		spoil(&o)
		if stands(o) {
			t.Errorf("%s: still stands", name)
		}
	}
	for name, spoil := range map[string]func(s *SuggestionSeen){
		"draft":   func(s *SuggestionSeen) { s.ReplyID = "" },
		"version": func(s *SuggestionSeen) { s.Version++ },
		"reason":  func(s *SuggestionSeen) { s.Reason += "。" },
		"time":    func(s *SuggestionSeen) { s.At = s.At.Add(1) },
	} {
		seen := s.Seen()
		spoil(&seen)
		if s.Same(seen) {
			t.Errorf("another %s is the same", name)
		}
	}
}
