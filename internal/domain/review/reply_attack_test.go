package review

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The edges of needs_agent and of the reply body (issue #18).

func TestAttackNeedsAgentEdges(t *testing.T) {
	body := func(state, text string) func(*GHComment) {
		return func(g *GHComment) { g.Kind, g.ReviewState = KindReviewBody, state }
	}
	withBody := func(c Comment, s string) Comment { c.Body = s; return c }
	draft := func(c Comment) Comment { c.State = Draft; return c }
	for _, tc := range []struct {
		name   string
		cms    []Comment
		viewer string
		want   bool
	}{
		{"an empty review body after the question", []Comment{ghc("rev", 1, nil), withBody(ghc("rev2", 2, body("COMMENTED", "")), "")}, "me", true},
		{"a blank review body is silent", []Comment{ghc("me", 1, nil), withBody(ghc("rev2", 2, body("COMMENTED", "")), " \n\t")}, "me", false},
		{"a blank review comment (not a body) counts", []Comment{ghc("me", 1, nil), withBody(ghc("rev2", 2, nil), "")}, "me", true},
		{"an approval with text is silent", []Comment{ghc("me", 1, nil), ghc("rev2", 2, body("APPROVED", ""))}, "me", false},
		{"an approval comment (not a body) counts", []Comment{ghc("me", 1, nil), ghc("rev2", 2, func(g *GHComment) { g.ReviewState = "APPROVED" })}, "me", true},
		{"changes requested with text counts", []Comment{ghc("me", 1, nil), ghc("rev2", 2, body("CHANGES_REQUESTED", ""))}, "me", true},
		{"input out of time order, the viewer last", []Comment{ghc("me", 5, nil), ghc("rev", 1, nil)}, "me", false},
		{"input out of time order, the member last", []Comment{ghc("rev", 5, nil), ghc("me", 1, nil)}, "me", true},
		{"the same time keeps the given order", []Comment{ghc("rev", 1, nil), ghc("me", 1, nil)}, "me", false},
		{"the same time, the other way", []Comment{ghc("me", 1, nil), ghc("rev", 1, nil)}, "me", true},
		{"no viewer known: the viewer's own counts as another", []Comment{ghc("me", 1, nil)}, "", true},
		{"the viewer's login in another case", []Comment{ghc("rev", 1, nil), ghc("Me", 2, nil)}, "mE", false},
		{"a draft of the user's is not sent", []Comment{ghc("me", 1, nil), draft(Comment{ID: "cm_d", Author: actor.UserTUI, Body: "x", CreatedAt: r0.Add(9)})}, "me", false},
		{"a login that is empty", []Comment{ghc("", 1, nil)}, "me", false},
		{"a bot with the viewer's login", []Comment{ghc("rev", 1, nil), ghc("ci", 2, func(g *GHComment) { g.AuthorType = "Bot" })}, "me", false},
	} {
		got := NeedsAgent(ghThread(), tc.cms, GHSide{Viewer: tc.viewer})
		if got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// A posted reply draft does not keep the thread from the agent; neither does a state.
	th := ghThread()
	th.State = ThreadResolved
	if NeedsAgent(th, []Comment{ghc("rev", 1, nil)}, GHSide{Viewer: "me"}) {
		t.Error("a resolved thread needs the agent")
	}
}

func TestAttackHoldReasonEdges(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType, g.Insider = "Bot", false }
	outsider := func(g *GHComment) { g.Insider = false }
	approved := func(g *GHComment) { g.Kind, g.ReviewState, g.Insider = KindReviewBody, "APPROVED", false }
	for _, tc := range []struct {
		name string
		cms  []Comment
		want string
	}{
		// Nothing of another person's: kept, but not as an outsider's (#24).
		{"no comments", nil, "own"},
		{"only the viewer's", []Comment{ghc("me", 1, nil)}, "own"},
		{"the viewer and a bot", []Comment{ghc("me", 1, nil), ghc("ci", 2, bot)}, "bot"},
		{"a silent outsider approval and a bot", []Comment{ghc("x", 1, approved), ghc("ci", 2, bot)}, "bot"},
		{"a member's approval is silent too", []Comment{ghc("rev", 1, func(g *GHComment) { g.Kind, g.ReviewState = KindReviewBody, "APPROVED" })}, "own"},
		{"an outsider then a member", []Comment{ghc("x", 1, outsider), ghc("rev", 2, nil)}, ""},
		{"a member whose login is the viewer's", []Comment{ghc("ME", 1, nil)}, "own"},
	} {
		if got := HoldReason(tc.cms, "me"); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// give and hold override the writers.
	th := ghThread()
	cms := []Comment{ghc("ci", 1, bot)}
	th.Hold = HoldGive
	if Held(th, cms, "me") {
		t.Error("give is held")
	}
	th.Hold = HoldHold
	if !Held(th, []Comment{ghc("rev", 1, nil)}, "me") {
		t.Error("hold is not held")
	}
	th.Hold = "" // a thread read before migration 4 is auto
	if !Held(th, cms, "me") || Held(th, []Comment{ghc("rev", 1, nil)}, "me") {
		t.Error("an empty hold is not auto")
	}
	if ValidHold("") || ValidHold("HOLD") || Hold("x").Next() != HoldHold {
		t.Error("hold values")
	}
}

func TestAttackReplyBodyEdges(t *testing.T) {
	for name, tc := range map[string]struct {
		in      string
		wantErr error
	}{
		"most":           {strings.Repeat("a", MaxReplyBytes), nil},
		"one over":       {strings.Repeat("a", MaxReplyBytes+1), ErrReplyTooLong},
		"most in kanji":  {strings.Repeat("あ", MaxReplyBytes/3), nil},
		"kanji over":     {strings.Repeat("あ", MaxReplyBytes/3+1), ErrReplyTooLong},
		"too long first": {strings.Repeat("\xff", MaxReplyBytes+1), ErrReplyTooLong},
		"bad utf-8":      {"a\xffb", ErrNotUTF8},
		"no-break space": {" ", ErrBodyEmpty},
		"one letter":     {"a", nil},
	} {
		if err := ValidateReplyBody(tc.in); err != tc.wantErr {
			t.Errorf("%s: %v, want %v", name, err, tc.wantErr)
		}
	}
}

// A text of characters that are not seen alone is empty: the screens and the store drop them
// (#260). One seen among them is enough.
func TestAttackInvisibleBodyIsEmpty(t *testing.T) {
	for name, s := range map[string]string{
		"zero width space": "\u200b", "joiners": "\u200d\u200c", "word joiner": " \u2060\n", "bom": "\ufeff",
		"direction": "\u202e\u202c", "isolates": "\u2066\u2069", "tags": "\U000e0041\U000e007f", "soft hyphen": "\u00ad",
		"variation selectors": "\ufe0f\U000e0100", "hangul filler": "\u3164\u115f", "controls": "\x1b\x07\x00", "line separator": "\u2028\u2029",
	} {
		if err := ValidateReplyBody(s); err != ErrBodyEmpty {
			t.Errorf("reply of %s: %v", name, err)
		}
		if err := ValidatePlanBody(s); err != ErrBodyEmpty && name != "controls" { // (a NUL is told first)
			t.Errorf("plan of %s: %v", name, err)
		}
		if err := ValidateReplyBody(s + "あ"); err != nil {
			t.Errorf("reply of %s and a letter: %v", name, err)
		}
	}
	if err := ValidateReplyBody("👩\u200d💻\ufe0f"); err != nil {
		t.Errorf("an emoji joined: %v", err)
	}
}

// Holding and resolving: the choices of a thread that cannot take them.
func TestAttackThreadChoices(t *testing.T) {
	line := ghThread()
	conv := ghThread()
	conv.GH.Subject = SubjectConversation
	local := Thread{ID: "th_l", State: ThreadOpen}
	if err := conv.SetResolveOnSend(true, true, r0); err != ErrCannotResolve {
		t.Errorf("conversation: %v", err)
	}
	if err := conv.SetResolveOnSend(false, true, r0); err != nil {
		t.Errorf("turning it off on a conversation: %v", err)
	}
	if err := local.SetResolveOnSend(false, true, r0); err != ErrNotGitHubThread {
		t.Errorf("local: %v", err)
	}
	if err := local.SetHold(HoldHold, r0); err != ErrNotGitHubThread {
		t.Errorf("local hold: %v", err)
	}
	gone := ghThread()
	gone.GH.Gone = true
	if err := gone.SetResolveOnSend(true, true, r0); err != ErrCannotResolve {
		t.Errorf("gone: %v", err)
	}
	noResolve := ghThread()
	noResolve.GH.CanResolve = false
	if err := noResolve.SetResolveOnSend(true, true, r0); err != ErrCannotResolve {
		t.Errorf("cannot resolve: %v", err)
	}
	done := ghThread()
	done.State = ThreadResolved
	if err := done.SetResolveOnSend(true, true, r0); err != ErrAlreadyResolved {
		t.Errorf("resolved: %v", err)
	}
	if err := line.SetHold("nope", r0); err == nil {
		t.Error("a bad hold")
	}
	// Picking needs a thread GitHub lets the viewer reply to.
	noReply := ghThread()
	noReply.GH.CanReply = false
	r := GHReply{State: ReplyDraft}
	if err := r.SetPickedDraft(noReply, Change{}, true, false, r0); err != ErrCannotReply {
		t.Errorf("pick without reply: %v", err)
	}
	if err := r.SetPickedDraft(noReply, Change{}, false, false, r0); err != nil {
		t.Errorf("unpick without reply: %v", err)
	}
	if err := r.SetPickedDraft(line, Change{}, true, true, r0); err != ErrReplySending {
		t.Errorf("pick while sending: %v", err)
	}
	if err := r.CheckDeletable(true); err != ErrReplySending {
		t.Errorf("delete while sending: %v", err)
	}
	// A gone thread takes no reply.
	if _, err := WriteDraft(&gone, Change{}, nil, actor.AgentCLI, "x", false, "rp_1", r0); err != ErrCannotReply {
		t.Errorf("reply to a gone thread: %v", err)
	}
}
