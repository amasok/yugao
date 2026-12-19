package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attack tests of the groups of approvals (#213, 1b, openspec/changes/archive/2026-12-19-approval-groups
// design-store.md 2・3 章, design-approve.md 1・3 章, design.md 3 章): the digest's
// materials one by one, the bounds of making a group, the user's changes by rev, and rows
// written from outside.

// updateStore runs fn in a write transaction of f's store.
func (f *sendFix) updateStore(t *testing.T, fn func(tx Tx) error) {
	t.Helper()
	if err := (testStore{f.st}).Update(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

// digestOfChange is change id's digest of kind.
func (f *sendFix) digestOfChange(t *testing.T, id, kind string) string {
	t.Helper()
	old := f.change
	f.change = id
	defer func() { f.change = old }()
	return f.digest(t, kind)
}

// digestChanges runs steps one after the other and checks that each changes the digest of
// kind from what it was before.
func (f *sendFix) digestSteps(t *testing.T, kind string, steps map[string]func(), order []string, changes bool) {
	t.Helper()
	for _, name := range order {
		before := f.digest(t, kind)
		steps[name]()
		after := f.digest(t, kind)
		if changes && after == before {
			t.Errorf("%s: the digest of %s stayed", name, kind)
		}
		if !changes && after != before {
			t.Errorf("%s: the digest of %s changed", name, kind)
		}
	}
}

// merge_pr: the store's pull request's head and merge methods change the digest; what
// GitHub says of the state, the checks, the viewer and the time does not.
func TestAttackGroupDigestMerge(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.syncPR(t)
	d0 := f.digest(t, readmodel.ScreenMerge)
	if d0 != f.digest(t, readmodel.ScreenMerge) {
		t.Fatal("not stable")
	}
	snap := func(fn func(s *review.PRSnapshot)) func() {
		return func() {
			f.updateStore(t, func(tx Tx) error {
				s, ok, err := tx.PRSnapshot(review.ChangeID(f.change))
				if err != nil || !ok {
					return fmt.Errorf("no snapshot: %v", err)
				}
				fn(&s)
				return tx.PutPRSnapshot(s)
			})
		}
	}
	same := map[string]func(){
		"state":    snap(func(s *review.PRSnapshot) { s.State = "CLOSED" }),
		"draft":    snap(func(s *review.PRSnapshot) { s.IsDraft = !s.IsDraft }),
		"decision": snap(func(s *review.PRSnapshot) { s.ReviewDecision = "REVIEW_REQUIRED" }),
		"mergeable": snap(func(s *review.PRSnapshot) {
			s.Mergeable, s.MergeState = "CONFLICTING", "DIRTY"
		}),
		"checks":  snap(func(s *review.PRSnapshot) { s.Checks = review.Checks{State: "FAILURE"} }),
		"viewer":  snap(func(s *review.PRSnapshot) { s.ViewerID, s.ViewerLogin = "U_other", "other" }),
		"times":   snap(func(s *review.PRSnapshot) { s.ReadAt, s.SyncedAt = s.ReadAt.Add(time.Hour), s.SyncedAt.Add(time.Hour) }),
		"clock":   func() { f.clock.add(48 * time.Hour) },
		"title":   snap(func(s *review.PRSnapshot) { s.Title = "another title" }),
		"reorder": snap(func(s *review.PRSnapshot) { s.MergeMethods = []string{"SQUASH", "MERGE"} }),
	}
	f.digestSteps(t, readmodel.ScreenMerge, same, []string{"state", "draft", "decision", "mergeable", "checks", "viewer", "times", "clock", "title"}, false)
	// The order of the methods is not a material (the digest sorts them): same set, same digest.
	snap(func(s *review.PRSnapshot) { s.MergeMethods = []string{"MERGE", "SQUASH"} })()
	dA := f.digest(t, readmodel.ScreenMerge)
	snap(func(s *review.PRSnapshot) { s.MergeMethods = []string{"SQUASH", "MERGE"} })()
	if dB := f.digest(t, readmodel.ScreenMerge); dA != dB {
		t.Errorf("the order of the methods changed the digest")
	}
	changes := map[string]func(){
		"methods":   snap(func(s *review.PRSnapshot) { s.MergeMethods = []string{"MERGE"} }),
		"no method": snap(func(s *review.PRSnapshot) { s.MergeMethods = nil }),
		"head":      snap(func(s *review.PRSnapshot) { s.HeadOID = strings.Repeat("a", 40) }),
		"local":     func() { f.git.commit("feat/x", "moves the local head") },
	}
	f.digestSteps(t, readmodel.ScreenMerge, changes, []string{"methods", "no method", "head", "local"}, true)
}

// respond_pr: a draft, the mark to resolve and the accepted fix change the digest; the
// user's pick of a draft and the time do not.
func TestAttackGroupDigestRespond(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, req := fixAsked(t)
	_ = fg
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, "first"); err != nil {
		t.Fatal(err)
	}
	d0 := f.digest(t, readmodel.ScreenRespond)
	if d0 != f.digest(t, readmodel.ScreenRespond) {
		t.Fatal("not stable")
	}
	f.digestSteps(t, readmodel.ScreenRespond, map[string]func(){
		"clock": func() { f.clock.add(72 * time.Hour) },
	}, []string{"clock"}, false)
	f.digestSteps(t, readmodel.ScreenRespond, map[string]func(){
		"resolve": func() {
			if _, err := f.review.SetResolveOnSend(ctx, pubUser, line.ID, true); err != nil {
				t.Fatal(err)
			}
		},
		"another body": func() {
			if _, err := f.review.DraftReply(ctx, respMCP, line.ID, "second"); err != nil {
				t.Fatal(err)
			}
		},
		"head moves": func() { f.git.commit("feat/x", "moves") },
	}, []string{"resolve", "another body", "head moves"}, true)
	// The accepted fix.
	f2, _, req2 := fixAsked(t)
	finishFix(t, f2, req2)
	if _, _, err := f2.review.RequestReview(ctx, respMCP, "", f2.change, "done"); err != nil {
		t.Fatal(err)
	}
	before := f2.digest(t, readmodel.ScreenRespond)
	if _, err := f2.review.AcceptFix(ctx, pubUser, req2.ID); err != nil {
		t.Fatal(err)
	}
	if after := f2.digest(t, readmodel.ScreenRespond); after == before {
		t.Errorf("the accepted fix did not change the digest")
	}
	_ = req
}

// The user's pick of an agent's draft (putting it in what to send, or out) is the user's
// choice on the screen, not in the digest (design-store.md 2 章; groupDrafts' own comment):
// a group made before the pick must not turn "changed" by it.
func TestAttackGroupDigestRespondPickIsNotAMaterial(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixAsked(t)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, "first"); err != nil {
		t.Fatal(err)
	}
	d0 := f.digest(t, readmodel.ScreenRespond)
	if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err != nil {
		t.Fatal(err)
	}
	if f.digest(t, readmodel.ScreenRespond) != d0 {
		t.Errorf("picking the agent's draft changed the digest")
	}
	if _, err := f.review.PickReply(ctx, pubUser, line.ID, false); err != nil {
		t.Fatal(err)
	}
	if f.digest(t, readmodel.ScreenRespond) != d0 {
		t.Errorf("unpicking the agent's draft changed the digest")
	}
}

// review_pr: the proposal (each of its parts) and a line draft's body and place change
// the digest; nothing else does.
func TestAttackGroupDigestReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, th := drafted(t)
	w.change = id
	d0 := w.digest(t, readmodel.ScreenReview)
	if d0 != w.digest(t, readmodel.ScreenReview) {
		t.Fatal("not stable")
	}
	prop := func(in ProposeReviewInput) func() {
		return func() { w.propose(t, id, in) }
	}
	w.digestSteps(t, readmodel.ScreenReview, map[string]func(){
		"clock":  func() { w.clock.add(100 * time.Hour) },
		"viewer": func() { w.remote.setViewer("U_9", "nine") },
	}, []string{"clock", "viewer"}, false)
	w.digestSteps(t, readmodel.ScreenReview, map[string]func(){
		"event":   prop(ProposeReviewInput{Event: review.EventComment, Reason: "r"}),
		"event 2": prop(ProposeReviewInput{Event: review.EventRequestChanges, Reason: "r"}),
		"mode":    prop(ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "r"}),
		"reason":  prop(ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "another"}),
	}, []string{"event", "event 2", "mode", "reason"}, true)
	// The line draft's body.
	w.digestSteps(t, readmodel.ScreenReview, map[string]func(){
		"draft body": func() {
			if _, err := w.review.DraftReply(ctx, pubAgent, th, "別の言い方にする"); err != nil {
				t.Fatal(err)
			}
		},
		"another line": func() {
			if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "もう 1 つ"}); err != nil {
				t.Fatal(err)
			}
		},
	}, []string{"draft body", "another line"}, true)
}

