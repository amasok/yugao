package review

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// checkChains is what every answer of LinkStacks holds, whatever the nodes are.
func checkChains(t *testing.T, label string, nodes []StackNode, chains []StackChain) {
	t.Helper()
	real := map[int]bool{}
	for _, ch := range chains {
		if len(ch.Layers) < 2 || len(ch.Layers) > MaxStackLayers || len(ch.Links) != len(ch.Layers) || ch.Links[0] != "" {
			t.Fatalf("%s: a chain of a wrong form: %+v", label, ch)
		}
		seen := map[int]bool{}
		for i, n := range ch.Layers {
			if seen[n] {
				t.Fatalf("%s: a layer twice in one chain: %+v", label, ch)
			}
			seen[n] = true
			if nodes[n].Fork {
				t.Fatalf("%s: a fork in a chain: %+v", label, ch)
			}
			if i > 0 && nodes[n].Base != nodes[ch.Layers[i-1]].Head {
				t.Fatalf("%s: layer %d is not on the one under it: %+v", label, i, ch)
			}
			if ch.Faint && i == 0 {
				continue
			}
			if real[n] {
				t.Fatalf("%s: node %d is a real layer of two chains", label, n)
			}
			real[n] = true
		}
	}
}

// Rings, branches, forks, duplicated and unusable names thrown together: LinkStacks ends
// and no node is a real layer of two chains.
func TestLinkStacksRandomAttack(t *testing.T) {
	t.Parallel()
	names := []string{"main", "a", "b", "c", "d", "e", "f", "g", "", "x\x1b[2J", "-r", "h..i"}
	r := rand.New(rand.NewPCG(3, 7))
	for round := range 3000 {
		nodes := make([]StackNode, r.IntN(40))
		for i := range nodes {
			nodes[i] = StackNode{Number: r.IntN(12), Head: names[r.IntN(len(names))], Base: names[r.IntN(len(names))],
				Fork:  r.IntN(10) == 0,
				Stack: StackRef{Number: r.IntN(3), Position: r.IntN(4), Size: r.IntN(5)}}
		}
		checkChains(t, fmt.Sprintf("round %d", round), nodes, LinkStacks(nodes))
	}
}

// A release pull request (develop into main) beside its back-merge (main into develop)
// is a ring of two; with another pull request into main, the lower layer of the branch is
// not shown twice.
func TestLinkStacksRingBranchAttack(t *testing.T) {
	t.Parallel()
	nodes := []StackNode{
		{Number: 10, Head: "develop", Base: "main"},
		{Number: 11, Head: "main", Base: "develop"},
		{Number: 3, Head: "hotfix", Base: "main"},
	}
	checkChains(t, "ring with a branch", nodes, LinkStacks(nodes))
}

// Thousands of layers: one long line, one long ring, and all on one lower layer.
func TestLinkStacksManyAttack(t *testing.T) {
	t.Parallel()
	const n = 4000
	line, ring, fan := make([]StackNode, n), make([]StackNode, n), make([]StackNode, n)
	for i := range n {
		line[i] = StackNode{Number: i + 1, Head: fmt.Sprintf("l%d", i), Base: fmt.Sprintf("l%d", i-1)}
		ring[i] = StackNode{Number: i + 1, Head: fmt.Sprintf("r%d", i), Base: fmt.Sprintf("r%d", (i+n-1)%n)}
		fan[i] = StackNode{Number: i + 1, Head: fmt.Sprintf("f%d", i), Base: "f0"}
	}
	fan[0].Base = "main"
	for label, nodes := range map[string][]StackNode{"line": line, "ring": ring, "fan": fan} {
		checkChains(t, label, nodes, LinkStacks(nodes))
	}
}

// The bound at its edges: a line of 21, 40 and 41 layers.
func TestLinkStacksEdgesAttack(t *testing.T) {
	t.Parallel()
	for n, want := range map[int][]int{20: {20}, 21: {20}, 22: {20, 2}, 40: {20, 20}, 41: {20, 20}} {
		nodes := make([]StackNode, n)
		for i := range nodes {
			base := fmt.Sprintf("l%d", i-1)
			if i == 0 {
				base = "main"
			}
			nodes[i] = StackNode{Number: i + 1, Head: fmt.Sprintf("l%d", i), Base: base}
		}
		chains := LinkStacks(nodes)
		checkChains(t, fmt.Sprint(n), nodes, chains)
		got := []int{}
		for _, ch := range chains {
			got = append(got, len(ch.Layers))
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%d layers: chains of %v, want %v", n, got, want)
		}
		if n > 20 && !chains[0].Cut {
			t.Errorf("%d layers: the first chain does not say it was cut", n)
		}
	}
}
