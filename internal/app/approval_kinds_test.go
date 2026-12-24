package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The tables of the kinds of confirmation screens have every kind, and say of each what is
// written here by hand (openspec/changes/approval-flow design.md 2.2). readmodel's list is
// checked in its own package (screen_kinds_test.go). What each kind may be approved in, and
// its permission, is TestScreenRange's.

// kindFacts is every kind, in the order of review.GroupKinds.
var kindFacts = []struct {
	kind    string
	pv      readmodel.Screen
	picks   bool // something can be picked on it in the browser
	discard bool // it has a proposal thrown away with its group: the same by hand in internal/tui's TestDiscardTextKinds
	plan    bool // it has an outbox plan
}{
	{kind: "publish_pr", pv: readmodel.PublishPreview{}, picks: true, plan: true},
	{kind: "respond_pr", pv: readmodel.RespondPreview{}, picks: true, plan: true},
	{kind: "merge_pr", pv: readmodel.MergePreview{}, picks: true, plan: true},
	{kind: "review_pr", pv: readmodel.ReviewPreview{}, picks: true, discard: true, plan: true},
	{kind: "edit_pr", pv: readmodel.EditPreview{}, discard: true, plan: true},
	{kind: "link_pr", pv: readmodel.LinkPreview{}, discard: true},
}

func TestScreenKindTables(t *testing.T) {
	t.Parallel()
	if len(screenKinds) != len(kindFacts) || len(review.GroupKinds) != len(kindFacts) {
		t.Fatalf("%d kinds in the table, %d in review.GroupKinds, want %d", len(screenKinds), len(review.GroupKinds), len(kindFacts))
	}
	p := newPubFix(t).publish
	ctx := context.Background()
	for i, want := range kindFacts {
		k := screenKinds[i]
		if k.name != want.kind || review.GroupKinds[i] != want.kind {
			t.Errorf("kind %d is %s in the table, %s in review.GroupKinds, want %s", i, k.name, review.GroupKinds[i], want.kind)
			continue
		}
		if k.op == "" || k.materials == nil || !k.group || !k.web {
			t.Errorf("%s: a column is not written: %+v", k.name, k)
		}
		if (k.picks != nil) != want.picks || (k.discard != nil) != want.discard {
			t.Errorf("%s: picks %v, discard %v", k.name, k.picks != nil, k.discard != nil)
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
			if _, err := flow.plan(ctx, other.pv); err == nil || (err.Error() == bad) == own {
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
	if _, err := p.planOf(ctx, readmodel.LinkPreview{}); err == nil || err.Error() != i18n.Errorf(tBadScreen, readmodel.LinkPreview{}).Error() {
		t.Errorf("link_pr has an outbox plan: %v", err)
	}
}

// Each kind's screen is written in the kind's own field of what the browser's is made of.
func TestScreenInOfPutsInItsField(t *testing.T) {
	t.Parallel()
	for _, f := range kindFacts {
		in, _ := screenInOf(f.kind, f.pv)
		got := map[string]bool{"publish_pr": in.Publish != nil, "respond_pr": in.Respond != nil, "merge_pr": in.Merge != nil,
			"review_pr": in.Review != nil, "edit_pr": in.Edit != nil, "link_pr": in.LinkRead != nil}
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
