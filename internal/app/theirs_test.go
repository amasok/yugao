package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Another person's pull request on the ports' fakes (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md 2・3 章, #50): started from its number, fetched into refs/yugao/pr/<n>/,
// followed when its author pushes, done with when it closes, and started by an agent only
// of the repository the user registered. Nothing is written to GitHub.

func TestStartTheirsFetchesIntoThePRRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	mine := f.git.oid("feat/x")
	c := f.startC(t)
	if c.Role != review.RoleTheirs || c.HeadOID != f.head || c.PRNumber != 2 || c.Title != "Fix parser" {
		t.Fatalf("change = %+v", c)
	}
	if got := f.rgit.head(2); got != f.head {
		t.Errorf("refs/yugao/pr/2/head = %q, want %q", got, f.head)
	}
	if got := f.rgit.base(2); got != f.git.oid("main") {
		t.Errorf("base ref = %q", got)
	}
	if f.git.oid("feat/x") != mine || f.git.oid("fix") != "" {
		t.Error("a branch moved or was made")
	}
	if f.wrote() != 0 {
		t.Errorf("%d writes reached GitHub", f.wrote())
	}

	// Again: the same change, and pr:2 names it.
	again := f.startC(t)
	if again.ID != c.ID {
		t.Errorf("again = %s, want %s", again.ID, c.ID)
	}
	d, err := f.query.Detail(ctx, pubAgent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Role != "theirs" || !d.External || d.PR == nil || !d.PR.External || d.PR.Author == nil ||
		d.PR.Author.Login != "octocat" || !d.PR.HiddenHTML || len(d.Files) != 1 {
		t.Errorf("detail = %+v pr %+v", d.ChangeSummary, d.PR)
	}
	// One's own PR's operations are refused.
	x := "x"
	if _, err := f.review.UpdateDescription(ctx, pubAgent, "", "pr:2", &x, nil); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("update_description = %v", err)
	}
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, "pr:2", []string{"alice"}); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("propose_reviewers = %v", err)
	}
	if _, err := f.publish.Prepare(ctx, pubUser, string(c.ID), false); !errors.Is(err, review.ErrTheirs) {
		t.Errorf("publish = %v", err)
	}
}

func TestStartTheirsRefusesTheViewersOwnPR(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	f.reads.setEdit(func(r *review.PRRead) { r.Theirs.ViewerDidAuthor = true })
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, review.ErrOwnPR) {
		t.Fatalf("own PR = %v", err)
	}
	if f.rgit.fetched() != 0 || f.rgit.anyRefs() {
		t.Error("the own PR was fetched")
	}
}

func TestTheirsFollowsAPushAndClosesWithThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	// A local thread on the first head.
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(c.ID), Body: "ここ", Path: "b.go", Side: "RIGHT",
		StartLine: 1, Line: 1}); err != nil {
		t.Fatal(err)
	}
	first := f.head
	next := f.push(addedFile("b.go", 2))
	if _, err := f.sync.SyncPR(ctx, pubUser, "pr:2", SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	cur, err := f.query.Summary(ctx, pubUser, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != next || f.rgit.head(2) != next {
		t.Fatalf("head = %s (ref %s), want %s", cur.HeadOID, f.rgit.head(2), next)
	}
	if !f.rgit.kept(2, first) || !f.rgit.kept(2, next) {
		t.Error("the first head or the new one is not kept")
	}
	if f.wrote() != 0 {
		t.Errorf("%d writes reached GitHub", f.wrote())
	}

	f.hub.edit(2, func(p *hubPR) { p.state = "CLOSED" })
	res, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.query.Summary(ctx, pubUser, string(c.ID)); got.State != "closed" || !res.Closed {
		t.Errorf("state = %s, res = %+v", got.State, res)
	}
	if f.rgit.anyRefs() {
		t.Error("refs left after the pull request closed")
	}
}

func TestTheirsLinkRewrittenIsNotSynced(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	// The role rewritten to mine (and published, as a synced one of one's own is): its
	// signature of another person's link does not check out as one's own.
	if err := f.exec(t, `UPDATE changes SET role = 'mine', state = 'published' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true}); !errors.Is(err, review.ErrLinkUnverified) {
		t.Errorf("theirs made mine = %v", err)
	}
	if _, err := f.publish.PrepareRespond(ctx, pubUser, string(c.ID), false); err == nil {
		t.Error("the response screen opened on a rewritten link")
	}
	if _, err := f.publish.PrepareMerge(ctx, pubUser, string(c.ID)); err == nil {
		t.Error("the merge screen opened on a rewritten link")
	}

	// The other way: one's own published change made theirs (and open).
	f.published(t)
	if err := f.exec(t, `UPDATE changes SET role = 'theirs', state = 'open' WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); !errors.Is(err, review.ErrLinkUnverified) {
		t.Errorf("mine made theirs = %v", err)
	}
}

// The pull request picked from the list of another repository than the one this one is
// recorded as (the store's repo_meta rewritten from a sandbox) is not read, fetched nor
// signed; the same owner/name in other letters is this one.
func TestStartTheirsOfAnotherRepositoryIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	if _, _, err := f.sync.StartTheirsOf(ctx, pubUser, "", 2, "attacker/evil", nil); !errors.Is(err, ErrRepoMismatch) {
		t.Fatalf("other repository = %v", err)
	}
	if f.reads.count() != 0 || f.rgit.fetched() != 0 {
		t.Errorf("read %d, fetched %d", f.reads.count(), f.rgit.fetched())
	}
	c, _, err := f.sync.StartTheirsOf(ctx, pubUser, "", 2, "OCTO/hello", nil)
	if err != nil || c.Role != review.RoleTheirs {
		t.Fatalf("same repository = %+v, %v", c, err)
	}
	// The head the change reads is kept apart from refs/yugao/pr/2/head, which a later
	// fetch moves before the change does.
	if !f.rgit.kept(2, c.HeadOID) {
		t.Error("the change's head is not kept")
	}
}

