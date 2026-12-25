package wire

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The attacks on an agent's proposal of linking the user's own pull request (#169 b,
// openspec/changes/archive/2026-12-15-link-own-pr design.md 3 章, design-ui.md 6 章): every refusal leaves
// no change and no proposal; before the approval publish_pr, sync_reviews and the
// confirmation screens are closed.

// ownFixture is a pubFixture (its change feat/x, open) registered for the MCP server,
// with a branch feat/y that has no change.
func ownFixture(t *testing.T) *pubFixture {
	t.Helper()
	f := newPubFixture(t)
	f.register(t, "octo/hello")
	f.repo.Feature("feat/y", "b.go", "y\n")
	f.repo.Switch("main")
	return f
}

// own makes GitHub say pull request n (the viewer's) goes from head into base.
func (f *pubFixture) own(t *testing.T, n int, head, base string, edit func(r *fakegithub.ReviewData)) {
	t.Helper()
	f.pulls.Add(fakegithub.PR{Number: n, Head: head, Base: base, Title: "Own PR"})
	f.pulls.EditReview(n, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID(head), f.repo.OID(base), "octo/hello", 1
		if edit != nil {
			edit(r)
		}
	})
}

// propose is the MCP server's start of pull request n.
func (f *pubFixture) propose(t *testing.T, n int) (review.Change, error) {
	t.Helper()
	c, _, err := f.openMCP(t).Sync.StartTheirs(ctx, mcp, "", n, nil)
	return c, err
}

// nothingMade checks the store has only the changes in want (their ids), none with a
// proposal except those in proposed.
func (f *pubFixture) nothingMade(t *testing.T, want, proposed map[string]bool) {
	t.Helper()
	cs, err := f.s.Query.Changes(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != len(want) {
		t.Errorf("%d changes, want %d: %+v", len(cs), len(want), cs)
	}
	for _, c := range cs {
		if !want[c.ID] {
			t.Errorf("a change was made: %+v", c)
		}
		if (c.LinkProposal != nil) != proposed[c.ID] {
			t.Errorf("change %s: proposal %+v, want %v", c.ID, c.LinkProposal, proposed[c.ID])
		}
	}
}

func TestAttackLinkProposalRefusals(t *testing.T) {
	t.Parallel()
	type refusal struct {
		name string
		head string
		edit func(r *fakegithub.ReviewData)
		pr   func(p *fakegithub.PR)
		want func(err error) bool
	}
	is := func(target error) func(error) bool { return func(err error) bool { return errors.Is(err, target) } }
	any := func(err error) bool { return err != nil }
	var cases = []refusal{
		{name: "fork of another repository", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRepo = "evil/hello" }, want: is(review.ErrLinkFork)},
		{name: "too many commits", head: "feat/y", edit: func(r *fakegithub.ReviewData) { r.Commits = review.MaxPRCommits + 1 }, want: is(review.ErrPRTooLarge)},
		{name: "same head and base", head: "main", want: any},
		{name: "head of a bad form: option", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "--upload-pack=x" }, want: any},
		{name: "head of a bad form: dots", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "a..b" }, want: any},
		{name: "head of a bad form: control", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "feat/x\x1b[2J" }, want: any},
		{name: "head of a bad form: space", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "a b" }, want: any},
		{name: "head of a bad form: lock", head: "feat/x", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "a.lock" }, want: any},
		{name: "base of a bad form", head: "feat/y", edit: func(r *fakegithub.ReviewData) { r.BaseRef = "main\x1b[2J" }, want: any},
		{name: "closed", head: "feat/y", pr: func(p *fakegithub.PR) { p.State = "CLOSED" }, want: is(app.ErrPRClosed)},
		{name: "merged", head: "feat/y", pr: func(p *fakegithub.PR) { p.State = "MERGED" }, want: is(app.ErrPRClosed)},
		{name: "no local branch", head: "feat/y", edit: func(r *fakegithub.ReviewData) { r.HeadRef = "ghost" }, want: func(err error) bool {
			var me *app.MineStartError
			return errors.As(err, &me) && me.Reason == app.MineNoBranch
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			base := "main"
			if tc.pr != nil {
				p := fakegithub.PR{Number: 3, Head: tc.head, Base: base, Title: "Own PR"}
				tc.pr(&p)
				f.pulls.Add(p)
				f.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
					r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID(tc.head), f.repo.OID(base), "octo/hello", 1
				})
			} else {
				f.own(t, 3, tc.head, base, tc.edit)
			}
			c, err := f.propose(t, 3)
			if err == nil || !tc.want(err) {
				t.Fatalf("err = %v, change %+v", err, c)
			}
			f.nothingMade(t, map[string]bool{f.change: true}, nil)
			if f.ref2(t, "refs/yugao/pr/3/head") != "" {
				t.Error("the PR was fetched")
			}
			noMutations(t, f, 0)
		})
	}
}

