package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// A reading of a repository given up on (out of time) that still runs is not joined by
// another of the same repository: the next readings say it is being read, and once it
// ends the repository is read again.

type firstBlocked struct {
	*plannedFolders
	block chan struct{}
	mu    sync.Mutex
	calls int
}

func (f *firstBlocked) Worktrees(ctx context.Context, name, dir string) (Worktrees, error) {
	f.mu.Lock()
	f.calls++
	first := f.calls == 1
	f.mu.Unlock()
	if first {
		<-f.block // the worktrees' reading does not heed the context (workspace does not)
	}
	return f.plannedFolders.Worktrees(ctx, name, dir)
}

func (f *firstBlocked) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestPlannedReadsGivenUpIsNotJoined(t *testing.T) {
	old := plannedRepoWait
	t.Cleanup(func() { plannedRepoWait = old })
	plannedRepoWait = 50 * time.Millisecond
	block := make(chan struct{})
	f := &firstBlocked{plannedFolders: &plannedFolders{
		reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}}}}}, block: block}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossNoData}}
	var reads PlannedReads
	ctx := context.Background()
	note := func(p readmodel.StatusPlanned) string {
		if len(p.Notes) != 1 {
			return ""
		}
		return p.Notes[0].Text
	}
	if p := reads.Read(ctx, f, h); note(p) != statusTimeout() {
		t.Fatalf("first = %+v", p)
	}
	if p := reads.Read(ctx, f, h); note(p) != plannedRepoRunning() {
		t.Errorf("second = %+v", p)
	}
	if p := reads.Of(ctx, f, h, "api"); note(p) != plannedRepoRunning() {
		t.Errorf("of = %+v", p)
	}
	if n := f.count(); n != 1 {
		t.Errorf("worktrees read %d times while the first ran", n)
	}
	close(block)
	deadline := time.Now().Add(5 * time.Second)
	for {
		p := reads.Read(ctx, f, h)
		if len(p.Rows) == 1 {
			break
		}
		if note(p) != plannedRepoRunning() || time.Now().After(deadline) {
			t.Fatalf("after the first ended = %+v", p)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := f.count(); n != 2 {
		t.Errorf("worktrees read %d times, want 2", n)
	}
}
