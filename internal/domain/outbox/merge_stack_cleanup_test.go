package outbox

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

func stackApproval(p MergePayload) MergeApproval {
	return MergeApproval{ChangeID: "chg_2", ApprovalID: "apv_1", ID: "op_1", DeleteIDs: []string{"op_2", "op_3"}, By: actor.UserTUI, At: stackAt,
		Viewer: Viewer{ID: "U_me", Login: "me"}, Merge: p}
}

// The fingerprint of a stack's merge with nothing to clean up is what it was before the
// layers had a cleanup (made outside this code, of the JSON of the fields).
func TestStackDigestWithoutCleanup(t *testing.T) {
	t.Parallel()
	if got := MergeDigest(stackPayload(), "U_me"); got != "a85ca9420418039e326e315a6140ede153dd64ed9b40b48505063b7a8b77d8b6" {
		t.Errorf("digest = %s", got)
	}
}

// Each layer's branch on GitHub goes by an operation of its own change, from the bottom;
// the layer's cleanup is in the merge's fingerprint, and in no deletion.
func TestStackCleanupOperations(t *testing.T) {
	t.Parallel()
	p := stackPayload()
	p.Layers[0].Cleanup = &MergeCleanup{GHBranch: true, Worktree: &CleanupTree{Path: "/w/secret", Branch: "feat/a"}, Branch: "feat/a"}
	p.Layers[1].Cleanup = &MergeCleanup{GHBranch: true, Base: cleanupBase(nil)}
	ops, err := NewMergeApproval(stackApproval(p))
	if err != nil || len(ops) != 3 {
		t.Fatalf("%+v, %v", ops, err)
	}
	for i, want := range []struct {
		id, change, branch, base, head string
	}{{"op_2", "chg_1", "feat/a", "main", stackHead1}, {"op_3", "chg_2", "feat/b", "feat/a", stackHead2}} {
		d := ops[i+1]
		if d.Kind != KindDeleteBranch || d.Seq != i+2 || d.ID != want.id || d.ChangeID != want.change || d.Merge.Branch != want.branch ||
			d.Merge.BaseBranch != want.base || d.Merge.HeadOID != want.head || d.Merge.IsStack() || d.Merge.Cleanup != nil ||
			d.Digest != DeleteBranchDigest(*d.Merge, "U_me") {
			t.Errorf("deletion %d = %+v / %+v", i, d, d.Merge)
		}
		if bytes.Contains(SignedMessage(d), []byte("secret")) {
			t.Error("a deletion has a local path")
		}
	}
	plain := stackPayload()
	if ops[0].Digest == MergeDigest(plain, "U_me") || !slices.Equal(MergeChanges(p, plain), []string{tChLayers.In(0)}) {
		t.Errorf("the layers' cleanup is not in the fingerprint (changes %q)", MergeChanges(p, plain))
	}
	// Only the upper one's is chosen: its own id, of its own change.
	p.Layers[0].Cleanup = nil
	if ops, err = NewMergeApproval(stackApproval(p)); err != nil || len(ops) != 2 || ops[1].ID != "op_3" || ops[1].ChangeID != "chg_2" || ops[1].Seq != 2 {
		t.Errorf("%+v, %v", ops, err)
	}
}

