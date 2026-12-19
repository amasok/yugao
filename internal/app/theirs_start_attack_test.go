package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on the review of another person's pull request on the ports' fakes
// (design-theirs.md 5 章): bad numbers, a rewritten store, a rewritten ref, a force push,
// the limits, and what an agent may not do. What ghsync checks of GitHub's answer and what
// git does of a fetch are attacked in wire.

func TestAttackTheirsBadNumbers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	for _, n := range []int{0, -1, -2, review.MaxPRNumber + 1, 1 << 40} {
		if _, _, err := f.sync.StartTheirs(ctx, pubUser, "", n, nil); err == nil {
			t.Errorf("StartTheirs(%d) was taken", n)
		}
	}
	for _, ref := range []string{"pr:02", "pr:+2", "pr: 2", "pr:2 ", "pr:0x2", "pr:2\n", "pr:", "pr:-2", "pr:2.0", "pr:99999999999999999999", "pr:١"} {
		if _, err := f.query.Detail(ctx, pubAgent, ref); err == nil {
			t.Errorf("pr ref %q named a change", ref)
		}
	}
	if d, err := f.query.Detail(ctx, pubAgent, "pr:2"); err != nil || d.ID != string(c.ID) {
		t.Errorf("pr:2 = %v, %v", d.ID, err)
	}
	if f.rgit.fetched() != 1 || f.reads.count() != 1 {
		t.Errorf("fetched %d, read %d: a bad number reached git or GitHub", f.rgit.fetched(), f.reads.count())
	}
}

// The role, the number and the signature of a theirs change rewritten in the store: nothing
// is fetched, synced or published for it.
func TestAttackTheirsRewrittenLink(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"role mine":       `UPDATE changes SET role = 'mine' WHERE id = ?`,
		"pr_number":       `UPDATE changes SET pr_number = 3 WHERE id = ?`,
		"sig empty":       `UPDATE changes SET pr_link_sig = '' WHERE id = ?`,
		"sig garbage":     `UPDATE changes SET pr_link_sig = 'v2:AAAA' WHERE id = ?`,
		"sig null":        `UPDATE changes SET pr_link_sig = NULL WHERE id = ?`,
		"node id":         `UPDATE changes SET pr_node_id = 'PR_other' WHERE id = ?`,
		"base_branch":     `UPDATE changes SET base_branch = 'other' WHERE id = ?`,
		"head_branch dot": `UPDATE changes SET head_branch = 'x' WHERE id = ?`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newOthersFix(t)
			c := f.startC(t)
			next := f.push(addedFile("b.go", 2))
			if err := f.exec(t, q, c.ID); err != nil {
				t.Skipf("the store refused the edit: %v", err)
			}
			if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil); err == nil && name != "head_branch dot" {
				t.Error("FetchTheirs worked on a rewritten link")
			}
			if _, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true}); err == nil && name != "head_branch dot" {
				t.Error("SyncPR worked on a rewritten link")
			}
			if f.rgit.head(2) == next {
				t.Error("the new head was fetched for a rewritten link")
			}
			if f.wrote() != 0 {
				t.Errorf("%d writes reached GitHub", f.wrote())
			}
		})
	}
}

// pr_url is not signed: a rewritten one is never shown (the overview and the list show only
// the form github.com/<owner>/<name>/pull/<n> of this repository).
func TestAttackTheirsRewrittenPRURLIsNotShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	if err := f.exec(t, `UPDATE changes SET pr_url = 'https://evil.example/x/pull/2' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	d, err := f.query.Detail(ctx, pubAgent, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	list, err := f.query.Changes(ctx, pubAgent)
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprintf("%+v %+v", d, list); strings.Contains(s, "evil.example") {
		t.Errorf("a rewritten pr_url is shown: %+v", d.PR)
	}
}

// The MCP server starts a theirs change only with the key the TUI made: without it it
// refuses and records nothing, and with it it does not sync a change whose role was
// rewritten to one's own.
func TestAttackMCPNeedsTheKeyAndNeverSignsMine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	f.reg.set("octo/hello")
	if _, _, err := f.mcp(noTheirsKey{}).StartTheirs(ctx, syncMCP, "", 2, nil); !errors.Is(err, ErrNoTheirsKey) {
		t.Fatalf("without the key = %v", err)
	}
	if _, err := f.query.Detail(ctx, pubAgent, "pr:2"); err == nil {
		t.Error("a change was made without a key")
	}
	f.lockFree(t, "after a start refused for the key")
	m := f.mcp(fakeLinks{})
	c, _, err := m.StartTheirs(ctx, syncMCP, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.exec(t, `UPDATE changes SET role = 'mine' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SyncPR(ctx, syncMCP, string(c.ID), SyncOptions{Force: true}); err == nil {
		t.Error("the MCP server synced a change whose role was rewritten")
	}
}

