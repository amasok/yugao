package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// Aligning a base with no one asked (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md
// 1・2・4・8 章).

// followable is alignable with the new base on GitHub too, and here as GitHub has it.
func followable(t *testing.T) *alignFix {
	t.Helper()
	f := alignable(t)
	f.remote.setBranch("release", f.git.oid("release"))
	f.git.setTracking("origin/release", f.git.oid("release"))
	return f
}

func (f *alignFix) follow(t *testing.T, ids ...string) []AutoFollowed {
	t.Helper()
	if len(ids) == 0 {
		ids = []string{f.id}
	}
	got, err := f.sync.AutoFollow(context.Background(), pubUser, ids)
	if err != nil {
		t.Fatalf("auto follow: %v", err)
	}
	return got
}

// refs are the local branches of the fake git: none may move.
func (f *alignFix) localRefs() string {
	f.git.mu.Lock()
	defer f.git.mu.Unlock()
	return fmt.Sprint(f.git.branches)
}

// unmoved checks that nothing was aligned since was.
func (f *alignFix) unmoved(t *testing.T, was string) {
	t.Helper()
	if got := f.stored(t); got != was {
		t.Errorf("stored = %q, was %q", got, was)
	}
	if n := f.countRows(t, `SELECT count(*) FROM auto_follows`); n != 0 {
		t.Errorf("%d records of what was not done", n)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != 0 {
		t.Errorf("%d operations thrown away", n)
	}
	if len(f.hub.writesOf()) != 0 {
		t.Errorf("GitHub got %s", f.hub.opsOf())
	}
}

// With no approval waiting the base is GitHub's, signed, with a record of it in the
// overview and on the screen to merge; no write reached GitHub and no branch moved.
func TestAutoFollowAligns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := followable(t)
	refs := f.localRefs()
	got := f.follow(t)
	if len(got) != 1 || !got[0].Aligned || got[0].Number != 1 || got[0].From != "main" || got[0].To != "release" || got[0].Err != nil || got[0].Approvals != 0 {
		t.Fatalf("followed = %+v", got)
	}
	if !strings.HasPrefix(f.stored(t), "release ") || f.baseMoved(t, f.id) != nil {
		t.Errorf("stored = %q", f.stored(t))
	}
	if len(f.hub.writesOf()) != 0 || f.localRefs() != refs || len(f.hgit.bases) != 0 {
		t.Errorf("GitHub got %s; the branches %s, were %s; fetched %v", f.hub.opsOf(), f.localRefs(), refs, f.hgit.bases)
	}
	if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 0 {
		t.Errorf("%d web approvals", n)
	}
	// The link signed again is good: the next sync goes through with nothing moved.
	if res := f.syncPR(t); res.BaseMoved != nil || res.PR == nil {
		t.Errorf("the next sync = %+v", res)
	}
	if got := f.follow(t); len(got) != 0 {
		t.Errorf("again = %+v", got)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.id)
	if err != nil || len(ov.Followed) != 1 || ov.Followed[0].From != "main" || ov.Followed[0].To != "release" || ov.Followed[0].Kind != string(review.FollowBase) {
		t.Errorf("overview = %+v, %v", ov.Followed, err)
	}
	if ov, err := f.query.Overview(ctx, pubAgent, f.id); err != nil || ov.Followed != nil {
		t.Errorf("an agent's overview = %+v, %v", ov.Followed, err)
	}
	fo, err := baseFollowed(ctx, testStore{f.st}, review.ChangeID(f.id), "release")
	if err != nil || fo == nil || fo.From != "main" {
		t.Errorf("for the merge = %+v, %v", fo, err)
	}
	if fo, err := baseFollowed(ctx, testStore{f.st}, review.ChangeID(f.id), "main"); err != nil || fo != nil {
		t.Errorf("of another base = %+v, %v", fo, err)
	}
}

// An approval waiting is not thrown away: it is told how many, once, and b still asks.
func TestAutoFollowKeepsApprovals(t *testing.T) {
	t.Parallel()
	f := followable(t)
	f.approveRespondOnMain(t)
	f.wired(t)
	was := f.stored(t)
	got := f.follow(t)
	if len(got) != 1 || got[0].Aligned || got[0].Approvals != 1 || got[0].Err != nil {
		t.Fatalf("followed = %+v", got)
	}
	f.unmoved(t, was)
	if got := f.follow(t); len(got) != 0 {
		t.Errorf("told again: %+v", got)
	}
	pv := f.prepare(t) // (another process)
	if len(pv.DroppedIDs) != 1 {
		t.Errorf("b = %+v", pv)
	}
}

