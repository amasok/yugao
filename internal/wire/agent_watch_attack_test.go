package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/xdg"
)

// The agents' waits of another repository, through [mcp] repos (agent-watch design-status.md
// 10.5): get_status of an allowed repository and of the folder reads the record, only of
// the repositories it reads, and only when asked.
func TestAgentWatchAttackMCPReposStatus(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web", "acme/api"`)
	state := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AgentWatchFile)
	log := approvalkey.NewAgentWatches(state, approvalkey.NoRepo())
	now := time.Now()
	for _, scope := range []string{"acme/web", "acme/api", "other/repo"} {
		w := approvalkey.WatchRecord{Scope: scope, Writer: "agent:mcp:" + strings.ReplaceAll(scope, "/", "-"),
			Via: approvalkey.WatchViaRequest, Since: now.Add(-time.Second), Until: now.Add(time.Minute)}
		if ok, err := log.Mark(w, now); !ok || err != nil {
			t.Fatal(scope, ok, err)
		}
	}
	m := f.repos(t)
	writers := func(st *app.Status, ask app.StatusAsk) []string {
		t.Helper()
		s, err := st.ReadWith(ctx, ask)
		if err != nil {
			t.Fatal(err)
		}
		if !ask.Watchers {
			if s.Watchers != nil {
				t.Errorf("watchers without asking: %+v", s.Watchers)
			}
			if j, _ := json.Marshal(s); strings.Contains(string(j), `"watchers"`) {
				t.Errorf("a watchers key without asking: %s", j)
			}
			return nil
		}
		if s.Watchers == nil {
			t.Error("watchers: nil when asked (must be a list)")
		}
		var out []string
		for _, w := range s.Watchers {
			out = append(out, w.Writer)
		}
		return out
	}
	one, _, err := m.ReadOnly(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	writers(one, app.StatusAsk{})
	if got := writers(one, app.StatusAsk{Watchers: true}); len(got) != 1 || got[0] != "agent:mcp:acme-web" {
		t.Errorf("repo web: %v", got)
	}
	folder, err := m.FolderStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	writers(folder, app.StatusAsk{})
	got := writers(folder, app.StatusAsk{Watchers: true})
	if len(got) != 2 {
		t.Errorf("folder: %v, want the two allowed repositories' (never other/repo's)", got)
	}
	for _, g := range got {
		if strings.Contains(g, "other") {
			t.Errorf("another repository's watcher: %s", g)
		}
	}
	noStore(t, f.web)
}

// A state folder's record that is a link or the wrong thing never fails a status.
func TestAgentWatchAttackStatusWithBadFile(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	state := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AgentWatchFile)
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", state); err != nil {
		t.Skip(err)
	}
	m := f.repos(t)
	st, _, err := m.ReadOnly(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.ReadWith(ctx, app.StatusAsk{Watchers: true})
	if err != nil || s.Watchers == nil || len(s.Watchers) != 0 {
		t.Errorf("status = %+v %v", s.Watchers, err)
	}
}
