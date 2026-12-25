package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The tables of the kinds of confirmation screens have every kind, and say of each what is
// written here by hand (openspec/changes/archive/2026-12-25-approval-flow design.md 2.2). readmodel's list is
// checked in its own package (screen_kinds_test.go). What each kind may be approved in, and
// its permission, is TestScreenRange's.

// kindFacts is every kind, in the order of review.GroupKinds.
var kindFacts = []struct {
	kind    string
	pv      readmodel.Screen
	picks   bool // something can be picked on it in the browser
	discard bool // it has a proposal thrown away with its group: the same by hand in internal/tui's TestDiscardTextKinds
	plan    bool // it has an outbox plan
	solo    bool // it waits in no group: not in review.GroupKinds, no digest of a group
	tuiOnly bool // the browser does not approve it
}{
	{kind: "publish_pr", pv: readmodel.PublishPreview{}, picks: true, plan: true},
	{kind: "respond_pr", pv: readmodel.RespondPreview{}, picks: true, plan: true},
	{kind: "merge_pr", pv: readmodel.MergePreview{}, picks: true, plan: true},
	{kind: "review_pr", pv: readmodel.ReviewPreview{}, picks: true, discard: true, plan: true},
	{kind: "edit_pr", pv: readmodel.EditPreview{}, discard: true, plan: true},
	{kind: "link_pr", pv: readmodel.LinkPreview{}, discard: true},
	// After review.GroupKinds': the kinds that wait in no group (#367).
	{kind: "align_base", pv: readmodel.AlignBasePreview{}, solo: true},
	// artifact_pr (#387) is in no group and not in the browser. Its screenFlow's prepare
	// refuses: its screen is of one proposal, opened by the proposal's name (never by a
	// change's id alone).
	{kind: "artifact_pr", pv: readmodel.ArtifactPreview{}, plan: true, solo: true, tuiOnly: true},
}