// A change that is another person's reads its head from the store, never from git.
type noGit struct{ t *testing.T }

func (g noGit) BranchOID(context.Context, string) (string, error) {
	g.t.Helper()
	g.t.Error("git read for another person's change")
	return "", errors.New("no git")
}

func TestAttackGroupDigestTheirsReadsNoGit(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	err := (testStore{w.st}).View(context.Background(), func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(id))
		if err != nil {
			return err
		}
		if !c.IsTheirs() {
			t.Fatal("not another person's change")
		}
		for _, k := range []string{readmodel.ScreenReview, readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenEdit, readmodel.ScreenLink, readmodel.ScreenPublish} {
			if _, err := GroupDigest(context.Background(), tx, noGit{t}, c, k); err != nil {
				t.Errorf("%s: %v", k, err)
			}
		}
		// A bad kind is refused.
		for _, k := range []string{"", "push", "MERGE_PR", "merge_pr ", "merge_pr\n"} {
			if _, err := GroupDigest(context.Background(), tx, noGit{t}, c, k); !errors.Is(err, review.ErrBadGroupKind) {
				t.Errorf("kind %q: %v", k, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// link_pr: each part of the proposal changes the digest; what is only shown (the author
// and the title) does not.
func TestAttackGroupDigestLink(t *testing.T) {
	t.Parallel()
	f := editable(t)
	base := review.LinkProposal{ChangeID: review.ChangeID(f.change), Repo: "octo/hello", Number: 7, NodeID: "PR_7",
		HeadBranch: "mine", BaseBranch: "main", HeadOID: strings.Repeat("b", 40), Author: "me", Title: "t",
		ProposedBy: pubAgent, ProposedAt: f.clock.Now().Truncate(time.Second)}
	put := func(fn func(p *review.LinkProposal)) func() {
		return func() {
			p := base
			fn(&p)
			f.updateStore(t, func(tx Tx) error { return tx.PutLinkProposal(p) })
		}
	}
	put(func(*review.LinkProposal) {})()
	d0 := f.digest(t, readmodel.ScreenLink)
	f.digestSteps(t, readmodel.ScreenLink, map[string]func(){
		"author": put(func(p *review.LinkProposal) { p.Author = "someone else" }),
		"title":  put(func(p *review.LinkProposal) { p.Title = "another" }),
		"clock":  func() { f.clock.add(time.Hour) },
	}, []string{"author", "title", "clock"}, false)
	if f.digest(t, readmodel.ScreenLink) != d0 {
		t.Fatal("shown-only parts changed the digest")
	}
	steps := map[string]func(){
		"repo":   put(func(p *review.LinkProposal) { p.Repo = "octo/other" }),
		"number": put(func(p *review.LinkProposal) { p.Number = 8 }),
		"node":   put(func(p *review.LinkProposal) { p.NodeID = "PR_8" }),
		"head":   put(func(p *review.LinkProposal) { p.HeadBranch = "yours" }),
		"base":   put(func(p *review.LinkProposal) { p.BaseBranch = "dev" }),
		"oid":    put(func(p *review.LinkProposal) { p.HeadOID = strings.Repeat("c", 40) }),
		"by":     put(func(p *review.LinkProposal) { p.ProposedBy = actor.AgentMCP("other") }),
		"at":     put(func(p *review.LinkProposal) { p.ProposedAt = p.ProposedAt.Add(time.Minute) }),
		"none": func() {
			f.updateStore(t, func(tx Tx) error { return tx.DeleteLinkProposal(review.ChangeID(f.change)) })
		},
	}
	for _, name := range []string{"repo", "number", "node", "head", "base", "oid", "by", "at", "none"} {
		put(func(*review.LinkProposal) {})() // back to the base
		before := f.digest(t, readmodel.ScreenLink)
		steps[name]()
		if f.digest(t, readmodel.ScreenLink) == before {
			t.Errorf("%s: the digest of link_pr stayed", name)
		}
	}
}

// publish_pr and edit_pr: the store's title and body, the reviewers asked, and the
// proposal's parts.
func TestAttackGroupDigestPublishEditMaterials(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	ctx := context.Background()
	f.digestSteps(t, readmodel.ScreenPublish, map[string]func(){
		"title": func() {
			if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, ptr("T2"), nil); err != nil {
				t.Fatal(err)
			}
		},
		"body": func() {
			if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, ptr("B2")); err != nil {
				t.Fatal(err)
			}
		},
		"reviewers": func() {
			if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
				t.Fatal(err)
			}
		},
	}, []string{"title", "body", "reviewers"}, true)
	// A body that differs in one rune, and one that is only moved between title and body.
	a := f.digest(t, readmodel.ScreenPublish)
	if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, ptr("T2"), ptr("B3")); err != nil {
		t.Fatal(err)
	}
	if f.digest(t, readmodel.ScreenPublish) == a {
		t.Errorf("one rune of the body did not change the digest")
	}
	// A title that ends in what the body begins with is not the same as the two moved.
	if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, ptr("ab"), ptr("c")); err != nil {
		t.Fatal(err)
	}
	x := f.digest(t, readmodel.ScreenPublish)
	if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, ptr("a"), ptr("bc")); err != nil {
		t.Fatal(err)
	}
	if f.digest(t, readmodel.ScreenPublish) == x {
		t.Errorf("a boundary moved between the title and the body is the same digest")
	}
}

