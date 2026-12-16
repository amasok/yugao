package review

import (
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

const oidA = "0123456789abcdef0123456789abcdef01234567"

func seenC(c Comment, seen bool, imported time.Time) Comment {
	c.Seen, c.ImportedAt = seen, imported
	return c
}

// The marks of a GitHub thread as the viewer sees it (openspec/changes/tui-redesign
// design-review.md 3.1): last word, who wrote, resolved, one's own pull request, others.
func TestThreadStatusTable(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType = "Bot" }
	approved := func(g *GHComment) { g.Kind, g.ReviewState = KindReviewBody, "APPROVED" }
	resolved := ghThread()
	resolved.State = ThreadResolved
	gone := ghThread()
	gone.GH.Gone = true
	seen := func(c Comment) Comment { return seenC(c, true, time.Time{}) }
	cases := []struct {
		name     string
		th       Thread
		cms      []Comment
		mark     ThreadMark
		prAuthor string
		want     []StatusMark
	}{
		{"mine answered by the author", ghThread(), []Comment{seen(ghc("me", 0, nil)), seenC(ghc("alice", 1, nil), false, time.Time{})},
			ThreadMark{}, "alice", []StatusMark{StatusNew, StatusUnreplied}},
		{"mine, my last word", ghThread(), []Comment{seen(ghc("me", 0, nil)), seen(ghc("alice", 1, nil)), seen(ghc("me", 2, nil))},
			ThreadMark{}, "alice", []StatusMark{StatusWaiting}},
		{"others' thread", ghThread(), []Comment{seen(ghc("bob", 0, nil)), seen(ghc("alice", 1, nil))},
			ThreadMark{}, "alice", []StatusMark{StatusOthers}},
		{"others' thread on my pull request", ghThread(), []Comment{seen(ghc("bob", 0, nil))},
			ThreadMark{}, "me", []StatusMark{StatusUnreplied}},
		{"I wrote in someone else's thread", ghThread(), []Comment{seen(ghc("bob", 0, nil)), seen(ghc("me", 1, nil)), seen(ghc("bob", 2, nil))},
			ThreadMark{}, "alice", []StatusMark{StatusUnreplied}},
		{"a bot's last word", ghThread(), []Comment{seen(ghc("me", 0, nil)), seen(ghc("ci", 1, bot))},
			ThreadMark{}, "alice", nil},
		{"an approval is no word", ghThread(), []Comment{seen(ghc("me", 0, nil)), seen(ghc("alice", 1, approved))},
			ThreadMark{}, "alice", []StatusMark{StatusWaiting}},
		{"resolved", resolved, []Comment{seen(ghc("me", 0, nil)), seen(ghc("alice", 1, nil))},
			ThreadMark{TouchedOID: oidA}, "alice", []StatusMark{StatusResolved}},
		{"gone", gone, []Comment{seen(ghc("me", 0, nil)), seen(ghc("alice", 1, nil))}, ThreadMark{}, "alice", nil},
		{"fixed", ghThread(), []Comment{seen(ghc("me", 0, nil))}, ThreadMark{TouchedOID: oidA}, "alice",
			[]StatusMark{StatusWaiting, StatusFixed}},
		{"unknown viewer", ghThread(), []Comment{seen(ghc("bob", 0, nil))}, ThreadMark{}, "alice", []StatusMark{StatusOthers}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			viewer := "me"
			if tc.name == "unknown viewer" {
				viewer = ""
			}
			got := ThreadStatus(tc.th, tc.cms, tc.mark, viewer, tc.prAuthor).Marks()
			if tc.want == nil {
				tc.want = []StatusMark{}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("marks = %v, want %v", got, tc.want)
			}
		})
	}
}