// An agent's TheirsConfirm is refused in every entry, and F is the user's only.
func TestAttackAgentConfirmRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	f.reg.set("octo/hello")
	m := f.mcp(fakeLinks{})
	for _, s := range []struct {
		by   actor.Actor
		sync *Sync
	}{{syncMCP, m}, {pubAgent, f.sync}, {syncMCP, f.sync}} {
		if _, _, err := s.sync.StartTheirs(ctx, s.by, "", 2, &TheirsConfirm{}); err == nil {
			t.Errorf("%s: a confirmation was taken", s.by)
		}
	}
	for _, s := range []*Sync{m, f.sync} {
		if _, err := s.FetchTheirs(ctx, syncMCP, "pr:2", &TheirsConfirm{}); err == nil {
			t.Error("an agent fetched with F")
		}
	}
	if f.rgit.fetched() != 0 || f.rgit.anyRefs() || f.agents.taken() != 0 {
		t.Errorf("fetched %d, counted %d", f.rgit.fetched(), f.agents.taken())
	}
}

// A repository setting that needs the user's confirmation stops every unconfirmed path: the
// follow only warns (the head stays), the MCP server refuses; the user's F with the
// settings shown fetches, and one with other settings does not.
func TestAttackUnconfirmedSettingStopsAgentAndFollow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	f.rgit.setRuns(inRepoSetting)
	next := f.push(addedFile("b.go", 2))
	res, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Warnings, tNewPushFetch.In(i18n.Default())) {
		t.Errorf("warnings = %v", res.Warnings)
	}
	if f.rgit.head(2) == next {
		t.Error("fetched with an unconfirmed repository setting")
	}
	if cur, _ := f.query.Summary(ctx, pubUser, string(c.ID)); cur.HeadOID != first {
		t.Errorf("head moved to %s", cur.HeadOID)
	}
	shown, runs, err := f.sync.TheirsSettings(ctx)
	if err != nil || len(shown) != 1 || !strings.HasPrefix(shown[0], "core.sshcommand=") {
		t.Fatalf("settings = %q, %v", shown, err)
	}
	other := inRepoSetting
	other.Value = "touch elsewhere #"
	var stop *FetchStopError
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), &TheirsConfirm{Runs: []outbox.PushRun{other}}); !errors.As(err, &stop) ||
		stop.Reason != outbox.FFRunsChanged {
		t.Errorf("F with other settings = %v", err)
	}
	if f.rgit.head(2) == next {
		t.Error("fetched with settings the user did not see")
	}
	if _, err := f.sync.FetchTheirs(ctx, pubUser, string(c.ID), &TheirsConfirm{Runs: runs}); err != nil {
		t.Fatalf("F = %v", err)
	}
	if got := f.rgit.head(2); got != next {
		t.Errorf("after F: ref %s, want %s", got, next)
	}

	if err := f.review.Close(ctx, pubUser, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	f.reg.set("octo/hello")
	fetched := f.rgit.fetched()
	if _, _, err := f.mcp(fakeLinks{}).StartTheirs(ctx, syncMCP, "", 2, nil); !errors.As(err, &stop) || stop.Reason != outbox.FFNeedsConfirm {
		t.Errorf("the MCP server's start with an in-repository setting = %v", err)
	}
	if f.rgit.fetched() != fetched+1 || f.rgit.anyRefs() {
		t.Error("fetched for the agent")
	}
	if _, err := f.query.Detail(ctx, pubAgent, "pr:2"); err == nil {
		t.Error("a change was made for the agent")
	}
}

