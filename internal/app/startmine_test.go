package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
)

// Starting from the viewer's own pull request (openspec/changes/archive/2026-12-10-cross-organize
// design-read.md 8 章, tasks.md 7.4) on the ports' fakes and the real store: reading it
// again with FindOpenPRs, starting on its base, and refusing on mismatches or changes since
// the confirmation. What ghsync leaves out of FindOpenPRs (forks, closed ones, answers not
// of their form) and the store wire makes for a repository with none are tested in wire.

// mine is a pull request of the viewer's, from head into base, as FindOpenPRs gives it.
func mine(n int, head, base, title string) review.OpenPR {
	return review.OpenPR{NodeID: "PR_" + strings.Repeat("n", n%3+1) + head, Number: n, Title: title, Head: head, Base: base,
		ByViewer: true, URL: review.PullURL(testOwner, testName, n)}
}

// branchY makes feat/y, a commit on main.
func (f *syncFix) branchY() {
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "y")
}

// offer makes pull request pr the only one FindOpenPRs finds, and readable.
func (f *syncFix) offer(pr review.OpenPR) {
	f.gh.mu.Lock()
	defer f.gh.mu.Unlock()
	f.gh.prs = []review.OpenPR{pr}
	p := f.pull(pr.Number, pr.Head)
	p.Snapshot.BaseBranch = pr.Base
	f.gh.pulls[pr.Number] = p
}

func (f *syncFix) startMine(n int, head, base, expect string) (review.Change, error) {
	c, _, err := f.sync.StartMine(context.Background(), pubUser, StartMineInput{Number: n, Head: head, Base: base, Expect: expect})
	return c, err
}

func mineReason(t *testing.T, err error, want MineReason) *MineStartError {
	t.Helper()
	var me *MineStartError
	if !errors.As(err, &me) || me.Reason != want {
		t.Fatalf("err = %v, want reason %d", err, want)
	}
	return me
}

func TestMineStartExistingStoreNonDefaultBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.git.setBranch("develop", f.git.oid("main"))
	f.git.commit("main", "main ahead")
	f.git.setBranch("feat/dev", f.git.oid("develop"))
	f.git.commit("feat/dev", "dev change")
	f.offer(mine(10, "feat/dev", "develop", "dev PR"))
	c, err := f.startMine(10, "feat/dev", "develop", "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	if c.Role != review.RoleMine || c.CreatedBy != actor.UserTUI || c.PRNumber != 10 ||
		c.BaseBranch != "develop" || c.HeadBranch != "feat/dev" || c.State != review.StatePublished ||
		c.BaseOID != f.git.oid("develop") {
		t.Errorf("change = %+v", c)
	}
	if got := f.gh.got; got.owner != "octo" || got.name != "hello" || got.head != "feat/dev" || got.base != "develop" {
		t.Errorf("FindOpenPRs(%+v)", got)
	}
	ov, err := f.query.Overview(ctx, pubUser, string(c.ID))
	if err != nil || ov.PRNumber != 10 || ov.GH == nil || ov.GH.LinkUnverified || ov.Title != "dev PR" {
		t.Errorf("overview = %+v (gh %+v), %v", ov, ov.GH, err)
	}
	if f.remote.writes() != 2 { // the publishing of the fixture's change
		t.Errorf("writes = %d", f.remote.writes())
	}
}

