package review

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
)

// The drafts of the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md 1 章).
func TestLineDraftThreads(t *testing.T) {
	theirs := Change{ID: "chg_t", Role: RoleTheirs, State: StateOpen, BaseOID: "b", HeadOID: "h"}
	mine := Change{ID: "chg_m", Role: RoleMine, State: StatePublished}
	th := NewLineDraftThread("thr_1", theirs, anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 2, Line: 3}, actor.AgentCLI, r0)
	if th.Anchor.CommitOID != "h" || th.BaseOID != "b" || th.Current == nil || th.Current.Line != 3 || th.IsGitHub() {
		t.Fatalf("thread = %+v", th)
	}
	if err := th.CheckDraftable(theirs); err != nil {
		t.Errorf("theirs line thread: %v", err)
	}
	// One's own local threads get no draft to GitHub; nor does a resolved (sent) one.
	own := th
	own.ChangeID = mine.ID
	if err := own.CheckDraftable(mine); !errors.Is(err, ErrNotGitHubThread) {
		t.Errorf("mine local: %v", err)
	}
	sent := th
	sent.State = ThreadResolved
	if err := sent.CheckDraftable(theirs); !errors.Is(err, ErrNotDraftable) {
		t.Errorf("sent: %v", err)
	}
	whole := th
	whole.Anchor = nil
	if err := whole.CheckDraftable(theirs); !errors.Is(err, ErrNotDraftable) {
		t.Errorf("whole change: %v", err)
	}
	// Another person's GitHub review thread takes a reply (stage 4); the conversation's
	// draft is the review's body.
	gh := ghThread()
	if err := gh.CheckDraftable(theirs); err != nil {
		t.Errorf("theirs GitHub thread: %v", err)
	}
	gone := ghThread()
	gone.GH.Gone = true
	if err := gone.CheckDraftable(theirs); err == nil {
		t.Errorf("theirs GitHub thread gone: drafted")
	}
	conv := ghThread()
	conv.GH.Subject = SubjectConversation
	if err := conv.CheckDraftable(theirs); err != nil {
		t.Errorf("conversation: %v", err)
	}
	// The agent's draft does not move the thread; the agent may not replace the user's.
	r, err := WriteDraft(&th, theirs, nil, actor.AgentCLI, "ここ", false, "rpl_1", r0)
	if err != nil || th.State != ThreadOpen || r.Picked {
		t.Fatalf("agent draft: %v %+v %s", err, r, th.State)
	}
	r.WrittenBy, r.Picked = actor.UserTUI, true
	if _, err := WriteDraft(&th, theirs, &r, actor.AgentCLI, "上書き", false, "", r0); !errors.Is(err, ErrUserReply) {
		t.Errorf("agent over the user's: %v", err)
	}
	if err := r.SetPickedDraft(sent, theirs, true, false, r0); !errors.Is(err, ErrNotDraftable) {
		t.Errorf("pick a sent one: %v", err)
	}
}
