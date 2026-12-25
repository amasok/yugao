package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The rules of a GitHub thread for the agent (openspec/changes/archive/2026-12-04-review-response design.md
// 4.2) and of its reply draft (4.4).

var r0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func ghThread() Thread {
	return Thread{ID: "th_1", State: ThreadOpen, Origin: OriginGitHub, Hold: HoldAuto,
		GH: GHThread{NodeID: "PRRT_1", Subject: SubjectLine, CanReply: true, CanResolve: true}}
}

func ghc(login string, at int, f func(*GHComment)) Comment {
	c := Comment{ID: CommentID("cm_" + login), Author: actor.Actor("github:" + login), State: SentLocal, Body: "直して",
		Origin: OriginGitHub, CreatedAt: r0.Add(time.Duration(at) * time.Minute),
		GH: GHComment{Kind: KindReviewComment, AuthorType: "User", Insider: true}}
	if f != nil {
		f(&c.GH)
	}
	return c
}

func TestNeedsAgentGH(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType, g.Insider = "Bot", false }
	outsider := func(g *GHComment) { g.Insider = false }
	approved := func(g *GHComment) { g.Kind, g.ReviewState = KindReviewBody, "APPROVED" }
	local := func(by actor.Actor, at int) Comment {
		return Comment{ID: "cm_l", Author: by, State: SentLocal, Body: "x", CreatedAt: r0.Add(time.Duration(at) * time.Minute)}
	}
	userDraft := &GHReply{WrittenBy: actor.UserTUI, State: ReplyDraft}
	agentDraft := &GHReply{WrittenBy: actor.AgentCLI, State: ReplyDraft}
	for _, tc := range []struct {
		name  string
		th    func(*Thread)
		cms   []Comment
		reply *GHReply
		want  bool
	}{
		{"a member asks", nil, []Comment{ghc("rev", 1, nil)}, nil, true},
		{"a bot only", nil, []Comment{ghc("ci", 1, bot)}, nil, false},
		{"an outsider only", nil, []Comment{ghc("someone", 1, outsider)}, nil, false},
		{"an outsider, given", func(t *Thread) { t.Hold = HoldGive }, []Comment{ghc("someone", 1, outsider)}, nil, true},
		{"held", func(t *Thread) { t.Hold = HoldHold }, []Comment{ghc("rev", 1, nil)}, nil, false},
		{"the viewer answered last", nil, []Comment{ghc("rev", 1, nil), ghc("me", 2, nil)}, nil, false},
		{"the viewer's login in other case", nil, []Comment{ghc("rev", 1, nil), ghc("ME", 2, nil)}, nil, false},
		{"an approval after the question", nil, []Comment{ghc("rev", 1, nil), ghc("rev2", 2, approved)}, nil, true},
		{"a bot after the question", nil, []Comment{ghc("rev", 1, nil), ghc("ci", 2, bot)}, nil, false},
		{"the user's reply draft", nil, []Comment{ghc("rev", 1, nil)}, userDraft, false},
		{"the agent's reply draft", nil, []Comment{ghc("rev", 1, nil)}, agentDraft, true},
		{"resolve on sending", func(t *Thread) { t.ResolveOnSend = true }, []Comment{ghc("me", 0, nil), ghc("rev", 1, nil)}, nil, false},
		{"resolve on sending another's (written into the store)", func(t *Thread) { t.ResolveOnSend = true }, []Comment{ghc("rev", 1, nil)}, nil, true},
		{"addressed", func(t *Thread) { t.State = ThreadAddressed }, []Comment{ghc("rev", 1, nil)}, nil, false},
		{"gone", func(t *Thread) { t.GH.Gone = true }, []Comment{ghc("rev", 1, nil)}, nil, false},
		{"the user asks locally last", nil, []Comment{ghc("rev", 1, nil), ghc("me", 2, nil), local(actor.UserTUI, 3)}, nil, true},
		{"the agent answered locally last", nil, []Comment{ghc("rev", 1, nil), local(actor.AgentCLI, 3)}, nil, false},
		{"no comment", nil, nil, nil, false},
	} {
		th := ghThread()
		if tc.th != nil {
			tc.th(&th)
		}
		if got := NeedsAgent(th, tc.cms, GHSide{Reply: tc.reply, Viewer: "me"}); got != tc.want {
			t.Errorf("%s: needs agent = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHoldReason(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType, g.Insider = "Bot", false }
	outsider := func(g *GHComment) { g.Insider = false }
	for _, tc := range []struct {
		cms  []Comment
		want string
	}{
		{[]Comment{ghc("ci", 1, bot)}, "bot"},
		{[]Comment{ghc("ci", 1, bot), ghc("x", 2, outsider)}, "outsider"},
		{[]Comment{ghc("ci", 1, bot), ghc("rev", 2, nil)}, ""},
	} {
		if got := HoldReason(tc.cms, "me"); got != tc.want {
			t.Errorf("%v: reason %q, want %q", tc.cms, got, tc.want)
		}
	}
	if HoldAuto.Next() != HoldHold || HoldHold.Next() != HoldGive || HoldGive.Next() != HoldAuto {
		t.Error("the order of n")
	}
}

// The agent writes a draft (the thread becomes addressed); it cannot replace the user's;
// rewriting takes it out of what to send; nothing changes while it is being sent. (On
// one's own pull request, the zero Change: the reply of a GitHub thread.)
func TestWriteReply(t *testing.T) {
	th := ghThread()
	r, err := WriteDraft(&th, Change{}, nil, actor.AgentCLI, "直しました", false, "rp_1", r0)
	if err != nil || r.Body != "直しました" || th.State != ThreadAddressed || r.State != ReplyDraft {
		t.Fatalf("write = %+v, %v (thread %s)", r, err, th.State)
	}
	th.ResolveOnSend = true
	r2, err := WriteDraft(&th, Change{}, &r, actor.AgentCLI, "直しました (2)", false, "rp_2", r0)
	if err != nil || r2.Picked || th.ResolveOnSend || r2.ID != "rp_1" {
		t.Errorf("rewrite = %+v, %v (resolve %v)", r2, err, th.ResolveOnSend)
	}
	// Putting the proposal in accepts it (tui-redesign design-agent.md 2 章): the agent may
	// no longer rewrite it.
	picked := r2
	if err := picked.SetPickedDraft(th, Change{}, true, false, r0); err != nil || !picked.Picked || picked.AcceptedAt.IsZero() {
		t.Fatalf("pick: %v", err)
	}
	if _, err := WriteDraft(&th, Change{}, &picked, actor.AgentCLI, "直しました (3)", false, "", r0); !errors.Is(err, ErrAcceptedReply) {
		t.Errorf("agent over an accepted draft: %v", err)
	}
	user, err := WriteDraft(&th, Change{}, &r2, actor.UserTUI, "ユーザー", false, "", r0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteDraft(&th, Change{}, &user, actor.AgentCLI, "上書き", false, "", r0); !errors.Is(err, ErrUserReply) {
		t.Errorf("agent over the user's: %v", err)
	}
	if _, err := WriteDraft(&th, Change{}, &user, actor.UserTUI, "送っている", true, "", r0); !errors.Is(err, ErrReplySending) {
		t.Errorf("while sending: %v", err)
	}
	if err := user.CheckDeletable(true); !errors.Is(err, ErrReplySending) {
		t.Errorf("delete while sending: %v", err)
	}
	if _, err := WriteDraft(&th, Change{}, nil, actor.AgentCLI, strings.Repeat("a", MaxReplyBytes+1), false, "rp_3", r0); !errors.Is(err, ErrReplyTooLong) {
		t.Errorf("too long: %v", err)
	}
	local := Thread{ID: "th_2", State: ThreadOpen}
	if _, err := WriteDraft(&local, Change{}, nil, actor.AgentCLI, "x", false, "rp_4", r0); !errors.Is(err, ErrNotGitHubThread) {
		t.Errorf("local thread: %v", err)
	}
	noReply := ghThread()
	noReply.GH.CanReply = false
	if _, err := WriteDraft(&noReply, Change{}, nil, actor.AgentCLI, "x", false, "rp_5", r0); !errors.Is(err, ErrCannotReply) {
		t.Errorf("cannot reply: %v", err)
	}
}

// A published change is written while its pull request is open; it is closed only when
// the pull request is not, or its link is not to be trusted; its description is not
// changed.
func TestPublishedRules(t *testing.T) {
	c := Change{State: StatePublished}
	if err := c.CheckLocal(PROpen); err != nil {
		t.Errorf("open PR: %v", err)
	}
	if err := c.CheckLocal("CLOSED"); err == nil {
		t.Error("closed PR written")
	}
	if err := c.CheckDescribable(); err == nil {
		t.Error("description of a published change")
	}
	if err := c.CheckClosable(PROpen, true, false); err == nil {
		t.Error("closed with the PR open")
	}
	for _, tc := range []struct {
		st string
		ok bool
	}{{"CLOSED", true}, {"MERGED", true}, {PROpen, false}} {
		if err := c.CheckClosable(tc.st, tc.ok, false); err != nil {
			t.Errorf("%s: %v", tc.st, err)
		}
	}
	// GitHub changed the base (#367): closed with the pull request open, the link good.
	if err := c.CheckClosable(PROpen, true, true); err != nil {
		t.Errorf("base moved: %v", err)
	}
	if err := (&Change{State: StateClosed}).CheckClosable(PROpen, true, true); err == nil {
		t.Error("a closed change closed again")
	}
}

func TestRemoteBase(t *testing.T) {
	c := Change{State: StatePublished, BaseBranch: "feat/lower"}
	open := PRSnapshot{State: PROpen, BaseBranch: "main"}
	if to, ok := RemoteBase(c, open, true); !ok || to != "main" {
		t.Errorf("moved = %q %v", to, ok)
	}
	// Another person's pull request is an open change.
	if to, ok := RemoteBase(Change{Role: RoleTheirs, State: StateOpen, BaseBranch: "feat/lower"}, open, true); !ok || to != "main" {
		t.Errorf("theirs: moved = %q %v", to, ok)
	}
	for name, tc := range map[string]struct {
		c    Change
		snap PRSnapshot
		ok   bool
	}{
		"same base":       {c, PRSnapshot{State: PROpen, BaseBranch: "feat/lower"}, true},
		"no sync yet":     {c, open, false},
		"no base read":    {c, PRSnapshot{State: PROpen}, true},
		"merged":          {c, PRSnapshot{State: PRMerged, BaseBranch: "main"}, true},
		"closed on GH":    {c, PRSnapshot{State: PRClosed, BaseBranch: "main"}, true},
		"a closed change": {Change{State: StateClosed, BaseBranch: "feat/lower"}, open, true},
	} {
		if to, ok := RemoteBase(tc.c, tc.snap, tc.ok); ok || to != "" {
			t.Errorf("%s: moved = %q %v", name, to, ok)
		}
	}
}