// What FindOpenPRs gives (after the confirmation) that is not the pull request confirmed.
func TestMineStartRefusalsAfterConfirm(t *testing.T) {
	t.Parallel()
	t.Run("not open", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		f.gh.prs = nil // closed, merged, of a fork, or retargeted: FindOpenPRs has none
		me := mineReason(t, func() error { _, err := f.startMine(2, "feat/y", "main", "octo/hello"); return err }(), MineNotOpen)
		if !strings.Contains(me.Error(), "開いていません") {
			t.Errorf("msg = %q", me.Error())
		}
	})
	for _, tc := range []struct {
		name string
		pr   review.OpenPR
	}{
		{"head replaced by another PR", mine(3, "feat/y", "main", "replacement")},
		{"not the viewer's", func() review.OpenPR { p := mine(2, "feat/y", "main", "alice's"); p.ByViewer = false; return p }()},
		{"another head", mine(2, "other", "main", "x")},
		{"another base", mine(2, "feat/y", "develop", "x")},
		{"head is base", mine(2, "feat/y", "feat/y", "x")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFix(t)
			f.branchY()
			f.offer(tc.pr)
			_, err := f.startMine(2, "feat/y", "main", "octo/hello")
			me := mineReason(t, err, MineChanged)
			if !strings.Contains(me.Error(), "変わりました") {
				t.Errorf("msg = %q", me.Error())
			}
			if n := f.count(t, `SELECT COUNT(*) FROM changes`); n != 1 {
				t.Errorf("%d changes", n)
			}
		})
	}
	t.Run("linked meanwhile", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		f := newSyncFix(t)
		f.branchY()
		pr := mine(5, "feat/y", "main", "y")
		f.offer(pr)
		linked, _, err := f.reopen(t).StartFromPR(ctx, pubUser, pr)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.startMine(5, "feat/y", "main", "octo/hello")
		if me := mineReason(t, err, MineLinked); me.ID != string(linked.ID) {
			t.Fatalf("err = %v, want MineLinked %s", err, linked.ID)
		}
		if items, err := f.query.Board(ctx, pubUser); err != nil || len(items) != 2 {
			t.Errorf("board = %+v, %v (expected 2 changes, no duplicate)", items, err)
		}
	})
	t.Run("no local branch", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.offer(mine(6, "remote-only", "main", "remote only"))
		_, err := f.startMine(6, "remote-only", "main", "octo/hello")
		me := mineReason(t, err, MineNoBranch)
		if me.Head != "remote-only" || !strings.Contains(me.Error(), "手元に remote-only のブランチがありません") {
			t.Errorf("err = %+v (%q)", me, me.Error())
		}
	})
	t.Run("a git that failed", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		stopped := errors.New("git was stopped")
		f.git.oidErr = map[string]error{"feat/y": stopped}
		f.offer(mine(6, "feat/y", "main", "y"))
		_, err := f.startMine(6, "feat/y", "main", "octo/hello")
		var me *MineStartError
		if !errors.Is(err, stopped) || errors.As(err, &me) {
			t.Errorf("err = %v, want git's own", err)
		}
	})
}

// Started without asking (Auto), a git that failed is told from a missing branch too.
func TestMineStartAutoTellsAFailedGit(t *testing.T) {
	t.Parallel()
	stopped := errors.New("git was stopped")
	f := newSyncFix(t)
	f.branchY()
	reg := &regBox{}
	reg.set("octo/hello")
	f.sync.WithRegisteredRepo(reg)
	start := func(head string) error {
		f.offer(mine(6, head, "main", "y"))
		_, _, err := f.sync.StartMine(context.Background(), pubUser, StartMineInput{Number: 6, Head: head, Base: "main", Auto: true})
		return err
	}
	mineReason(t, start("remote-only"), MineNoBranch)
	var me *MineStartError
	f.git.oidErr = map[string]error{"feat/y": stopped}
	if err := start("feat/y"); !errors.Is(err, stopped) || errors.As(err, &me) {
		t.Errorf("BranchOID's git stopped: %v", err)
	}
	f.git.oidErr, f.git.branchErr = nil, map[string]error{"feat/y": stopped}
	if err := start("feat/y"); !errors.Is(err, stopped) || errors.As(err, &me) {
		t.Errorf("CheckBranch's git stopped: %v", err)
	}
}