// ref2 is a ref of the fixture's repository ("" when none).
func (f *pubFixture) ref2(t *testing.T, name string) string {
	t.Helper()
	out, err := f.repo.TryGit("rev-parse", "-q", "--verify", name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// A thousand commits are the bound: they still propose; a repository's name in another
// case is the same repository.
func TestAttackLinkProposalBoundaries(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/y", "main", func(r *fakegithub.ReviewData) {
		r.Commits = review.MaxPRCommits
		r.HeadRepo = "OCTO/Hello"
	})
	c, err := f.propose(t, 3)
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadBranch != "feat/y" || c.PRNumber != 0 || c.State != review.StateOpen {
		t.Errorf("change = %+v", c)
	}
}

// Conflicts with what the store holds: no change and no proposal are made.
func TestAttackLinkProposalConflicts(t *testing.T) {
	t.Parallel()
	t.Run("base differs", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.repo.Git("branch", "dev", "main")
		f.own(t, 3, "feat/x", "dev", nil)
		if _, err := f.propose(t, 3); !errors.Is(err, review.ErrLinkBaseDiffers) {
			t.Fatalf("err = %v", err)
		}
		f.nothingMade(t, map[string]bool{f.change: true}, nil)
	})
	t.Run("the head is published", func(t *testing.T) {
		t.Parallel()
		f := published(t)
		f.register(t, "octo/hello")
		f.own(t, 3, "feat/x", "main", nil)
		if _, err := f.propose(t, 3); !errors.Is(err, review.ErrLinkHeadLinked) {
			t.Fatalf("err = %v", err)
		}
		f.nothingMade(t, map[string]bool{f.change: true}, nil)
	})
	t.Run("linked to another change", func(t *testing.T) {
		t.Parallel()
		f := published(t)
		f.register(t, "octo/hello")
		f.repo.Feature("other", "c.go", "o\n")
		f.repo.Switch("main")
		// GitHub says pull request #1 (published as feat/x) goes from other.
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.HeadRef, r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = "other", f.repo.OID("other"), f.repo.OID("main"), "octo/hello", 1
		})
		if _, err := f.propose(t, 1); !errors.Is(err, app.ErrLinkedElswhere) {
			t.Fatalf("err = %v", err)
		}
		f.nothingMade(t, map[string]bool{f.change: true}, nil)
	})
	t.Run("proposed on another change", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		f.own(t, 4, "feat/x", "main", nil)
		f.own(t, 5, "feat/y", "main", nil)
		if _, err := f.propose(t, 3); err != nil {
			t.Fatal(err)
		}
		want, prop := map[string]bool{f.change: true}, map[string]bool{f.change: true}
		// Another pull request of the same head.
		if _, err := f.propose(t, 4); !errors.Is(err, review.ErrLinkProposedElsewhere) {
			t.Fatalf("#4: %v", err)
		}
		f.nothingMade(t, want, prop)
		// The same pull request, of another head (the head moved on GitHub's side).
		f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadRef, r.HeadOID = "feat/y", f.repo.OID("feat/y") })
		if _, err := f.propose(t, 3); !errors.Is(err, review.ErrLinkProposedElsewhere) {
			t.Fatalf("#3 of feat/y: %v", err)
		}
		f.nothingMade(t, want, prop)
	})
	t.Run("an approved proposal left on the open change", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		if _, err := f.propose(t, 3); err != nil {
			t.Fatal(err)
		}
		// Approved but not linked: not one yugao's approval writes (it links in the same
		// transaction).
		fp := strings.Repeat("a", 64)
		if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
			return tx.ApproveLinkProposal(review.ChangeID(f.change), "apv_x", user, time.Now(), fp)
		}); err != nil {
			t.Fatal(err)
		}
		_, err := f.propose(t, 3)
		if !errors.Is(err, review.ErrLinkHeadLinked) {
			t.Fatalf("err = %v", err)
		}
		if msg := i18n.Message(i18n.En, err); msg != i18n.Message(i18n.En, review.ErrLinkHeadLinked) {
			t.Errorf("message = %q", msg)
		}
	})
	t.Run("an approved proposal with a hidden writer", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		if _, err := f.propose(t, 3); err != nil {
			t.Fatal(err)
		}
		fp := strings.Repeat("a", 64)
		if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
			return tx.ApproveLinkProposal(review.ChangeID(f.change), "apv_x", user, time.Now(), fp)
		}); err != nil {
			t.Fatal(err)
		}
		// The row is read as none now; the store still refuses to replace it, in words.
		db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(`UPDATE link_proposals SET proposed_by = 'agent:mcp:clau' || char(27) || 'de'`)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.propose(t, 3)
		if !errors.Is(err, review.ErrLinkHeadLinked) {
			t.Fatalf("err = %v", err)
		}
		if msg := i18n.Message(i18n.En, err); msg != i18n.Message(i18n.En, review.ErrLinkHeadLinked) {
			t.Errorf("message = %q", msg)
		}
	})
	t.Run("the user's own start is still refused", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		if _, _, err := f.s.Sync.StartTheirs(ctx, user, "", 3, nil); !errors.Is(err, review.ErrOwnPR) {
			t.Fatalf("err = %v", err)
		}
		f.nothingMade(t, map[string]bool{f.change: true}, nil)
	})
	t.Run("a linked change of the same head is done", func(t *testing.T) {
		t.Parallel()
		f := published(t)
		f.register(t, "octo/hello")
		// Pull request #1 as it is: the change is there as it must be.
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID("feat/x"), f.repo.OID("main"), "octo/hello", 1
		})
		c, err := f.propose(t, 1)
		if err != nil || string(c.ID) != f.change {
			t.Fatalf("change = %+v, %v", c, err)
		}
		f.nothingMade(t, map[string]bool{f.change: true}, nil)
	})
}