// A force push whose new head is not a descendant of the old: the head and the threads move
// by the two oids' difference, the old head is kept, and a lie in refs/yugao/pr is not
// believed.
func TestAttackTheirsForcePush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(c.ID), Body: "ここ", Path: "b.go", Side: "RIGHT",
		StartLine: 1, Line: 1}); err != nil {
		t.Fatal(err)
	}
	first := f.head
	// amend: the new head is a sibling of the old one.
	f.git.setBranch("amended", f.git.oid("main"))
	next := f.git.commit("amended", "Fix parser (amended)")
	f.hgit.setDiff(next, addedFile("b.go", 1))
	f.hub.edit(2, func(p *hubPR) { p.headOID = next })
	// A sandbox lies in the ref before the sync.
	f.rgit.lie(2, f.git.oid("main"), "")
	f.syncTheirs(t, string(c.ID))
	if cur, _ := f.query.Summary(ctx, pubUser, string(c.ID)); cur.HeadOID != next {
		t.Fatalf("head = %s, want %s", cur.HeadOID, next)
	}
	if got := f.rgit.head(2); got != next {
		t.Errorf("ref head = %s, want %s", got, next)
	}
	if !f.rgit.kept(2, first) {
		t.Error("the old head is not kept")
	}
	if d, err := f.query.Diff(ctx, string(c.ID), ""); err != nil || len(d.Files) != 1 {
		t.Errorf("diff = %+v, %v", d, err)
	}
}

// A force push to an unrelated history (no common ancestor with the base) is not trusted
// into a broken state: the head is the old one or the new one with a consistent diff.
func TestAttackTheirsUnrelatedHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	first := f.head
	next := f.git.commit("alien", "alien") // a root: no parent
	f.hgit.setDiff(next, addedFile("z.go", 1))
	f.hub.edit(2, func(p *hubPR) { p.headOID = next })
	res, err := f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	t.Logf("res warnings = %v, err = %v", res.Warnings, err)
	cur, err := f.query.Summary(ctx, pubUser, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if cur.HeadOID != first && cur.HeadOID != next {
		t.Fatalf("head = %s", cur.HeadOID)
	}
	if _, err := f.query.Diff(ctx, string(c.ID), ""); err != nil {
		t.Errorf("the change's diff is broken after an unrelated push: %v", err)
	}
	if f.wrote() != 0 {
		t.Errorf("%d writes reached GitHub", f.wrote())
	}
}

// The DB's head_oid is the truth: refs written over are not what the diff shows, and the
// next sync (no push) does not move the head.
func TestAttackTheirsRefLieNotBelieved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	c := f.startC(t)
	before, err := f.query.Diff(ctx, string(c.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	f.rgit.lie(2, f.git.oid("main"), f.head)
	f.syncTheirs(t, string(c.ID))
	if cur, _ := f.query.Summary(ctx, pubUser, string(c.ID)); cur.HeadOID != f.head {
		t.Errorf("head = %s", cur.HeadOID)
	}
	after, err := f.query.Diff(ctx, string(c.ID), "")
	if err != nil || len(after.Files) != len(before.Files) {
		t.Errorf("diff changed: %+v vs %+v, %v", before.Files, after.Files, err)
	}
	if f.rgit.fetched() != 1 {
		t.Errorf("fetched %d times with no push", f.rgit.fetched())
	}
}

// A pull request merged: the change closes and the refs go; X on a closed change whose pull
// request was started again leaves the new change's refs.
func TestAttackTheirsMergedAndCloseKeepsLiveRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	a := f.startC(t)
	if err := f.review.Close(ctx, pubUser, string(a.ID)); err != nil {
		t.Fatal(err)
	}
	if f.rgit.anyRefs() {
		t.Fatal("refs left after X")
	}
	b := f.startC(t)
	if b.ID == a.ID {
		t.Fatal("the closed change was reused")
	}
	// X again on the old, closed change: refused or not, the live change's refs stay.
	_ = f.review.Close(ctx, pubUser, string(a.ID))
	if got := f.rgit.head(2); got != f.head {
		t.Errorf("the live change's ref = %q", got)
	}
	f.hub.edit(2, func(p *hubPR) { p.state = "MERGED" })
	res, err := f.sync.SyncPR(ctx, pubUser, string(b.ID), SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.query.Summary(ctx, pubUser, string(b.ID)); got.State != "closed" || !res.Closed {
		t.Errorf("state = %s", got.State)
	}
	if f.rgit.anyRefs() {
		t.Error("refs left after the merge")
	}
}

// A start of a closed or merged PR is refused, nothing fetched.
func TestAttackStartClosedPR(t *testing.T) {
	t.Parallel()
	for _, st := range []string{"CLOSED", "MERGED"} {
		t.Run(st, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			f.hub.edit(2, func(p *hubPR) { p.state = st })
			if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, ErrPRClosed) {
				t.Errorf("started: %v", err)
			}
			if f.rgit.fetched() != 0 || f.rgit.anyRefs() {
				t.Error("fetched")
			}
		})
	}
}