func TestScreenKindTables(t *testing.T) {
	t.Parallel()
	const solos = 2
	if len(screenKinds) != len(kindFacts) || len(review.GroupKinds) != len(kindFacts)-solos {
		t.Fatalf("%d kinds in the table, %d in review.GroupKinds, want %d (%d in no group)", len(screenKinds), len(review.GroupKinds),
			len(kindFacts), solos)
	}
	// The rows a group may approve are review.GroupKinds, in its order: no more, no fewer.
	var grouped []string
	for _, k := range screenKinds {
		if k.group {
			grouped = append(grouped, k.name)
		}
	}
	if !slices.Equal(grouped, review.GroupKinds) {
		t.Fatalf("the rows with group are %v, review.GroupKinds %v", grouped, review.GroupKinds)
	}
	p := newPubFix(t).publish
	ctx := context.Background()
	for i, want := range kindFacts {
		k := screenKinds[i]
		grouped := ""
		if i < len(review.GroupKinds) {
			grouped = review.GroupKinds[i]
		}
		if k.name != want.kind || (grouped != want.kind) != want.solo || want.solo != (grouped == "") {
			t.Errorf("kind %d is %s in the table, %q in review.GroupKinds, want %s", i, k.name, grouped, want.kind)
			continue
		}
		// A kind in no group has nothing a group's digest is made of, and is not approved in one.
		if k.op == "" || (k.materials == nil) != want.solo || k.group == want.solo || k.web == want.tuiOnly || webKind(k.name) != k.web {
			t.Errorf("%s: a column is not written: %+v", k.name, k)
		}
		if (k.picks != nil) != want.picks || (k.discard != nil) != want.discard {
			t.Errorf("%s: picks %v, discard %v", k.name, k.picks != nil, k.discard != nil)
		}
		// The merge and the base's alignment are approved on their own screens only (#419).
		if alone := k.name == "merge_pr" || k.name == "align_base"; (k.seen == nil) != alone {
			t.Errorf("%s: what was seen of it is asked: %v", k.name, k.seen != nil)
		} else if op, err := k.opIn(want.pv, approvedIn{together: true}); (err != nil) != alone || !alone && op != k.op {
			t.Errorf("%s with others: %q, %v", k.name, op, err)
		}
		flow, ok := p.screenFlow(k.name)
		if !ok || flow.prepare == nil || (flow.plan != nil) != want.plan {
			t.Errorf("%s: flow %v, prepare %v, plan %v", k.name, ok, flow.prepare != nil, flow.plan != nil)
			continue
		}
		// Each row takes its own type of screen, and no other's.
		for _, other := range kindFacts {
			own, bad := other.kind == want.kind, i18n.Errorf(tBadScreen, other.pv).Error()
			if k.is(other.pv) != own {
				t.Errorf("%s takes %T: %v", k.name, other.pv, !own)
			}
			if _, ok := screenInOf(k.name, other.pv); ok != own {
				t.Errorf("the screen of %s with %T: %v", k.name, other.pv, ok)
			}
			if flow.plan == nil {
				continue
			}
			// (Its own, of zero values, is refused for another reason.)
			if _, err := flow.plan(ctx, other.pv, planIn{}); err == nil || (err.Error() == bad) == own {
				t.Errorf("the plan of %s with %T: %v", k.name, other.pv, err)
			}
		}
	}
	for _, kind := range []string{"", "ff", "publish", "Publish_pr"} {
		_, named := kindNamed(kind)
		_, flow := p.screenFlow(kind)
		if named || flow || webKind(kind) {
			t.Errorf("%q is a kind: %v %v", kind, named, flow)
		}
	}
	// link_pr is approved by its own way only (Sync.planLink).
	if _, err := p.planOf(ctx, readmodel.LinkPreview{}, planIn{}); err == nil || err.Error() != i18n.Errorf(tBadScreen, readmodel.LinkPreview{}).Error() {
		t.Errorf("link_pr has an outbox plan: %v", err)
	}
	// Nor has align_base (Sync.approveAlign), which no group's approval takes.
	pv := readmodel.AlignBasePreview{}
	if _, err := p.planOf(ctx, pv, planIn{}); err == nil || err.Error() != i18n.Errorf(tBadScreen, pv).Error() {
		t.Errorf("align_base has an outbox plan: %v", err)
	}
	k, _ := kindNamed(readmodel.ScreenAlignBase)
	if _, err := k.opIn(pv, approvedIn{group: true}); err == nil {
		t.Error("align_base is approved in a group")
	}
	if op, err := k.opIn(pv, approvedIn{web: true}); err != nil || op != actor.OpApproveAlignBase {
		t.Errorf("align_base in the browser: %v, %v", op, err)
	}
	// artifact_pr is approved alone in the TUI only: not in a group, not in the browser.
	apv := readmodel.ArtifactPreview{}
	bad := i18n.Errorf(tBadScreen, apv).Error()
	k, _ = kindNamed(readmodel.ScreenArtifact)
	for _, in := range []approvedIn{{group: true}, {web: true}, {group: true, web: true}} {
		if op, err := k.opIn(apv, in); err == nil || err.Error() != bad || op != "" {
			t.Errorf("artifact_pr approved in %+v: %q, %v", in, op, err)
		}
		if op, err := opOf(apv, in); err == nil || op != "" {
			t.Errorf("artifact_pr's permission in %+v: %q, %v", in, op, err)
		}
	}
	if op, err := k.opIn(apv, approvedIn{}); err != nil || op != actor.OpApproveArtifact {
		t.Errorf("artifact_pr alone in the TUI: %q, %v", op, err)
	}
	// Its screen is not made by the entry the kinds share, and one that did not read GitHub
	// (approval show's) has no plan.
	flow, _ := p.screenFlow(readmodel.ScreenArtifact)
	if pv, err := flow.prepare(ctx, actor.UserTUI, "chg_x", false); pv != nil || !errors.Is(err, ErrArtifactByName) {
		t.Errorf("artifact_pr's screen is made: %#v, %v", pv, err)
	}
	if pl, err := p.planOf(ctx, apv, planIn{}); pl != nil || !errors.Is(err, ErrChanged) {
		t.Errorf("artifact_pr has a plan: %v, %v", pl, err)
	}
}

// Each kind's screen is written in the kind's own field of what the browser's is made of.
func TestScreenInOfPutsInItsField(t *testing.T) {
	t.Parallel()
	for _, f := range kindFacts {
		in, _ := screenInOf(f.kind, f.pv)
		got := map[string]bool{"publish_pr": in.Publish != nil, "respond_pr": in.Respond != nil, "merge_pr": in.Merge != nil,
			"review_pr": in.Review != nil, "edit_pr": in.Edit != nil, "link_pr": in.LinkRead != nil, "align_base": in.Align != nil,
			"artifact_pr": len(in.Artifacts) > 0}
		for kind, set := range got {
			if set != (kind == f.kind) {
				t.Errorf("%s: the field of %s is set: %v", f.kind, kind, set)
			}
		}
	}
}

