package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

var (
	oidA = strings.Repeat("a", 40)
	oidB = strings.Repeat("b", 40)
	oidC = strings.Repeat("c", 40)
	oidD = strings.Repeat("d", 40)
)

func chgID(n int) string { return "chg_01HZZZZZZZZZZZZZZZZZZZZZ" + string(rune('A'+n)) + "0" }

// mineLayer is one's own change n (its pull request n, open, approved, its checks
// passed) of head on base, on the commit under.
func mineLayer(n int, head, base, headOID, under string) StackEntry {
	return StackEntry{Mine: true, Title: "t" + head, PRState: review.PROpen, Decision: "APPROVED", CI: "SUCCESS",
		HeadOID: headOID, BaseOID: under, UnderOID: under,
		Node: review.StackNode{ChangeID: chgID(n), Number: n, Head: head, Base: base}}
}

func nextOf(t *testing.T, entries []StackEntry, n int) StackNext {
	t.Helper()
	s := StacksOf(entries)[chgID(n)]
	if s == nil {
		t.Fatalf("change %d is in no stack", n)
	}
	return s.Next
}

// What to do next, in its order (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.2): each case
// is the one before with the earlier reason taken away.
func TestStackNextOrder(t *testing.T) {
	t.Parallel()
	// 1 (a on main) ← 2 (b on a) ← 3 (c on b), seen from 3. Everything holds at once.
	all := func() []StackEntry {
		e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA), mineLayer(3, "c", "b", oidC, oidB)}
		e[0].BaseOID = oidD
		return e
	}
	e := all()
	e[2].BaseMoved = true
	e[1].PRState = review.PRMerged
	e[2].UnderOID, e[2].BaseOID = oidD, oidD // 2's head is no longer what 3 saw
	e[2].Awaiting = 4
	e[0].Node.Number = 0
	e[0].PRState, e[0].Decision, e[0].CI = "", "", ""
	steps := []struct {
		want StackNext
		undo func()
	}{
		{StackNext{Kind: NextAlignBase, Layer: 3, Number: 3}, func() { e[2].BaseMoved = false }},
		{StackNext{Kind: NextFixBase, Layer: 3, Number: 3}, func() { e[1].PRState = review.PROpen }},
		{StackNext{Kind: NextRestack, Layer: 3, Number: 3}, func() { e[2].UnderOID, e[2].BaseOID = oidB, oidB }},
		{StackNext{Kind: NextReply, Layer: 3, Number: 3, Count: 4}, func() { e[2].Awaiting = 0 }},
		{StackNext{Kind: NextPublish, Layer: 1}, func() { e[0].Node.Number, e[0].PRState, e[0].Decision = 1, review.PROpen, "REVIEW_REQUIRED" }},
		{StackNext{Kind: NextWaitLower, Layer: 1, Number: 1}, func() { e[0].Decision, e[0].CI = "APPROVED", "SUCCESS" }},
		// Joined by the base only: merging is from the bottom, and 3 is not the bottom.
		{StackNext{Kind: NextNone}, func() { e[0].PRState, e[1].PRState = review.PRMerged, review.PRMerged }},
		{StackNext{Kind: NextFixBase, Layer: 3, Number: 3}, nil},
	}
	for i, st := range steps {
		if got := nextOf(t, e, 3); got != st.want {
			t.Fatalf("step %d: %+v, want %+v", i, got, st.want)
		}
		if st.undo != nil {
			st.undo()
		}
	}
	// Seen from the bottom layer of one's own, ready: it can be merged.
	if got := nextOf(t, all(), 1); got != (StackNext{Kind: NextMerge, Layer: 1, Number: 1}) {
		t.Errorf("the bottom: %+v", got)
	}
	// The lowest stale layer of one's own is the one to stack again, from any layer above.
	e = all()
	e[1].UnderOID, e[1].BaseOID = oidD, oidD
	e[2].UnderOID, e[2].BaseOID = oidD, oidD
	if got := nextOf(t, e, 3); got != (StackNext{Kind: NextRestack, Layer: 2, Number: 2}) {
		t.Errorf("two stale layers: %+v", got)
	}
	if got := nextOf(t, e, 1); got.Kind != NextMerge {
		t.Errorf("a stale layer above does not hold the bottom: %+v", got)
	}
	// A lower layer whose checks fail, or that waits for its review, is waited for.
	for _, set := range []func(*StackEntry){
		func(x *StackEntry) { x.CI = "FAILURE" },
		func(x *StackEntry) { x.CI = "PENDING" },
		func(x *StackEntry) { x.Decision = "REVIEW_REQUIRED" },
		func(x *StackEntry) { x.Decision = "CHANGES_REQUESTED" },
	} {
		e = all()
		set(&e[1])
		if got := nextOf(t, e, 3); got != (StackNext{Kind: NextWaitLower, Layer: 2, Number: 2}) {
			t.Errorf("a lower layer not ready: %+v", got)
		}
	}
}

