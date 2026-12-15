package wire

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
)

// The agents' syncs of two repositories are one count (agent-sync.json in the state
// folder, not in the repository): 29 written, one repository's sync is the 30th, and the
// other repository's is the 31st and refused, GitHub not asked. (#170)
func TestSyncAttackTwoReposShareTheHourCount(t *testing.T) {
	t.Parallel()
	a := published(t)
	a.reviewed(t)
	b := published(t)
	b.reviewed(t)

	state := a.stateDir
	path := filepath.Join(state, approvalkey.AgentSyncFile)
	now := time.Now()
	times := make([]time.Time, approvalkey.AgentSyncsPerHour-1)
	for i := range times {
		times[i] = now.Add(-time.Duration(i+1) * time.Minute)
	}
	raw, _ := json.Marshal(map[string]any{"times": times})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// Both repositories count in the same file.
	b.stateDir = state

	if _, err := a.openMCP(t).Sync.SyncPR(ctx, mcp, a.change, app.SyncOptions{}); err != nil {
		t.Fatalf("the 30th sync (repository a): %v", err)
	}
	before := len(b.fake.Queries())
	_, err := b.openMCP(t).Sync.SyncPR(ctx, mcp, b.change, app.SyncOptions{})
	var lim *app.AgentLimitError
	if !errors.As(err, &lim) || lim.RetryAfter <= 0 {
		t.Fatalf("the 31st sync (repository b): %v", err)
	}
	if len(b.fake.Queries()) != before {
		t.Error("GitHub was asked past the limit")
	}
	var d struct {
		Times []time.Time `json:"times"`
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Times) != approvalkey.AgentSyncsPerHour {
		t.Errorf("agent-sync.json holds %d, want %d", len(d.Times), approvalkey.AgentSyncsPerHour)
	}
}
