package wire

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The record of the agents' waits through the wiring (openspec/changes/archive/2026-12-22-agent-watch
// design-status.md 10 章): an MCP server's wait writes the state folder's agent-watch.json,
// and `yugao status --watchers` and get_status's watchers read it, the same shape.
func TestAgentWatchThroughTheWiring(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	removeReposTOML(t)
	t.Cleanup(func() { removeReposTOML(t) })
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: f.repo.Dir}, false); err != nil {
		t.Fatal(err)
	}
	s, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)), WithWatchLane("prj-a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	dv, err := s.store.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}

	wctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := s.Agent().Query.WaitRequests(wctx, actor.AgentMCP("claude-code"), app.RequestFilter{Lane: "prj-a"}, time.Minute)
		done <- err
	}()
	file := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AgentWatchFile)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Lstat(file); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent-watch.json was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if fi, err := os.Lstat(file); err != nil || fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("file: %v %v", fi, err)
	}

	cli, err := OpenStatus(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	ask := app.StatusAsk{Watchers: true}
	fromCLI, err := cli.ReadWith(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	fromMCP, err := s.Status.ReadWith(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromCLI.Watchers) != 1 {
		t.Fatalf("watchers = %+v", fromCLI.Watchers)
	}
	w := fromCLI.Watchers[0]
	if w.Repo != "octo/hello" || w.Writer != "agent:mcp:claude-code" || w.Lane != "prj-a" || w.ServerLane != "prj-a" ||
		w.State != readmodel.WatchStateWatching || w.Via != app.WatchViaRequest {
		t.Errorf("watcher = %+v", w)
	}
	a, _ := json.Marshal(fromCLI.Watchers)
	b, _ := json.Marshal(fromMCP.Watchers)
	if string(a) != string(b) {
		t.Errorf("status --watchers and get_status differ:\n%s\n%s", a, b)
	}
	// Without watchers, no key at all, as before.
	plain, err := cli.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := json.Marshal(plain); strings.Contains(string(j), `"watchers"`) {
		t.Errorf("watchers without asking: %s", j)
	}
	// The wait wrote nothing to the store.
	if v, err := s.store.DataVersion(ctx); err != nil || v != dv {
		t.Errorf("data_version %d -> %d (%v)", dv, v, err)
	}

	cancel()
	<-done
	// The wait's end is written: replying.
	st, err := cli.ReadWith(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Watchers) != 1 || st.Watchers[0].State != readmodel.WatchStateReplying || st.Watchers[0].Ended == nil {
		t.Errorf("after the wait: %+v", st.Watchers)
	}
}

// A repository with no registration: its rows have no scope, so the watchers are those of
// the owner/name its store sends to (the waits write that one).
func TestAgentWatchUnregisteredRepo(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	removeReposTOML(t)
	t.Cleanup(func() { removeReposTOML(t) })
	s, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := s.Agent().Query.WaitRequests(wctx, actor.AgentMCP("claude-code"), app.RequestFilter{}, time.Minute)
		done <- err
	}()
	defer func() { cancel(); <-done }()
	file := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AgentWatchFile)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Lstat(file); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent-watch.json was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cli, err := OpenStatus(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	for name, st := range map[string]*app.Status{"status": cli, "get_status": s.Status} {
		got, err := st.ReadWith(ctx, app.StatusAsk{Watchers: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Watchers) != 1 || got.Watchers[0].Repo != "octo/hello" || got.Watchers[0].State != readmodel.WatchStateWatching {
			t.Errorf("%s: watchers = %+v", name, got.Watchers)
		}
	}
}