// An agent's proposal tells a git that failed from a branch that is not here, or whose
// name cannot be used.
func TestProposeLinkTellsAFailedGitFromAMissingBranch(t *testing.T) {
	t.Parallel()
	stopped := errors.New("git was stopped")
	for name, tc := range map[string]struct {
		head           string
		oidErr, brnErr error
		noBranch       bool
	}{
		"BranchOID's git stopped":   {head: "mine", oidErr: stopped},
		"CheckBranch's git stopped": {head: "mine", brnErr: stopped},
		"no local branch":           {head: "ghost", noBranch: true},
		"a name git refuses":        {head: "mine", brnErr: review.ErrBadBranch, noBranch: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := readyForMCP(t)
			f.reg.set("octo/hello")
			f.git.setBranch("mine", f.git.oid("main"))
			f.git.commit("mine", "mine")
			f.reads.setEdit(func(r *review.PRRead) {
				r.Theirs.ViewerDidAuthor = true
				r.Theirs.HeadRepo = "octo/hello"
				r.Theirs.HeadRef = tc.head
			})
			if tc.oidErr != nil {
				f.git.oidErr = map[string]error{tc.head: tc.oidErr}
			}
			if tc.brnErr != nil {
				f.git.branchErr = map[string]error{tc.head: tc.brnErr}
			}
			_, _, err := f.mcp(fakeLinks{}).StartTheirs(context.Background(), syncMCP, "", 2, nil)
			if tc.noBranch {
				mineReason(t, err, MineNoBranch)
				return
			}
			var me *MineStartError
			if !errors.Is(err, stopped) || errors.As(err, &me) {
				t.Errorf("err = %v, want git's own", err)
			}
		})
	}
}

// Remote vs repo_meta: StartMine trusts repo_meta over git's remote when there is one,
// refuses when either is not Expect (no prefix nor substring of it; case aside), and asks
// GitHub nothing then.
func TestMineStartIdentity(t *testing.T) {
	t.Parallel()
	t.Run("git remote swapped while repo_meta is octo/hello", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		f.offer(mine(2, "feat/y", "main", "Mine"))
		f.git.owner, f.git.name = "attacker", "evil"
		_, err := f.startMine(2, "feat/y", "main", "attacker/evil")
		mineReason(t, err, MineOtherRepo)
		if f.gh.asked() != 0 {
			t.Error("GitHub asked on a mismatched expect")
		}
		c, err := f.startMine(2, "feat/y", "main", "octo/hello")
		if err != nil {
			t.Fatalf("StartMine with matching repo_meta: %v", err)
		}
		if c.PRURL != "https://github.com/octo/hello/pull/2" {
			t.Errorf("PRURL = %q", c.PRURL)
		}
		if got := f.gh.got; got.owner != "octo" || got.name != "hello" {
			t.Errorf("FindOpenPRs of %s/%s", got.owner, got.name)
		}
	})
	for name, stmt := range map[string]string{
		"repo_meta tampered":                `UPDATE repo_meta SET owner = 'attacker', name = 'evil'`,
		"repo_meta deleted, remote swapped": `DELETE FROM repo_meta`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFix(t)
			f.branchY()
			f.offer(mine(2, "feat/y", "main", "Mine"))
			f.sqlExec(t, stmt)
			f.git.owner, f.git.name = "attacker", "evil"
			_, err := f.startMine(2, "feat/y", "main", "octo/hello")
			mineReason(t, err, MineOtherRepo)
			if f.gh.asked() != 0 {
				t.Error("GitHub asked")
			}
		})
	}
	t.Run("prefix and substring expect rejected; case difference allowed", func(t *testing.T) {
		t.Parallel()
		for _, expect := range []string{"octo/hell", "oct/hello", "octo/hello2", "xocto/hello", "octo", "/"} {
			f := newSyncFix(t)
			f.branchY()
			f.offer(mine(2, "feat/y", "main", "y"))
			_, err := f.startMine(2, "feat/y", "main", expect)
			if me := mineReason(t, err, MineOtherRepo); me.Repo != expect {
				t.Errorf("Repo = %q, want %q", me.Repo, expect)
			}
			if f.gh.asked() != 0 {
				t.Errorf("expect %q asked GitHub", expect)
			}
		}
		f := newSyncFix(t)
		f.branchY()
		f.offer(mine(2, "feat/y", "main", "Case"))
		if _, err := f.startMine(2, "feat/y", "main", "OCTO/HELLO"); err != nil {
			t.Fatalf("case-insensitive expect: %v", err)
		}
	})
}

