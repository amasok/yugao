package readmodel

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// stackDash is a repository with one's own pull requests 1 ← 2, one's own change 3 on 2
// before its pull request, one's own pull request 4 branching off 1, and 5 alone; GitHub's
// search has other people's 10 ← 11, not taken in, and 12 alone.
func stackDash(now time.Time) map[DashSection][]DashRow {
	row := func(n int, state, head, base string, ago time.Duration) CrossRow {
		r := CrossRow{Repo: "api", ChangeID: chgID(n), State: state, Title: termsafe.TextOf("t" + head), Updated: now.Add(-ago)}
		if state == "published" {
			r.PRNumber, r.PRState = n, review.PROpen
		}
		return r
	}
	local := StackEntry{Mine: true, Title: "tc", HeadOID: oidD, BaseOID: oidC, UnderOID: oidC,
		Node: review.StackNode{ChangeID: chgID(3), Head: "c", Base: "b"}}
	api := CrossRepo{Key: "api", Name: "api", Status: CrossOK,
		Rows: []CrossRow{row(1, "published", "a", "main", time.Minute), row(2, "published", "b", "a", 3*time.Hour),
			row(3, "open", "c", "b", time.Hour), row(4, "published", "d", "a", 2*time.Minute), row(5, "published", "x", "main", 0)},
		StackEntries: []StackEntry{mineLayer(1, "a", "main", oidB, oidA), mineLayer(2, "b", "a", oidC, oidB), local,
			mineLayer(4, "d", "a", oidD, oidB), mineLayer(5, "x", "main", oidD, oidA)}}
	other := func(n int, head, base string) OtherPR {
		return OtherPR{Key: "api", Repo: "api", Number: n, Title: "o", Author: "alice", Ask: "direct", UpdatedAt: now,
			Head: termsafe.TextOf(head), Base: termsafe.TextOf(base)}
	}
	others := &Others{Viewer: "me", PRs: []OtherPR{other(10, "p", "main"), other(11, "q", "p"), other(12, "z", "main")}}
	return DashRows([]CrossRepo{api}, others, nil, nil)
}

func stackNames(rows []DashRow) []string {
	var out []string
	for _, r := range rows {
		s := string(r.Kind) + ":" + strconv.Itoa(r.Number)
		if r.Stack != nil {
			s += ":" + strconv.Itoa(r.Stack.Position) + "/" + strconv.Itoa(r.Stack.Size)
		}
		out = append(out, s)
	}
	return out
}

// The rows have the stacks they are layers of, a pull request not taken in by its number,
// and SortDash puts a stack where its row of the highest place is, the upper layer first.
func TestDashRowsStacks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	all := stackDash(now)
	mine := all[DashMine]
	SortDash(mine, DashMine, true) // by the update: 5, 1, 4, 2
	if got, want := stackNames(mine), []string{"change:5", "change:2:2/3", "change:1:1/3", "change:4:2/2"}; !slices.Equal(got, want) {
		t.Errorf("section 2 = %v, want %v", got, want)
	}
	review1 := all[DashReview]
	SortDash(review1, DashReview, false)
	if got, want := stackNames(review1), []string{"other:11:2/2", "other:10:1/2", "other:12"}; !slices.Equal(got, want) {
		t.Errorf("section 1 = %v, want %v", got, want)
	}
	if got, want := stackNames(all[DashLocal]), []string{"change:0:3/3"}; !slices.Equal(got, want) {
		t.Errorf("section 3 = %v, want %v", got, want)
	}
	for _, r := range mine {
		if l := r.Layer(); (r.Stack != nil) != (l != nil) || l != nil && (l.Position != r.Stack.Position || l.ChangeID != r.ChangeID) {
			t.Errorf("#%d: its layer is %+v", r.Number, l)
		}
	}
}

// The layers that have no row in a section are its faint rows: of another section, or the
// layer a branch left; each has the row it stands for, they are put among their stack's
// rows, and one whose stack has no row shown is left out.
func TestDashStackRefs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	all := stackDash(now)
	mine := slices.Clone(all[DashMine])
	SortDash(mine, DashMine, true)
	refs := DashStackRefs(all, DashMine)
	rows := WithStackRefs(slices.Clone(mine), refs)
	want := []string{"change:5", "stack_ref:0:3/3", "change:2:2/3", "change:1:1/3", "change:4:2/2", "stack_ref:1:1/2"}
	if got := stackNames(rows); !slices.Equal(got, want) {
		t.Fatalf("section 2 = %v, want %v", got, want)
	}
	ids := map[string]bool{}
	for _, r := range rows {
		if ids[r.ID()] {
			t.Errorf("two rows of ID %q", r.ID())
		}
		ids[r.ID()] = true
	}
	top, base := rows[1], rows[5]
	if top.Section != DashMine || top.ChangeID != "" || top.Ref == nil || top.Ref.ChangeID != chgID(3) || top.Ref.Section != DashLocal ||
		top.Layer() == nil || top.Layer().Section != StackSectionLocal || top.Title != "tc" || top.Head != "c" {
		t.Errorf("the local layer's faint row: %+v (ref %+v)", top, top.Ref)
	}
	if base.Ref == nil || base.Ref.ChangeID != chgID(1) || base.Ref.Kind != DashChange || base.Layer() == nil || base.Layer().Position != 1 {
		t.Errorf("the faint row of the layer a branch left: %+v (ref %+v)", base, base.Ref)
	}
	// Section 3: the two pull requests under the change.
	local := WithStackRefs(slices.Clone(all[DashLocal]), DashStackRefs(all, DashLocal))
	if got, want := stackNames(local), []string{"change:0:3/3", "stack_ref:2:2/3", "stack_ref:1:1/3"}; !slices.Equal(got, want) {
		t.Errorf("section 3 = %v, want %v", got, want)
	}
	// Section 1 has none; a stack with no row shown gives none; one row alone keeps its place.
	if got := DashStackRefs(all, DashReview); len(got) != 0 {
		t.Errorf("section 1's faint rows: %v", stackNames(got))
	}
	if got := stackNames(WithStackRefs([]DashRow{mine[0]}, refs)); !slices.Equal(got, []string{"change:5"}) {
		t.Errorf("rows of no stack: %v", got)
	}
	if got, want := stackNames(WithStackRefs([]DashRow{mine[0], mine[2]}, refs)), []string{"change:5", "stack_ref:0:3/3", "change:1:1/3"}; !slices.Equal(got, want) {
		t.Errorf("one layer left = %v, want %v", got, want)
	}
}
