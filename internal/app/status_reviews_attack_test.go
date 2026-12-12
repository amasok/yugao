package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A reading that the file's error stopped writes no gap time, and the next one (the file
// mended) is counted once and read: nothing is lost or counted twice (issue #83).
func TestAttackAgentOthersFileErrorThenMended(t *testing.T) {
	t.Parallel()
	s, others, gate, _, agents := agentFixture("acme/api", 30)
	s.agents = brokenAgents{}
	if _, err := s.AgentOthers(context.Background(), "api"); err == nil {
		t.Fatal("no error")
	}
	if others.calls != 0 || len(gate.rec.Reads) != 0 {
		t.Fatalf("calls %d, reads %v: a failed count wrote the gap", others.calls, gate.rec.Reads)
	}
	s.agents = agents
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil || agents.taken != 1 || others.calls != 1 {
		t.Fatalf("after mended: %v, taken %d, calls %d", err, agents.taken, others.calls)
	}
}

// Over the limit: the gap is not written and nothing is read, again and again; the count
// does not go above the limit.
func TestAttackAgentOthersOverLimitRepeatedly(t *testing.T) {
	t.Parallel()
	s, others, gate, clock, agents := agentFixture("acme/api", 1)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		clock.add(2 * time.Minute)
		_, err := s.AgentOthers(context.Background(), "api")
		var lim *AgentLimitError
		if !errors.As(err, &lim) {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	if agents.taken != 1 || others.calls != 1 || len(gate.rec.Reads) != 1 {
		t.Errorf("taken %d, calls %d, reads %v", agents.taken, others.calls, gate.rec.Reads)
	}
}

// Exactly at the gap (60 s) the reading is let through and counted; one nanosecond short
// it is not counted.
func TestAttackAgentOthersGapBoundaryCounts(t *testing.T) {
	t.Parallel()
	s, others, _, clock, agents := agentFixture("acme/api", 30)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	clock.add(time.Minute - time.Nanosecond)
	if _, err := s.AgentOthers(context.Background(), "api"); err == nil || agents.taken != 1 {
		t.Fatalf("just short: %v, taken %d", err, agents.taken)
	}
	clock.add(time.Nanosecond)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil || agents.taken != 2 || others.calls != 2 {
		t.Fatalf("at the gap: %v, taken %d, calls %d", err, agents.taken, others.calls)
	}
}
