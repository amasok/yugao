package wire

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Linking a change to the user's own pull request without asking, through the real store,
// git and the fake GitHub (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 6 章). Each
// condition alone is tested in internal/domain/review.

// autoLinks is how many rows auto_links has.
func (f *pubFixture) autoLinks(t *testing.T) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM auto_links`)
}

// auto looks at f's change now, as ctrl+r does.
func (f *pubFixture) auto(t *testing.T) app.AutoLinkResult {
	t.Helper()
	res, err := f.s.Sync.AutoLink(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// notAuto checks that nothing is linked without asking, and that only want is told.
func (f *pubFixture) notAuto(t *testing.T, want ...review.AutoLinkMiss) {
	t.Helper()
	res := f.auto(t)
	if res.Linked || !slices.Equal(res.Misses, want) {
		t.Errorf("AutoLink = %+v, want the misses %v", res, want)
	}
	if c := f.changeState(t); c.State != review.StateOpen || c.PRNumber != 0 {
		t.Errorf("change = %+v", c)
	}
	noMutation(t, f.fake)
}

// A pull request opened in the browser is linked by opening the change, the overview says
// so, and GitHub is only read. Taken off, it is linked by nothing but the user's choice.
func TestAutoLinkThenUnlink(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	res, err := f.s.Sync.AutoLink(ctx, user, f.change, false)
	if err != nil || !res.Linked || res.Number != 3 || res.SyncErr != nil {
		t.Fatalf("AutoLink = %+v %v", res, err)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil || ov.State != "published" || ov.PRNumber != 3 || ov.GH == nil || ov.GH.LinkUnverified ||
		ov.AutoLinked == nil || ov.AutoLinked.Number != 3 || ov.AutoLinked.Title != "Own PR" || ov.AutoLinked.Sent {
		t.Fatalf("overview = %+v %v", ov.BoardItem, err)
	}
	if res := f.auto(t); res.Linked || res.Found() {
		t.Errorf("a change linked already: %+v", res)
	}
	noMutation(t, f.fake)

	scr, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change)
	if err != nil || scr.Number != 3 || scr.HeadOID != f.repo.OID("feat/x") || scr.Blocked != nil || scr.Discards.Any() {
		t.Fatalf("AutoLinkedPR = %+v %v", scr, err)
	}
	if err := f.s.Sync.UnlinkPR(ctx, user, scr); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Sync.UnlinkPR(ctx, user, scr); err == nil {
		t.Error("taken off twice")
	}
	f.notAuto(t, review.MissUndone)
	// Not by an agent's proposal either, nor by a change made anew.
	if _, err := f.propose(t, 3); err != nil {
		t.Fatal(err)
	}
	f.notAuto(t, review.MissUndone)
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	c, err := f.s.Review.StartReview(ctx, user, app.StartInput{Head: "feat/x", Base: "main", Title: "Anew"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	f.notAuto(t, review.MissUndone)
	var miss *app.AutoLinkMissError
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 3, Head: "feat/x", Base: "main", Auto: true}); !errors.As(err, &miss) ||
		!slices.Equal(miss.Misses, []review.AutoLinkMiss{review.MissUndone}) {
		t.Errorf("StartMine without asking: %v", err)
	}
	if c, err = f.s.Review.StartReview(ctx, user, app.StartInput{Head: "feat/x", Base: "main", Title: "Anew"}); err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	// The user's choice links it, and it is no longer one made without asking.
	ch, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil || len(ch.Choices) != 1 || !ch.Choices[0].Undone || ch.Choices[0].Blocked != "" {
		t.Fatalf("FindLink = %+v %v", ch, err)
	}
	if _, err := f.s.Sync.LinkPR(ctx, user, ch.Choices[0].Candidate); err != nil {
		t.Fatal(err)
	}
	if ov, err := f.s.Query.Overview(ctx, user, f.change); err != nil || ov.PRNumber != 3 || ov.AutoLinked != nil || f.autoLinks(t) != 0 {
		t.Errorf("chosen: %+v %v", ov.BoardItem, err)
	}
	noMutation(t, f.fake)
}

// With [agent] auto_request on, the comments a pull request had when it was linked without
// asking are not handed to an agent, at the link's sync nor later; one written since is.
func TestAutoLinkAutoRequest(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	writeAutoRequest(t, "reply")
	said := func(line int, at time.Time) fakegithub.Thread {
		return fakegithub.Thread{Path: "a.go", Line: line,
			Comments: []fakegithub.Comment{{Author: "rev", Association: "MEMBER", Body: "直して", CreatedAt: at}}}
	}
	f.own(t, 3, "feat/x", "main", func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{said(2, time.Now().Add(-time.Hour))}
	})
	if res := f.auto(t); !res.Linked || res.SyncErr != nil || res.Sync.NewThreads != 1 {
		t.Fatalf("AutoLink = %+v", res)
	}
	f.sync(t)
	if rs := autoAsked(t, f, f.s); len(rs) != 0 {
		t.Errorf("asked of what was there: %+v", rs)
	}
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.Threads = append(r.Threads, said(1, time.Now().Add(time.Hour))) })
	f.sync(t)
	if rs := autoAsked(t, f, f.s); len(rs) != 1 || len(rs[0].Threads) != 1 {
		t.Errorf("asked of the new one: %+v", rs)
	}
}

// The screen of what is sent has the title GitHub gives when it opens.
func TestAutoLinkSendTitle(t *testing.T) {
	t.Parallel()
	f, _ := autoReviewed(t)
	f.exec(t, `UPDATE pr_snapshots SET title = 'another title'`)
	if pv := f.prepareRespond(t); pv.Title != "Own PR" {
		t.Errorf("title = %q", pv.Title)
	}
}

// Starting from the list of one's own pull requests links at once when all is well.
func TestAutoLinkStartMine(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 4, "feat/y", "main", nil)
	in := app.StartMineInput{Number: 4, Head: "feat/y", Base: "main", Auto: true}
	c, _, err := f.s.Sync.StartMine(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	ov, err := f.s.Query.Overview(ctx, user, string(c.ID))
	if err != nil || ov.PRNumber != 4 || ov.AutoLinked == nil {
		t.Errorf("overview = %+v %v", ov.BoardItem, err)
	}
	noMutation(t, f.fake)
}

// What GitHub says, or the store holds, that is not the user's pull request of this head
// links nothing.
func TestAttackAutoLinkRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit func(t *testing.T, f *pubFixture)
		want []review.AutoLinkMiss
	}{
		"another person's": {func(t *testing.T, f *pubFixture) {
			f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/x", Base: "main", AuthorID: "U_eve", AuthorLogin: "eve"})
			f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID, r.HeadRepo = f.repo.OID("feat/x"), "octo/hello" })
		}, []review.AutoLinkMiss{review.MissNotYours}},
		"a fork's of the same name": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", func(r *fakegithub.ReviewData) { r.HeadRepo = "eve/hello" })
		}, nil},
		"closed": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", nil)
			f.pulls.SetState(3, "CLOSED")
		}, nil},
		"another base": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", func(r *fakegithub.ReviewData) { r.BaseRef = "dev" })
		}, []review.AutoLinkMiss{review.MissBase}},
		"another commit": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("main") })
		}, []review.AutoLinkMiss{review.MissCommit}},
		"two of one head": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", nil)
			f.own(t, 5, "feat/x", "main", func(r *fakegithub.ReviewData) { r.BaseRef = "dev" })
		}, []review.AutoLinkMiss{review.MissMany}},
		"more than a page": {func(t *testing.T, f *pubFixture) {
			for n := 3; n < 24; n++ {
				f.own(t, n, "feat/x", "main", nil)
			}
		}, []review.AutoLinkMiss{review.MissMany, review.MissUnread}},
		"another change's proposal": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", nil)
			f.own(t, 4, "feat/y", "main", nil)
			if _, err := f.propose(t, 4); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE link_proposals SET pr_number = 3, pr_node_id = (SELECT 'PR_3')`)
		}, []review.AutoLinkMiss{review.MissProposedElsewhere}},
		"a proposal of another": {func(t *testing.T, f *pubFixture) {
			f.own(t, 3, "feat/x", "main", nil)
			if _, err := f.propose(t, 3); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE link_proposals SET pr_number = 4`)
		}, []review.AutoLinkMiss{review.MissProposal}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			tc.edit(t, f)
			f.notAuto(t, tc.want...)
			if n := f.autoLinks(t); n != 0 {
				t.Errorf("auto_links has %d rows", n)
			}
		})
	}
}

// The repository read is the registered one: a rewritten repo_meta, and a repository not
// registered, ask GitHub nothing.
func TestAttackAutoLinkRepoRewritten(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	quiet := func(what string) {
		t.Helper()
		n := len(f.fake.Queries())
		if res := f.auto(t); res.Linked || res.Found() {
			t.Errorf("%s: %+v", what, res)
		}
		if got := f.fake.Queries()[n:]; len(got) != 0 {
			t.Errorf("%s: asked %+v", what, got)
		}
	}
	quiet("not registered")
	f.register(t, "octo/hello")
	f.exec(t, `UPDATE repo_meta SET owner = 'eve', name = 'trap'`)
	quiet("repo_meta rewritten")
	if n := f.autoLinks(t); n != 0 {
		t.Errorf("auto_links has %d rows", n)
	}
}

// What changes after GitHub was read and before the write links nothing.
func TestAttackAutoLinkChangedBeforeWrite(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(t *testing.T, f *pubFixture)
		want   []review.AutoLinkMiss
	}{
		"a commit here": {func(t *testing.T, f *pubFixture) {
			f.repo.Switch("feat/x")
			f.repo.Write("a.go", "later\n")
			f.repo.Commit("later")
		}, []review.AutoLinkMiss{review.MissCommit}},
		"the change's base": {func(t *testing.T, f *pubFixture) {
			f.exec(t, `UPDATE changes SET base_branch = 'dev'`)
		}, []review.AutoLinkMiss{review.MissBase}},
		"repo_meta": {func(t *testing.T, f *pubFixture) {
			f.exec(t, `UPDATE repo_meta SET name = 'trap'`)
		}, []review.AutoLinkMiss{review.MissRepo}},
		"the change closed": {func(t *testing.T, f *pubFixture) {
			f.exec(t, `UPDATE changes SET state = 'closed'`)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			f.own(t, 3, "feat/x", "main", nil)
			var once sync.Once
			f.s.Sync.WithBeforeApplyForTests(func() { once.Do(func() { tc.change(t, f) }) })
			res := f.auto(t)
			if res.Linked || !slices.Equal(res.Misses, tc.want) {
				t.Errorf("AutoLink = %+v, want %v", res, tc.want)
			}
			if n := f.count(t, `SELECT count(*) FROM changes WHERE pr_number IS NOT NULL OR pr_link_sig IS NOT NULL`); n != 0 || f.autoLinks(t) != 0 {
				t.Errorf("%d linked", n)
			}
		})
	}
}

// GitHub's head is read again just before the link: one pushed meanwhile is not it.
func TestAttackAutoLinkHeadMovedOnGitHub(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	s, ht := f.hooked(t, func() {
		f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
	})
	ht.op, ht.armed = "OpenPullsOfHead", true
	res, err := s.Sync.AutoLink(ctx, user, f.change, true)
	if err != nil || res.Linked || !slices.Equal(res.Misses, []review.AutoLinkMiss{review.MissCommit}) {
		t.Errorf("AutoLink = %+v %v", res, err)
	}
	if ht.armed {
		t.Error("the list was not read")
	}
}

// Only the TUI links without asking and takes off, and the MCP server cannot sign.
func TestAttackAutoLinkActors(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	for _, by := range []actor.Actor{actor.UserWeb, actor.AgentCLI, mcp} {
		if _, err := f.s.Sync.AutoLink(ctx, by, f.change, true); err == nil {
			t.Errorf("%s linked", by)
		}
		if _, err := f.s.Sync.AutoLinkedPR(ctx, by, f.change); err == nil {
			t.Errorf("%s read the link", by)
		}
		if err := f.s.Sync.UnlinkPR(ctx, by, app.LinkedPRScreen{ChangeID: review.ChangeID(f.change), Number: 3}); err == nil {
			t.Errorf("%s took it off", by)
		}
	}
	if _, err := f.openMCP(t).Sync.AutoLink(ctx, user, f.change, true); !errors.Is(err, app.ErrNoSigner) {
		t.Errorf("the MCP server's: %v", err)
	}
	f.notAutoYet(t)
}

func (f *pubFixture) notAutoYet(t *testing.T) {
	t.Helper()
	if c := f.changeState(t); c.State != review.StateOpen || f.autoLinks(t) != 0 {
		t.Errorf("linked: %+v", c)
	}
}

// Two processes that find it at the same time make one link.
func TestAutoLinkTwoProcesses(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	both := []*Services{f.s, f.open(t)}
	var ready, wg sync.WaitGroup
	ready.Add(len(both))
	linked := make([]bool, len(both))
	for i, s := range both {
		var once sync.Once
		s.Sync.WithBeforeApplyForTests(func() { once.Do(func() { ready.Done(); ready.Wait() }) })
		wg.Go(func() {
			res, err := s.Sync.AutoLink(ctx, user, f.change, true)
			if err != nil || res.Found() {
				t.Errorf("%d: %+v %v", i, res, err)
			}
			linked[i] = res.Linked
		})
	}
	wg.Wait()
	if linked[0] == linked[1] || f.autoLinks(t) != 1 || f.changeState(t).PRNumber != 3 {
		t.Errorf("linked %v, %d rows, %+v", linked, f.autoLinks(t), f.changeState(t))
	}
}
