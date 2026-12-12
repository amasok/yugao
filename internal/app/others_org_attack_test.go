package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Attacks on 24h org-refusal gate boundaries, entry isolation, token absence, and
// concurrent Cross/GatedOthers calls.

func TestAttackOthersGate24hExactBoundaryAndReRefusal(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.orgRefused = true

	// 1st read at t0: refused, records cli timestamp.
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Advance to 24h - 1ns: still within 24h -> must NOT ask org.
	clock.add(24*time.Hour - time.Nanosecond)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if others.withOrg[1] {
		t.Fatalf("at 24h-1ns, withOrg was true")
	}

	// Change scope so the 60s gap doesn't block, and advance 1ns to exact 24h boundary.
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "web", GitHub: "acme/web"})
	clock.add(time.Nanosecond)
	// Still refused at 24h -> must ask org and refresh org_refused timestamp to t0+24h.
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !others.withOrg[2] {
		t.Fatalf("at exact 24h, withOrg was false")
	}
	if got := gate.rec.OrgRefused[reviewsCLI]; !got.Equal(clock.Now()) {
		t.Errorf("refreshed org_refused = %v, want %v", got, clock.Now())
	}

	// Next call within 24h of the refreshed refusal skips org again.
	clock.add(2 * time.Minute)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if others.withOrg[3] {
		t.Errorf("after re-refusal, withOrg was true")
	}
}

func TestAttackOthersGateEntryIsolationClearingAndScopeChange(t *testing.T) {
	t.Parallel()
	s, others, gate, clock, _ := agentFixture("acme/api", 30)
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api", GitHub: "acme/api"}}}}

	// CLI refused at t0; MCP refused at t0 + 12h.
	others.orgRefused = true
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.add(12 * time.Hour)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}

	// Even when CLI's scope changes within 24h, CLI still skips org because org_refused is per entry point.
	clock.add(2 * time.Minute)
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "web", GitHub: "acme/web"})
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if others.withOrg[2] {
		t.Fatalf("scope change bypassed 24h org_refused for cli")
	}

	// Past 24h for CLI (t0 + 24h + 1m): CLI retries and succeeds; CLI's entry is cleared, MCP's remains!
	clock.add(12*time.Hour - time.Minute)
	others.orgRefused = false
	others.teamsKnown = true
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, hasCLI := gate.rec.OrgRefused[reviewsCLI]; hasCLI {
		t.Errorf("cli org_refused not cleared")
	}
	if _, hasMCP := gate.rec.OrgRefused[reviewsMCP]; !hasMCP {
		t.Errorf("mcp org_refused was wrongly cleared when cli recovered")
	}

	// MCP is only ~12h into its 24h hold, so it must still skip org.
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if others.withOrg[4] {
		t.Errorf("mcp did not keep its own 24h hold")
	}
}

func TestAttackOthersGateNoTokenPreservesOrgRefused(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	t0 := clock.Now()
	gate.rec.OrgRefused = map[string]time.Time{reviewsCLI: t0}

	// Past 24h, token is missing: ErrNotLoggedIn must neither clear nor overwrite org_refused.
	clock.add(25 * time.Hour)
	others.err = outbox.ErrNotLoggedIn
	_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	if !errors.Is(err, outbox.ErrNotLoggedIn) {
		t.Fatalf("err = %v", err)
	}
	if got, ok := gate.rec.OrgRefused[reviewsCLI]; !ok || !got.Equal(t0) {
		t.Errorf("org_refused altered on ErrNotLoggedIn: %+v", gate.rec.OrgRefused)
	}
	if len(gate.rec.Reads) != 0 {
		t.Errorf("Reads not rolled back on ErrNotLoggedIn: %+v", gate.rec.Reads)
	}
}

func TestAttackOthersGateErrorStopsGitHubAndAgentCount(t *testing.T) {
	t.Parallel()
	s, others, gate, _, agents := agentFixture("acme/api", 30)
	gate.err = errors.New("broken gate")
	if _, err := s.AgentOthers(context.Background(), "api"); err == nil {
		t.Fatal("expected error when gate fails")
	}
	if others.calls != 0 || agents.taken != 0 {
		t.Fatalf("calls=%d taken=%d, want 0/0", others.calls, agents.taken)
	}
}

func TestAttackCrossAndGatedOthersConcurrentRace(t *testing.T) {
	t.Parallel()
	t.Run("Cross Others and OthersTryOrg concurrent", func(t *testing.T) {
		c, clock, _, others, _ := crossFixture(2)
		others.orgRefused = true
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if idx%2 == 0 {
					_, _ = c.Others(context.Background())
				} else {
					_, _ = c.OthersTryOrg(context.Background())
				}
			}(i)
		}
		wg.Wait()
		clock.add(2 * time.Minute)
		others.orgRefused = false
		if _, err := c.OthersTryOrg(context.Background()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("GatedOthers and AgentOthers concurrent on shared gate", func(t *testing.T) {
		s, others, gate, clock, _ := agentFixture("acme/api", 30)
		folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api", GitHub: "acme/api"}}}}
		others.orgRefused = true
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if idx%2 == 0 {
					_, _ = NewGatedOthers(folders, others, gate, clock).Read(context.Background())
				} else {
					_, _ = s.AgentOthers(context.Background(), "api")
				}
			}(i)
		}
		wg.Wait()
	})
}
