package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The pull request's artifacts against what an agent must not get, and against a clock and
// syncs that do not behave (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2・5 章).

// Nothing of an artifact that changed after it was handed reaches the agent, whichever of
// its name, type or body changed; nor the words of the failure or of the error.
func TestAgentGetsNothingOfAHandedArtifactThatChanged(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(a *review.Artifact){
		"name": func(a *review.Artifact) { a.Name = "NEWSECRET" },
		"type": func(a *review.Artifact) { a.Type = review.ArtifactHTML },
		"body past the cut": func(a *review.Artifact) {
			a.BodySHA = review.ArtifactBodySHA("NEWSECRET")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := ghArt(12, 2, "OLDSECRET-name", "OLDSECRET-body", 7)
			f := newArtFix(t, a)
			f.arts.set(review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, nil)
			if err := f.run(t, SyncOptions{}); err != nil {
				t.Fatal(err)
			}
			f.hand(t, 12)
			if got := f.list(t, syncMCP); len(got.Items) != 1 {
				t.Fatalf("handed: %+v", got)
			}
			change(&a)
			f.arts.set(review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, nil)
			f.clock.add(time.Hour)
			if err := f.run(t, SyncOptions{}); err != nil {
				t.Fatal(err)
			}
			q := f.mcpQuery(fakeLinks{})
			list := f.list(t, syncMCP)
			d, err := q.Detail(context.Background(), syncMCP, f.change)
			if err != nil {
				t.Fatal(err)
			}
			_, errOne := q.Artifact(context.Background(), syncMCP, f.change, 2)
			if !errors.Is(errOne, ErrArtifactStale) {
				t.Errorf("get: %v", errOne)
			}
			b, err := json.Marshal([]any{list, d.PR.Artifacts, errOne.Error()})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "SECRET") || len(list.Items) != 0 || len(list.Stale) != 1 || list.NotHanded != 0 {
				t.Errorf("the agent got %s", b)
			}
		})
	}
}

// A reading with another account (gh switched) that then fails must not give the first
// account's own artifacts to the agent.
func TestAgentAfterTheAccountChanged(t *testing.T) {
	t.Parallel()
	f := newArtFix(t, ghArt(11, 1, "mine", "my report", artViewer))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	f.edit(1, func(r *review.PRRead) { r.ViewerDBID = 7 })
	f.arts.set(review.ArtifactsRead{Outcome: review.ArtifactsFailed}, nil)
	f.clock.add(time.Hour)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.list(t, syncMCP); len(got.Items) != 0 || got.NotHanded != 1 {
		t.Errorf("%+v", got)
	}
}

// The clock went back, or a time ahead was written: the TUI's own sync reads again rather
// than never. Exactly five minutes is long enough.
func TestArtifactsAutoGapAndTheClock(t *testing.T) {
	t.Parallel()
	f := newArtFix(t, ghArt(11, 1, "mine", "b", artViewer))
	for i, c := range []struct {
		wait time.Duration
		want int
	}{
		{0, 1},
		{review.ArtifactAutoGap, 2},
		{-24 * time.Hour, 3},
		{time.Minute, 3},
	} {
		f.clock.add(c.wait)
		if err := f.run(t, SyncOptions{Auto: true}); err != nil {
			t.Fatal(err)
		}
		if got := f.arts.asked(); got != c.want {
			t.Errorf("step %d: asked %d times, want %d", i, got, c.want)
		}
	}
}

// Syncs and the agent's readings at the same time: the agent never gets other people's.
func TestArtifactsConcurrentSyncAndRead(t *testing.T) {
	t.Parallel()
	f := newArtFix(t, ghArt(11, 1, "mine", "my report", artViewer), ghArt(12, 2, "theirs", "SECRET", 7))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	q := f.mcpQuery(fakeLinks{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 3 {
				if _, err := f.tui().WithArtifacts(f.arts).SyncPR(context.Background(), pubUser, f.change, SyncOptions{Force: true}); err != nil {
					t.Error(err)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for range 5 {
				got, err := q.Artifacts(context.Background(), syncMCP, f.change)
				if err != nil || artNames(got.Items) != "mine" || got.NotHanded != 1 {
					t.Errorf("%+v, %v", got, err)
				}
				if _, err := q.Artifact(context.Background(), syncMCP, f.change, 2); !errors.Is(err, ErrNoArtifact) {
					t.Errorf("get theirs: %v", err)
				}
			}
		}()
	}
	wg.Wait()
}