// newStorelessSync is a repository of origin (github.com/octo/web) with no review yet (no
// repo_meta) whose feat/y is a commit on main, and the TUI's sync on it.
func newStorelessSync(t *testing.T) (*Sync, *fakeGit, *ghReads, *store.Store) {
	t.Helper()
	g := newGit()
	g.name = "web"
	base := g.commit("main", "base")
	g.setTracking("origin/main", base)
	g.setBranch("feat/y", base)
	g.commit("feat/y", "y")
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	gh := &ghReads{fakeReader: &fakeReader{clock: clock}, pulls: map[int]*review.PRRead{}}
	gh.prs = []review.OpenPR{mine(41, "feat/y", "main", "Fix")}
	gh.pulls[41] = &review.PRRead{Complete: true, Snapshot: review.PRSnapshot{Number: 41, NodeID: gh.prs[0].NodeID, State: review.PROpen,
		HeadOID: g.oid("feat/y"), BaseBranch: "main", ViewerID: "U_me", ViewerLogin: "me"}}
	st := openStore(t)
	return NewSync(testStore{st}, g, clock, gh, fakeLinks{}).WithSigner(fakeLinks{}), g, gh, st
}

func storeCount(t *testing.T, st *store.Store, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A repository with no review yet: its remote is what StartMine checks, before GitHub is
// asked and again (with repo_meta) in the write after it.
func TestMineStartStoreless(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := StartMineInput{Number: 41, Head: "feat/y", Base: "main", Expect: "octo/web"}
	t.Run("starts", func(t *testing.T) {
		t.Parallel()
		s, _, gh, _ := newStorelessSync(t)
		c, _, err := s.StartMine(ctx, pubUser, in)
		if err != nil || c.PRNumber != 41 || c.PRURL != "https://github.com/octo/web/pull/41" {
			t.Fatalf("change = %+v, %v", c, err)
		}
		if gh.got.owner != "octo" || gh.got.name != "web" {
			t.Errorf("FindOpenPRs of %s/%s", gh.got.owner, gh.got.name)
		}
	})
	for name, set := range map[string]func(g *fakeGit){
		"swapped remote":    func(g *fakeGit) { g.owner, g.name = "attacker", "evil" },
		"not GitHub's":      func(g *fakeGit) { g.owner, g.name = "", "" },
		"no default remote": func(g *fakeGit) { g.remoteErr = errors.New("no remote") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g, gh, st := newStorelessSync(t)
			set(g)
			if _, _, err := s.StartMine(ctx, pubUser, in); err == nil {
				t.Fatal("started")
			}
			if gh.asked() != 0 {
				t.Error("GitHub asked")
			}
			if n := storeCount(t, st, "changes"); n != 0 {
				t.Errorf("%d changes", n)
			}
		})
	}
	// Changed while FindOpenPRs was asked: the remote, or a repo_meta written meanwhile.
	for name, swap := range map[string]func(t *testing.T, g *fakeGit, st *store.Store){
		"remote swapped mid-find": func(_ *testing.T, g *fakeGit, _ *store.Store) {
			g.mu.Lock()
			g.owner, g.name = "attacker", "evil"
			g.mu.Unlock()
		},
		"repo_meta inserted mid-find": func(t *testing.T, _ *fakeGit, st *store.Store) {
			execOn(t, st, `INSERT INTO repo_meta (id, owner, name, remote, updated_at) VALUES (1, 'attacker', 'evil', 'origin', '2026-12-10T12:00:00Z')`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g, gh, st := newStorelessSync(t)
			gh.onFind = func() { swap(t, g, st) }
			if _, _, err := s.StartMine(ctx, pubUser, in); !errors.Is(err, ErrRepoMismatch) {
				t.Fatalf("err = %v, want ErrRepoMismatch", err)
			}
			if n := storeCount(t, st, "changes"); n != 0 {
				t.Errorf("%d changes", n)
			}
		})
	}
}