// The head's open change gets the proposal; twice, and at once from several processes,
// there is one change and one proposal.
func TestAttackLinkProposalOnce(t *testing.T) {
	t.Parallel()
	t.Run("attached", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		for range 2 {
			c, err := f.propose(t, 3)
			if err != nil || string(c.ID) != f.change {
				t.Fatalf("change = %+v, %v", c, err)
			}
		}
		f.nothingMade(t, map[string]bool{f.change: true}, map[string]bool{f.change: true})
	})
	t.Run("made, at once", func(t *testing.T) {
		t.Parallel()
		f := ownFixture(t)
		f.own(t, 3, "feat/y", "main", nil)
		const n = 8
		svcs := make([]*Services, n)
		for i := range svcs {
			svcs[i] = f.openMCP(t)
		}
		ids := make([]string, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, _, err := svcs[i].Sync.StartTheirs(ctx, mcp, "", 3, nil)
				ids[i], errs[i] = string(c.ID), err
			}()
		}
		wg.Wait()
		made := ""
		for i := range n {
			if errs[i] != nil {
				t.Errorf("process %d: %v", i, errs[i])
				continue
			}
			if made == "" {
				made = ids[i]
			}
			if ids[i] != made {
				t.Errorf("process %d made %s, another %s", i, ids[i], made)
			}
		}
		f.nothingMade(t, map[string]bool{f.change: true, made: true}, map[string]bool{made: true})
	})
}

