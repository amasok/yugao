package webui

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// changedLater is a Publisher whose screens, made again by begin, are as change makes them;
// what the approval would sign (the fingerprint) is always the store's own.
type changedLater struct {
	Publisher
	change *atomic.Pointer[func(in *app.WebScreenIn)]
	prints *atomic.Pointer[[]string] // the fingerprints given, in order
}

func (p changedLater) WebScreenAgain(ctx context.Context, by actor.Actor, change, kind string, picks app.WebPicks) (app.WebScreenIn, error) {
	in, err := p.Publisher.WebScreenAgain(ctx, by, change, kind, picks)
	in.Screen.Reapprove = new(true)
	if fn := p.change.Load(); err == nil && fn != nil {
		(*fn)(&in)
	}
	return in, err
}

// WebScreens are shown as ones approved again, as WebScreenAgain's are: what holds one of
// those from the browser is not in what is drawn (WebScreenIn.SignatureHeld).
func (p changedLater) WebScreens(ctx context.Context, by actor.Actor) (app.WebScreenSet, error) {
	set, err := p.Publisher.WebScreens(ctx, by)
	for i := range set.Screens {
		set.Screens[i].Screen.Reapprove = new(true)
	}
	return set, err
}

func (p changedLater) ApprovalDigests(ctx context.Context, by actor.Actor, preview readmodel.Screen) (app.ChallengeItem, error) {
	item, err := p.Publisher.ApprovalDigests(ctx, by, preview)
	was := p.prints.Load()
	now := append(slices.Clone(*was), item.Fingerprint)
	p.prints.Store(&now)
	return item, err
}

// Begin leaves out a screen that is not the one the page drew, though its approval would sign
// the very same (openspec/changes/archive/2026-12-25-approval-flow design.md 3 章の 7): only a warning is another, only
// the change's last approval, or only whether the browser may approve it.
func TestBeginChangedWithTheSameFingerprint(t *testing.T) {
	t.Parallel()
	p := changedLater{change: &atomic.Pointer[func(*app.WebScreenIn)]{}, prints: &atomic.Pointer[[]string]{}}
	p.prints.Store(&[]string{})
	f := newFixture(t, func(o *Options) { p.Publisher = o.Publish; o.Publish = p })
	id := f.approvable(readmodel.ScreenPublish)
	for _, tc := range []struct {
		name   string
		change func(in *app.WebScreenIn)
	}{
		{"a warning more", func(in *app.WebScreenIn) {
			in.Screen.Warnings = append(slices.Clone(in.Screen.Warnings), termsafe.TextOf("not shown yet"))
		}},
		{"another last approval", func(in *app.WebScreenIn) { in.LastApproval += "ap_other" }},
		// (nothing is asked for its fingerprint, then: it has none)
		{"the browser may not approve it any more", func(in *app.WebScreenIn) { in.SignatureHeld = true }},
	} {
		p.change.Store(&tc.change)
		code, b := f.begin(id)
		if code != http.StatusOK || b.Session != "" || len(b.Items) != 0 || len(b.Excluded) != 1 ||
			b.Excluded[0].ID != id || b.Excluded[0].Message != ja(msgChanged) {
			t.Errorf("%s: begin = %d %+v", tc.name, code, b)
		}
	}
	p.change.Store(nil)
	if code, b := f.begin(id); code != http.StatusOK || b.Session == "" || len(b.Items) != 1 {
		t.Errorf("as it was: begin = %d %+v", code, b)
	}
	if prints := slices.Compact(*p.prints.Load()); len(prints) != 1 || prints[0] == "" {
		t.Errorf("the fingerprint was not the same throughout: %q", prints)
	}
}

// One screen of a group is not the one the page drew: no challenge is made for the others
// either, all or none.
func TestBeginGroupWithOneChanged(t *testing.T) {
	t.Parallel()
	p := changedLater{change: &atomic.Pointer[func(*app.WebScreenIn)]{}, prints: &atomic.Pointer[[]string]{}}
	p.prints.Store(&[]string{})
	g := newGroupFixture(t, func(o *Options) { p.Publisher = o.Publish; o.Publish = p })
	ids := g.threeIDs(g.screens())
	warn := func(in *app.WebScreenIn) {
		if in.Change == g.w {
			in.Screen.Warnings = append(slices.Clone(in.Screen.Warnings), termsafe.TextOf("not shown yet"))
		}
	}
	p.change.Store(&warn)
	if code, b := g.beginGroup(g.gid, 0, ids...); code != http.StatusOK || b.Session != "" || len(b.Items) != 0 ||
		len(b.Excluded) != 1 || b.Excluded[0].ID != ids[2] {
		t.Errorf("one changed: begin = %d %+v", code, b)
	}
	p.change.Store(nil)
	if code, b := g.beginGroup(g.gid, 0, ids...); code != http.StatusOK || b.Session == "" || len(b.Items) != 3 {
		t.Errorf("as it was: begin = %d %+v", code, b)
	}
}