// GitHub's head moved between the reading and the fetch: the start reads once more and
// fetches the new head; a head that moves again stops it, with nothing recorded.
func TestAttackTheirsHeadMovedWhileStarting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("once", func(t *testing.T) {
		t.Parallel()
		f := newOthersFix(t)
		moved := false
		f.rgit.onFetch = func(outbox.PRFetchRequest) error {
			if !moved {
				moved = true
				return &outbox.FFStop{Reason: outbox.FFRemoteMoved}
			}
			return nil
		}
		c, _, err := f.sync.StartTheirs(ctx, pubUser, "", 2, nil)
		if err != nil || c.HeadOID != f.head {
			t.Fatalf("start = %+v, %v", c, err)
		}
		if f.reads.count() < 2 || f.rgit.fetched() != 2 {
			t.Errorf("read %d, fetched %d: want it read again once", f.reads.count(), f.rgit.fetched())
		}
		f.lockFree(t, "after a start read again")
	})
	t.Run("again", func(t *testing.T) {
		t.Parallel()
		f := newOthersFix(t)
		// GitHub says a head the fetch never finds.
		f.hub.edit(2, func(p *hubPR) { p.headOID = strings.Repeat("a", 40) })
		_, _, err := f.sync.StartTheirs(ctx, pubUser, "", 2, nil)
		var stop *FetchStopError
		if !errors.As(err, &stop) || stop.Reason != outbox.FFRemoteMoved {
			t.Fatalf("err = %v", err)
		}
		if f.rgit.fetched() != 2 || f.rgit.anyRefs() {
			t.Errorf("fetched %d (want 2), refs written", f.rgit.fetched())
		}
		if _, err := f.query.Detail(ctx, pubAgent, "pr:2"); err == nil {
			t.Error("a change was made")
		}
		f.lockFree(t, "after a start stopped")
	})
}

// More than review.MaxOpenTheirs open changes of other people's PRs are refused.
func TestAttackTooManyOpenTheirs(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	fillTheirs(t, f.db(t), 0, review.MaxOpenTheirs)
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("err = %v", err)
	}
	if f.rgit.fetched() != 0 || f.rgit.anyRefs() {
		t.Error("fetched past the limit")
	}
}

// A write never reaches GitHub through any path of other people's pull requests.
func TestAttackNoMutationAnyPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	f.reg.set("octo/hello")
	m := f.mcp(fakeLinks{})
	c := f.startC(t)
	_, _, _ = m.StartTheirs(ctx, syncMCP, "", 2, nil)
	f.push(addedFile("b.go", 2))
	_, _ = f.sync.SyncPR(ctx, pubUser, string(c.ID), SyncOptions{Force: true})
	_, _ = m.SyncPR(ctx, syncMCP, string(c.ID), SyncOptions{Force: true})
	_, _ = f.sync.FetchTheirs(ctx, pubUser, string(c.ID), nil)
	_ = f.review.Close(ctx, pubUser, string(c.ID))
	if f.wrote() != 0 {
		t.Errorf("%d writes reached GitHub: %v", f.wrote(), f.hub.writesOf())
	}
}
