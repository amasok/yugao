package wire

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Additional attacks on wire status reviews with real OthersGate files: symlink/broken
// gate protection (neither CLI nor MCP calls GitHub) and concurrent readers.

func TestAttackStatusReviewsSymlinkAndBrokenGateStopGitHub(t *testing.T) {
	t.Parallel()
	t.Run("symlink gate stops CLI and MCP without hitting GitHub", func(t *testing.T) {
		x := newReviewsFx(t)
		n0 := x.asked()
		state := x.state(t)
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "elsewhere.json")
		if err := os.WriteFile(target, []byte(`{"version":1,"reads":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, gateFile(state)); err != nil {
			t.Fatal(err)
		}

		rCLI := x.read(t, x.folder, state)
		if rCLI.State != readmodel.ReviewsUnavailable {
			t.Fatalf("CLI state = %+v, want unavailable", rCLI)
		}
		s, err := OpenMCP(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(state)...)...)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		st, err := s.Status.ReadWith(ctx, askReviews)
		if err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Fatalf("MCP reviews = %+v, err = %v", st.Reviews, err)
		}
		if x.asked() != n0 {
			t.Errorf("GitHub asked %d new times on symlink gate", x.asked()-n0)
		}
	})

	t.Run("broken gate replaced first then recovers on next call", func(t *testing.T) {
		x := newReviewsFx(t)
		n0 := x.asked()
		state := x.state(t)
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gateFile(state), []byte("{corrupt"), 0o600); err != nil {
			t.Fatal(err)
		}

		r1 := x.read(t, x.folder, state)
		if r1.State != readmodel.ReviewsUnavailable || x.asked() != n0 {
			t.Fatalf("1st read = %+v (asked=%d, want %d)", r1, x.asked(), n0)
		}
		r2 := x.read(t, x.folder, state)
		if r2.State != readmodel.ReviewsOK || x.asked() <= n0 {
			t.Fatalf("2nd read = %+v (asked=%d, baseline=%d)", r2, x.asked(), n0)
		}
	})
}

func TestAttackStatusReviewsConcurrentGateProcessesWithOrgRefusal(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	x.others.InTeams("octo/frontend")
	x.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number:    10,
		Title:     "team PR",
		Author:    "carol",
		Teams:     []string{"octo/frontend"},
		UpdatedAt: time.Now(),
	})
	x.others.FailOrg("", fakegithub.OrgErrNullData, "FORBIDDEN", 0)

	var wg sync.WaitGroup
	results := make(chan readmodel.StatusReviews, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- x.read(t, x.folder, state)
		}()
	}
	wg.Wait()
	close(results)

	okCount, waitCount := 0, 0
	for r := range results {
		switch r.State {
		case readmodel.ReviewsOK:
			okCount++
			if r.ViewerTeamsKnown {
				t.Errorf("ViewerTeamsKnown=true on refused org")
			}
		case readmodel.ReviewsWait:
			waitCount++
		default:
			t.Errorf("unexpected state: %+v", r)
		}
	}
	if okCount != 1 || waitCount != 5 {
		t.Errorf("ok=%d wait=%d, want 1 and 5", okCount, waitCount)
	}
	if n := len(searchOps(x.f.fake.Queries())); n != 2 {
		t.Errorf("OthersSearch calls = %d, want 2 (1 initial + 1 retry)", n)
	}
}
