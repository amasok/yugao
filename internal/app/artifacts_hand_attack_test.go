package app

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on handing artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md 5 章): nothing of
// an artifact that is not handed as it is now reaches an agent's side.

// theirArt is another person's artifact whose name, body and login all carry mark.
func theirArt(id int64, number int, mark string) review.Artifact {
	a := ghArt(id, number, "name-"+mark, "body-"+mark, 7)
	a.Creator = "login-" + mark
	return a
}

// agentSide is everything an agent reads of the change that could carry an artifact.
func (f *artFix) agentSide(t *testing.T, viewer actor.Actor, numbers ...int) string {
	t.Helper()
	ctx := context.Background()
	q := f.mcpQuery(fakeLinks{})
	var out []any
	add := func(v any, err error) {
		if err != nil {
			out = append(out, err.Error())
			return
		}
		out = append(out, v)
	}
	add(q.Artifacts(ctx, viewer, f.change))
	for _, n := range numbers {
		add(q.Artifact(ctx, viewer, f.change, n))
	}
	add(q.Detail(ctx, viewer, f.change))
	add(q.Summary(ctx, viewer, f.change))
	add(q.Changes(ctx, viewer))
	add(q.Overview(ctx, viewer, f.change))
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *artFix) reread(t *testing.T, items ...review.Artifact) {
	t.Helper()
	f.arts.set(review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: items}, nil)
	f.clock.add(review.ArtifactAutoGap)
	if err := f.run(t, SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
}

func TestAttackAgentSeesNothingUnhanded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// 2: one's own that another person changed afterwards: no longer one's own.
	edited := ghArt(13, 3, "name-EDITED", "body-EDITED", artViewer)
	edited.Updater, edited.UpdaterID = "login-EDITED", 8
	f := newArtFix(t, theirArt(12, 2, "ORIG"), edited)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	agents := []actor.Actor{syncMCP, actor.AgentCLI}
	check := func(stage string, secrets ...string) {
		t.Helper()
		for _, by := range agents {
			got := f.agentSide(t, by, 2, 3)
			for _, s := range secrets {
				if strings.Contains(got, s) {
					t.Errorf("%s: %s reads %q: %s", stage, by, s, got)
				}
			}
		}
	}
	check("never handed", "ORIG", "EDITED")

	for _, change := range map[string]func(*review.Artifact){
		"name": func(a *review.Artifact) { a.Name = "name-NEWNAME" },
		"body": func(a *review.Artifact) {
			a.Body = "body-NEWBODY"
			a.BodySHA, a.BodyBytes = review.ArtifactBodySHA(a.Body), len(a.Body)
		},
		"type": func(a *review.Artifact) { a.Type = review.ArtifactHTML },
	} {
		f.reread(t, theirArt(12, 2, "ORIG"), edited)
		shown := artOf(t, f.list(t, pubUser), 2)
		if err := f.review.HandArtifact(ctx, pubUser, f.change, 12, shown.Mark, true); err != nil {
			t.Fatal(err)
		}
		if got := f.agentSide(t, syncMCP, 2); !strings.Contains(got, "body-ORIG") {
			t.Fatalf("handed, not read: %s", got)
		}
		next := theirArt(12, 2, "ORIG")
		change(&next)
		next.Updater, next.UpdaterID = "login-NEWUPDATER", 9
		f.reread(t, next, edited)
		check("changed after handing", "ORIG", "EDITED", "NEWNAME", "NEWBODY", "NEWUPDATER")
		if got := f.list(t, syncMCP); len(got.Stale) != 1 || got.Stale[0].Number != 2 || len(got.Items) != 0 {
			t.Errorf("stale = %+v", got)
		}
		// Taken back while stale: not even the number stays.
		if err := f.review.HandArtifact(ctx, pubUser, f.change, 12, "", false); err != nil {
			t.Fatal(err)
		}
		if got := f.list(t, syncMCP); len(got.Stale) != 0 || got.NotHanded != 2 {
			t.Errorf("taken back: %+v", got)
		}
	}
}

func TestAttackHandByOthersAndByOtherMarks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t, theirArt(12, 2, "AAA"), theirArt(14, 4, "BBB"))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	a, b := artOf(t, f.list(t, pubUser), 2), artOf(t, f.list(t, pubUser), 4)
	for _, by := range []actor.Actor{"", "user", "user:", "user:tui ", "USER:tui", "user:evil", "agent:", "agent:mcp:user:tui", "github:x", "system"} {
		for _, on := range []bool{true, false} {
			if err := f.review.HandArtifact(ctx, by, f.change, 12, a.Mark, on); err == nil {
				t.Errorf("%q handed (on %v)", by, on)
			}
		}
	}
	for _, seen := range []string{b.Mark, "", a.Mark[:63], a.Mark + " ", strings.ToUpper(a.Mark)} {
		if err := f.review.HandArtifact(ctx, pubUser, f.change, 12, seen, true); err == nil {
			t.Errorf("handed with %q", seen)
		}
	}
	if got := f.list(t, syncMCP); len(got.Items) != 0 || got.NotHanded != 2 {
		t.Errorf("the agent sees %+v", got)
	}
}

// Handing what was shown while a sync writes another body: whichever goes first, the agent
// never reads the new one.
func TestAttackHandRacesSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t, theirArt(12, 2, "ORIG"))
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		f.reread(t, theirArt(12, 2, "ORIG"))
		shown := artOf(t, f.list(t, pubUser), 2)
		f.arts.set(review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{theirArt(12, 2, "LATER")}}, nil)
		f.clock.add(review.ArtifactAutoGap)
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := f.tui().WithArtifacts(f.arts).SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			// (ErrArtifactMoved when the sync went first)
			_ = f.review.HandArtifact(ctx, pubUser, f.change, 12, shown.Mark, true)
		})
		wg.Wait()
		if got := f.agentSide(t, syncMCP, 2); strings.Contains(got, "LATER") {
			t.Fatalf("the agent reads what the user did not see: %s", got)
		}
		if err := f.review.HandArtifact(ctx, pubUser, f.change, 12, "", false); err != nil {
			t.Fatal(err)
		}
	}
}
