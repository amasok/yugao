package review

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
)

// Every shape of a thread on one's own change and on another person's pull request, its kind
// and what the kind says (#346).
func TestThreadKind(t *testing.T) {
	t.Parallel()
	mine, theirs := Change{ID: "chg_1", State: StatePublished, Role: RoleMine}, Change{ID: "chg_1", Role: RoleTheirs}
	line := &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 1, Line: 1}
	at := time.Unix(9, 0)
	for _, tc := range []struct {
		name         string
		th           Thread
		mine, theirs ThreadKind
	}{
		{"line", Thread{Anchor: line}, ThreadOwn, ThreadLineDraft},
		{"whole", Thread{}, ThreadOwn, ThreadTheirsNote},
		{"title and body", Thread{About: &BodyPlace{}}, ThreadOwn, ThreadTheirsNote},
		{"question", Thread{Anchor: line, Question: true}, ThreadQuestion, ThreadQuestion},
		{"GitHub line", Thread{Origin: OriginGitHub, Anchor: line, GH: GHThread{Subject: SubjectLine}}, ThreadGitHub, ThreadGitHub},
		{"conversation", Thread{Origin: OriginGitHub, GH: GHThread{Subject: SubjectConversation}}, ThreadConversation, ThreadConversation},
	} {
		th := tc.th
		th.ChangeID = "chg_1"
		for _, of := range []struct {
			c    Change
			want ThreadKind
		}{{mine, tc.mine}, {theirs, tc.theirs}, {Change{ID: "chg_2"}, ThreadNotOf}, {Change{ID: "chg_2", Role: RoleTheirs}, ThreadNotOf}} {
			got := th.Kind(of.c)
			if got != of.want {
				t.Errorf("%s of %s %q: %q, want %q", tc.name, of.c.ID, of.c.Role, got, of.want)
			}
			talk := of.want == ThreadOwn || of.want == ThreadQuestion
			if th.IsTalkThread(of.c) != talk || th.IsLineDraftThread(of.c) != (of.want == ThreadLineDraft) {
				t.Errorf("%s of %s %q: a talk %v, a line draft's %v", tc.name, of.c.ID, of.c.Role, th.IsTalkThread(of.c), th.IsLineDraftThread(of.c))
			}
			in := ThreadTalk{Local: !talk, UserSays: 1, UserAt: at, PlanWaitingAt: at, PlanAcceptedAt: at, ProposedAt: at}
			want := in
			want.Local = talk
			if of.want == ThreadQuestion {
				want.PlanWaitingAt, want.PlanAcceptedAt = time.Time{}, time.Time{}
			}
			if out := in.OfKind(got); out != want {
				t.Errorf("%s of %s %q: talk %+v, want %+v", tc.name, of.c.ID, of.c.Role, out, want)
			}
		}
	}
}