// The MCP server starts another person's pull request of the registered repository,
// counted with its syncs; a confirmation is the user's only, and the CLI (no sync) cannot
// start.
func TestMCPStartsTheirsAndTheCLIDoesNot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := readyForMCP(t)
	f.reg.set("octo/hello")
	m := f.mcp(fakeLinks{})
	c, _, err := m.StartTheirs(ctx, syncMCP, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Role != review.RoleTheirs || c.HeadOID != f.head || c.CreatedBy != syncMCP {
		t.Errorf("change = %+v", c)
	}
	if f.agents.taken() != 1 {
		t.Errorf("the agents' count = %d, want 1", f.agents.taken())
	}
	if _, _, err := m.StartTheirs(ctx, syncMCP, "", 2, &TheirsConfirm{}); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent's confirmation = %v", err)
	}
	if _, _, err := f.sync.StartTheirs(ctx, pubAgent, "", 3, nil); err == nil {
		t.Error("the CLI started a pull request")
	}
	if f.wrote() != 0 {
		t.Errorf("%d writes reached GitHub", f.wrote())
	}
}

// ---- the registration (#50) ----

// refused checks the MCP server's start of #2 is refused with want, before GitHub is read
// and with nothing fetched.
func (f *othersFix) refused(t *testing.T, m *Sync, want error) {
	t.Helper()
	n, fetched, before := f.reads.count(), f.rgit.fetched(), f.rgit.head(2)
	_, _, err := m.StartTheirs(context.Background(), syncMCP, "", 2, nil)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if got := f.reads.count(); got != n {
		t.Errorf("GitHub was read %d more times", got-n)
	}
	if f.rgit.fetched() != fetched || f.rgit.head(2) != before {
		t.Error("fetched")
	}
	if f.agents.taken() != 0 {
		t.Errorf("a refused start was counted (%d)", f.agents.taken())
	}
}

func TestMCPTheirsNeedsTheRegistration(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	f.refused(t, f.mcp(fakeLinks{}), ErrTheirsUnregistered)
	// No registry at all (a server assembled without one).
	bare := NewSync(testStore{f.st}, f.rgit, f.clock, f.reads, fakeLinks{}).WithAgentCounter(f.agents).
		WithTheirs(f.rgit, f.reads, fakeLinks{}, f.lock)
	f.refused(t, bare, ErrTheirsUnregistered)
}

func TestMCPTheirsRegisteredStarts(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	f.reg.set("OCTO/hello")
	c, _, err := f.mcp(fakeLinks{}).StartTheirs(context.Background(), syncMCP, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadOID != f.head {
		t.Errorf("head = %s, want %s", c.HeadOID, f.head)
	}
	if got := f.reads.asked; len(got) == 0 || got[len(got)-1] != "octo/hello" {
		t.Errorf("read of %v", got)
	}
}

func TestAttackMCPTheirsRepoMetaRewritten(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	f.reg.set("octo/hello")
	if err := f.exec(t, `UPDATE repo_meta SET owner = 'attacker', name = 'evil'`); err != nil {
		t.Fatal(err)
	}
	f.refused(t, f.mcp(fakeLinks{}), ErrTheirsRepoMismatch)
}

func TestAttackMCPTheirsRemoteRewritten(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	f.reg.set("octo/hello")
	// No repo_meta: the owner/name comes from .git/config.
	if err := f.exec(t, `DELETE FROM repo_meta`); err != nil {
		t.Fatal(err)
	}
	f.git.mu.Lock()
	f.git.owner, f.git.name = "attacker", "evil"
	f.git.mu.Unlock()
	f.refused(t, f.mcp(fakeLinks{}), ErrTheirsRepoMismatch)
}

// The registration names another repository than the store's: refused before GitHub.
func TestAttackMCPTheirsRegistrationDiffersFromStore(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	f.reg.set("other/hello")
	f.refused(t, f.mcp(fakeLinks{}), ErrTheirsRepoMismatch)
}

// A registered name with a longer/shorter owner, or a prefix of the right one, is not it.
func TestAttackMCPTheirsRegistrationNotAPrefixMatch(t *testing.T) {
	t.Parallel()
	for _, gh := range []string{"octo/hell", "oct/hello", "octo/hello2", "xocto/hello"} {
		t.Run(gh, func(t *testing.T) {
			t.Parallel()
			f := readyForMCP(t)
			f.reg.set(gh)
			f.refused(t, f.mcp(fakeLinks{}), ErrTheirsRepoMismatch)
		})
	}
}

// The registration is read at every start: one taken away while the server runs stops it,
// one changed to another repository stops it, and the right one again starts it.
func TestAttackMCPTheirsRegistrationChangesWhileRunning(t *testing.T) {
	t.Parallel()
	f := readyForMCP(t)
	m := f.mcp(fakeLinks{})
	f.refused(t, m, ErrTheirsUnregistered)
	f.reg.set("attacker/evil")
	f.refused(t, m, ErrTheirsRepoMismatch)
	f.reg.set("octo/hello")
	if _, _, err := m.StartTheirs(context.Background(), syncMCP, "", 2, nil); err != nil {
		t.Fatalf("registered again: %v", err)
	}
}

// The user's TUI start is unchanged: no registration needed.
func TestAttackUserStartNeedsNoRegistration(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); err != nil {
		t.Fatal(err)
	}
}

