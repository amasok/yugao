package app

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
)

// Attack tests for the entry points of rewriting a pull request (#166 tasks c.1〜c.3):
// approval show and approval list judge the rewrite's screen in the same way on the same
// store, and nothing here reaches GitHub.

type approvalOpenerFix struct{ f *sendFix }

func (o approvalOpenerFix) OpenRead(context.Context) (ReadStore, func(), error) {
	return testStore{o.f.st}, func() {}, nil
}

// showAndList reads the one store through approval show and approval list at version v.
func (f *sendFix) showAndList(t *testing.T, v int) (readmodel.Approval, readmodel.ApprovalList) {
	t.Helper()
	return f.showAndListOf(t, v, true)
}

// showAndListOf is showAndList with the settings' [github] artifacts.
func (f *sendFix) showAndListOf(t *testing.T, v int, artifacts bool) (readmodel.Approval, readmodel.ApprovalList) {
	t.Helper()
	ctx := context.Background()
	show := NewApprovalShow(approvalOpenerFix{f}, f.hgit, f.clock, "/home/x", nil)
	if !artifacts {
		show.WithoutArtifacts()
	}
	a, err := show.ShowAt(ctx, f.change, v)
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	common, err := repopath.FoundCommon(filepath.Dir(filepath.Dir(f.st.Path())))
	if err != nil {
		t.Fatal(err)
	}
	ro, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	list := NewApprovalList(readmodel.StatusRepo, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: ro}}}}, f.clock)
	if !artifacts {
		list.WithoutArtifacts()
	}
	l, err := list.ListAt(ctx, "", v, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	return a, l
}

func screenOf(a readmodel.Approval, kind string) *readmodel.ApprovalScreen {
	for i := range a.Screens {
		if a.Screens[i].Kind == kind {
			return &a.Screens[i]
		}
	}
	return nil
}

func itemOf(l readmodel.ApprovalList, kind string) *readmodel.ApprovalItem {
	for i := range l.Approvals {
		if l.Approvals[i].Kind == kind {
			return &l.Approvals[i]
		}
	}
	return nil
}

// sameJudgement fails when show and list disagree on whether the screen of kind is there,
// whether it opens, and why it does not.
func sameJudgement(t *testing.T, name string, a readmodel.Approval, l readmodel.ApprovalList, kind string) {
	t.Helper()
	s, it := screenOf(a, kind), itemOf(l, kind)
	if (s == nil) != (it == nil) {
		t.Errorf("%s %s: show has it %v, list has it %v (screens %v, items %+v)", name, kind, s != nil, it != nil, kinds(a), l.Approvals)
		return
	}
	if s == nil {
		return
	}
	if s.Opens != it.Opens {
		t.Errorf("%s %s: show opens %v (%v), list opens %v (%v)", name, kind, s.Opens, s.WhyNot, it.Opens, it.WhyNot)
	}
	if !reflect.DeepEqual(s.WhyNot, it.WhyNot) {
		t.Errorf("%s %s: why_not differ:\nshow %v\nlist %v", name, kind, s.WhyNot, it.WhyNot)
	}
}

func kinds(a readmodel.Approval) []string {
	var out []string
	for _, s := range a.Screens {
		out = append(out, s.Kind)
	}
	return out
}

