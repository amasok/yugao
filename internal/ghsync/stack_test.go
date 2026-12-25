package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What joins the pull requests of the lists into stacks (openspec/changes/archive/2026-12-25-stacked-prs
// design.md 2.1・6.1) is read with the lists themselves: the branches, the fork, the head's
// commit and GitHub's stack, each only in its form, and with no more queries than a
// reading of the lists without stacks asks.
func TestOthersReadsStacks(t *testing.T) {
	head := strings.Repeat("ab", 20)
	lists := func(stacked bool) (review.OthersRead, int) {
		imp, fake, o := othersImporter(t)
		st := func(pos, size int) *fakegithub.Stack {
			if !stacked {
				return nil
			}
			return &fakegithub.Stack{Number: 40, Position: pos, Size: size, Base: "main"}
		}
		o.Repo("acme", "api",
			fakegithub.OtherPR{Number: 1, Title: "bottom", Author: "alice", Head: "feat/a", Base: "main", HeadOID: head, Stack: st(1, 3), UpdatedAt: ago(1)},
			fakegithub.OtherPR{Number: 2, Title: "middle", Author: "alice", Head: "feat/b", Base: "feat/a", HeadOID: "not an oid", Stack: st(2, 3), UpdatedAt: ago(2)},
			fakegithub.OtherPR{Number: 3, Title: "mine", Author: "me", Head: "feat/c", Base: "feat/b", HeadOID: head, Stack: st(3, 3), UpdatedAt: ago(3)},
			fakegithub.OtherPR{Number: 4, Title: "fork", Author: "bob", Head: "feat/a", Base: "main", Cross: true, UpdatedAt: ago(4)},
			// Stacks not of their form: a position over the size, a size over the bound, a number that is none.
			fakegithub.OtherPR{Number: 5, Title: "over", Author: "bob", Head: "x5", Base: "main", Stack: st(4, 3), UpdatedAt: ago(5)},
			fakegithub.OtherPR{Number: 6, Title: "big", Author: "bob", Head: "x6", Base: "main", Stack: st(1, review.MaxStackLayers+1), UpdatedAt: ago(6)},
			fakegithub.OtherPR{Number: 7, Title: "zero", Author: "bob", Head: "x7", Base: "main", Stack: &fakegithub.Stack{Number: -1, Position: 1, Size: 1}, UpdatedAt: ago(7)},
			fakegithub.OtherPR{Number: 8, Title: "names", Author: "bob", Head: "x\x1b[2J", Base: "ma in", UpdatedAt: ago(8)})
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
		if err != nil {
			t.Fatal(err)
		}
		noMutation(t, fake)
		return read, len(fake.Queries())
	}
	read, asked := lists(true)
	prs := map[int]review.OtherPR{}
	for _, p := range read.PRs {
		prs[p.Number] = p
	}
	if p := prs[1]; p.Head != "feat/a" || p.Base != "main" || p.Fork || p.HeadOID != head || p.Stack != (review.StackRef{Number: 40, Position: 1, Size: 3}) {
		t.Errorf("#1 = %+v", p)
	}
	if p := prs[2]; p.Head != "feat/b" || p.Base != "feat/a" || p.HeadOID != "" || p.Stack != (review.StackRef{Number: 40, Position: 2, Size: 3}) {
		t.Errorf("#2 = %+v", p)
	}
	if p := prs[4]; !p.Fork || p.Stack != (review.StackRef{}) {
		t.Errorf("#4 = %+v", p)
	}
	for _, n := range []int{5, 6, 7} {
		if p, ok := prs[n]; !ok || p.Stack != (review.StackRef{}) {
			t.Errorf("#%d took a stack not of its form: %+v (read %v)", n, p.Stack, ok)
		}
	}
	if p := prs[8]; strings.Contains(p.Head, "\x1b") || review.ValidRef(p.Head) && p.Head != "" || review.ValidRef(p.Base) && p.Base != "" {
		t.Errorf("#8 took names not of a branch's form: %q on %q", p.Head, p.Base)
	}
	var mine *review.MinePR
	for i := range read.Mine {
		if read.Mine[i].Number == 3 {
			mine = &read.Mine[i]
		}
	}
	if mine == nil {
		t.Fatalf("the viewer's own #3 is not in %+v", read.Mine)
	}
	if mine.Head != "feat/c" || mine.Base != "feat/b" || mine.Fork || mine.HeadOID != head || mine.Stack != (review.StackRef{Number: 40, Position: 3, Size: 3}) {
		t.Errorf("mine #3 = %+v", *mine)
	}
	// The same lists without stacks ask as many queries.
	plain, askedPlain := lists(false)
	if asked != askedPlain {
		t.Errorf("%d queries with stacks, %d without", asked, askedPlain)
	}
	for _, p := range plain.PRs {
		if p.Stack != (review.StackRef{}) {
			t.Errorf("#%d has a stack GitHub did not give: %+v", p.Number, p.Stack)
		}
	}
}