// A GitHub stack is merged from any of its layers once the layers under are ready: the
// kind is merge (the entry point says "on GitHub" until yugao merges a stack itself).
func TestStackNextGitHubStack(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA), mineLayer(3, "c", "b", oidC, oidB)}
	for i := range e {
		e[i].Node.Stack = review.StackRef{Number: 9, Position: i + 1, Size: 3}
	}
	e[0].BaseOID = oidD
	s := StacksOf(e)[chgID(3)]
	if s.GitHub != 9 || s.Loose != 0 || s.Next != (StackNext{Kind: NextMerge, Layer: 3, Number: 3}) {
		t.Errorf("github %d, loose %d, next %+v", s.GitHub, s.Loose, s.Next)
	}
	// The trunk went ahead: GitHub asks to rebase the stack.
	e[0].MergeState = review.MergeStateBehind
	s = StacksOf(e)[chgID(3)]
	if s.Layers[2].Stale != review.StaleTrunkMoved || s.Next != (StackNext{Kind: NextRestack, Layer: 1, Number: 1}) {
		t.Errorf("behind: %+v, next %+v", s.Layers[2], s.Next)
	}
	// A joint by the base only makes it no GitHub stack as a whole.
	e[0].MergeState = ""
	e[2].Node.Stack = review.StackRef{}
	s = StacksOf(e)[chgID(3)]
	if s.GitHub != 0 || s.Loose != 1 || s.Next.Kind != NextNone {
		t.Errorf("mixed: github %d, loose %d, next %+v", s.GitHub, s.Loose, s.Next)
	}
	if got := []string{s.Layers[0].Link, s.Layers[1].Link, s.Layers[2].Link}; got[0] != review.StackLinkBase || got[1] != review.StackLinkGitHub || got[2] != "" {
		t.Errorf("links from the top: %v", got)
	}
	// A stack's values not of their form are no stack: joined by the base.
	for i := range e {
		e[i].Node.Stack = review.StackRef{Number: 9, Position: i + 1, Size: review.MaxStackLayers + 1}
	}
	if s = StacksOf(e)[chgID(3)]; s.GitHub != 0 || s.Loose != 2 {
		t.Errorf("a size over the bound: github %d, loose %d", s.GitHub, s.Loose)
	}
}

// Another person's stack: answer first, then the lower layers not taken in.
func TestStackNextTheirs(t *testing.T) {
	t.Parallel()
	theirs := func(n int, head, base string) StackEntry {
		return StackEntry{Title: "t", PRState: review.PROpen, HeadOID: oidA, BaseOID: oidB,
			Node: review.StackNode{ChangeID: chgID(n), Number: n, Head: head, Base: base}}
	}
	listed := StackEntry{Title: "lower", PRState: review.PROpen, Node: review.StackNode{Number: 1, Head: "a", Base: "main"}}
	e := []StackEntry{listed, theirs(2, "b", "a")}
	e[1].Awaiting = 2
	s := StacksOf(e)
	if len(s) != 1 {
		t.Fatalf("%d stacks: a pull request not taken in has none of its own", len(s))
	}
	if got := s[chgID(2)].Next; got != (StackNext{Kind: NextReply, Layer: 2, Number: 2, Count: 2}) {
		t.Errorf("%+v", got)
	}
	e[1].Awaiting = 0
	st := StacksOf(e)[chgID(2)]
	if st.Next != (StackNext{Kind: NextReviewLower, Layer: 1, Number: 1}) {
		t.Errorf("%+v", st.Next)
	}
	// Nothing is told of a lower layer whose head this store does not have.
	if st.Layers[0].Stale != "" || st.Layers[1].ChangeID != "" || st.Layers[1].Section != StackSectionReview {
		t.Errorf("%+v", st.Layers)
	}
	e[0] = theirs(1, "a", "main")
	if got := StacksOf(e)[chgID(2)].Next; got.Kind != NextNone {
		t.Errorf("the lower layer is taken in: %+v", got)
	}
}

