package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// agentSyncCount is how many readings agent-sync.json holds (0 when there is no file).
func agentSyncCount(t *testing.T, state string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "yugao", approvalkey.AgentSyncFile))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Times []time.Time `json:"times"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return len(d.Times)
}

// 700 calls of get_status {reviews: true} (writesPerHour+100): none is an error, none is
// counted as a write (the writes still go), GitHub hears the first only and
// agent-sync.json grows by one (design.md 3.3・10 章 9).
func TestAttackGetStatusReviewsIsNotAWrite(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "t", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()})
	ctx := context.Background()
	fo, err := workspace.New(xdg.ConfigDir(env.OS()), filepath.Dir(f.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	s, err := wire.OpenMCP(ctx, f.repo.Dir, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	before := agentSyncCount(t, state)
	var first readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &first)
	if first.Reviews == nil || first.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("first = %+v", first.Reviews)
	}
	asked := len(fake.Queries())
	if asked == 0 {
		t.Fatal("GitHub was not asked")
	}
	start := time.Now()
	for i := 1; i < writesPerHour+100; i++ {
		res := call(t, cs, "get_status", map[string]any{"reviews": true}, nil)
		if res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	// One reading is let through every 60 seconds (app's othersGap): on a busy machine the
	// calls take longer than that (70 seconds under the full -race run, #127), and each
	// gap that passed lets one more reading go. Without the gap, there would be hundreds.
	gaps := int(time.Since(start) / (60 * time.Second))
	if n := len(fake.Queries()); n < asked || n > asked*(1+gaps) {
		t.Errorf("GitHub was asked %d more times (%d gaps passed)", n-asked, gaps)
	}
	if after := agentSyncCount(t, state); after < before+1 || after > before+1+gaps {
		t.Errorf("agent-sync.json: %d -> %d (%d gaps passed)", before, after, gaps)
	}
	mustCall(t, cs, "update_description", map[string]any{"change": id, "title": "書ける"}, nil)
}

// Without reviews, get_status makes neither agent-sync.json nor others-read.json.
func TestAttackGetStatusWithoutReviewsMakesNoFile(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")
	mustCall(t, cs, "get_status", map[string]any{}, nil)
	mustCall(t, cs, "get_status", map[string]any{"reviews": false}, nil)
	if _, err := s.Status.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{approvalkey.AgentSyncFile, approvalkey.OthersReadFile} {
		if _, err := os.Lstat(filepath.Join(state, "yugao", name)); !os.IsNotExist(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