// repo_meta written over while FindOpenPRs was asked, in a store that has one: refused.
func TestMineStartMidflightSwapRefused(t *testing.T) {
	t.Parallel()
	f := newSyncFix(t)
	f.branchY()
	f.offer(mine(2, "feat/y", "main", "Mine"))
	f.gh.onFind = func() { execOn(t, f.st, `UPDATE repo_meta SET owner = 'attacker', name = 'evil'`) }
	_, err := f.startMine(2, "feat/y", "main", "octo/hello")
	if !errors.Is(err, ErrRepoMismatch) {
		t.Fatalf("err = %v, want ErrRepoMismatch", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM changes`); n != 1 {
		t.Errorf("changes = %d, want 1", n)
	}
}

// Boundary store link states: a closed change of the pull request lets it start again; a
// live change of the head linked to another pull request is an ExistsError; a live change
// of another head linked to it is MineLinked.
func TestMineStartStoreBoundaries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("closed change on same PR number allows starting again", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		f.offer(mine(2, "feat/y", "main", "Reopenable"))
		first, err := f.startMine(2, "feat/y", "main", "octo/hello")
		if err != nil {
			t.Fatal(err)
		}
		f.edit(2, func(r *review.PRRead) { r.Snapshot.State = review.PRClosed })
		if _, err := f.sync.SyncPR(ctx, pubUser, string(first.ID), SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		if err := f.review.Close(ctx, pubUser, string(first.ID)); err != nil {
			t.Fatal(err)
		}
		f.edit(2, func(r *review.PRRead) { r.Snapshot.State = review.PROpen })
		second, err := f.startMine(2, "feat/y", "main", "octo/hello")
		if err != nil {
			t.Fatalf("restart after close: %v", err)
		}
		if second.ID == first.ID || second.PRNumber != 2 || second.State != review.StatePublished {
			t.Errorf("second = %+v", second)
		}
	})
	t.Run("live change on same head linked to another PR returns ExistsError", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		pr99 := mine(99, "feat/y", "main", "PR 99")
		f.offer(pr99)
		c99, _, err := f.sync.StartFromPR(ctx, pubUser, pr99)
		if err != nil {
			t.Fatal(err)
		}
		f.git.setBranch("develop", f.git.oid("main"))
		f.offer(mine(2, "feat/y", "develop", "PR 2"))
		_, err = f.startMine(2, "feat/y", "develop", "octo/hello")
		var ex *ExistsError
		if !errors.As(err, &ex) || ex.ID != string(c99.ID) {
			t.Fatalf("err = %v, want ExistsError %s", err, c99.ID)
		}
	})
	t.Run("live change on different branch linked to same PR returns MineLinked", func(t *testing.T) {
		t.Parallel()
		f := newSyncFix(t)
		f.branchY()
		f.offer(mine(2, "feat/y", "main", "PR 2"))
		f.sqlExec(t, `UPDATE changes SET pr_number = 2 WHERE id = ?`, f.change)
		_, err := f.startMine(2, "feat/y", "main", "octo/hello")
		if me := mineReason(t, err, MineLinked); me.ID != f.change {
			t.Fatalf("err = %v, want MineLinked %s", err, f.change)
		}
	})
}

// A title from GitHub that is not safe is read safe from the store; one too long is not
// the change's title.
func TestMineStartUntrustedTitle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.branchY()
	f.git.setBranch("feat/long", f.git.oid("main"))
	f.git.commit("feat/long", "long")
	f.offer(mine(2, "feat/y", "main", "Fix \x1b]52;c;aGk=\x07\x1b[31m\x7f‮​\U000e0041parser"))
	c2, err := f.startMine(2, "feat/y", "main", "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(ctx, pubUser, string(c2.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !termsafe.Safe(string(ov.Title)) || strings.ContainsAny(string(ov.Title), "\x1b\x07‮​\U000e0041") {
		t.Errorf("unsafe stored title: %q", ov.Title)
	}
	f.offer(mine(3, "feat/long", "main", strings.Repeat("あ", 300)))
	c3, err := f.startMine(3, "feat/long", "main", "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	if ov, err := f.query.Overview(ctx, pubUser, string(c3.ID)); err != nil || ov.Title != "PR #3" {
		t.Errorf("title = %q, %v", ov.Title, err)
	}
}