// A row that forgets to say where its kind may be approved is approved alone in the TUI only.
func TestScreenKindNotWrittenIsRefused(t *testing.T) {
	t.Parallel()
	pv := readmodel.MergePreview{}
	bad := i18n.Errorf(tBadScreen, pv).Error()
	for _, tc := range []struct {
		row  screenRow[readmodel.MergePreview]
		in   approvedIn
		want bool
	}{
		{in: approvedIn{}, want: true},
		{in: approvedIn{group: true}},
		{in: approvedIn{web: true}},
		{row: screenRow[readmodel.MergePreview]{group: true}, in: approvedIn{group: true}, want: true},
		{row: screenRow[readmodel.MergePreview]{group: true}, in: approvedIn{group: true, web: true}},
		{row: screenRow[readmodel.MergePreview]{web: true}, in: approvedIn{web: true}, want: true},
		{row: screenRow[readmodel.MergePreview]{web: true}, in: approvedIn{group: true, web: true}},
	} {
		tc.row.op = actor.OpApproveMerge
		op, err := kindOf(tc.row).opIn(pv, tc.in)
		if tc.want != (err == nil && op == actor.OpApproveMerge) || err != nil && (err.Error() != bad || op != "") {
			t.Errorf("group %v, web %v approved in %+v: %q, %v", tc.row.group, tc.row.web, tc.in, op, err)
		}
	}
}

// Discarding a group throws away link_pr's own proposal.
func TestGroupDiscardLink(t *testing.T) {
	t.Parallel()
	f := linkable(t)
	proposals := func() string {
		return f.query1(t, `SELECT count(*) FROM link_proposals WHERE change_id = '`+f.change+`'`)
	}
	out := f.groupOne(t, readmodel.ScreenLink, "")
	if proposals() != "1" {
		t.Fatal("no proposal to throw away")
	}
	if err := f.groups().Discard(context.Background(), pubUser, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if n := proposals(); n != "0" {
		t.Errorf("%s proposals stay", n)
	}
}

// The browser's screens to respond and to review open again after a send that failed.
func TestWebScreenApprovesAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	again := func(t *testing.T, f *sendFix, change, kind string) readmodel.Screen {
		t.Helper()
		f.exec(t, `UPDATE outbox SET state = 'failed' WHERE change_id = '`+change+`'`)
		in, err := f.publish.WebScreenAgain(ctx, actor.UserWeb, change, kind, WebPicks{})
		if err != nil || !in.Screen.Opens {
			t.Fatalf("%s does not open again: %v, %v", kind, in.Screen.WhyNot, err)
		}
		return in.Preview
	}
	t.Run("respond_pr", func(t *testing.T) {
		t.Parallel()
		f, pv := respondScreen(t)
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		if pv, ok := again(t, f, f.change, readmodel.ScreenRespond).(readmodel.RespondPreview); !ok || !pv.Reapprove {
			t.Errorf("not one approved again: %v", ok)
		}
	})
	t.Run("review_pr", func(t *testing.T) {
		t.Parallel()
		w, pv := reviewScreen(t)
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		if pv, ok := again(t, w.sendFix, w.id, readmodel.ScreenReview).(readmodel.ReviewPreview); !ok || !pv.Reapprove {
			t.Errorf("not one approved again: %v", ok)
		}
	})
}

// The browser's screen to respond opens with what cannot be stacked put out.
func TestWebScreenUnpicksBlocked(t *testing.T) {
	t.Parallel()
	f, pv := respondScreen(t)
	f.hub.setPending(1, &hubPending{id: "PRR_p", commit: pv.GitHubOID})
	f.publish.WithSendMode(readmodel.SendPending)
	in, err := f.publish.WebScreenAgain(context.Background(), actor.UserWeb, f.change, readmodel.ScreenRespond, WebPicks{})
	if err != nil || in.Preview == nil {
		t.Fatalf("does not open: %v, %v", in.Screen.WhyNot, err)
	}
	blocked, got := 0, in.Preview.(readmodel.RespondPreview)
	for _, r := range got.Replies {
		if got.BlockedBody(r) {
			blocked++
			if r.Selected {
				t.Errorf("%s is picked", r.ThreadID)
			}
		}
	}
	if blocked == 0 {
		t.Error("nothing is blocked: the test shows nothing")
	}
}

// Picks are put only on the kinds that have some, a cleanup only on the screen to merge.
func TestApplyWebPicksOfOtherKinds(t *testing.T) {
	t.Parallel()
	cleanup, method := WebPicks{Cleanup: map[string]bool{"base": true}}, WebPicks{Method: "MERGE"}
	screens := map[string]readmodel.Screen{"nil": nil, "a pointer": &readmodel.MergePreview{}}
	for _, f := range kindFacts {
		if f.kind != "merge_pr" {
			screens[f.kind] = f.pv
		}
	}
	for name, pv := range screens {
		for _, tc := range []struct {
			w    WebPicks
			want error
		}{{cleanup, badPick(PickCleanup)}, {method, badPick("")}} {
			got, err := ApplyWebPicks(pv, tc.w)
			if got != nil || !errors.Is(err, ErrBadPick) || err.Error() != tc.want.Error() {
				t.Errorf("%s with %+v: %v, %v, want %v", name, tc.w, got, err, tc.want)
			}
		}
	}
}