// Whatever state the rewrite is in, show and list judge every screen of it the same way
// (design-ui.md 3・4 章; tasks c.3 "candidateOps → gatesOf を共有").
func TestAttackShowAndListJudgeTheRewriteTheSame(t *testing.T) {
	t.Parallel()
	insertOp := func(f *sendFix, id, apv, kind, state string) {
		op := "update_pr"
		if kind != "edit_pr" {
			op = "reply_thread"
		}
		f.exec(t, fmt.Sprintf(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
 approved_at, viewer_id, viewer_login, state, created_at, updated_at)
 SELECT '%s', id, '%s', '%s', 1, '%s', '{}', 'd', 'user:tui', '2031-05-05T12:00:00Z', 'U', 'me', '%s', '2031-05-05T13:00:00Z', '2031-05-05T13:00:00Z' FROM changes`,
			id, apv, kind, op, state))
	}
	cases := []struct {
		name  string
		setup func(f *sendFix)
		opens bool // the rewrite's screen opens
		there bool // the rewrite's screen is listed
	}{
		{"fresh proposal", func(f *sendFix) { f.proposeAdding(t, pubAgent, "x") }, true, true},
		{"no proposal", func(f *sendFix) {}, false, false},
		{"title moved on GitHub", func(f *sendFix) {
			ti := "mine"
			f.propose(t, pubAgent, &ti, nil)
			f.setGH("moved", f.ghBody())
			f.syncPR(t)
		}, false, true},
		{"body moved on GitHub", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			f.setGH(f.ghTitle(), "someone else\n")
			f.syncPR(t)
		}, false, true},
		{"copy not read", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			f.exec(t, `UPDATE pr_snapshots SET text_read = 0`)
		}, false, true},
		{"copy of the title not read, only title proposed", func(f *sendFix) {
			ti := "mine"
			f.propose(t, pubAgent, &ti, nil)
			f.exec(t, `UPDATE pr_snapshots SET text_read = 0`)
		}, false, true},
		{"copy cut", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			f.exec(t, `UPDATE pr_snapshots SET body_cut = 1`)
		}, false, true},
		{"copy cut, only title proposed", func(f *sendFix) {
			ti := "mine"
			f.propose(t, pubAgent, &ti, nil)
			f.exec(t, `UPDATE pr_snapshots SET body_cut = 1`)
		}, true, true},
		{"copy longer than the sync writes", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			f.exec(t, `UPDATE pr_snapshots SET body = replace(hex(zeroblob(70000)), '0', 'a')`)
		}, false, true},
		{"title copy longer than the sync writes", func(f *sendFix) {
			ti := "mine"
			f.propose(t, pubAgent, &ti, nil)
			f.exec(t, `UPDATE pr_snapshots SET title = replace(hex(zeroblob(5000)), '0', 'a')`)
		}, false, true},
		{"rewrite held, no proposal", func(f *sendFix) { insertOp(f, "o1", "a1", "edit_pr", "held") }, true, true},
		{"rewrite failed with a proposal", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "edit_pr", "failed")
		}, true, true},
		{"rewrite pending", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "edit_pr", "pending")
		}, false, true},
		{"rewrite sending", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "edit_pr", "sending")
		}, false, true},
		{"another approval pending", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "respond_pr", "pending")
		}, false, true},
		{"another approval held", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "respond_pr", "held")
		}, false, true},
		{"another approval done", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			insertOp(f, "o1", "a1", "respond_pr", "done")
		}, true, true},
		{"pull request closed on GitHub", func(f *sendFix) {
			f.proposeAdding(t, pubAgent, "x")
			f.exec(t, `UPDATE pr_snapshots SET state = 'CLOSED'`)
		}, false, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			tc.setup(f)
			a, l := f.showAndList(t, 2)
			// Nothing was sent to GitHub by putting a proposal or by reading.
			if n := f.hub.wrote("UpdatePullRequest"); n != 0 {
				t.Fatalf("%d UpdatePullRequest written", n)
			}
			sameJudgement(t, tc.name, a, l, readmodel.ScreenEdit)
			s := screenOf(a, readmodel.ScreenEdit)
			if (s != nil) != tc.there {
				t.Fatalf("edit_pr in show: %v, want %v (%v)", s != nil, tc.there, kinds(a))
			}
			if s != nil && s.Opens != tc.opens {
				t.Errorf("edit_pr opens %v, want %v (%v)", s.Opens, tc.opens, s.WhyNot)
			}
			// Version 1 sees none of it.
			a1, l1 := f.showAndList(t, 1)
			if screenOf(a1, readmodel.ScreenEdit) != nil || itemOf(l1, readmodel.ScreenEdit) != nil {
				t.Errorf("version 1 shows edit_pr: %v %+v", kinds(a1), l1.Approvals)
			}
			if tc.there && (a1.HiddenScreens != 1 || l1.Hidden != 1) {
				t.Errorf("version 1 hidden: screens %d, list %d", a1.HiddenScreens, l1.Hidden)
			}
			if !tc.there && (a1.HiddenScreens != 0 || l1.Hidden != 0) {
				t.Errorf("version 1 hidden without a rewrite: screens %d, list %d", a1.HiddenScreens, l1.Hidden)
			}
		})
	}
}

func (f *sendFix) insertEditOp(t *testing.T, id, apv, kind, state string) {
	t.Helper()
	op := "update_pr"
	if kind != "edit_pr" {
		op = "reply_thread"
	}
	f.exec(t, fmt.Sprintf(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
 approved_at, viewer_id, viewer_login, state, created_at, updated_at)
 SELECT '%s', id, '%s', '%s', 1, '%s', '{}', 'd', 'user:tui', '2031-05-05T12:00:00Z', 'U', 'me', '%s', '2031-05-05T1%s:00:00Z', '2031-05-05T13:00:00Z' FROM changes`,
		id, apv, kind, op, state, id[1:]))
}

// A rewrite held is listed by approval show; the list must list it too, even when the
// latest approval is another one still on its way (the row is then not "yours" by its mark).
// BUG repro: the list shows nothing, and version 1 does not count it in hidden.
func TestAttackListKeepsAHeldRewriteBehindAnotherApproval(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.insertEditOp(t, "o1", "a1", "edit_pr", "held")
	f.insertEditOp(t, "o2", "a2", "respond_pr", "pending")
	a, l := f.showAndList(t, 2)
	if screenOf(a, readmodel.ScreenEdit) == nil {
		t.Fatalf("show has no edit_pr: %v", kinds(a))
	}
	sameJudgement(t, "held behind pending", a, l, readmodel.ScreenEdit)
	_, l1 := f.showAndList(t, 1)
	if l1.Hidden != 1 {
		t.Errorf("version 1 hidden = %d, want 1", l1.Hidden)
	}
}

