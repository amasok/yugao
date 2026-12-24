package review

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
)

// What a reading shows and what a writer reaches differ in the empty threads alone, and the
// agents as one read no more than each does but another agent's draft (#346). Who sees which
// thread is app's TestThreadsVisibleTable.
func TestReachedAndVisible(t *testing.T) {
	t.Parallel()
	agent, other := actor.AgentMCP("claude"), actor.AgentCLI
	line := Thread{Anchor: &anchor.Anchor{Path: "a.go", Line: 1}}
	question := line
	question.Question = true
	conv := Thread{Origin: OriginGitHub, GH: GHThread{Subject: SubjectConversation}}
	gh := Thread{Origin: OriginGitHub, GH: GHThread{Subject: SubjectLine}}
	said := ThreadTalk{Local: true, UserSays: 1}
	draftOf := func(by actor.Actor) []Comment { return []Comment{{Author: by, State: Draft}} }
	for _, tc := range []struct {
		name             string
		th               Thread
		cms              []Comment
		talk             ThreadTalk
		v                Viewer
		reached, visible bool
	}{
		{"an empty line thread", line, nil, ThreadTalk{}, ViewerOf(agent), false, true},
		{"an empty line thread, every agent", line, nil, ThreadTalk{}, EveryAgent(), false, true},
		{"the empty conversation", conv, nil, ThreadTalk{}, ViewerOf(agent), false, true},
		{"an empty GitHub thread", gh, nil, ThreadTalk{}, ViewerOf(actor.UserTUI), false, false},
		{"an empty question", question, nil, ThreadTalk{Local: true}, ViewerOf(agent), false, false},
		{"a question asked", question, nil, said, EveryAgent(), true, true},
		{"a say on no talk", Thread{}, nil, ThreadTalk{UserSays: 1}, EveryAgent(), false, false},
		{"a say on GitHub's", gh, nil, said, EveryAgent(), false, false},
		{"an agent's say alone", Thread{}, nil, ThreadTalk{Local: true, AgentSays: 1}, EveryAgent(), false, false},
		{"an agent's say alone, the user", Thread{}, nil, ThreadTalk{Local: true, AgentSays: 1}, ViewerOf(actor.UserWeb), true, true},
		{"the user's draft", line, draftOf(actor.UserTUI), ThreadTalk{}, EveryAgent(), false, false},
		{"the user's draft, the user", line, draftOf(actor.UserTUI), ThreadTalk{}, ViewerOf(actor.UserTUI), true, true},
		{"an agent's draft, itself", line, draftOf(agent), ThreadTalk{}, ViewerOf(agent), true, true},
		{"an agent's draft, another", line, draftOf(agent), ThreadTalk{}, ViewerOf(other), false, false},
		{"an agent's draft, every agent", line, draftOf(agent), ThreadTalk{}, EveryAgent(), true, true},
	} {
		if got := tc.th.ReachedBy(tc.v, tc.cms, tc.talk); got != tc.reached {
			t.Errorf("%s: reached %v, want %v", tc.name, got, tc.reached)
		}
		if got := tc.th.VisibleTo(tc.v, tc.cms, tc.talk); got != tc.visible {
			t.Errorf("%s: visible %v, want %v", tc.name, got, tc.visible)
		}
	}
}
