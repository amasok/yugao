package review

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// chainsText writes chains as "1>2>3" a chain (the nodes' numbers from the bottom, "~"
// before a faint bottom, "=" for a joint of a GitHub stack, ">" for one of the base only,
// "+" after a cut chain), in their order.
func chainsText(nodes []StackNode, chains []StackChain) string {
	var out []string
	for _, ch := range chains {
		var b strings.Builder
		for i, idx := range ch.Layers {
			switch {
			case i == 0 && ch.Faint:
				b.WriteString("~")
			case i == 0:
			case ch.Links[i] == StackLinkGitHub:
				b.WriteString("=")
			case ch.Links[i] == StackLinkBase:
				b.WriteString(">")
			default:
				b.WriteString("?")
			}
			if n := nodes[idx]; n.Number > 0 {
				fmt.Fprintf(&b, "%d", n.Number)
			} else {
				b.WriteString(n.ChangeID)
			}
		}
		if ch.Cut {
			b.WriteString("+")
		}
		out = append(out, b.String())
	}
	return strings.Join(out, " ")
}

// The rules that join the layers (openspec/changes/archive/2026-12-25-stacked-prs design.md 2.1・2.3).
func TestLinkStacks(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	pr := func(n int, head, base string) StackNode { return StackNode{Number: n, Head: head, Base: base} }
	gh := func(n int, head, base string, stack, pos, size int) StackNode {
		return StackNode{Number: n, Head: head, Base: base, Stack: StackRef{Number: stack, Position: pos, Size: size}}
	}
	local := func(id, head, base string, age int) StackNode {
		return StackNode{ChangeID: id, Head: head, Base: base, CreatedAt: t0.Add(time.Duration(age) * time.Hour)}
	}
	for _, tc := range []struct {
		name  string
		nodes []StackNode
		want  string
	}{
		{"nothing", nil, ""},
		{"one pull request is no stack", []StackNode{pr(1, "a", "main")}, ""},
		{"three by their bases, in any order", []StackNode{pr(3, "c", "b"), pr(1, "a", "main"), pr(2, "b", "a")}, "1>2>3"},
		{"a GitHub stack", []StackNode{gh(1, "a", "main", 7, 1, 3), gh(2, "b", "a", 7, 2, 3), gh(3, "c", "b", 7, 3, 3)}, "1=2=3"},
		{"joints of both kinds", []StackNode{gh(1, "a", "main", 7, 1, 2), gh(2, "b", "a", 7, 2, 2), pr(3, "c", "b")}, "1=2>3"},
		{"two GitHub stacks one on the other are joined by the base",
			[]StackNode{gh(1, "a", "main", 7, 1, 2), gh(2, "b", "a", 7, 2, 2), gh(3, "c", "b", 8, 1, 2), gh(4, "d", "c", 8, 2, 2)}, "1=2>3=4"},
		{"positions that do not follow are joined by the base", []StackNode{gh(1, "a", "main", 7, 1, 3), gh(2, "b", "a", 7, 3, 3)}, "1>2"},
		{"a change before its pull request on a pull request", []StackNode{pr(1, "a", "main"), local("chg_x", "b", "a", 0)}, "1>chg_x"},
		{"a branch: the smaller number goes on, the other starts its own with the lower faint",
			[]StackNode{pr(1, "a", "main"), pr(5, "c", "a"), pr(2, "b", "a")}, "1>2 ~1>5"},
		{"a branch: the same GitHub stack wins over a smaller number",
			[]StackNode{gh(1, "a", "main", 7, 1, 2), pr(2, "b", "a"), gh(5, "c", "a", 7, 2, 2)}, "1=5 ~1>2"},
		{"a branch: a pull request wins over a change with none, the older change over the newer",
			[]StackNode{pr(1, "a", "main"), local("chg_new", "n", "a", 2), local("chg_old", "o", "a", 1)}, "1>chg_old ~1>chg_new"},
		{"a branch whose loser has layers above", []StackNode{pr(1, "a", "main"), pr(2, "b", "a"), pr(3, "c", "a"), pr(4, "d", "c")}, "1>2 ~1>3>4"},
		{"a fork is never joined, nor sat on", []StackNode{pr(1, "a", "main"), {Number: 2, Head: "b", Base: "a", Fork: true}, pr(3, "c", "b")}, ""},
		{"a fork's head of the same name is not the lower layer",
			[]StackNode{{Number: 1, Head: "a", Base: "main", Fork: true}, pr(2, "a", "main"), pr(3, "b", "a")}, "2>3"},
		{"a ring is cut", []StackNode{pr(1, "a", "c"), pr(2, "b", "a"), pr(3, "c", "b")}, "1>2>3"},
		{"a ring of two", []StackNode{pr(1, "a", "b"), pr(2, "b", "a")}, "1>2"},
		{"a pull request on itself", []StackNode{pr(1, "a", "a"), pr(2, "b", "a")}, ""},
		{"names not of a branch's form join nothing",
			[]StackNode{pr(1, "a", "main"), pr(2, "b\x1b[31m", "a"), pr(3, "c", "b\x1b[31m"), pr(4, "", "a"), pr(5, "e", "")}, ""},
		{"two layers of one head: the first is sat on", []StackNode{pr(1, "a", "main"), pr(9, "a", "main"), pr(2, "b", "a")}, "1>2"},
	} {
		got := LinkStacks(tc.nodes)
		if s := chainsText(tc.nodes, got); s != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, s, tc.want)
		}
		for _, ch := range got {
			if len(ch.Layers) != len(ch.Links) || ch.Links[0] != "" {
				t.Errorf("%s: links %v of layers %v", tc.name, ch.Links, ch.Layers)
			}
		}
	}
}