// The layers: from the top down, the sections, the faint ones, the reasons, and git's
// answer of added or rewritten.
func TestStacksOfLayers(t *testing.T) {
	t.Parallel()
	// A's pull request 1 (another person's, taken in) ← one's own 2 ← one's own local 3,
	// and one's own 4 branching off 1.
	e := []StackEntry{
		{Title: "lower \x1b[31mred", PRState: review.PROpen, HeadOID: oidB, BaseOID: oidA,
			Node: review.StackNode{ChangeID: chgID(1), Number: 1, Head: "a", Base: "main"}},
		mineLayer(2, "b", "a", oidC, oidA),
		{Mine: true, Title: "local", HeadOID: oidD, BaseOID: oidC, UnderOID: oidC,
			Node: review.StackNode{ChangeID: chgID(3), Head: "c", Base: "b"}},
		mineLayer(4, "d", "a", oidD, oidB),
	}
	// What a refresh recorded: 1's history has the head 2 saw no more.
	e[1].UnderRewritten = true
	stacks := StacksOf(e)
	if len(stacks) != 4 {
		t.Fatalf("%d stacks", len(stacks))
	}
	s := stacks[chgID(3)]
	if s.Size != 3 || s.Position != 3 || s.Trunk != "main" || s.Loose != 2 || s.GitHub != 0 || s.Cut {
		t.Errorf("%+v", s)
	}
	top, mid, bottom := s.Layers[0], s.Layers[1], s.Layers[2]
	if !top.Here || top.Section != StackSectionLocal || top.State != StackBeforePR || top.Position != 3 || top.Elsewhere || top.Stale != "" {
		t.Errorf("top: %+v", top)
	}
	if mid.Here || mid.Section != StackSectionMine || mid.State != StackApproved || !mid.Elsewhere || mid.Stale != review.StaleLowerRewritten {
		t.Errorf("mid: %+v", mid)
	}
	if bottom.Section != StackSectionReview || !bottom.Elsewhere || bottom.Link != "" || bottom.Position != 1 ||
		strings.ContainsRune(string(bottom.Title), 0x1b) {
		t.Errorf("bottom: %+v", bottom)
	}
	if s.Next != (StackNext{Kind: NextRestack, Layer: 2, Number: 2}) {
		t.Errorf("next: %+v", s.Next)
	}
	if p := s.Pos(); p != (StackPos{Position: 3, Size: 3, Link: review.StackLinkBase}) {
		t.Errorf("pos: %+v", p)
	}
	if p := stacks[chgID(2)].Pos(); !p.Stale || p.Position != 2 {
		t.Errorf("pos of 2: %+v", p)
	}
	if p := (*Stack)(nil).Pos(); p != (StackPos{}) {
		t.Errorf("nil: %+v", p)
	}
	// The branch: its own stack of two, the layer it left faint under it.
	b := stacks[chgID(4)]
	if b.Size != 2 || b.Position != 2 || !b.Layers[1].Elsewhere || b.Layers[1].Number != 1 || b.Layers[0].Stale != "" {
		t.Errorf("branch: %+v", b)
	}
	// The layer the branches sit on is seen in the chain it goes on in.
	if one := stacks[chgID(1)]; one.Size != 3 || one.Position != 1 {
		t.Errorf("1: %+v", one)
	}
	// Not marked rewritten, a moved lower head reads as commits added.
	e[1].UnderRewritten = false
	if got := StacksOf(e)[chgID(2)].Layers[1].Stale; got != review.StaleLowerAdded {
		t.Errorf("not rewritten: %q", got)
	}
}

// A change alone has a stack only when it is to be stacked again: its lower layer went
// into the trunk squashed, and it still carries that layer's commits.
func TestStacksOfAloneStale(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(1, "a", "main", oidA, oidB), mineLayer(2, "x", "main", oidC, "")}
	e[0].BaseOID = oidD // the trunk's, not the lower head recorded
	e[1].BaseOID = oidD
	stacks := StacksOf(e)
	s := stacks[chgID(1)]
	if len(stacks) != 1 || s == nil || s.Size != 1 || s.Position != 1 || s.GitHub != 0 || s.Loose != 0 || len(s.Layers) != 1 ||
		!s.Layers[0].Here || s.Layers[0].Stale != review.StaleLowerLanded || s.Next != (StackNext{Kind: NextRestack, Layer: 1, Number: 1}) {
		t.Fatalf("%+v (%d stacks)", s, len(stacks))
	}
	// A pull request from a fork's branch of the trunk's name is no layer under it.
	fork := StackEntry{Unread: true, Title: "fork", PRState: review.PROpen,
		Node: review.StackNode{Number: 9, Head: "main", Base: "main", Fork: true}}
	if s := StacksOf(append(e[:2:2], fork))[chgID(1)]; s == nil || s.Size != 1 || s.Layers[0].Stale != review.StaleLowerLanded {
		t.Errorf("with a fork's pull request of head main: %+v", s)
	}
	// Merged or closed, nothing is to be done with it.
	e[0].PRState = review.PRMerged
	if got := StacksOf(e); len(got) != 0 {
		t.Errorf("a merged change alone: %+v", got)
	}
}

