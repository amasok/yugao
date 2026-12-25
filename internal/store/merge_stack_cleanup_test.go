//go:build !windows

package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// The cleanup of a stack's merge (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.5): the
// deletions of the layers' branches are each of its layer's change, and the approval is read
// whole from every one.
func TestStackDeletionsAreOfEveryLayer(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	o := stackOp(t)
	p := *o.Merge
	p.Layers[0].Cleanup, p.Layers[1].Cleanup = &outbox.MergeCleanup{GHBranch: true}, &outbox.MergeCleanup{GHBranch: true}
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: o.ChangeID, ApprovalID: "apv_1", ID: "op_1", DeleteIDs: []string{"op_2", "op_3"},
		By: o.ApprovedBy, At: t0, Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Merge: p})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		for id, branch := range map[string]string{chg1: "feat/a", chg2: "feat/b", chg3: "feat/c"} {
			if err := tx.InsertChange(sampleChange(id, branch)); err != nil {
				return err
			}
		}
		for _, x := range ops {
			x.Signature = "sig"
			if err := tx.InsertOp(x); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{chg1: 3, chg2: 3, chg3: 0} {
		if got := opsOf(t, s, id); len(got) != want {
			t.Errorf("of %s: %d operations, want %d", id, len(got), want)
		}
	}
	// Rows its payload does not say bind neither the merge nor what comes after it.
	if _, err := s.db.Exec(`INSERT INTO outbox_layers VALUES ('op_1', '` + chg3 + `', 3)`); err != nil {
		t.Fatal(err)
	}
	if got := opsOf(t, s, chg3); len(got) != 0 {
		t.Errorf("bound to a change it is not of: %+v", got)
	}
	if got := opsOf(t, s, chg1); len(got) != 1 || got[0].ChangeID != chg1 {
		t.Errorf("rows that do not match: %+v", got)
	}
}

// The counts of the list have a layer's approval with the other layers' deletions in it.
func TestApprovalCandidatesOfAStacksDeletions(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	var qs []string
	for _, id := range []string{apC1, apC2, apC3} {
		qs = append(qs, change+`('`+id+`','mine','main','feat/`+id[len(id)-1:]+`','o','o','h','user',1,'published','A','agent:cli','`+now+`','`+now+`')`)
	}
	const cols = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES `
	rawExec(t, c, append(qs,
		cols+`('o1','`+apC2+`','a1','merge_pr',1,'merge_pr','{"layers":[{"change_id":"`+apC1+`"},{"change_id":"`+apC2+`"}]}','d','user:tui','x','U','me','done','1','1'),
  ('o2','`+apC1+`','a1','merge_pr',2,'delete_branch','{}','d','user:tui','x','U','me','done','1','1'),
  ('o3','`+apC2+`','a1','merge_pr',3,'delete_branch','{}','d','user:tui','x','U','me','pending','1','1')`,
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
		pending := int64(1)
		if x.ID == apC3 {
			pending = 0
		}
		if x.OpsPending != pending || (x.ApprovalKind == "merge_pr") != (pending == 1) {
			t.Errorf("%s: %+v, want %d pending", x.ID, x, pending)
		}
	}
}

// Each merged layer is on the dashboard with the names of its own cleanup, and with none
// where the payload does not name its change.
func TestCrossSummaryMergedLayers(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC().Truncate(time.Second)
	var stmts []string
	for i := 1; i <= 3; i++ {
		stmts = append(stmts, mergedChange(mergedID(i), i, now)...)
	}
	h := `"head_oid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`
	payload := `{"owner":"o","name":"r","number":2,"branch":"feat/b","base_branch":"main","stack":40,` + h + `,"layers":[` +
		`{"number":1,"branch":"feat/a",` + h + `,"change_id":"` + mergedID(1) + `","cleanup":{"worktree":{"path":"/src/a","branch":"feat/a"},"branch":"feat/a"}},` +
		`{"number":2,"branch":"feat/b",` + h + `,"change_id":"` + mergedID(2) + `","cleanup":{"worktree":{"path":"/src/b","branch":"feat/b"},"branch":"feat/b"}}]}`
	stmts = append(stmts, outboxRow("ob1", mergedID(2), "apr_1", "merge_pr", "done", payload, now),
		outboxRow("ob22", mergedID(1), "apr_1", "delete_branch", "done", "{}", now),
		`INSERT INTO outbox_layers (op_id, change_id, position) VALUES ('ob1','`+mergedID(1)+`',1), ('ob1','`+mergedID(2)+`',2), ('ob1','`+mergedID(3)+`',3)`)
	rawExec(t, c, stmts...)
	s := attackSummary(t, c)
	if len(s.Merged) != 3 {
		t.Fatalf("merged = %+v", s.Merged)
	}
	for _, m := range s.Merged {
		want := map[string]review.MergedNames{
			mergedID(1): {Worktree: "/src/a", Branch: "feat/a"},
			mergedID(2): {Worktree: "/src/b", Branch: "feat/b"},
		}[m.ID]
		if m.Named != want {
			t.Errorf("%s names %+v, want %+v", m.ID, m.Named, want)
		}
	}
}
