package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on F with a confirmed setting of the repository's own (#138): the follow takes
// the head F fetched only while GitHub and refs/yugao/pr/<n>/ still say what F fetched.

// confirmedF runs F with the confirmed setting on the fixture after the author pushed.
func confirmedF(t *testing.T, f *othersFix, c review.Change) (readmodelWarnings []string, head string) {
	t.Helper()
	ctx := context.Background()
	_, runs, err := f.sync.TheirsSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), &TheirsConfirm{Runs: runs})
	if err != nil {
		t.Fatalf("F: %v", err)
	}
	cur, err := f.query.Summary(ctx, pubUser, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	return res.Warnings, cur.HeadOID
}

// editAfterF runs fn ahead of the reading F's sync makes (the second one), not the first.
func (f *othersFix) editAfterF(fn func(r *review.PRRead)) {
	base := f.reads.count()
	f.reads.setEdit(func(r *review.PRRead) {
		if f.reads.count() == base+2 {
			fn(r)
		}
	})
}

// The author pushes again between F's reading and the sync's: the change moves to the head
// F fetched (#128), never to the newer one, which needs a confirmation of its own.
func TestAttackConfirmedFetchAuthorPushesAgainMovesToTheFetchedHead(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	f.rgit.setRuns(inRepoSetting)
	fetched := f.push(addedFile("b.go", 2))
	newer := f.git.commit("pr2", "Again")
	f.editAfterF(func(r *review.PRRead) { r.Snapshot.HeadOID = newer })
	warn, head := confirmedF(t, f, c)
	if head != fetched {
		t.Errorf("the change's head = %s, want %s, the one F fetched (the newer one is %s)", head, fetched, newer)
	}
	if len(warn) == 0 {
		t.Error("no warning for the head that needs a confirmation")
	}
	if got := f.rgit.head(2); got == newer {
		t.Errorf("ref = the unfetched head %s", got)
	}
}

// The author pushes again, and the refs or the base are not what F fetched: nothing moves.
func TestAttackConfirmedFetchPushedAgainAndNotAsFetchedMovesNothing(t *testing.T) {
	t.Parallel()
	for name, also := range map[string]func(f *othersFix, r *review.PRRead){
		"head ref rewritten": func(f *othersFix, _ *review.PRRead) { f.rgit.lie(2, f.git.oid("main"), "") },
		"base ref rewritten": func(f *othersFix, _ *review.PRRead) { f.rgit.lie(2, "", f.head) },
		"base moved":         func(f *othersFix, r *review.PRRead) { r.Theirs.BaseOID = f.git.commit("main2", "Other base") },
		"closed":             func(_ *othersFix, r *review.PRRead) { r.Snapshot.State = review.PRClosed },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			c := f.startC(t)
			first := f.head
			f.rgit.setRuns(inRepoSetting)
			f.push(addedFile("b.go", 2))
			newer := f.git.commit("pr2", "Again")
			f.editAfterF(func(r *review.PRRead) {
				r.Snapshot.HeadOID = newer
				also(f, r)
			})
			if _, head := confirmedF(t, f, c); head != first {
				t.Errorf("the change's head moved to %s", head)
			}
		})
	}
}

// The base changes between the readings: same.
func TestAttackConfirmedFetchBaseChangesMovesNothing(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	f.rgit.setRuns(inRepoSetting)
	f.push(addedFile("b.go", 2))
	other := f.git.commit("main2", "Other base")
	f.editAfterF(func(r *review.PRRead) { r.Theirs.BaseOID = other })
	before := f.rgit.fetched()
	warn, head := confirmedF(t, f, c)
	if head != first {
		t.Errorf("the change's head moved to %s after the base changed", head)
	}
	if n := f.rgit.fetched() - before; n < 2 {
		t.Errorf("fetches asked = %d, want F's and the follow's attempt (the base is not what F fetched)", n)
	}
	if len(warn) == 0 {
		t.Error("no warning for the unconfirmed fetch")
	}
}

// A sandbox writes refs/yugao/pr/<n>/head (and base) as something else after F's fetch:
// the fetch is not skipped (it is tried, and stopped on the setting).
func TestAttackConfirmedFetchRefRewrittenIsNotTrusted(t *testing.T) {
	t.Parallel()
	for name, tamper := range map[string]func(f *othersFix){
		"head rewritten": func(f *othersFix) { f.rgit.lie(2, f.git.oid("main"), "") },
		"base rewritten": func(f *othersFix) { f.rgit.lie(2, "", f.head) },
		"refs dropped":   func(f *othersFix) { _ = f.rgit.DropPRRefs(context.Background(), 2) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			c := f.startC(t)
			first := f.head
			f.rgit.setRuns(inRepoSetting)
			f.push(addedFile("b.go", 2))
			f.editAfterF(func(*review.PRRead) { tamper(f) })
			before := f.rgit.fetched()
			warn, head := confirmedF(t, f, c)
			if head != first {
				t.Errorf("the change's head moved to %s though the refs were not what F fetched", head)
			}
			if len(warn) == 0 {
				t.Error("no warning")
			}
			if n := f.rgit.fetched() - before; n < 2 {
				t.Errorf("fetches asked = %d, want F's and the follow's attempt", n)
			}
		})
	}
}

// L (SyncPR) has no fetched: the refs happening to be GitHub's head and base does not let
// it skip the confirmation of the setting.
func TestAttackSyncPRRefsEqualToGitHubStillNeedsConfirm(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	f.rgit.setRuns(inRepoSetting)
	next := f.push(addedFile("b.go", 2))
	f.rgit.lie(2, next, "")
	res, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := f.query.Summary(ctx, pubUser, string(c.ID))
	if cur.HeadOID != first {
		t.Errorf("L moved the head to %s under a setting needing a confirmation", cur.HeadOID)
	}
	if len(res.Warnings) == 0 {
		t.Error("no warning")
	}
}

// The MCP server's sync: same.
func TestAttackMCPSyncRefsEqualToGitHubStillNeedsConfirm(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	f.rgit.setRuns(inRepoSetting)
	next := f.push(addedFile("b.go", 2))
	f.rgit.lie(2, next, "")
	if _, err := f.mcp(fakeLinks{}).SyncPR(ctx, syncMCP, string(c.ID), SyncOptions{Force: true}); err != nil {
		t.Logf("mcp sync: %v", err)
	}
	cur, _ := f.query.Summary(ctx, pubUser, string(c.ID))
	if cur.HeadOID != first {
		t.Errorf("the MCP sync moved the head to %s", cur.HeadOID)
	}
}

// F when GitHub's head is the change's own (nothing to fetch): nothing is fetched, even
// with a setting needing a confirmation, and the head stays.
func TestAttackFetchTheirsSameHeadFetchesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	f.rgit.setRuns(inRepoSetting)
	before := f.rgit.fetched()
	_, runs, _ := f.sync.TheirsSettings(ctx)
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), &TheirsConfirm{Runs: runs}); err != nil {
		t.Fatal(err)
	}
	if f.rgit.fetched() != before {
		t.Error("F fetched a head the change already has")
	}
	cur, _ := f.query.Summary(ctx, pubUser, string(c.ID))
	if cur.HeadOID != f.head {
		t.Errorf("head = %s, want %s", cur.HeadOID, f.head)
	}
}