// An approval made after GitHub was read, before the transaction: not aligned.
func TestAutoFollowApprovedMeanwhile(t *testing.T) {
	t.Parallel()
	f := followable(t)
	f.approveRespondOnMain(t)
	f.exec(t, `UPDATE outbox SET state = 'discarded' WHERE state = 'pending'`)
	was := f.stored(t)
	f.hooked(t, nil, func() { f.exec(t, `UPDATE outbox SET state = 'pending' WHERE state = 'discarded'`) })
	got := f.follow(t)
	if len(got) != 1 || got[0].Aligned || got[0].Approvals != 1 {
		t.Fatalf("followed = %+v", got)
	}
	f.unmoved(t, was)
}

// The same in the transaction itself, after the last reading of the store.
func TestAutoFollowApprovedInTheTransaction(t *testing.T) {
	t.Parallel()
	f := followable(t)
	st := &trialStore{Store: testStore{f.st}, change: review.ChangeID(f.id), late: true}
	st.moved = movedRows{op: &outbox.Op{ID: "op_other", ApprovalID: "ap_other", ApprovalKind: outbox.ApprovalRespond, State: outbox.Pending}}
	f.sync.store = st
	_, err := f.sync.alignWithNoOne(context.Background(), pubUser, review.ChangeID(f.id), "release")
	var drops *alignApprovalsError
	if !errors.As(err, &drops) || drops.n != 1 {
		t.Errorf("err = %v", err)
	}
}

// What cannot be checked is not signed: told once, and tried again each time.
func TestAutoFollowSignsNothingUnchecked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prep func(f *alignFix)
		want error
		tell bool
	}{
		"the signature broken": {func(f *alignFix) { f.exec(t, `UPDATE changes SET pr_link_sig = 'v1:00'`) }, ErrAlignUnverified, true},
		"another repository":   {func(f *alignFix) { f.reg.set("octo/other") }, ErrAlignUnregistered, true},
		"not registered":       {func(f *alignFix) { f.reg.set("") }, ErrAlignUnregistered, true},
		"another pull request": {func(f *alignFix) {
			f.hooked(t, func(r *review.LinkRead) { r.NodeID = "PR_other" }, nil)
		}, ErrAlignOtherPR, true},
		"a base of no form": {func(f *alignFix) {
			f.hooked(t, func(r *review.LinkRead) { r.BaseBranch = "-x" }, nil)
		}, ErrAlignBadBase, true},
		"closed": {func(f *alignFix) { f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed }) }, nil, false},
		"GitHub's base read as before": {func(f *alignFix) {
			f.hooked(t, func(r *review.LinkRead) { r.BaseBranch = "main" }, nil)
		}, nil, false},
		"an operation failed": {func(f *alignFix) {
			f.approveRespondOnMain(t)
			f.exec(t, `UPDATE outbox SET state = 'failed' WHERE state = 'pending'`)
			f.wired(t)
		}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			tc.prep(f)
			was := f.stored(t)
			got := f.follow(t)
			if tc.tell != (len(got) == 1) || tc.tell && !errors.Is(got[0].Err, tc.want) {
				t.Errorf("followed = %+v, want %v", got, tc.want)
			}
			f.unmoved(t, was)
			if got := f.follow(t); len(got) != 0 {
				t.Errorf("told again: %+v", got)
			}
		})
	}
}

// A stop is told again once why, or what GitHub has, is another.
func TestAutoFollowTellsAnotherStop(t *testing.T) {
	t.Parallel()
	f := followable(t)
	f.reg.set("octo/other")
	if got := f.follow(t); len(got) != 1 {
		t.Fatalf("followed = %+v", got)
	}
	f.reg.set("")
	if got := f.follow(t); len(got) != 1 {
		t.Errorf("another reason = %+v", got)
	}
	f.reg.set("octo/hello")
	if got := f.follow(t); len(got) != 1 || !got[0].Aligned {
		t.Errorf("mended = %+v", got)
	}
}

