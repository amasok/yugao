package app

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cleanup after a merge on the browser's screen (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2 章): the picks, and what they sign.

func pickClean() readmodel.MergePreview {
	pv := pickMerge()
	pv.Cleanup = &readmodel.CleanupPlan{Items: []readmodel.CleanupItem{
		{Step: review.CleanupWorktree, Can: true, On: true},
		{Step: review.CleanupBranch, Can: true, On: true},
		{Step: review.CleanupGHBranch, Why: "protected"},
		{Step: review.CleanupBase, Can: true, On: true},
		{Step: review.CleanupFix, None: true},
	}}
	return pv
}

func TestCleanupPicks(t *testing.T) {
	t.Parallel()
	pv := pickClean()
	got, err := ApplyWebPicks(pv, picks(t, WebPick{What: PickCleanup, Key: "worktree"}))
	if err != nil {
		t.Fatal(err)
	}
	// The worktree out takes its branch out too.
	if p := got.(readmodel.MergePreview).Cleanup; p.Chosen(0) || p.Chosen(1) || !p.Chosen(3) {
		t.Errorf("picked = %+v", p.Items)
	}
	if !reflect.DeepEqual(pv, pickClean()) {
		t.Error("the screen given changed")
	}
	for name, c := range map[string]struct {
		pv  readmodel.Screen
		key string
		on  bool
	}{
		"kept":            {pickClean(), "gh_branch", true},
		"none":            {pickClean(), "fix", true},
		"no plan":         {pickMerge(), "branch", false},
		"not a merge":     {pickPublish(), "branch", false},
		"another screen":  {pickReview(), "branch", false},
		"an edit's":       {readmodel.EditPreview{}, "branch", false},
		"replies' screen": {pickRespond(), "branch", false},
	} {
		if got, err := ApplyWebPicks(c.pv, WebPicks{Cleanup: map[string]bool{c.key: c.on}}); !errors.Is(err, ErrBadPick) || got != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for _, p := range []WebPick{{What: PickCleanup, Key: "repo", On: true}, {What: PickCleanup}, {What: PickCleanup, Key: "branch", Value: "/etc"}} {
		if _, err := (WebPicks{}).With(p); !errors.Is(err, ErrBadPick) {
			t.Errorf("With(%+v) = %v", p, err)
		}
	}
	before := picks(t, WebPick{What: PickCleanup, Key: "base"})
	if _, err := before.With(WebPick{What: PickCleanup, Key: "base", On: true}); err != nil || before.Cleanup["base"] {
		t.Errorf("With changed the picks it was called on: %+v %v", before, err)
	}
	c := readmodel.WebScreenOf(readmodel.ApprovalScreenIn{Kind: readmodel.ScreenMerge, Merge: &pv}, nil).Choices
	for key, want := range map[string]bool{"worktree": true, "branch": true, "base": true, "gh_branch": false, "fix": false, "x": false} {
		if err := CheckWebPick(c, WebPick{What: PickCleanup, Key: key, On: true}); (err == nil) != want {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func (f *cleanFixt) mergeScreen(t *testing.T) WebScreenIn {
	t.Helper()
	set, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range set.Screens {
		if s.Screen.Kind == readmodel.ScreenMerge {
			return s
		}
	}
	t.Fatalf("no screen to merge: %+v", set)
	return WebScreenIn{}
}

// What the browser picks is what the approval's payload has, and a pick changes the
// fingerprint; the screen as it opened is kept as it is.
func TestCleanupPickedIsSigned(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.publish.WithCleanup(f.c)
	in := f.mergeScreen(t)
	pv, ok := in.Preview.(readmodel.MergePreview)
	if !ok || pv.Cleanup == nil || !pv.Cleanup.Chosen(2) {
		t.Fatalf("screen = %+v", in.Preview)
	}
	w := picks(t, WebPick{What: PickCleanup, Key: "gh_branch"}, WebPick{What: PickCleanup, Key: "worktree"})
	got, err := f.publish.WebScreenPicked(context.Background(), actor.UserWeb, in, w)
	if err != nil {
		t.Fatal(err)
	}
	c := cleanupOf(got.Preview.(readmodel.MergePreview))
	if c.GHBranch || c.Worktree != nil || c.Branch != "" || c.Base == nil {
		t.Errorf("signed = %+v", c)
	}
	was, err1 := f.publish.ApprovalDigests(context.Background(), actor.UserWeb, in.Preview)
	now, err2 := f.publish.ApprovalDigests(context.Background(), actor.UserWeb, got.Preview)
	if err1 != nil || err2 != nil || reflect.DeepEqual(was, now) {
		t.Errorf("the challenge does not change with the pick: %v %v", err1, err2)
	}
	if !pv.Cleanup.Chosen(2) || !pv.Cleanup.Chosen(0) {
		t.Error("the screen as it opened changed")
	}
}

// A base's fast-forward that goes by a setting made inside the repository is chosen in the
// TUI only, and a plan not read offers nothing and does not stop the merge.
func TestCleanupTheBrowserMayNotChoose(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	f.publish.WithCleanup(f.c)
	run := outbox.PushRun{Kind: outbox.RunConfig, Name: "core.sshCommand", Value: "ssh -i x", InRepo: true}
	f.g.runs = []outbox.PushRun{run}
	in := f.mergeScreen(t)
	it := in.Preview.(readmodel.MergePreview).Cleanup.Items[3]
	tui := f.plan(t).Cleanup.Items[3] // there it is put in by hand only
	if !tui.Can || tui.On || it.Can || it.On || it.Why == "" || len(it.Runs) != 1 {
		t.Errorf("in the TUI %+v, in the browser %+v", tui, it)
	}
	f.publish.WithCleanup(plansNothing{})
	in = f.mergeScreen(t)
	c := in.Screen.Choices
	if c == nil || c.CleanupUnread == "" || len(c.Cleanup) != 0 || cleanupOf(in.Preview.(readmodel.MergePreview)) != nil {
		t.Errorf("not read: %+v", c)
	}
}

type plansNothing struct{}

func (plansNothing) Prepare(context.Context, actor.Actor, readmodel.MergePreview) (*readmodel.CleanupPlan, error) {
	return nil, errors.New("no git")
}
