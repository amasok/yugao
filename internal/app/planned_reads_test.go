package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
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

func (f *firstBlocked) Worktrees(ctx context.Context, name string, dir []string) (Worktrees, error) {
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
	t.Parallel()
	block := make(chan struct{})
	f := &firstBlocked{plannedFolders: &plannedFolders{
		reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}}}}}, block: block}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossNoData}}
	reads := PlannedReads{wait: 50 * time.Millisecond}
	ctx := context.Background()
	note := func(p readmodel.StatusPlanned) string {
		if len(p.Notes) != 1 {
			return ""
		}
		return p.Notes[0].Text.String()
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
	await.Until(t, "the repository read again after the first ended", func() bool {
		p := reads.Read(ctx, f, h)
		if len(p.Rows) != 1 && note(p) != plannedRepoRunning() {
			t.Fatalf("after the first ended = %+v", p)
		}
		return len(p.Rows) == 1
	})
	if n := f.count(); n != 2 {
		t.Errorf("worktrees read %d times, want 2", n)
	}
}