// Only the TUI's user, and only with the key that signs.
func TestAutoFollowIsTheTUIs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := followable(t)
	was := f.stored(t)
	for _, by := range []actor.Actor{actor.UserWeb, actor.UserChrome, pubAgent, pubMCP, actor.AgentCLI} {
		if _, err := f.sync.AutoFollow(ctx, by, []string{f.id}); err == nil {
			t.Errorf("%s may", by)
		}
	}
	links := fakeLinks{}
	if _, err := NewSync(testStore{f.st}, f.hgit, f.clock, hubReader{h: f.hub}, links).AutoFollow(ctx, pubUser, []string{f.id}); !errors.Is(err, ErrNoSigner) {
		t.Errorf("with no signer: %v", err)
	}
	f.unmoved(t, was)
}

// The new base is fetched when it is not here as GitHub has it, and GitHub is read again
// after it; what the fetch is asked for is the linked repository's.
func TestAutoFollowFetchesTheBase(t *testing.T) {
	t.Parallel()
	f := alignable(t)
	old := f.git.oid("main")
	tip := f.git.commit("release", "merged below")
	f.git.setBranch("release", old) // the user's own branch of the name is behind
	f.git.setTracking("origin/release", old)
	f.remote.setBranch("release", tip)
	refs := f.localRefs()
	reads := 0
	f.hooked(t, nil, func() { reads++ })
	got := f.follow(t)
	if len(got) != 1 || !got[0].Aligned {
		t.Fatalf("followed = %+v", got)
	}
	want := outbox.BaseFetchRequest{Remote: "origin", Branch: "release", OID: tip}
	if len(f.hgit.bases) != 1 || reads != 2 || f.localRefs() != refs {
		t.Fatalf("fetched %+v, read %d times, branches %s (were %s)", f.hgit.bases, reads, f.localRefs(), refs)
	}
	b := f.hgit.bases[0]
	if b.Remote != want.Remote || b.Branch != want.Branch || b.OID != want.OID || !strings.Contains(b.URL, "octo/hello") || len(b.Allowed) == 0 {
		t.Errorf("asked %+v", b)
	}
	if unlock, err := f.lock.LockSend(context.Background()); err != nil {
		t.Errorf("the send lock is still held: %v", err)
	} else {
		unlock()
	}
}

// A base that cannot be brought up to GitHub's: not aligned, and why, or silent when it may
// pass by itself.
func TestAutoFollowBaseNotFetched(t *testing.T) {
	t.Parallel()
	other := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		prep func(f *alignFix)
		tell bool
	}{
		"a setting of the repository's": {func(f *alignFix) { f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFSettings} }, true},
		"needs the user":                {func(f *alignFix) { f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFNeedsConfirm} }, true},
		"diverged":                      {func(f *alignFix) { f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFDiverged} }, true},
		"no push URL of it":             {func(f *alignFix) { f.git.setPushURL("", errors.New("another repository")) }, true},
		"the user's own branches":       {func(f *alignFix) { f.git.localBase = true }, true},
		"whose branches not told":       {func(f *alignFix) { f.git.localBaseErr = errors.New("git config failed") }, false},
		"no head of the base read":      {func(f *alignFix) { f.hooked(t, func(r *review.LinkRead) { r.BaseOID = "" }, nil) }, true},
		"no connection":                 {func(f *alignFix) { f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFFailed} }, false},
		"moved while fetched":           {func(f *alignFix) { f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFRemoteMoved} }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := followable(t)
			f.remote.setBranch("release", other)
			tc.prep(f)
			was := f.stored(t)
			got := f.follow(t)
			if tc.tell != (len(got) == 1) || tc.tell && !errors.Is(got[0].Err, ErrFollowNoBase) {
				t.Errorf("followed = %+v", got)
			}
			f.unmoved(t, was)
			if got := f.git.tracking["origin/release"]; got == other {
				t.Error("the tracking branch moved")
			}
		})
	}
	t.Run("another process sends", func(t *testing.T) {
		f := followable(t)
		f.remote.setBranch("release", other)
		unlock, err := f.lock.LockSend(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		was := f.stored(t)
		if got := f.follow(t); len(got) != 0 || len(f.hgit.bases) != 0 {
			t.Errorf("followed = %+v, fetched %v", got, f.hgit.bases)
		}
		f.unmoved(t, was)
	})
}

