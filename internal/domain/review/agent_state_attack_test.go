package review

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// AgentStateOf at the boundaries of the times (openspec/changes/archive/2026-12-22-review-layout
// design-agent.md 1.2): the same time is the user's move, and a time that did not read
// still is a proposal waiting.
func TestAttackAgentStateTimes(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	ns := func(n int) time.Time { return t0.Add(time.Duration(n)) }
	gh := Thread{State: ThreadOpen, Origin: OriginGitHub}
	agent := actor.AgentMCP("claude")
	reply := func(updated, accepted time.Time) *GHReply {
		return &GHReply{State: ReplyDraft, WrittenBy: agent, UpdatedAt: updated, AcceptedAt: accepted}
	}
	asked := func(at time.Time) ThreadTalk { return ThreadTalk{UserAt: at} }
	for _, c := range []struct {
		name string
		side GHSide
		want TalkState
	}{
		{"asked at the proposal's time", GHSide{Reply: reply(ns(5), time.Time{}), Talk: asked(ns(5))}, TalkAwaitingAgent},
		{"asked 1ns before the proposal", GHSide{Reply: reply(ns(5), time.Time{}), Talk: asked(ns(4))}, TalkPlanWaiting},
		{"a proposal of no time", GHSide{Reply: reply(time.Time{}, time.Time{})}, TalkPlanWaiting},
		{"a proposal of no time, asked", GHSide{Reply: reply(time.Time{}, time.Time{}), Talk: asked(ns(1))}, TalkAwaitingAgent},
		{"accepted at the agent's say", GHSide{Reply: reply(ns(1), ns(5)), Talk: ThreadTalk{AgentAt: ns(5)}}, TalkAwaitingAgent},
		{"accepted 1ns before the agent's say", GHSide{Reply: reply(ns(1), ns(4)), Talk: ThreadTalk{AgentAt: ns(5)}}, TalkOpen},
		{"accepted reply, a later plan", GHSide{Reply: reply(ns(1), ns(4)), Talk: ThreadTalk{PlanWaitingAt: ns(5)}}, TalkPlanWaiting},
		{"accepted plan, a later reply", GHSide{Reply: reply(ns(5), time.Time{}), Talk: ThreadTalk{PlanAcceptedAt: ns(4)}}, TalkPlanWaiting},
		{"waiting reply, a later accepted plan", GHSide{Reply: reply(ns(4), time.Time{}), Talk: ThreadTalk{PlanAcceptedAt: ns(5)}}, TalkAwaitingAgent},
	} {
		if got := AgentStateOf(gh, nil, c.side); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