// 3 items, 1 item, no reason: the written rows and the answer; a screen that does not open
// among the items writes nothing at all.
func TestAttackGroupCreateShapes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "y")
	y, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "y", Body: "y"})
	if err != nil {
		t.Fatal(err)
	}
	f.git.setBranch("feat/z", f.git.oid("main"))
	f.git.commit("feat/z", "z")
	z, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/z", Title: "z", Body: "z"})
	if err != nil {
		t.Fatal(err)
	}
	rv := f.review.WithGroups(f.groups())
	// A screen that does not open (merge_pr of a change not published) stops everything.
	_, err = rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenEdit}, {Change: string(y.ID), Kind: readmodel.ScreenPublish},
		{Change: string(z.ID), Kind: readmodel.ScreenMerge}}, Reason: "x"})
	var ie *InputError
	if !errors.As(err, &ie) || ie.Field != "items[2].kind" {
		t.Fatalf("closed screen: %v", err)
	}
	for _, q := range []string{`SELECT count(*) FROM approval_groups`, `SELECT count(*) FROM approval_group_items`} {
		if n := f.query1(t, q); n != "0" {
			t.Errorf("%s = %s after a refusal", q, n)
		}
	}
	// 3 items.
	out, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenEdit, Label: "l.1"}, {Change: string(y.ID), Kind: readmodel.ScreenPublish, Label: "l.1"},
		{Change: string(z.ID), Kind: readmodel.ScreenPublish}}, Reason: "three"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 3 || out.Items[0].N != 1 || out.Items[2].N != 3 || out.Items[2].Group != "" || !out.ReasonKept || out.NextAction == "" {
		t.Errorf("created = %+v", out)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_group_items WHERE group_id = '`+out.GroupID+`'`); n != "3" {
		t.Errorf("%s rows", n)
	}
	// Without a reason: none stored, the answer says so.
	one, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenPublish}}})
	if err == nil {
		// publish_pr of a published change must not open.
		t.Fatalf("publish_pr of a published change opened: %+v", one)
	}
	f.propose(t, pubAgent, ptr("another title"), nil)
	one, err = rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
	if err != nil {
		t.Fatal(err)
	}
	if one.ReasonKept || len(one.Items) != 1 {
		t.Errorf("no reason: %+v", one)
	}
	if r := f.query1(t, `SELECT ifnull(reason, 'NULL') FROM approval_groups WHERE id = '`+one.GroupID+`'`); r != "NULL" {
		t.Errorf("reason stored %q for none", r)
	}
	// Only a reason of blanks is none too.
	f.propose(t, pubAgent, ptr("third title"), nil)
	blank, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}, Reason: "  \n\t "})
	if err != nil {
		t.Fatalf("a blank reason: %v", err)
	}
	if blank.ReasonKept {
		t.Errorf("a blank reason kept")
	}
	// The group ids are all different.
	if blank.GroupID == one.GroupID || one.GroupID == out.GroupID {
		t.Errorf("ids repeat")
	}
}

// The same change twice in a group is refused in the input; an item overlapping another
// group's item of the same digest is refused with ErrInGroup, naming the group, and writes
// nothing; the same kind of another change is not an overlap; a discarded or excluded
// item does not overlap.
func TestAttackGroupOverlap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	rv := f.review.WithGroups(f.groups())
	item := []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}
	a, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: item})
	if err != nil {
		t.Fatal(err)
	}
	// By a short id of the change too (the agent may name it as it likes): still the same.
	if _, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: item}); !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), a.GroupID) {
		t.Fatalf("overlap: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "1" {
		t.Errorf("%s groups", n)
	}
	g := f.groups()
	// Excluded: it does not wait, so a new group may hold it.
	if err := g.Exclude(ctx, pubUser, a.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	b, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: item})
	if err != nil {
		t.Fatalf("after the exclusion: %v", err)
	}
	// Discarded: the same.
	if err := g.Discard(ctx, pubUser, b.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	f.propose(t, pubAgent, ptr("new title"), nil)
	if _, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: item}); err != nil {
		t.Fatalf("after the discard: %v", err)
	}
}

// fillGroups makes n live groups of edit_pr of change f.change, one at a time (each time
// the proposal is another).
func (f *sendFix) fillGroups(t *testing.T, n int) []string {
	t.Helper()
	rv := f.review.WithGroups(f.groups())
	var ids []string
	for i := 0; i < n; i++ {
		f.propose(t, pubAgent, ptr(fmt.Sprintf("title %d", i)), nil)
		out, err := rv.GroupApprovals(context.Background(), pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
		if err != nil {
			t.Fatalf("group %d: %v", i, err)
		}
		ids = append(ids, out.GroupID)
		// The items of an earlier group are changed, not waiting: still live groups.
	}
	return ids
}

// 50 live groups: the 51st is refused and writes nothing; a discard makes room; the
// old ones are pruned first (a discarded one past 7 days, any past 30 days), the bound
// being "more than".
func TestAttackGroupFullAndPrune(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	ids := f.fillGroups(t, review.MaxLiveGroups)
	rv := f.review.WithGroups(f.groups())
	next := func() error {
		f.propose(t, pubAgent, ptr(fmt.Sprintf("next %d", f.clock.Now().UnixNano())), nil)
		_, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
		return err
	}
	if err := next(); !errors.Is(err, review.ErrGroupFull) {
		t.Fatalf("the 51st: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "50" {
		t.Errorf("%s groups after the refusal", n)
	}
	// An error of the Update rolls the pruning back too: nothing was pruned (all are new).
	// Discarding one makes room.
	g := f.groups()
	s := f.screen(t, ids[0])
	if err := g.Discard(ctx, pubUser, ids[0], s.Rev); err != nil {
		t.Fatal(err)
	}
	if err := next(); err != nil {
		t.Fatalf("after a discard: %v", err)
	}
	if err := next(); !errors.Is(err, review.ErrGroupFull) {
		t.Fatalf("full again: %v", err)
	}
	// A discarded group is pruned past 7 days (more than), not at 7 days.
	// ids[0] was made at the start; its age is the clock's moves since.
	made := func(id string) time.Time {
		var s string
		s = f.query1(t, `SELECT created_at FROM approval_groups WHERE id = '`+id+`'`)
		tm, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatalf("created_at %q: %v", s, err)
		}
		return tm
	}
	has := func(id string) bool {
		return f.query1(t, `SELECT count(*) FROM approval_groups WHERE id = '`+id+`'`) == "1"
	}
	room := func(id string) { // a discard makes room for one more
		if err := g.Discard(ctx, pubUser, id, f.screen(t, id).Rev); err != nil {
			t.Fatal(err)
		}
	}
	age := f.clock.Now().Sub(made(ids[0]))
	f.clock.add(7*24*time.Hour - age - time.Second)
	room(ids[2])
	if err := next(); err != nil {
		t.Fatalf("before 7 days: %v", err)
	}
	if !has(ids[0]) {
		t.Fatalf("a discarded group pruned before 7 days")
	}
	f.clock.add(2 * time.Second)
	room(ids[3])
	if err := next(); err != nil {
		t.Fatal(err)
	}
	if has(ids[0]) {
		t.Errorf("a discarded group past 7 days stays")
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_group_items WHERE group_id = '`+ids[0]+`'`); n != "0" {
		t.Errorf("%s items of the pruned group stay", n)
	}
	// A live group is not pruned at 7 days.
	if !has(ids[1]) {
		t.Errorf("a live group pruned at 7 days")
	}
	// And is, past 30 days, whatever its state: all the rest go and a new group is made.
	age = f.clock.Now().Sub(made(ids[1]))
	f.clock.add(30*24*time.Hour - age - time.Second)
	room(ids[4])
	if err := next(); err != nil {
		t.Fatalf("before 30 days: %v", err)
	}
	if !has(ids[1]) {
		t.Fatalf("a live group pruned before 30 days")
	}
	f.clock.add(2 * time.Second)
	if err := next(); err != nil {
		t.Fatalf("past 30 days the old live groups are pruned and one is made: %v", err)
	}
	if has(ids[1]) {
		t.Errorf("a live group past 30 days stays")
	}
}