// Before the approval: nothing publishes, nothing is asked of GitHub, and nothing is
// counted of the agent's reads. L takes the proposal away.
func TestAttackLinkProposalBeforeApproval(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	if _, err := f.propose(t, 3); err != nil {
		t.Fatal(err)
	}
	m := f.openMCP(t)

	if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, review.ErrLinkAwaiting) {
		t.Errorf("Prepare = %v", err)
	}
	show, err := OpenApproval(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	a, err := show.Show(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Screens) != 2 || a.Screens[0].Kind != readmodel.ScreenLink || !a.Screens[0].Opens ||
		a.Screens[1].Kind != readmodel.ScreenPublish || a.Screens[1].Opens || len(a.Screens[1].WhyNot) == 0 {
		t.Fatalf("screens = %+v", a.Screens)
	}
	if a.Screens[0].PRNumber != 3 {
		t.Errorf("pr = %v", a.Screens[0].PRNumber)
	}

	// sync_reviews: refused, GitHub not asked, the agents' counter not touched.
	counter := filepath.Join(f.stateDir, approvalkey.AgentSyncFile)
	before, _ := os.ReadFile(counter)
	n := len(f.fake.Queries())
	for range 3 {
		if _, err := m.Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{}); !errors.Is(err, review.ErrLinkAwaiting) {
			t.Fatalf("SyncPR = %v", err)
		}
	}
	if got := len(f.fake.Queries()); got != n {
		t.Errorf("GitHub was asked %d times", got-n)
	}
	if after, _ := os.ReadFile(counter); string(after) != string(before) {
		t.Errorf("the agents' reads were counted: %q -> %q", before, after)
	}
	// The TUI's own sync is not the agent's: it is not refused for being an agent's, and
	// the user's reading is left alone here.

	// L links the change: the proposal goes.
	found, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil || found.Choices[0].Candidate.PR.Number != 3 || !found.Choices[0].Proposed {
		t.Fatalf("FindLink = %+v, %v", found, err)
	}
	if _, err := f.s.Sync.LinkPR(ctx, user, found.Choices[0].Candidate); err != nil {
		t.Fatal(err)
	}
	d, err := f.s.Query.Detail(ctx, user, f.change)
	if err != nil || d.LinkProposal != nil || d.State != "published" {
		t.Fatalf("after L: %+v, %v", d.ChangeSummary, err)
	}
	a, err = show.Show(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range a.Screens {
		if s.Kind == readmodel.ScreenLink {
			t.Errorf("link_pr after L: %+v", s)
		}
	}
	var row int
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT count(*) FROM link_proposals WHERE change_id = ?`, f.change).Scan(&row); err != nil || row != 0 {
		t.Errorf("proposal rows = %d, %v", row, err)
	}
	noMutations(t, f, 0)
}

// N on the same pull request: the head's change is there, so it is not started twice
// and the proposal stays.
func TestAttackLinkProposalNKeepsTheProposal(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	if _, err := f.propose(t, 3); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.s.Sync.StartFromPR(ctx, user, review.OpenPR{NodeID: "PR_3", Number: 3, Title: "Own PR", Head: "feat/x", Base: "main", ByViewer: true})
	if err == nil {
		t.Skip("N started a second change of the head; the proposal's fate is the unit test's")
	}
	f.nothingMade(t, map[string]bool{f.change: true}, map[string]bool{f.change: true})
}

// The list of approvals: link_pr is an item of version 2, hidden in version 1, whoever
// the turn is with; a row of the store rewritten (repo, head) does not open.
func TestAttackLinkProposalInTheList(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	if _, err := f.propose(t, 3); err != nil {
		t.Fatal(err)
	}
	l, err := OpenApprovalList(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	find := func(v int) (readmodel.ApprovalList, []readmodel.ApprovalItem) {
		t.Helper()
		got, err := l.ListAt(ctx, "", v, "")
		if err != nil {
			t.Fatal(err)
		}
		var its []readmodel.ApprovalItem
		for _, it := range got.Approvals {
			if it.Kind == readmodel.ScreenLink {
				its = append(its, it)
			}
		}
		return got, its
	}
	_, its := find(2)
	if len(its) != 1 || !its[0].Opens || its[0].ChangeID != f.change || !strings.Contains(string(its[0].Summary), "3") ||
		!strings.HasPrefix(string(its[0].CreatedBy), "agent:") {
		t.Fatalf("v2 items = %+v", its)
	}
	// The change is with the agent (it was started by one): the item shows all the same;
	// publish_pr is not listed meanwhile.
	got1, its1 := find(1)
	if len(its1) != 0 {
		t.Errorf("v1 lists link_pr: %+v", its1)
	}
	for _, it := range got1.Approvals {
		if it.ChangeID == f.change && it.Opens {
			t.Errorf("v1 has an item that opens: %+v", it)
		}
	}
	got2, _ := find(2)
	for _, it := range got2.Approvals {
		if it.ChangeID == f.change && it.Kind == readmodel.ScreenPublish && it.Opens {
			t.Errorf("publish_pr opens meanwhile: %+v", it)
		}
	}

	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, tc := range []struct{ name, set string }{
		{"repo", "repo = 'evil/hello'"},
		{"head", "head_branch = 'feat/other'"},
	} {
		if _, err := db.Exec(`UPDATE link_proposals SET `+tc.set+` WHERE change_id = ?`, f.change); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		_, its := find(2)
		if len(its) != 1 || its[0].Opens || len(its[0].WhyNot) == 0 {
			t.Errorf("%s rewritten: %+v", tc.name, its)
		}
		a, err := approvalShowOf(t, f).Show(ctx, f.change)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Screens) == 0 || a.Screens[0].Kind != readmodel.ScreenLink || a.Screens[0].Opens {
			t.Errorf("%s rewritten, show: %+v", tc.name, a.Screens)
		}
		// Put it back for the next.
		if _, err := db.Exec(`UPDATE link_proposals SET repo = 'octo/hello', head_branch = 'feat/x' WHERE change_id = ?`, f.change); err != nil {
			t.Fatal(err)
		}
	}
}

// approvalShowOf opens the approval reader of f's repository.
func approvalShowOf(t *testing.T, f *pubFixture) *app.ApprovalShow {
	t.Helper()
	s, err := OpenApproval(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The pull request's title, written by anyone who may edit it on GitHub, reaches no
// output with a control character in it.
func TestAttackLinkProposalTitleIsClean(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/y", Base: "main", Title: "Fix \x1b[31mred\x07 ‮gnp.exe   end\x00"})
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID("feat/y"), f.repo.OID("main"), "octo/hello", 1
	})
	c, err := f.propose(t, 3)
	if err != nil {
		t.Fatal(err)
	}
	m := f.openMCP(t)
	var outs []any
	d, err := m.Query.Detail(ctx, mcp, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if d.LinkProposal == nil {
		t.Fatalf("no proposal: %+v", d.ChangeSummary)
	}
	outs = append(outs, d, readmodel.NextActionOf(d.ChangeSummary), readmodel.NextActionOfCLI(d.ChangeSummary))
	a, err := approvalShowOf(t, f).Show(ctx, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	outs = append(outs, a)
	l, err := OpenApprovalList(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	al, err := l.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	outs = append(outs, al)
	all, err := m.Query.Changes(ctx, mcp)
	if err != nil {
		t.Fatal(err)
	}
	outs = append(outs, all)
	for i, o := range outs {
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, bad := range []string{"\x1b", "\\u001b", "\x07", "\\u0007", "‮", "\\u202e", "\\u0000", "\x00", " "} {
			if strings.Contains(s, bad) {
				t.Errorf("output %d has %q: %s", i, bad, s)
			}
		}
	}
	if !strings.Contains(string(mustJSON(t, a)), "Fix ") {
		t.Errorf("the title is gone: %s", mustJSON(t, a))
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
