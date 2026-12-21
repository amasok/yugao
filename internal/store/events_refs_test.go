package store

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216) tasks.md 3.1: the changes of the events' lines carry their references,
// read in the same transaction and checked again.

func eventChanges(t *testing.T, s *Store, ids ...review.ChangeID) map[review.ChangeID]review.EventChange {
	t.Helper()
	var out map[review.ChangeID]review.EventChange
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		out, err = tx.EventChanges(ids)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEventChangesCarryRefs(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	got := eventChanges(t, s, chg1, chg2)
	if len(got) != 2 || got[chg1].Refs != nil || got[chg2].Refs != nil {
		t.Fatalf("no refs: %+v", got)
	}
	if err := setRefs(s, chg1, nil, review.Refs{rf("asana", "https://app.asana.com/0/1/2", kA), rf("jira", "", kU), rf("prj", "prj-sec", kU)}); err != nil {
		t.Fatal(err)
	}
	got = eventChanges(t, s, chg1, chg2)
	r := got[chg1].Refs
	if len(r) != 3 || r.Values()["prj"] != "prj-sec" || r.Values()["asana"] != "https://app.asana.com/0/1/2" || got[chg2].Refs != nil {
		t.Fatalf("refs = %+v", got)
	}
	if got[chg1].HeadBranch != "feat/a" {
		t.Errorf("head = %q", got[chg1].HeadBranch)
	}
	// A value rewritten from a sandbox is not read; the other rows are.
	rawRefs(t, s, `UPDATE change_refs SET value = 'x' || char(27) || '[2J' WHERE key = 'asana'`)
	r = eventChanges(t, s, chg1)[chg1].Refs
	if _, ok := r.Get("asana"); ok || r.Values()["prj"] != "prj-sec" {
		t.Errorf("rewritten = %+v", r)
	}
}

// agent-watch (#250) design.md 14.2: the changes of the events' lines carry their lane as it
// is now; one not of its form written directly is none.
func TestEventChangesCarryLane(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	if got := eventChanges(t, s, chg1, chg2); got[chg1].Lane != "" || got[chg2].Lane != "" {
		t.Fatalf("no lane: %+v", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetChangeLane(review.ChangeID(chg1), "prj-a") }); err != nil {
		t.Fatal(err)
	}
	if got := eventChanges(t, s, chg1, chg2); got[chg1].Lane != "prj-a" || got[chg2].Lane != "" {
		t.Fatalf("lane = %+v", got)
	}
	rawRefs(t, s, `UPDATE changes SET lane = 'a b' || char(27) WHERE id = '`+chg1+`'`)
	if got := eventChanges(t, s, chg1)[chg1]; got.Lane != "" || got.HeadBranch != "feat/a" {
		t.Errorf("rewritten = %+v", got)
	}
}