// What cannot be merged is not said to be: conflicts, a draft, GitHub blocking it, a
// pull request never read, a lower one closed without merging.
func TestStackNextNotMergeable(t *testing.T) {
	t.Parallel()
	two := func() []StackEntry {
		e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
		e[0].BaseOID = oidD
		return e
	}
	if got := nextOf(t, two(), 1); got.Kind != NextMerge {
		t.Fatalf("the bottom, ready: %+v", got)
	}
	for _, state := range []string{"DIRTY", "BLOCKED", "DRAFT", "UNKNOWN", "BEHIND"} {
		e := two()
		e[0].MergeState = state
		if got := nextOf(t, e, 1); got.Kind != NextNone {
			t.Errorf("%s: %+v", state, got)
		}
		if got := nextOf(t, e, 2); got != (StackNext{Kind: NextWaitLower, Layer: 1, Number: 1}) {
			t.Errorf("%s under: %+v", state, got)
		}
	}
	for _, state := range []string{"CLEAN", "HAS_HOOKS", "UNSTABLE", ""} {
		e := two()
		e[0].MergeState = state
		if got := nextOf(t, e, 1); got.Kind != NextMerge {
			t.Errorf("%s: %+v", state, got)
		}
	}
	// Never synced: its number is known, nothing else.
	e := two()
	e[0].PRState, e[0].Decision, e[0].CI = "", "", ""
	if got := nextOf(t, e, 1); got.Kind != NextNone {
		t.Errorf("never read: %+v", got)
	}
	// The lower pull request closed without merging; merged, the upper is the bottom (and
	// is told to change its base first).
	e = two()
	e[0].PRState = review.PRClosed
	if got := nextOf(t, e, 2); got.Kind != NextNone {
		t.Errorf("on a closed lower layer: %+v", got)
	}
}

// A merged layer stays as the bottom (the store keeps it a day): the one on it is told to
// change its base, and it is not stale for it.
func TestStacksOfMergedLayer(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(2, "b", "a", oidB, oidA), mineLayer(1, "a", "main", oidA, "")}
	e[1].PRState = review.PRMerged
	stacks := StacksOf(e)
	s := stacks[chgID(2)]
	if s == nil || s.Layers[1].State != StackMerged || s.Layers[0].Stale != "" || s.Next.Kind != NextFixBase {
		t.Fatalf("%+v", s)
	}
}

// The values that are not the store's own are checked: an id not of a change's form is
// no change, a number out of range no number, a state not known no state.
func TestStacksOfUntrusted(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
	e[0].Node.ChangeID = "chg_\x1b[2J"
	e[0].CI = "\x1b[31mRED"
	e[0].Node.Number = -4
	e[1].Title = strings.Repeat("あ", 5000)
	stacks := StacksOf(e)
	if len(stacks) != 1 {
		t.Fatalf("%d stacks", len(stacks))
	}
	s := stacks[chgID(2)]
	if l := s.Layers[1]; l.ChangeID != "" || l.CI != "?" || l.Number != 0 {
		t.Errorf("%+v", l)
	}
	if n := len([]rune(string(s.Layers[0].Title))); n > 256 {
		t.Errorf("a title of %d runes", n)
	}
	b, err := json.Marshal(s)
	if err != nil || strings.Contains(string(b), `\u001b`) {
		t.Errorf("%s, %v", b, err)
	}
}

