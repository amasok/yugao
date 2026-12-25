package outbox

import (
	"slices"
	"testing"
)

// What Release must not let go, and a skipped operation's dependents.

// Only the held operations behind one sent again are put back: not one behind another still
// held for its own reason or failed, however many are between, and not one of an approval
// that goes as it always did.
func TestReleaseKeepsWhatIsStillStuck(t *testing.T) {
	t.Parallel()
	released := func(ops []Op) []string {
		var out []string
		for _, o := range Release(slices.Clone(ops), orderAt) {
			out = append(out, o.ID)
		}
		slices.Sort(out)
		return out
	}
	held := []string{"resolve1", "request"}
	for name, tt := range map[string]struct {
		stuck State
		want  []string
	}{
		"held for itself": {Held, []string{"resolve1"}},
		"failed":          {Failed, []string{"resolve1"}},
		"thrown away":     {Discarded, []string{"resolve1"}},
	} {
		ops := set(set(set(everything(), Done, "push"), Pending, "reply1"), Held, held...)
		ops = set(ops, tt.stuck, "reply2")
		if got := released(ops); !slices.Equal(got, tt.want) {
			t.Errorf("%s: released %v, want %v", name, got, tt.want)
		}
	}
	old := []Op{
		orderOp("m", "apv_m", ApprovalMerge, 1, KindMerge, ""),
		set([]Op{orderOp("d", "apv_m", ApprovalMerge, 2, KindDeleteBranch, "")}, Held, "d")[0],
	}
	if got := released(old); len(got) != 0 {
		t.Errorf("merge: released %v", got)
	}
}

// What waits for one tried already in this send is neither chosen nor held.
func TestNextOfSkippedKeepsDependents(t *testing.T) {
	t.Parallel()
	ops := everything()
	next, blocked := NextOf(ops, map[string]bool{"push": true})
	if next != nil || len(blocked) != 0 {
		t.Errorf("next = %v, blocked = %v", next, blocked)
	}
}