// The other paths that choose the owner/name are guarded by the link's signature, which
// holds owner/name: with repo_meta rewritten (or removed and .git/config rewritten) after
// a theirs change exists, the MCP server's sync, the TUI's fetch and the fast-forward's
// LinkedPR all refuse, and GitHub is not read.
func TestAttackRewrittenRepoMetaStopsEveryOtherPath(t *testing.T) {
	t.Parallel()
	for name, rewrite := range map[string]func(t *testing.T, f *othersFix){
		"repo_meta": func(t *testing.T, f *othersFix) {
			if err := f.exec(t, `UPDATE repo_meta SET owner = 'attacker', name = 'evil'`); err != nil {
				t.Fatal(err)
			}
		},
		"repo_meta owner only": func(t *testing.T, f *othersFix) {
			if err := f.exec(t, `UPDATE repo_meta SET owner = 'attacker'`); err != nil {
				t.Fatal(err)
			}
		},
		"repo_meta removed, remote rewritten": func(t *testing.T, f *othersFix) {
			if err := f.exec(t, `DELETE FROM repo_meta`); err != nil {
				t.Skipf("the store refused: %v", err)
			}
			f.git.mu.Lock()
			f.git.owner, f.git.name = "attacker", "evil"
			f.git.mu.Unlock()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newOthersFix(t)
			f.reg.set("octo/hello")
			c := f.startC(t)
			rewrite(t, f)
			n := f.reads.count()
			if _, err := f.mcp(fakeLinks{}).SyncPR(ctx, syncMCP, string(c.ID), SyncOptions{Force: true}); err == nil {
				t.Error("SyncPR worked after repo_meta was rewritten")
			}
			if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil); err == nil {
				t.Error("FetchTheirs worked after repo_meta was rewritten")
			}
			if _, err := f.sync.LinkedPR(ctx, c.ID); err == nil {
				t.Error("LinkedPR gave a pull request after repo_meta was rewritten")
			}
			if got := f.reads.count(); got != n {
				t.Errorf("GitHub was read %d more times", got-n)
			}
		})
	}
}

// ---- the limit of open changes (#43 item 13) ----

// One under review.MaxOpenTheirs open changes: the next one still starts.
func TestTheirsLimitOneUnder(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	fillTheirs(t, f.db(t), 0, review.MaxOpenTheirs-1)
	c, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil)
	if err != nil {
		t.Fatalf("start at %d open: %v", review.MaxOpenTheirs-1, err)
	}
	if c.PRNumber != 2 {
		t.Errorf("change = %+v", c)
	}
}

// review.MaxOpenTheirs open changes: refused before GitHub is read.
func TestTheirsLimitReached(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	fillTheirs(t, f.db(t), 0, review.MaxOpenTheirs)
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("err = %v", err)
	}
	if f.reads.count() != 0 || f.rgit.fetched() != 0 {
		t.Errorf("read %d, fetched %d past the limit", f.reads.count(), f.rgit.fetched())
	}
}

// Another process fills the store up to review.MaxOpenTheirs while this one reads GitHub:
// the count is taken again where the change is written, and the start is refused there.
func TestTheirsLimitReachedWhileFetching(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	db := f.db(t)
	fillTheirs(t, db, 0, review.MaxOpenTheirs-1)
	filled := false
	f.reads.before = func() {
		if !filled {
			filled = true
			fillTheirs(t, db, review.MaxOpenTheirs-1, 1)
		}
	}
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("err = %v (filled while reading GitHub: %v)", err, filled)
	}
	if !filled {
		t.Fatal("GitHub was not read: the store was not filled in between")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM changes WHERE role = 'theirs' AND pr_number = 2`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a change of #2 was written past the limit (%d)", n)
	}
	f.lockFree(t, "after a start refused past the limit")
}
