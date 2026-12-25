package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Proposals of artifacts put at once, and rows written from outside (design-write.md 3 章).

func TestAttackProposeArtifactAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	put := func(names []string) []error {
		errs := make([]error, len(names))
		var wg sync.WaitGroup
		for i, name := range names {
			wg.Go(func() {
				_, errs[i] = f.review.ProposeArtifact(ctx, syncMCP, ArtifactInput{Change: f.change, Name: name, Body: "b"})
			})
		}
		wg.Wait()
		return errs
	}
	// Names that fold to one: one row, whoever came first.
	taken := 0
	for _, err := range put([]string{"report", "Report", "REPORT", "rePort", "\uff52\uff45\uff50\uff4f\uff52\uff54"}) {
		switch {
		case err == nil:
			taken++
		case !errors.Is(err, review.ErrArtifactDraftClash):
			t.Errorf("a folded name: %v", err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM artifact_drafts`); taken != 1 || n != 1 {
		t.Fatalf("folded names at once: %d taken, %d rows", taken, n)
	}
	var names []string
	for i := range 25 {
		names = append(names, fmt.Sprintf("n%d", i))
	}
	taken = 0
	for _, err := range put(names) {
		switch {
		case err == nil:
			taken++
		case !errors.Is(err, review.ErrArtifactDraftMany):
			t.Errorf("over the bound: %v", err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM artifact_drafts`); taken != 9 || n != review.MaxArtifactDrafts {
		t.Fatalf("at once: %d more taken, %d rows", taken, n)
	}
}

// What a sandbox can write into the store is not shown, and breaks nothing; no agent takes
// the user's row away through it.
func TestAttackProposeArtifactRowsFromOutside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newArtFix(t)
	if err := f.run(t, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	row := func(name, body, by string, num, sha any) {
		f.sqlExec(t, `INSERT INTO artifact_drafts (change_id, name, body, proposed_by, seen_number, seen_sha, created_at, updated_at)
  VALUES (?,?,?,?,?,?,'junk','junk')`, f.change, name, body, by, num, sha)
	}
	row("../etc", "b", "user:tui", nil, nil)
	row("12", "b", "user:tui", nil, nil)
	row("empty", "  ", "user:tui", nil, nil)
	row("writer", "b", "github:mallory", nil, nil)
	row("nobody", "b", "", nil, nil)
	// (A number without its digest, or the other way, the table itself refuses.)
	row("huge-number", "b", "user:tui", int64(1)<<62, strings.Repeat("a", 64))
	row("control", "a\x1b[2Jb\x00", "user:tui", nil, nil)
	for _, viewer := range []actor.Actor{pubUser, syncMCP} {
		// The one with controls is read through termsafe: shown without them, or not at all.
		for _, d := range f.list(t, viewer).Drafts {
			if d.Name != "control" {
				t.Errorf("%s lists %+v", viewer, d)
			}
		}
	}
	if one, err := f.query.ArtifactDraft(ctx, pubUser, f.change, "control"); err == nil && !termsafe.Safe(one.Body.String()) {
		t.Errorf("a control reached the reader: %q", one.Body)
	}
	f.sqlExec(t, `DELETE FROM artifact_drafts WHERE name = 'control'`)
	for _, name := range []string{"writer", "huge-number", "empty"} {
		if _, err := f.query.ArtifactDraft(ctx, pubUser, f.change, name); !errors.Is(err, review.ErrNoArtifactDraft) {
			t.Errorf("read %s: %v", name, err)
		}
	}
	// Twelve good ones: ten are shown, an eleventh is not added.
	for i := range 12 {
		row(fmt.Sprintf("x%02d", i), "b", "user:tui", nil, nil)
	}
	if got := f.list(t, pubUser).Drafts; len(got) != review.MaxArtifactDrafts {
		t.Errorf("shown = %d", len(got))
	}
	if _, err := f.review.ProposeArtifact(ctx, syncMCP, ArtifactInput{Change: f.change, Name: "new", Body: "b"}); !errors.Is(err, review.ErrArtifactDraftMany) {
		t.Errorf("one more: %v", err)
	}
	// A row beyond the ten is not an agent's to write over.
	if _, err := f.review.ProposeArtifact(ctx, syncMCP, ArtifactInput{Change: f.change, Name: "x11", Body: "mine"}); err == nil {
		t.Error("the user's row beyond the bound was written over")
	}
}

// A closed pull request takes no proposal; one left there is still withdrawn, and the
// refusals write nothing.
func TestAttackProposeArtifactAfterClose(t *testing.T) {
	t.Parallel()
	for _, state := range []string{review.PRClosed, review.PRMerged} {
		ctx := context.Background()
		f := newArtFix(t)
		if err := f.run(t, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		in := ArtifactInput{Change: f.change, Name: "notes", Body: "b"}
		if _, err := f.review.ProposeArtifact(ctx, syncMCP, in); err != nil {
			t.Fatal(err)
		}
		f.edit(1, func(r *review.PRRead) { r.Snapshot.State = state })
		f.clock.add(time.Hour)
		if err := f.run(t, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		in.Body = "again"
		if _, err := f.review.ProposeArtifact(ctx, pubUser, in); err == nil {
			t.Errorf("%s: a proposal was put", state)
		}
		if f.list(t, pubUser).CanPropose {
			t.Errorf("%s: CanPropose", state)
		}
		if _, err := f.review.WithdrawArtifact(ctx, syncMCP, f.change, "notes"); err != nil {
			t.Errorf("%s: withdraw: %v", state, err)
		}
	}
}
