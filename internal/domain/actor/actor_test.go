package actor

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestCleanName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"claude-code", "claude-code"},
		{"evil\u001b[2Juser:tui", "evil2Jusertui"}, // spec: 名前に制御文字を入れたクライアント
		{"", "unknown"},
		{":::", "unknown"},
		{"名前", "unknown"},
		{"a b\tc\U0000202E.d_e", "abc.d_e"},
		{strings.Repeat("x", 100), strings.Repeat("x", MaxNameLen)},
	} {
		if got := CleanName(tc.in); got != tc.want {
			t.Errorf("CleanName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if a := AgentMCP("evil\u001b[2Juser:tui"); a != "agent:mcp:evil2Jusertui" || a.Kind() != KindAgent || a.IsUser() {
		t.Errorf("AgentMCP = %q (%s)", a, a.Kind())
	}
}

func TestKind(t *testing.T) {
	for _, tc := range []struct {
		a    Actor
		want Kind
	}{
		{UserTUI, KindUser},
		{AgentCLI, KindAgent},
		{AgentMCP("x"), KindAgent},
		{"github:octocat", KindGitHub},
		{UserAuto, KindAuto},
		{UserChrome, KindUser},
		{"user:chrome ", KindUnknown},
		{"user:chromehost", KindUnknown},
		{"user:auto ", KindUnknown},
		{"user:autox", KindUnknown},
		{"user:cli", KindUnknown},
		{"user:tui ", KindUnknown},
		{"agent:mcp:", KindUnknown},
		{"agent:mcp:a:b", KindUnknown},
		{"", KindUnknown},
	} {
		if got := tc.a.Kind(); got != tc.want {
			t.Errorf("%q.Kind() = %s, want %s", tc.a, got, tc.want)
		}
	}
}

// The table of ADR 0101: what each kind may do.
func TestCan(t *testing.T) {
	userOnly := map[Op]bool{OpEditDraft: true, OpDeleteDraft: true, OpHandOff: true, OpTakeBack: true,
		OpResolve: true, OpReopen: true, OpClose: true, OpApprove: true, OpLinkPR: true, OpMarkSeen: true,
		OpFastForward: true, OpPickReply: true, OpApproveRespond: true, OpApproveMerge: true, OpRegisterRepo: true,
		OpApproveReview: true, OpApproveEdit: true, OpApproveLink: true, OpApproveAlignBase: true, OpMarkHeadSeen: true,
		OpAcceptProposal: true, OpDiscardProposal: true, OpRequest: true, OpCancelRequest: true,
		OpExcludeGroupItem: true, OpDiscardGroup: true, OpReadConversation: true, OpStartThread: true,
		OpAcceptPlan: true, OpDiscardPlan: true, OpRestoreDraft: true, OpDecideWithdraw: true,
		OpPrepare: true, OpApproveInTUI: true, OpApproveLinkInTUI: true, OpLookupReviewer: true, OpRetry: true,
		OpDiscardApproval: true, OpDiscardLink: true, OpCleanup: true, OpHandArtifact: true,
		OpApproveArtifact: true, OpMarkSendSeen: true, OpApproveAll: true,
		OpAutoLink: true, OpUnlinkPR: true, OpAutoFollow: true,
		OpMarkFileSeen: true}
	agentOnly := map[Op]bool{OpMarkAddressed: true, OpRequestReview: true, OpProposeReviewers: true,
		OpProposeLink: true, OpProposeReview: true, OpTakeRequest: true, OpFinishRequest: true,
		OpGroupApprovals: true, OpWithdrawDraft: true, OpProposeStack: true}
	for _, op := range Ops {
		for _, a := range []Actor{UserTUI, AgentCLI, AgentMCP("claude-code"), "github:octocat", "nobody", UserAuto} {
			want := false
			switch a.Kind() {
			case KindUser:
				want = !agentOnly[op] && op != OpAutoRequest
			case KindAgent:
				// The CLI runs inside the sandbox without a token: it does not sync.
				want = !userOnly[op] && !((op == OpSync || op == OpSyncPR) && a == AgentCLI) && op != OpAutoRequest
			case KindAuto:
				want = op == OpAutoRequest // what the user's setting lets yugao do, and nothing else
			}
			if got := a.Can(op); got != want {
				t.Errorf("%q.Can(%s) = %v, want %v", a, op, got, want)
			}
			err := Check(a, op)
			if (err == nil) != want {
				t.Errorf("Check(%q, %s) = %v", a, op, err)
			}
			// Every agent (the CLI's and an MCP client's) is refused a user's op with
			// ErrUserOnly, and the user an agent's op with ErrAgentOnly (wire's
			// TestWriterTable took either; #156).
			if a.Kind() == KindAgent && userOnly[op] && !errors.Is(err, ErrUserOnly) {
				t.Errorf("Check(%q, %s) = %v, want ErrUserOnly", a, op, err)
			}
			if a.Kind() == KindUser && agentOnly[op] && !errors.Is(err, ErrAgentOnly) {
				t.Errorf("Check(%q, %s) = %v, want ErrAgentOnly", a, op, err)
			}
			if a != UserAuto && op == OpAutoRequest && !errors.Is(err, ErrAutoOnly) {
				t.Errorf("Check(%q, %s) = %v, want ErrAutoOnly", a, op, err)
			}
		}
	}
	if UserAuto.IsUser() || UserAuto.IsAgent() || !MineOnly(OpAutoRequest) {
		t.Error("user:auto passes for the user or an agent, or asks on another person's pull request")
	}
}

// The Chrome extension's user (openspec/changes/chrome-ask design.md 3.4) asks and says, and
// does nothing else of all the operations.
func TestChromeOps(t *testing.T) {
	for _, op := range Ops {
		want := op == OpStartThread || op == OpSay
		err := Check(UserChrome, op)
		if got := UserChrome.Can(op); got != want || (err == nil) != want {
			t.Errorf("user:chrome.Can(%s) = %v, Check = %v, want %v", op, got, err, want)
		}
		if want {
			continue
		}
		var why error
		switch {
		case op == OpAutoRequest:
			why = ErrAutoOnly
		case UserTUI.Can(op):
			why = ErrNotFromChrome
		default:
			why = ErrAgentOnly
		}
		if !errors.Is(err, why) {
			t.Errorf("Check(user:chrome, %s) = %v, want %v", op, err, why)
		}
	}
	if !UserChrome.IsUser() || !UserChrome.IsChrome() || UserTUI.IsChrome() || UserWeb.IsChrome() {
		t.Error("user:chrome is not told from the other users")
	}
}

// The link proposal (#169, design.md 5.1): only an agent proposes, only the user approves
// (the browser too), and both are of one's own pull request only.
func TestLinkOps(t *testing.T) {
	for _, a := range []Actor{AgentCLI, AgentMCP("claude-code")} {
		if !a.Can(OpProposeLink) || a.Can(OpApproveLink) {
			t.Errorf("%q: propose %v, approve %v", a, a.Can(OpProposeLink), a.Can(OpApproveLink))
		}
	}
	for _, a := range []Actor{UserTUI, UserWeb} {
		if a.Can(OpProposeLink) || !a.Can(OpApproveLink) {
			t.Errorf("%q: propose %v, approve %v", a, a.Can(OpProposeLink), a.Can(OpApproveLink))
		}
	}
	if UserWeb.Can(OpLinkPR) {
		t.Error("user:web may link_pr")
	}
	if !MineOnly(OpProposeLink) || !MineOnly(OpApproveLink) {
		t.Error("the link ops are not mine only")
	}
}

// The review's proposal (#168, design.md 3.1): only an agent proposes; the users (the
// TUI's and the browser's) never do. It and the review's approval are of another
// person's pull request only, and no op is both mine only and theirs only.
func TestProposeReviewOps(t *testing.T) {
	for _, a := range []Actor{AgentCLI, AgentMCP("claude-code")} {
		if err := Check(a, OpProposeReview); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	for _, a := range []Actor{UserTUI, UserWeb, "github:octocat", "AGENT:x", ""} {
		if a.Can(OpProposeReview) || Check(a, OpProposeReview) == nil {
			t.Errorf("%q may propose a review", a)
		}
	}
	if !TheirsOnly(OpProposeReview) || !TheirsOnly(OpApproveReview) || MineOnly(OpProposeReview) {
		t.Error("the review ops are not theirs only")
	}
	for _, op := range Ops {
		if MineOnly(op) && TheirsOnly(op) {
			t.Errorf("%s is both mine only and theirs only", op)
		}
	}
}

// An agent's group of approvals (#213, design.md 3 章): only an agent makes one; only the
// user (the TUI's and the browser's) excludes, restores and discards; no agent may.
func TestGroupOps(t *testing.T) {
	for _, a := range []Actor{AgentCLI, AgentMCP("claude-code")} {
		if err := Check(a, OpGroupApprovals); err != nil {
			t.Errorf("%q may not make a group: %v", a, err)
		}
		for _, op := range []Op{OpExcludeGroupItem, OpDiscardGroup} {
			if err := Check(a, op); !errors.Is(err, ErrUserOnly) {
				t.Errorf("Check(%q, %s) = %v, want ErrUserOnly", a, op, err)
			}
		}
	}
	for _, a := range []Actor{UserTUI, UserWeb} {
		if err := Check(a, OpGroupApprovals); err == nil {
			t.Errorf("%q may make a group", a)
		}
		for _, op := range []Op{OpExcludeGroupItem, OpDiscardGroup} {
			if err := Check(a, op); err != nil {
				t.Errorf("Check(%q, %s) = %v", a, op, err)
			}
		}
	}
	for _, a := range []Actor{"github:octocat", "", "user:cli"} {
		for _, op := range []Op{OpGroupApprovals, OpExcludeGroupItem, OpDiscardGroup} {
			if a.Can(op) {
				t.Errorf("%q may %s", a, op)
			}
		}
	}
}
