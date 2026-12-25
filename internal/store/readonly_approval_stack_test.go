//go:build !windows

package store

import (
	"testing"
	"time"
)

// The merge of a stack (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.2) is the latest
// approval of every change it is of, and blocks each while GitHub is at it; a row of
// outbox_layers its payload does not say is none.
func TestApprovalCandidatesOfAStacksMerge(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	var qs []string
	for _, id := range []string{apC1, apC2, apC3} {
		qs = append(qs, change+`('`+id+`','mine','main','feat/`+id[len(id)-1:]+`','o','o','h','user',1,'published','A','agent:cli','`+now+`','`+now+`')`)
	}
	rawExec(t, c, append(qs,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','`+apC2+`','a1','merge_pr',1,'merge_pr','{"layers":[{"change_id":"`+apC1+`"},{"change_id":"`+apC2+`"}]}','d','user:tui','x','U','me','waiting','1','1')`,
		`INSERT INTO outbox_layers (op_id, change_id, position) VALUES ('o1','`+apC1+`',1), ('o1','`+apC2+`',2), ('o1','`+apC3+`',3)`,
	)...)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil || len(got.Changes) != 3 {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, x := range got.Changes {
		in := x.ID != apC3
		if x.Blocking != in || (x.Unfinished == 1) != in || (x.ApprovalKind == "merge_pr") != in || (x.OpsPending == 1) != in {
			t.Errorf("%s: %+v, want a layer: %v", x.ID, x, in)
		}
	}
}