// A base that could not be fetched is not asked of GitHub again as it is, at every sync:
// only once the user fetched it (the remote-tracking ref is another), or asks for a sync.
func TestAutoFollowStopIsHeld(t *testing.T) {
	t.Parallel()
	for _, r := range []outbox.FFReason{outbox.FFDiverged, outbox.FFTooMany, outbox.FFNeedsConfirm, outbox.FFSettings} {
		t.Run(string(r), func(t *testing.T) {
			f := followable(t)
			reads := 0
			f.hooked(t, nil, func() { reads++ })
			tip := f.git.commit("release", "more")
			f.remote.setBranch("release", tip)
			f.hgit.baseStop = &outbox.FFStop{Reason: r}
			if got := f.follow(t); len(got) != 1 || !errors.Is(got[0].Err, ErrFollowNoBase) {
				t.Fatalf("followed = %+v", got)
			}
			asked := reads
			f.clock.add(24 * time.Hour)
			if got := f.follow(t); len(got) != 0 || len(f.hgit.bases) != 1 || reads != asked {
				t.Errorf("again = %+v: fetched %d times, read %d more", got, len(f.hgit.bases), reads-asked)
			}
			// A sync of its own does not have it tried, the user's does.
			for _, tc := range []struct {
				opt  SyncOptions
				want int
			}{{SyncOptions{Auto: true, Force: true}, 1}, {SyncOptions{Force: true}, 2}} {
				if _, err := f.sync.SyncPR(context.Background(), pubUser, f.id, tc.opt); err != nil {
					t.Fatal(err)
				}
				if got := f.follow(t); len(got) != 0 || len(f.hgit.bases) != tc.want {
					t.Errorf("after a sync %+v: %+v, fetched %d times", tc.opt, got, len(f.hgit.bases))
				}
			}
			f.git.setTracking("origin/release", tip) // git fetch
			if got := f.follow(t); len(got) != 1 || !got[0].Aligned || len(f.hgit.bases) != 2 {
				t.Errorf("after git fetch = %+v, fetched %d times", got, len(f.hgit.bases))
			}
		})
	}
}

// A fetch that fails waits longer each time, and is told when it goes on failing.
func TestAutoFollowFailuresWait(t *testing.T) {
	t.Parallel()
	f := followable(t)
	tip := f.git.commit("release", "more")
	f.remote.setBranch("release", tip)
	f.hgit.baseStop = &outbox.FFStop{Reason: outbox.FFFailed}
	for i, wait := range []time.Duration{4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour} {
		if got := f.follow(t); len(f.hgit.bases) != i+1 || (len(got) == 1) != (i == 2) {
			t.Fatalf("try %d: %+v, fetched %d times", i+1, got, len(f.hgit.bases))
		}
		f.clock.add(wait - time.Minute)
		if got := f.follow(t); len(got) != 0 || len(f.hgit.bases) != i+1 {
			t.Fatalf("too soon after try %d: %+v, fetched %d times", i+1, got, len(f.hgit.bases))
		}
		f.clock.add(2 * time.Minute)
	}
	f.hgit.baseStop = nil
	if got := f.follow(t); len(got) != 1 || !got[0].Aligned {
		t.Errorf("mended = %+v", got)
	}
}

// linked publishes a change of head on base as pull request n, whose base GitHub changed to
// newBase.
func (f *alignFix) linked(t *testing.T, n int, head, base, newBase string) string {
	t.Helper()
	ctx := context.Background()
	f.git.setBranch(head, f.git.oid(base))
	oid := f.git.commit(head, head)
	f.remote.setBranch(head, oid)
	c, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: head, Base: base, Title: head})
	if err != nil {
		t.Fatal(err)
	}
	f.hub.add(&hubPR{number: n, head: head, base: newBase})
	if err := f.st.Update(ctx, func(tx *store.Tx) error {
		c, err := tx.Change(c.ID)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		c.State, c.PRNumber, c.PRNodeID = review.StatePublished, n, f.hub.byNumber(n).id
		c.PRURL = fmt.Sprintf("https://github.com/octo/hello/pull/%d", n)
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		return tx.SetPRLinkSig(c.ID, mac(testLinkKey, review.LinkOf(c, m).Message()))
	}); err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}