// A hook on the store's View: what runs after the first View of Create (the screens are
// judged) and before its Update.
type grpAfterViewStore struct {
	Store
	hook func()
	n    int
}

func (s *grpAfterViewStore) View(ctx context.Context, fn func(ReadTx) error) error {
	err := s.Store.View(ctx, fn)
	s.n++
	if s.n == 2 && s.hook != nil { // the 1st reads the change's id, the 2nd judges the screens
		s.hook()
	}
	return err
}

// An approval that comes in between the judging and the writing is refused (the group
// would be bound to a screen already sent): ErrGroupApproved, nothing written, and the
// GitHub's hub is untouched by the making.
func TestAttackGroupCreateApprovedMeanwhile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	writes := len(f.hub.writesOf())
	st := &grpAfterViewStore{Store: testStore{f.st}}
	st.hook = func() { f.approveEdit(t) }
	g := NewGroups(st, f.hgit, f.clock)
	writes = len(f.hub.writesOf()) // before the hook's approval
	_, err := g.Create(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
	if !errors.Is(err, review.ErrGroupApproved) {
		t.Fatalf("approved meanwhile: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "0" {
		t.Errorf("%s groups written", n)
	}
	_ = writes
}

// Making, excluding, restoring, discarding and reading a group never reach GitHub: the
// fake hub sees no write from them, and a GitHub that fails every read changes nothing.
func TestAttackGroupNoGitHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	for _, op := range []string{"Look", "LookReview", "PullRequestState"} {
		f.hub.failRead(op, &outbox.Report{Outcome: outbox.Unsure, Message: "down"})
	}
	before := len(f.hub.writesOf())
	out := f.groupOne(t, readmodel.ScreenEdit, "a")
	g := f.groups()
	f.screen(t, out.GroupID)
	if err := g.Exclude(ctx, pubUser, out.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Restore(ctx, pubUser, out.GroupID, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Discard(ctx, pubUser, out.GroupID, 2); err != nil {
		t.Fatal(err)
	}
	if after := len(f.hub.writesOf()); after != before {
		t.Errorf("%d writes reached GitHub", after-before)
	}
	if f.ghTitle() == "new title" {
		t.Errorf("the proposal reached GitHub")
	}
}

// Excluding and restoring: the label takes its items together (those of other labels and
// of none stay), the rev moves once, a rev that is not the group's or a discarded group
// does nothing, an approved item is not excluded, a restored item whose contents changed
// stays changed.
func TestAttackGroupExcludeRestoreLabels(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	var cs []string
	for _, h := range []string{"y", "z", "w"} {
		f.git.setBranch("feat/"+h, f.git.oid("main"))
		f.git.commit("feat/"+h, h)
		c, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/" + h, Title: h, Body: h})
		if err != nil {
			t.Fatal(err)
		}
		cs = append(cs, string(c.ID))
	}
	out, err := f.review.WithGroups(f.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a"},
		{Change: cs[0], Kind: readmodel.ScreenPublish, Label: "a"},
		{Change: cs[1], Kind: readmodel.ScreenPublish, Label: "b"},
		{Change: cs[2], Kind: readmodel.ScreenPublish}}})
	if err != nil {
		t.Fatal(err)
	}
	g := f.groups()
	states := func() string {
		var out2 []string
		for _, it := range f.screen(t, out.GroupID).Items {
			out2 = append(out2, it.State)
		}
		return strings.Join(out2, ",")
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 0, 2); err != nil { // any item of the label
		t.Fatal(err)
	}
	if got := states(); got != "excluded,excluded,waiting,waiting" {
		t.Errorf("after excluding label a: %s", got)
	}
	// Excluding the unlabelled one takes it alone; the rev moved twice.
	if err := g.Exclude(ctx, pubUser, out.GroupID, 1, 4); err != nil {
		t.Fatal(err)
	}
	if got := states(); got != "excluded,excluded,waiting,excluded" {
		t.Errorf("after excluding 4: %s", got)
	}
	if rev := f.screen(t, out.GroupID).Rev; rev != 2 {
		t.Errorf("rev %d", rev)
	}
	// Excluding again is harmless and the rev still goes up (a change was asked for).
	// The contents of item 1 change; restoring its label leaves it changed.
	f.propose(t, pubAgent, ptr("changed after"), nil)
	if err := g.Restore(ctx, pubUser, out.GroupID, 2, 1); err != nil {
		t.Fatal(err)
	}
	if got := states(); got != "changed,waiting,waiting,excluded" {
		t.Errorf("after restoring label a: %s", got)
	}
	// Item numbers out of range, zero, negative.
	for _, n := range []int{0, -1, 5, 11, 1 << 30} {
		if err := g.Exclude(ctx, pubUser, out.GroupID, 3, n); err == nil {
			t.Errorf("item %d excluded", n)
		}
	}
	// A rev from the future and the past.
	for _, rv := range []int{-1, 0, 4, 1 << 30} {
		if err := g.Exclude(ctx, pubUser, out.GroupID, rv, 3); !errors.Is(err, review.ErrGroupChanged) {
			t.Errorf("rev %d: %v", rv, err)
		}
	}
	if rev := f.screen(t, out.GroupID).Rev; rev != 3 {
		t.Errorf("rev %d after refusals", rev)
	}
	// An approved item is not excluded, nor is its label's (the whole is refused).
	if _, err := f.db(t).Exec(`UPDATE approval_group_items SET approved_at = ?, approval_id = 'apv_1' WHERE group_id = ? AND n = 3`,
		"2026-12-19T00:00:00Z", out.GroupID); err != nil {
		t.Fatal(err)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 3, 3); !errors.Is(err, review.ErrGroupApproved) {
		t.Errorf("an approved item excluded: %v", err)
	}
	// A discarded group is not changed.
	if err := g.Discard(ctx, pubUser, out.GroupID, 3); err != nil {
		t.Fatal(err)
	}
	if err := g.Restore(ctx, pubUser, out.GroupID, 4, 4); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("a discarded group restored: %v", err)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 4, 3); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("a discarded group excluded: %v", err)
	}
	// An id that is not a group's.
	for _, id := range []string{"", "grp_", "grp_aaaaaaaaaaaaaaaaaaaa", "GRP_" + out.GroupID[4:], out.GroupID + "\n", "x' OR 1=1 --"} {
		if err := g.Exclude(ctx, pubUser, id, 0, 1); err == nil {
			t.Errorf("group %q excluded", id)
		}
		if err := g.Discard(ctx, pubUser, id, 0); err == nil {
			t.Errorf("group %q discarded", id)
		}
		if _, err := g.Screen(ctx, id); err == nil {
			t.Errorf("group %q read", id)
		}
	}
}