// A stack has MaxStackLayers layers at most: what is above starts another, and the cut
// one says so. Every layer is in one chain only.
func TestLinkStacksBound(t *testing.T) {
	t.Parallel()
	var nodes []StackNode
	for i := 1; i <= 2*MaxStackLayers+5; i++ {
		nodes = append(nodes, StackNode{Number: i, Head: fmt.Sprintf("b%d", i), Base: fmt.Sprintf("b%d", i-1)})
	}
	got := LinkStacks(nodes)
	if len(got) != 3 {
		t.Fatalf("%d chains: %s", len(got), chainsText(nodes, got))
	}
	seen := map[int]bool{}
	for i, ch := range got {
		if len(ch.Layers) > MaxStackLayers {
			t.Errorf("chain %d has %d layers", i, len(ch.Layers))
		}
		if ch.Cut != (i < 2) || ch.Faint {
			t.Errorf("chain %d: cut %v, faint %v", i, ch.Cut, ch.Faint)
		}
		for _, idx := range ch.Layers {
			if seen[idx] {
				t.Errorf("node %d is in two chains", idx)
			}
			seen[idx] = true
		}
	}
	if len(seen) != len(nodes) {
		t.Errorf("%d of %d nodes are in a chain", len(seen), len(nodes))
	}
}

// GitHub's stack of a pull request is taken only in its form (design.md 6.1).
func TestStackRefOf(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		number, position, size int
		ok                     bool
	}{
		{7, 1, 1, true}, {7, 2, 3, true}, {7, MaxStackLayers, MaxStackLayers, true},
		{0, 1, 2, false}, {-1, 1, 2, false}, {MaxPRNumber + 1, 1, 2, false},
		{7, 0, 2, false}, {7, 3, 2, false}, {7, -1, 2, false},
		{7, 1, 0, false}, {7, 1, MaxStackLayers + 1, false}, {7, MaxStackLayers + 1, MaxStackLayers + 1, false},
	} {
		got := StackRefOf(tc.number, tc.position, tc.size)
		if want := (StackRef{}); !tc.ok && got != want {
			t.Errorf("%+v was taken: %+v", tc, got)
		}
		if want := (StackRef{Number: tc.number, Position: tc.position, Size: tc.size}); tc.ok && (got != want || !got.Valid()) {
			t.Errorf("%+v: %+v", tc, got)
		}
		if raw := (StackRef{Number: tc.number, Position: tc.position, Size: tc.size}); raw.Valid() != tc.ok {
			t.Errorf("%+v: Valid %v", tc, raw.Valid())
		}
	}
	lo, up := StackRef{Number: 7, Position: 1, Size: 3}, StackRef{Number: 7, Position: 2, Size: 3}
	if !lo.Below(up) || up.Below(lo) || lo.Below(lo) || lo.Below(StackRef{Number: 8, Position: 2, Size: 3}) ||
		(StackRef{}).Below(StackRef{Position: 1}) || lo.Below(StackRef{Number: 7, Position: 3, Size: 3}) {
		t.Error("Below")
	}
}

