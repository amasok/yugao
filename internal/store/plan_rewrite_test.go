package store

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A plan's rewrite and a version's are read as they were written, a text left as it is told
// from an empty one; a plan of a note alone has none.
func TestPlanRewriteRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	title, body, empty := "新しい題", "一\n二", ""
	base := review.TextsDigest(review.BodyTexts{Title: "題"})
	p := review.ThreadPlan{ThreadID: th1, ChangeID: chg1, Body: "説明", WrittenBy: actor.AgentCLI, Version: 1, State: review.PlanWaiting,
		CreatedAt: t0, UpdatedAt: t0, Rewrite: &review.Rewrite{Body: &body, Base: base}}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		if err := tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, About: &review.BodyPlace{Part: review.PartTitle},
			CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
			return err
		}
		return tx.InsertPlan(p)
	}); err != nil {
		t.Fatal(err)
	}
	check := func(step string) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			got, ok, err := tx.Plan(th1)
			if err != nil || !ok || !reflect.DeepEqual(got, p) {
				t.Errorf("%s: %+v (%+v), %v", step, got, got.Rewrite, err)
			}
			all, err := tx.PlansOfChange(chg1)
			if err != nil || !reflect.DeepEqual(all[th1], p) {
				t.Errorf("%s, of the change: %+v, %v", step, all, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("put")
	for _, rw := range []*review.Rewrite{{Title: &title, Base: base}, {Title: &title, Body: &empty, Base: base}, nil} {
		p.Rewrite = rw
		p.Version++
		if err := s.Update(ctx, func(tx *Tx) error { return tx.UpdatePlan(p) }); err != nil {
			t.Fatal(err)
		}
		check("written over")
	}

	vs := []review.ProposalVersion{
		{ThreadID: th1, Kind: review.ProposalPlan, Version: 1, Body: "a", WrittenBy: actor.AgentCLI, CreatedAt: t0, Rewrite: &review.Rewrite{Body: &empty}},
		{ThreadID: th1, Kind: review.ProposalPlan, Version: 2, Body: "b", WrittenBy: actor.AgentCLI, CreatedAt: t0, Rewrite: &review.Rewrite{Title: &title}},
		{ThreadID: th1, Kind: review.ProposalPlan, Version: 3, Body: "c", WrittenBy: actor.AgentCLI, CreatedAt: t0},
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		for _, v := range vs {
			if err := tx.KeepVersion(v); err != nil {
				return err
			}
		}
		got, err := tx.ProposalVersions(th1, review.ProposalPlan)
		if err != nil || !reflect.DeepEqual(got, vs) {
			t.Errorf("versions %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