// Three layers, the lowest first and each on its own: one that stops leaves the others to
// go on, and another process goes on with it afterwards.
func TestAutoFollowLayers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := followable(t)
	f.git.setTracking("origin/main", f.git.oid("main"))
	f.remote.setBranch("main", f.git.oid("main"))
	y := f.linked(t, 2, "feat/y", "feat/x", "main")
	z := f.linked(t, 3, "feat/z", "feat/y", "main")
	ids := []string{z, y, f.id}
	for _, id := range ids {
		if res, err := f.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true}); err != nil || res.BaseMoved == nil {
			t.Fatalf("sync of %s = %+v, %v", id, res, err)
		}
	}
	sig := f.query1(t, `SELECT pr_link_sig FROM changes WHERE id = ?`, y)
	f.exec(t, `UPDATE changes SET pr_link_sig = 'v1:00' WHERE id = ?`, y)
	got := f.follow(t, ids...)
	order := []string{}
	for _, g := range got {
		order = append(order, g.ChangeID)
	}
	if !slices.Equal(order, []string{f.id, y, z}) || !got[0].Aligned || !errors.Is(got[1].Err, ErrAlignUnverified) || !got[2].Aligned || !got[2].Mixed {
		t.Fatalf("followed = %+v", got)
	}
	f.exec(t, `UPDATE changes SET pr_link_sig = ? WHERE id = ?`, sig, y)
	f.wired(t)
	if got := f.follow(t, ids...); len(got) != 1 || got[0].ChangeID != y || !got[0].Aligned {
		t.Errorf("the next process = %+v", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM auto_follows`); n != 3 {
		t.Errorf("%d records", n)
	}
}

// After a stack's lower layer is merged GitHub first changes the base, and a few seconds
// later the head: read in between, the base is aligned with the head still the old one, and
// the next sync finds GitHub's new head.
func TestAutoFollowBetweenBaseAndHead(t *testing.T) {
	t.Parallel()
	f := followable(t)
	if got := f.follow(t); len(got) != 1 || !got[0].Aligned {
		t.Fatalf("followed = %+v", got)
	}
	was := f.stored(t)
	f.git.setBranch("rebased", f.git.oid("release"))
	head := f.git.commit("rebased", "stacked again by GitHub")
	f.hub.edit(1, func(p *hubPR) { p.headOID = head })
	res := f.syncPR(t)
	if res.BaseMoved != nil || res.PR == nil {
		t.Errorf("sync = %+v", res)
	}
	if got := f.query1(t, `SELECT head_oid FROM pr_snapshots WHERE change_id = ?`, f.id); got != head {
		t.Errorf("GitHub's head = %s, want %s", got, head)
	}
	if got := f.stored(t); got != was {
		t.Errorf("stored = %q, was %q (own commits are the user's to move)", got, was)
	}
	if got := f.follow(t); len(got) != 0 {
		t.Errorf("followed again: %+v", got)
	}
}

// Another person's: aligned as b does it, and the author's push made with it is followed
// then, as the base is the recorded one again.
func TestAutoFollowAnotherPersonsPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	f := &alignFix{sendFix: w.sendFix, reg: &regBox{}, id: id}
	f.reg.set("octo/hello")
	base0 := f.git.oid("main")
	f.git.setBranch("release", base0)
	f.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "release", base0 })
	head := w.push(addedFile("b.go", 2))
	f.wired(t)
	if res, err := f.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true}); err != nil || res.BaseMoved == nil {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	if got := f.follow(t); len(got) != 1 || !got[0].Aligned {
		t.Fatalf("followed = %+v", got)
	}
	ov, err := f.query.Overview(ctx, pubUser, id)
	if err != nil || ov.BaseMoved != nil || len(ov.Followed) != 1 {
		t.Errorf("overview = %+v, %v", ov.Followed, err)
	}
	if got := f.query1(t, `SELECT head_oid FROM changes WHERE id = ?`, id); got != head {
		t.Errorf("head = %s, want the author's %s", got, head)
	}
	if len(f.hub.writesOf()) != 0 {
		t.Errorf("GitHub got %s", f.hub.opsOf())
	}
}