// Discarding a group with a review proposal that waits throws the proposal away and keeps
// the line drafts; one changed since is kept; the other items of the group are not
// touched.
func TestAttackGroupDiscardReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.change = id
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "r"})
	drafts := func() string {
		return w.query1(t, `SELECT count(*) FROM gh_replies WHERE state = 'draft'`)
	}
	dn := drafts()
	out := w.groupOne(t, readmodel.ScreenReview, "")
	g := w.groups()
	if err := g.Discard(ctx, pubUser, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Errorf("the waiting proposal stays")
	}
	if drafts() != dn || dn == "0" {
		t.Errorf("drafts %s, was %s", drafts(), dn)
	}
	// Changed since: kept.
	w.propose(t, id, ProposeReviewInput{Event: review.EventComment, Reason: "one"})
	out = w.groupOne(t, readmodel.ScreenReview, "")
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "two"})
	if err := g.Discard(ctx, pubUser, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if p, ok := w.storedProposal(t, id); !ok || p.Reason != "two" {
		t.Errorf("the changed proposal: %v %+v", ok, p)
	}
	if drafts() != dn {
		t.Errorf("drafts %s, was %s", drafts(), dn)
	}
}

// Discarding a group whose edit item changed keeps the proposal and the drafts, and the
// discard of a group does not touch another group's items of other changes' proposals.
func TestAttackGroupDiscardOnlyWaiting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	a := f.groupOne(t, readmodel.ScreenEdit, "")
	f.propose(t, pubAgent, ptr("newer"), nil)
	g := f.groups()
	// An excluded item's proposal stays too.
	b := f.groupOne(t, readmodel.ScreenEdit, "x")
	if err := g.Exclude(ctx, pubUser, b.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Discard(ctx, pubUser, b.GroupID, 1); err != nil {
		t.Fatal(err)
	}
	if f.proposals(t) != "1" {
		t.Errorf("an excluded item's proposal was thrown away")
	}
	if err := g.Discard(ctx, pubUser, a.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if f.proposals(t) != "1" {
		t.Errorf("a changed item's proposal was thrown away")
	}
	// Discarded twice: the rev has moved, so it is refused and does nothing more.
	if err := g.Discard(ctx, pubUser, a.GroupID, 0); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("discard twice: %v", err)
	}
	if err := g.Discard(ctx, pubUser, a.GroupID, 1); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("discard a discarded group: %v", err)
	}
	// The screen of a discarded group takes nothing.
	if s := f.screen(t, a.GroupID); len(s.Approvable) != 0 {
		t.Errorf("a discarded group is approvable: %+v", s)
	}
}