// A new reply is told by when it was copied here, not by GitHub's time: one written
// before the user looked but copied after is new; a row copied before imported_at was
// kept falls back to seen.
func TestThreadStatusNewByImport(t *testing.T) {
	seenAt := r0.Add(time.Hour)
	early := ghc("alice", 0, nil) // GitHub's time before seen_at
	cases := []struct {
		name string
		c    Comment
		mark ThreadMark
		want bool
	}{
		{"copied after the look", seenC(early, true, seenAt.Add(time.Minute)), ThreadMark{SeenAt: seenAt}, true},
		{"copied before the look", seenC(early, false, seenAt.Add(-time.Minute)), ThreadMark{SeenAt: seenAt}, false},
		{"no imported_at, unseen", seenC(early, false, time.Time{}), ThreadMark{SeenAt: seenAt}, true},
		{"no imported_at, seen", seenC(early, true, time.Time{}), ThreadMark{SeenAt: seenAt}, false},
		{"never opened, unseen", seenC(early, false, seenAt), ThreadMark{}, true},
		{"never opened, seen", seenC(early, true, seenAt), ThreadMark{}, false},
		{"the viewer's own", seenC(ghc("me", 0, nil), false, seenAt.Add(time.Minute)), ThreadMark{SeenAt: seenAt}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ThreadStatus(ghThread(), []Comment{tc.c}, tc.mark, "me", "alice").New; got != tc.want {
				t.Errorf("new = %v, want %v", got, tc.want)
			}
		})
	}
}

// A local thread maps its last word: the agent's is the user's turn, the user's the
// agent's; a draft is no word.
func TestThreadStatusLocal(t *testing.T) {
	th := Thread{ID: "th_l", State: ThreadOpen, CreatedBy: actor.UserTUI}
	user := Comment{Author: actor.UserTUI, State: SentLocal, Seen: true, UpdatedAt: r0}
	agent := Comment{Author: actor.AgentCLI, State: SentLocal, Seen: true, UpdatedAt: r0.Add(time.Minute)}
	draft := Comment{Author: actor.UserTUI, State: Draft, Seen: true, UpdatedAt: r0.Add(2 * time.Minute)}
	if s := ThreadStatus(th, []Comment{user, agent, draft}, ThreadMark{}, "", ""); !s.Unreplied || s.Waiting || s.Others {
		t.Errorf("agent last: %+v", s)
	}
	if s := ThreadStatus(th, []Comment{agent, user}, ThreadMark{}, "", ""); s.Unreplied || !s.Waiting {
		t.Errorf("user last: %+v", s)
	}
	if s := ThreadStatus(th, []Comment{user, agent}, ThreadMark{SeenAt: r0}, "", ""); !s.New {
		t.Errorf("agent after the look is not new: %+v", s)
	}
	th.State = ThreadResolved
	if s := ThreadStatus(th, []Comment{user, agent}, ThreadMark{}, "", ""); !s.Resolved || s.Unreplied || s.Waiting {
		t.Errorf("resolved: %+v", s)
	}
}

func TestStatusCountsFixedSeen(t *testing.T) {
	var n StatusCounts
	n.Add(Status{Fixed: true})
	n.Add(Status{Fixed: true, FixedSeen: true})
	if n.Fixed != 1 {
		t.Errorf("fixed = %d, want 1 (a fix looked at is not counted)", n.Fixed)
	}
}

func TestThreadRoleOf(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType = "Bot" }
	cases := []struct {
		cms  []Comment
		want ThreadRole
	}{
		{[]Comment{ghc("alice", 0, nil)}, RoleAuthor},
		{[]Comment{ghc("ME", 0, nil)}, RoleYou},
		{[]Comment{ghc("bob", 0, nil), ghc("me", 1, nil)}, RoleReviewer},
		{[]Comment{ghc("ci", 0, bot)}, RoleBot},
	}
	for _, tc := range cases {
		if got := ThreadRoleOf(ghThread(), tc.cms, "me", "alice"); got != tc.want {
			t.Errorf("%v: role = %s, want %s", tc.cms[0].Author, got, tc.want)
		}
	}
	local := Thread{CreatedBy: actor.AgentCLI}
	if got := ThreadRoleOf(local, nil, "", ""); got != RoleAgent {
		t.Errorf("local agent's: %s", got)
	}
	// On one's own pull request the author is the viewer.
	if got := ThreadRoleOf(ghThread(), []Comment{ghc("me", 0, nil)}, "me", "me"); got != RoleYou {
		t.Errorf("own pull request: %s", got)
	}
}