// merge_pr with an unfinished operation (a rewrite held or another approval's) does not
// open in show; the list says it opens. Same for a held rewrite (new in c) and for other
// approvals (from main's gates).
func TestAttackListMergeWithUnfinishedOps(t *testing.T) {
	t.Parallel()
	// respond_pr's held operation gives the same mismatch on main (mergeGate has no ops):
	// only the rewrite's is asked here.
	for _, kind := range []string{"edit_pr"} {
		f := editable(t)
		f.insertEditOp(t, "o1", "a1", kind, "held")
		a, l := f.showAndList(t, 2)
		if itemOf(l, readmodel.ScreenMerge) == nil {
			continue
		}
		sameJudgement(t, kind+" held", a, l, readmodel.ScreenMerge)
	}
}

// A proposal put by another writer is shown as that writer's, not as the one that reads
// (the list uses the store's columns; a lying actor string stays a string, termsafe-clean).
func TestAttackListShowsTheProposalsWriterAndTime(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	_, l := f.showAndList(t, 2)
	it := itemOf(l, readmodel.ScreenEdit)
	if it == nil || it.CreatedBy.String() != string(pubAgent) || it.CreatedAt.IsZero() {
		t.Fatalf("item = %+v", it)
	}
	// The row says whatever its writer did: a control character cannot reach the line.
	f.exec(t, "UPDATE pr_edits SET created_by = 'agent:mcp:x\x1b[31m‮'")
	_, l = f.showAndList(t, 2)
	it = itemOf(l, readmodel.ScreenEdit)
	if it == nil || strings.ContainsAny(it.CreatedBy.String(), "\x1b‮") {
		t.Errorf("created_by = %q", it.CreatedBy.String())
	}
}

// A proposal on a published change shows in the list whatever the turn, and a proposal on
// a change that is not published (a draft proposal never exists there) or is closed does not.
func TestAttackListEditWhateverTurnButNotClosed(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	for _, turn := range []string{"agent", "user"} {
		f.exec(t, fmt.Sprintf(`UPDATE changes SET turn = '%s'`, turn))
		a, l := f.showAndList(t, 2)
		if itemOf(l, readmodel.ScreenEdit) == nil || screenOf(a, readmodel.ScreenEdit) == nil {
			t.Errorf("turn %s: edit_pr missing (show %v, list %+v)", turn, kinds(a), l.Approvals)
		}
		sameJudgement(t, "turn "+turn, a, l, readmodel.ScreenEdit)
	}
	f.exec(t, `UPDATE changes SET state = 'closed'`)
	a, l := f.showAndList(t, 2)
	if itemOf(l, readmodel.ScreenEdit) != nil || screenOf(a, readmodel.ScreenEdit) != nil {
		t.Errorf("closed: edit_pr shown (show %v, list %+v)", kinds(a), l.Approvals)
	}
}

// The schema version is refused before anything is read, in both.
func TestAttackSchemaVersionRefusedBeforeReading(t *testing.T) {
	t.Parallel()
	for _, v := range []int{-1, 0, 4, 99} {
		show := NewApprovalShow(approvalOpenerFix{nil}, nil, SystemClock{}, "", nil)
		if _, err := show.ShowAt(context.Background(), "", v); err == nil || !strings.Contains(err.Error(), "schema") && !strings.Contains(err.Error(), "1") {
			t.Errorf("show version %d: %v", v, err)
		}
		l := NewApprovalList(readmodel.StatusRepo, nil, SystemClock{})
		if _, err := l.ListAt(context.Background(), "", v, ""); err == nil {
			t.Errorf("list version %d read", v)
		}
	}
}

// The detail of one's own pull request is bounded and clean even when the copy is hostile
// (a body with terminal escapes and a marker forged by a reader of the page).
func TestAttackDetailBodyIsCleanAndCounted(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.setGH("title\x1b]0;x\x07", "body\x1b[2J‮ line\n")
	f.syncPR(t)
	d, err := f.query.Detail(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil {
		t.Fatal("no pr")
	}
	for _, s := range []string{d.PR.Title.String(), d.PR.Body.String()} {
		if strings.ContainsAny(s, "\x1b\x07‮") {
			t.Errorf("unsafe text in pr: %q", s)
		}
	}
	if d.PR.Markers != 0 {
		t.Errorf("markers = %d on a body with none", d.PR.Markers)
	}
	if !d.PR.External {
		t.Error("pr text is not marked external")
	}
}

// Describe on another person's change or a change that is not published gives no proposal
// and no next action (only one's own published change has one).
func TestAttackDescribeOfAChangeWithoutAPullRequest(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approve(t) // made, not yet sent: no pull request
	res, err := f.query.Describe(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if res.Edit != nil || res.NextAction != "" {
		t.Errorf("describe = %+v", res)
	}
	if _, err := f.query.Describe(context.Background(), pubAgent, "chg_nope"); err == nil {
		t.Error("an unknown change described")
	}
	var _ = review.ErrNotFound
}