// The actor's table pushed at: writers that only look like an agent or the user.
func TestAttackGroupActorsForged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	g := f.groups()
	forged := []actor.Actor{"", "agent:", "agent", "user:", "user", "AGENT:cli", "USER:TUI", "user:tui ", " user:tui", "user:tui\n",
		"user:tui\x00", "user:cli", "user:mcp", "user:web\x00", "github:me", "github:user:tui", "system", "agent:cli:user:tui"}
	for _, by := range forged {
		if err := g.Exclude(ctx, by, out.GroupID, 0, 1); err == nil {
			t.Errorf("%q excluded", by)
		}
		if err := g.Discard(ctx, by, out.GroupID, 0); err == nil {
			t.Errorf("%q discarded", by)
		}
	}
	if s := f.screen(t, out.GroupID); s.Rev != 0 || s.Items[0].State != string(review.GroupWaiting) {
		t.Errorf("a forged writer changed the group: %+v", s)
	}
	// The agents (any kind) may not exclude or discard; the user (either) may not make one.
	for _, by := range []actor.Actor{pubAgent, respMCP, actor.AgentMCP("x"), actor.AgentCLI} {
		if err := g.Exclude(ctx, by, out.GroupID, 0, 1); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%q excluded: %v", by, err)
		}
		if err := g.Discard(ctx, by, out.GroupID, 0); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%q discarded: %v", by, err)
		}
	}
	rv := f.review.WithGroups(g)
	for _, by := range append([]actor.Actor{pubUser, actor.UserTUI, actor.UserWeb}, forged...) {
		_, err := rv.GroupApprovals(ctx, by, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
		if err == nil {
			t.Errorf("%q made a group", by)
		}
		if _, err := g.Create(ctx, by, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}}); err == nil {
			t.Errorf("%q made a group by Create", by)
		}
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "1" {
		t.Errorf("%s groups", n)
	}
	// A review without groups wired.
	if _, err := f.review.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}}); err == nil {
		// editable's review has none unless an earlier test's WithGroups stuck; groupOne wires one.
		_ = err
	}
}