func TestStackCleanupForm(t *testing.T) {
	t.Parallel()
	tree := func(path, branch string) *CleanupTree { return &CleanupTree{Path: path, Branch: branch} }
	for name, change := range map[string]func(a *MergeApproval){
		"another layer's branch": func(a *MergeApproval) {
			a.Merge.Layers[0].Cleanup = &MergeCleanup{Branch: "feat/b"}
		},
		"another layer's worktree": func(a *MergeApproval) {
			a.Merge.Layers[1].Cleanup = &MergeCleanup{Worktree: tree("/w/a", "feat/a")}
		},
		"one worktree twice": func(a *MergeApproval) {
			a.Merge.Layers[0].Cleanup = &MergeCleanup{Worktree: tree("/w/a", "feat/a")}
			a.Merge.Layers[1].Cleanup = &MergeCleanup{Worktree: tree("/w/a", "feat/b")}
		},
		"the base with a lower layer": func(a *MergeApproval) { a.Merge.Layers[0].Cleanup = &MergeCleanup{Base: cleanupBase(nil)} },
		"a layer's branch as the base": func(a *MergeApproval) {
			a.Merge.Layers[1].Cleanup = &MergeCleanup{Base: cleanupBase(func(b *CleanupBase) { b.Branch = "feat/a" })}
		},
		"nothing in it": func(a *MergeApproval) { a.Merge.Layers[0].Cleanup = &MergeCleanup{} },
		"no id for a deletion": func(a *MergeApproval) {
			a.Merge.Layers[1].Cleanup, a.DeleteIDs = &MergeCleanup{GHBranch: true}, []string{"op_2"}
		},
		"one id for two": func(a *MergeApproval) {
			a.Merge.Layers[0].Cleanup, a.Merge.Layers[1].Cleanup = &MergeCleanup{GHBranch: true}, &MergeCleanup{GHBranch: true}
			a.DeleteIDs = []string{"op_2", "op_2"}
		},
		"the merge's id": func(a *MergeApproval) {
			a.Merge.Layers[0].Cleanup, a.DeleteIDs = &MergeCleanup{GHBranch: true}, []string{"op_1", "op_3"}
		},
	} {
		a := stackApproval(stackPayload())
		change(&a)
		if _, err := NewMergeApproval(a); !errors.Is(err, ErrBadCleanup) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMergeOf(t *testing.T) {
	t.Parallel()
	p := stackPayload()
	p.Layers[0].Cleanup = &MergeCleanup{Branch: "feat/a"}
	o := Op{ChangeID: "chg_2", Merge: &p}
	if got, ok := MergeOf(o, "chg_1"); !ok || got.Number != 1 || got.HeadOID != stackHead1 || got.Branch != "feat/a" || got.BaseBranch != "main" ||
		got.PRNodeID != "PR_1" || got.Cleanup == nil || got.IsStack() || got.Owner != "octo" {
		t.Errorf("the bottom = %+v, %v", got, ok)
	}
	if got, ok := MergeOf(o, "chg_2"); !ok || got.Number != 2 || got.BaseBranch != "feat/a" || got.Cleanup != nil {
		t.Errorf("the top = %+v, %v", got, ok)
	}
	if _, ok := MergeOf(o, "chg_3"); ok {
		t.Error("a change it does not merge")
	}
	one := stackPayload()
	one.Stack, one.Layers = 0, nil
	if _, ok := MergeOf(Op{ChangeID: "chg_2", Merge: &one}, "chg_1"); ok {
		t.Error("another change's merge of one")
	}
	if got, ok := MergeOf(Op{ChangeID: "chg_2", Merge: &one}, "chg_2"); !ok || got.Number != 2 {
		t.Errorf("a merge of one = %+v, %v", got, ok)
	}
}

// A branch that could not be deleted keeps no other layer's from being, and the merge
// goes before all of them.
func TestNextOfDeletions(t *testing.T) {
	t.Parallel()
	op := func(seq int, k Kind, s State) Op {
		return Op{ID: fmt.Sprint(seq), ApprovalID: "apv_1", ApprovalKind: ApprovalMerge, Seq: seq, Kind: k, State: s}
	}
	merge := func(s State) Op { return op(1, KindMerge, s) }
	del := func(seq int, s State) Op { return op(seq, KindDeleteBranch, s) }
	for name, tt := range map[string]struct {
		ops  []Op
		want int // 0: none
	}{
		"the merge first":       {[]Op{del(3, Pending), del(2, Pending), merge(Pending)}, 1},
		"the merge failed":      {[]Op{del(3, Pending), del(2, Pending), merge(Failed)}, 0},
		"GitHub is at it":       {[]Op{merge(Waiting), del(2, Pending)}, 0},
		"in order":              {[]Op{merge(Done), del(3, Pending), del(2, Pending)}, 2},
		"past one failed":       {[]Op{merge(Done), del(2, Failed), del(3, Pending)}, 3},
		"past one held, before": {[]Op{del(3, Pending), del(2, Held)}, 3},
		"all failed":            {[]Op{del(3, Failed), del(2, Failed)}, 0},
	} {
		n, blocked := NextOf(tt.ops, nil)
		got := 0
		if n != nil {
			got = n.Seq
		}
		if got != tt.want {
			t.Errorf("%s: %d, want %d", name, got, tt.want)
		}
		// None is held behind another: they wait as they did.
		if len(blocked) > 0 {
			t.Errorf("%s: blocked %+v", name, blocked)
		}
	}
	// One tried already keeps the later ones of the approval back for this send.
	if n, _ := NextOf([]Op{merge(Done), del(2, Pending), del(3, Pending)}, map[string]bool{"2": true}); n != nil {
		t.Errorf("past one tried again later: %+v", n)
	}
}