// Why a layer is to be stacked again (design.md 3.1), from the store's values.
func TestStaleOf(t *testing.T) {
	t.Parallel()
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	for _, tc := range []struct {
		name string
		in   StaleInput
		want string
	}{
		{"on its lower layer", StaleInput{HasLower: true, LowerHead: a, BaseOID: a, UnderOID: a}, ""},
		{"commits went into the lower layer", StaleInput{HasLower: true, LowerHead: b, BaseOID: a, UnderOID: a}, StaleLowerAdded},
		{"the lower layer was rewritten", StaleInput{HasLower: true, LowerHead: b, BaseOID: c, UnderOID: a, Rewritten: true}, StaleLowerRewritten},
		{"Rewritten says nothing when the lower layer did not move", StaleInput{HasLower: true, LowerHead: a, BaseOID: a, UnderOID: a, Rewritten: true}, ""},
		{"a change from before: nothing recorded, started on the lower head", StaleInput{HasLower: true, LowerHead: a, BaseOID: a}, ""},
		{"a change from before: nothing recorded, not on the lower head", StaleInput{HasLower: true, LowerHead: b, BaseOID: a}, StaleUnknownLower},
		{"a lower head not known tells nothing", StaleInput{HasLower: true, BaseOID: a, UnderOID: b}, ""},
		{"a lower head not of a commit's form tells nothing", StaleInput{HasLower: true, LowerHead: "zz", BaseOID: a, UnderOID: b}, ""},
		{"the lower layer went into the trunk squashed", StaleInput{BaseOID: c, UnderOID: a}, StaleLowerLanded},
		{"no lower layer, nothing recorded", StaleInput{BaseOID: c}, ""},
		{"no lower layer, starting where it was", StaleInput{BaseOID: a, UnderOID: a}, ""},
		{"the trunk went ahead of a GitHub stack", StaleInput{BaseOID: c, GitHubStack: true, MergeState: MergeStateBehind}, StaleTrunkMoved},
		{"behind, but in no GitHub stack", StaleInput{BaseOID: c, MergeState: MergeStateBehind}, ""},
		{"a GitHub stack not behind", StaleInput{BaseOID: c, GitHubStack: true, MergeState: "CLEAN"}, ""},
		{"the lower layer's reason comes before the trunk's",
			StaleInput{HasLower: true, LowerHead: b, BaseOID: a, UnderOID: a, GitHubStack: true, MergeState: MergeStateBehind}, StaleLowerAdded},
		{"the trunk's reason on a layer that is on its lower one",
			StaleInput{HasLower: true, LowerHead: a, BaseOID: a, UnderOID: a, GitHubStack: true, MergeState: MergeStateBehind}, StaleTrunkMoved},
	} {
		if got := StaleOf(tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if all := []string{StaleLowerAdded, StaleLowerRewritten, StaleLowerLanded, StaleUnknownLower, StaleTrunkMoved}; !reflect.DeepEqual(all,
		[]string{"lower_added", "lower_rewritten", "lower_landed", "unknown_lower", "trunk_moved"}) {
		t.Errorf("the reasons' values changed: %v", all)
	}
}