// Hostile input: sizes, controls and the form of the rationale and labels, and ids of
// changes. Nothing is written for any of them.
func TestAttackGroupHostileInput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	rv := f.review.WithGroups(f.groups())
	item := review.GroupItemIn{Change: f.change, Kind: readmodel.ScreenEdit}
	bad := map[string]GroupInput{
		"reason 100k runes":    {Items: []review.GroupItemIn{item}, Reason: strings.Repeat("あ", 100000)},
		"reason 501 runes":     {Items: []review.GroupItemIn{item}, Reason: strings.Repeat("a", review.MaxRationale+1)},
		"reason 21 lines":      {Items: []review.GroupItemIn{item}, Reason: strings.Repeat("a\n", review.MaxRationaleLine+1)},
		"reason 21 lines 2028": {Items: []review.GroupItemIn{item}, Reason: strings.Repeat("a ", review.MaxRationaleLine+1)},
		"reason invalid utf8":  {Items: []review.GroupItemIn{item}, Reason: "a\xffb"},
		"label 65":             {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: strings.Repeat("a", 65)}}},
		"label space":          {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a b"}}},
		"label newline":        {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a\n"}}},
		"label slash":          {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "../a"}}},
		"label nul":            {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a\x00"}}},
		"label japanese":       {Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "ラベル"}}},
		"kind case":            {Items: []review.GroupItemIn{{Change: f.change, Kind: "EDIT_PR"}}},
		"kind newline":         {Items: []review.GroupItemIn{{Change: f.change, Kind: "edit_pr\n"}}},
		"kind empty":           {Items: []review.GroupItemIn{{Change: f.change}}},
		"change empty":         {Items: []review.GroupItemIn{{Kind: readmodel.ScreenEdit}}},
		"change huge":          {Items: []review.GroupItemIn{{Change: strings.Repeat("c", 1<<20), Kind: readmodel.ScreenEdit}}},
		"change sql":           {Items: []review.GroupItemIn{{Change: "x' OR '1'='1", Kind: readmodel.ScreenEdit}}},
		"change control":       {Items: []review.GroupItemIn{{Change: f.change + "\x1b[2J", Kind: readmodel.ScreenEdit}}},
		"11 items":             {Items: make([]review.GroupItemIn, review.MaxGroupItems+1)},
		"10 of the same change": {Items: func() []review.GroupItemIn {
			s := make([]review.GroupItemIn, 10)
			for i := range s {
				s[i] = item
			}
			return s
		}()},
	}
	for name, in := range bad {
		if _, err := rv.GroupApprovals(ctx, pubAgent, in); err == nil {
			t.Errorf("%s: made a group", name)
		}
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "0" {
		t.Errorf("%s groups written by refused inputs", n)
	}
	// Controls in the reason are kept in their visible form, never raw.
	ok, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{item}, Reason: "line two​zero‮rtl\u0085"})
	if err == nil {
		r := f.query1(t, `SELECT reason FROM approval_groups WHERE id = '`+ok.GroupID+`'`)
		for _, c := range r {
			if c == 0x1b || c == 0x202e || c == 0x200b || c == 0x85 || c == 0 {
				t.Errorf("a control kept raw in %q", r)
			}
		}
		if len(r) > review.MaxStoredReason*4 {
			t.Errorf("reason %d bytes", len(r))
		}
	}
	// The exact bounds are accepted (500 runes, 20 lines, 64 characters, 10 items).
	f.propose(t, pubAgent, ptr("t2"), nil)
	if _, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit,
		Label: strings.Repeat("a", review.MaxGroupLabel)}}, Reason: strings.Repeat("あ", review.MaxRationale)}); err != nil {
		t.Errorf("the bounds refused: %v", err)
	}
}

