package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// anyPrep gives every kind's screen, with err.
type anyPrep struct {
	Publisher
	err error
}

func (p *anyPrep) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	return readmodel.PublishPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareRespond(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.RespondPreview, error) {
	return readmodel.RespondPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareReview(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.ReviewPreview, error) {
	return readmodel.ReviewPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareMerge(_ context.Context, _ actor.Actor, id string) (readmodel.MergePreview, error) {
	return readmodel.MergePreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareEdit(_ context.Context, _ actor.Actor, id string) (readmodel.EditPreview, error) {
	return readmodel.EditPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareAlignBase(_ context.Context, _ actor.Actor, id string) (readmodel.AlignBasePreview, error) {
	return readmodel.AlignBasePreview{ChangeID: id}, p.err
}

// anyLink is anyPrep's link_pr.
type anyLink struct {
	noAutoLink
	p *anyPrep
}

func (s anyLink) PrepareLink(_ context.Context, _ actor.Actor, id string) (readmodel.LinkPreview, error) {
	return readmodel.LinkPreview{ChangeID: id}, s.p.err
}

// A group's item is made as the screen of its kind, and as nil when that fails: what its
// Prepare* gave with the error (a value, never nil in an interface) is not passed on.
func TestPrepareItemOfEveryKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, _ := groupModel(t, "")
	p := &anyPrep{}
	m.opt.Publish, m.opt.Sync = p, anyLink{p: p}
	failed := errors.New("cannot be made")
	for _, kind := range []string{"publish_pr", "respond_pr", "review_pr", "merge_pr", "edit_pr", "link_pr"} {
		p.err = nil
		if pv, err := m.prepareItem(ctx, kind, "chg_a"); err != nil || pv == nil || pv.ScreenKind() != kind || pv.ScreenChange() != "chg_a" {
			t.Errorf("%s: made %#v, %v", kind, pv, err)
		}
		p.err = failed
		if pv, err := m.prepareItem(ctx, kind, "chg_a"); pv != nil || !errors.Is(err, failed) {
			t.Errorf("%s fails: made %#v, %v", kind, pv, err)
		}
	}
	if pv, err := m.prepareItem(ctx, "ff_pr", "chg_a"); pv != nil || !errors.Is(err, errGroupNoLink) {
		t.Errorf("a kind there is none of: %#v, %v", pv, err)
	}
	m.opt.Sync = nil
	if pv, err := m.prepareItem(ctx, "link_pr", "chg_a"); pv != nil || !errors.Is(err, errGroupNoLink) {
		t.Errorf("link_pr with nothing that reads GitHub: %#v, %v", pv, err)
	}
}