// The JSON of a stack: the keys, and none for a change in no stack (the JSON of a change
// before this does not change).
func TestStackJSON(t *testing.T) {
	t.Parallel()
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA)}
	e[0].BaseOID = oidD
	b, err := json.Marshal(ChangeSummary{Stack: StacksOf(e)[chgID(2)]})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Stack map[string]json.RawMessage `json:"stack"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	const want = `{"trunk":"main","size":2,"position":2,"loose":1,"layers":[` +
		`{"position":2,"change_id":"` + "chg_01HZZZZZZZZZZZZZZZZZZZZZC0" + `","number":2,"title":"tb","head":"b","section":"mine","link":"base","state":"approved","ci":"SUCCESS","here":true},` +
		`{"position":1,"change_id":"` + "chg_01HZZZZZZZZZZZZZZZZZZZZZB0" + `","number":1,"title":"ta","head":"a","section":"mine","state":"approved","ci":"SUCCESS"}],` +
		`"next":{"kind":"none"}}`
	one, _ := json.Marshal(StacksOf(e)[chgID(2)])
	if string(one) != want {
		t.Errorf("the stack's JSON:\n%s\nwant:\n%s", one, want)
	}
	for _, v := range []any{ChangeSummary{}, CrossRow{}, ChangeDetail{}} {
		b, err := json.Marshal(v)
		if err != nil || strings.Contains(string(b), `"stack"`) {
			t.Errorf("%T with no stack: %s, %v", v, b, err)
		}
	}
	// What the lists give for joining is not printed.
	for _, v := range []any{OtherPR{Head: "h", Base: "b", Fork: true, HeadOID: oidA, Stack: review.StackRef{Number: 1, Position: 1, Size: 1}},
		MinePR{Fork: true, HeadOID: oidA, Stack: review.StackRef{Number: 1, Position: 1, Size: 1}},
		CrossRepo{StackEntries: e}} {
		b, err := json.Marshal(v)
		if err != nil || strings.Contains(string(b), oidA) || strings.Contains(strings.ToLower(string(b)), "stack") || strings.Contains(string(b), "fork") {
			t.Errorf("%T prints what joins: %s, %v", v, b, err)
		}
	}
}

// The stacks of the rows of the cross-repo view: the store's layers alone, and with
// GitHub's lists the pull requests not taken in, of the same repository only.
func TestStackRepos(t *testing.T) {
	t.Parallel()
	repos := func() []CrossRepo {
		return []CrossRepo{
			{Name: "api", Key: "k1", Status: CrossOK,
				Rows:         []CrossRow{{ChangeID: chgID(2)}, {ChangeID: chgID(5)}},
				StackEntries: []StackEntry{mineLayer(2, "b", "a", oidB, oidA), mineLayer(5, "e", "main", oidC, "")}},
			{Name: "web", Key: "k2", Status: CrossOK, Rows: []CrossRow{{ChangeID: chgID(3)}},
				StackEntries: []StackEntry{mineLayer(3, "b", "a", oidB, oidA)}},
			{Name: "old", Key: "k3", Status: CrossOlder, Rows: []CrossRow{{ChangeID: chgID(4)}},
				StackEntries: []StackEntry{mineLayer(4, "b", "a", oidB, oidA), mineLayer(6, "a", "main", oidA, "")}},
		}
	}
	// The store alone: 2's lower layer is not here, so it is in no stack.
	rs := repos()
	StackRepos(rs, nil)
	for _, r := range rs {
		for _, row := range r.Rows {
			if row.Stack != nil {
				t.Errorf("%s %s has a stack without the lists", r.Name, row.ChangeID)
			}
		}
	}
	// The lists: #1 of api is the lower layer (another person's). The same number of the
	// change itself is not a second layer, and web's rows take nothing of api's.
	others := &Others{
		PRs: []OtherPR{{Key: "k1", Repo: "api", Number: 1, Title: "lower", Head: "a", Base: "main", HeadOID: oidD},
			{Key: "k1", Repo: "api", Number: 7, Title: "fork", Head: "a", Base: "main", Fork: true}},
		Mine: []MinePR{{Key: "k1", Repo: "api", Number: 2, Title: "the change itself", Head: "b", Base: "a"}},
	}
	rs = repos()
	entries := len(rs[0].StackEntries)
	StackRepos(rs, others)
	s := rs[0].Rows[0].Stack
	if s == nil || s.Size != 2 || s.Position != 2 || s.Layers[1].Number != 1 || s.Layers[1].Section != StackSectionReview || s.Layers[1].ChangeID != "" {
		t.Fatalf("api: %+v", s)
	}
	// The lower layer is not a change: its head is not compared (GitHub's, not fetched),
	// and nothing says it is approved, so it is waited for.
	if s.Layers[0].Stale != "" || s.Next != (StackNext{Kind: NextWaitLower, Layer: 1, Number: 1}) {
		t.Errorf("api: %+v, next %+v", s.Layers[0], s.Next)
	}
	if rs[0].Rows[1].Stack != nil || rs[1].Rows[0].Stack != nil || rs[2].Rows[0].Stack != nil {
		t.Error("a row not in a stack, of another repository, or of a store not read has one")
	}
	if len(rs[0].StackEntries) != entries {
		t.Error("the store's layers were written over")
	}
}