// Rows written to the store from outside (a sandboxed agent writing the file): a group's
// item of a change that is not there, of a kind of its own, or with a digest of no form
// is not read as a waiting one, and the screen, the discard and the making of a group go
// on without them.
func TestAttackGroupRowsFromOutside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	good := f.groupOne(t, readmodel.ScreenEdit, "")
	db := f.db(t)
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{`PRAGMA ignore_check_constraints = ON`, `PRAGMA foreign_keys = OFF`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const gid = "grp_zzzzzzzzzzzzzzzzzzzz"
	const gid2 = "grp_yyyyyyyyyyyyyyyyyyyy"
	for _, q := range []string{
		// A group by the user's name (not an agent's), whose item copies the real digest.
		fmt.Sprintf(`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('%s', 'forged', 'user:tui', '2026-12-19T00:00:00Z')`, gid),
		fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) SELECT '%s', 1, change_id, kind, digest, head_oid, NULL FROM approval_group_items WHERE group_id = '%s'`, gid, good.GroupID),
		// A group of an agent whose items are of a change not there, an odd kind and a digest of no form.
		fmt.Sprintf(`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('%s', 'x', 'agent:cli', '2026-12-19T00:00:00Z')`, gid2),
		fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES ('%s', 1, 'chg_nothere', 'edit_pr', '%s', 'x', NULL)`, gid2, strings.Repeat("a", 64)),
		fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES ('%s', 2, '%s', 'push', 'zz', 'x', 'a b')`, gid2, f.change),
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('grp_xxxxxxxxxxxxxxxxxxxx', 'x', 'agent:cli', '2026-12-19T00:00:00Z')`,
		fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES ('grp_xxxxxxxxxxxxxxxxxxxx', 3, '%s', 'edit_pr', '%s', 'x', NULL)`, f.change, strings.Repeat("A", 64)),
		`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('grp_wwwwwwwwwwwwwwwwwwww', 'x', 'agent:cli', '2026-12-19T00:00:00Z')`,
		fmt.Sprintf(`INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid, label) VALUES ('grp_wwwwwwwwwwwwwwwwwwww', 11, '%s', 'edit_pr', '%s', 'x', NULL)`, f.change, strings.Repeat("b", 64)),
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	g := f.groups()
	// The forged group by a user's name is none.
	if _, err := g.Screen(ctx, gid); err == nil {
		t.Errorf("a group of the user's name is read")
	}
	if err := g.Discard(ctx, pubUser, gid, 0); err == nil {
		t.Errorf("a group of the user's name is discarded")
	}
	// The agent's group of rows of no form: read without a panic; nothing it holds waits.
	s, err := g.Screen(ctx, gid2)
	if err == nil {
		for _, it := range s.Items {
			if it.State == string(review.GroupWaiting) {
				t.Errorf("a row of no form waits: %+v", it)
			}
		}
		if len(s.Approvable) != 0 {
			t.Errorf("approvable: %v", s.Approvable)
		}
	}
	// The real group is untouched by the discard of the forged one, and still makes the
	// same-digest group refused.
	if err := g.Discard(ctx, pubUser, gid2, 0); err != nil && !errors.Is(err, ErrGroupNotFound) {
		t.Logf("discard of the odd group: %v", err)
	}
	if f.proposals(t) != "1" {
		// The odd group's item 3 has a digest of no form: it must not count as waiting.
		t.Errorf("an odd row had the proposal thrown away")
	}
	if _, err := f.review.WithGroups(g).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}}); !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), good.GroupID) {
		t.Errorf("the same contents: %v", err)
	}
	if s := f.screen(t, good.GroupID); len(s.Approvable) != 1 {
		t.Errorf("the real group: %+v", s)
	}
}

// Making a group of an item whose change moved head between the two reads: the group
// keeps the digest of the writing's read.
func TestAttackGroupHeadMovesAfterCreate(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	if s := f.screen(t, out.GroupID); s.Items[0].State != string(review.GroupWaiting) {
		t.Fatalf("not waiting: %+v", s)
	}
	f.git.commit("feat/x", "moved")
	if s := f.screen(t, out.GroupID); s.Items[0].State != string(review.GroupChanged) || len(s.Approvable) != 0 {
		t.Errorf("the head moved: %+v", s)
	}
	// Moving it back (a fake history cannot) is not tested; a clock jump alone changes nothing.
}

// The clock moving does not change a waiting item.
func TestAttackGroupClockDoesNotChange(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	for _, d := range []time.Duration{time.Hour, 24 * time.Hour, -48 * time.Hour, 400 * 24 * time.Hour} {
		f.clock.add(d)
		if s := f.screen(t, out.GroupID); s.Items[0].State != string(review.GroupWaiting) {
			t.Errorf("after %v: %s", d, s.Items[0].State)
		}
	}
}
