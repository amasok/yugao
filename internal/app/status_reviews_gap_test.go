package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The gap of the status's reviews moved from wire (#137): the CLI's and the MCP server's
// readings are two scopes of one file, and GitHub's points read low by one scope hold the
// others.

// The CLI and the MCP server have their own gap: both are read one after the other, and
// then each waits.
func TestGatedOthersCLIAndMCPHaveTheirOwnGap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, others, gate, clock, agents := agentFixture("acme/api", 30)
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api", GitHub: "acme/api"}}}}
	cli := func() error {
		_, err := NewGatedOthers(folders, others, gate, clock).Read(ctx)
		return err
	}
	if err := cli(); err != nil {
		t.Fatalf("cli: %v", err)
	}
	if _, err := s.AgentOthers(ctx, "api"); err != nil {
		t.Fatalf("mcp: %v", err)
	}
	if others.calls != 2 || agents.taken != 1 {
		t.Fatalf("calls %d, taken %d", others.calls, agents.taken)
	}
	clock.add(10 * time.Second)
	var w *WaitError
	if err := cli(); !errors.As(err, &w) {
		t.Errorf("cli again: %v", err)
	}
	if _, err := s.AgentOthers(ctx, "api"); !errors.As(err, &w) {
		t.Errorf("mcp again: %v", err)
	}
	if others.calls != 2 || agents.taken != 1 {
		t.Errorf("asked within the gap: calls %d, taken %d", others.calls, agents.taken)
	}
}

// GitHub's points under a fifth, as a reading said them: another scope's reading (the
// minute is of the scope) waits, and GitHub is not asked.
func TestGatedOthersLowPointsHoldAnotherScope(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.rate = review.GitHubRate{Limit: 5000, Remaining: 500, ResetAt: clock.Now().Add(30 * time.Minute), Known: true}
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(ctx); err != nil {
		t.Fatalf("first: %v", err)
	}
	if !gate.rec.Rate.Known || gate.rec.Rate.Remaining != 500 {
		t.Fatalf("the points were not kept: %+v", gate.rec.Rate)
	}
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "web", GitHub: "acme/web"})
	_, err := NewGatedOthers(folders, others, gate, clock).Read(ctx)
	var w *WaitError
	if !errors.As(err, &w) || w.RetryAfter <= 0 || w.RetryAfter > 30*time.Minute || others.calls != 1 {
		t.Errorf("low points: %v, calls %d", err, others.calls)
	}
}
