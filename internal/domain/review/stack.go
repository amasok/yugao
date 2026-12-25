package review

import "time"

// Pull requests stacked on one another (openspec/changes/archive/2026-12-25-stacked-prs design.md 2 章): the
// rules that join the layers of a repository, and that tell a layer to be stacked again.
// Pure functions: nothing here reads a file, runs a process or asks GitHub.

// MaxStackLayers is the most layers one stack has: the layers beyond it are not joined.
const MaxStackLayers = 20

// StackRef is GitHub's stack a pull request is in, as a reading gave it: the stack's
// number, the pull request's position in it (1 is the bottom) and how many it has. The
// zero value is no stack.
type StackRef struct {
	Number, Position, Size int
}

// StackRefOf is the stack of number, position and size when they are of their form (a
// number of a pull request's range, 1 ≦ position ≦ size ≦ MaxStackLayers), else no stack
// (design.md 6.1: such a pull request is joined by its base only).
func StackRefOf(number, position, size int) StackRef {
	if !ValidPRNumber(number) || size < 1 || size > MaxStackLayers || position < 1 || position > size {
		return StackRef{}
	}
	return StackRef{Number: number, Position: position, Size: size}
}

// Valid reports whether r is a stack (of its form).
func (r StackRef) Valid() bool { return r.Number != 0 && r == StackRefOf(r.Number, r.Position, r.Size) }

// Below reports whether r is the layer right under up in the same GitHub stack.
func (r StackRef) Below(up StackRef) bool {
	return r.Valid() && up.Valid() && r.Number == up.Number && r.Position+1 == up.Position
}

// StackNode is one layer to join: a change, or a pull request not taken in.
type StackNode struct {
	ChangeID string // "" for a pull request not taken in
	Number   int    // the pull request's (0 before it)
	// Head and Base are the branches' names. A node whose names are not of a branch's form,
	// or the same, is joined to nothing.
	Head, Base string
	// Fork: the head is another repository's branch. Never joined (2.3).
	Fork  bool
	Stack StackRef
	// CreatedAt is when the change was made: the older wins among the layers with no pull
	// request on one lower layer.
	CreatedAt time.Time
	// Gone: its pull request is merged or closed. Among the layers on one lower layer a
	// live one wins over it (a branch name used again).
	Gone bool
}

// How a layer is joined to the one under it.
const (
	StackLinkGitHub = "github" // the two are next to each other in one GitHub stack
	StackLinkBase   = "base"   // only the upper's base is the lower's head
)

// StackChain is one stack: the nodes' indexes from the bottom up.
type StackChain struct {
	Layers []int
	// Links[i] is how Layers[i] is joined to Layers[i-1] ("" for the bottom).
	Links []string
	// Faint: Layers[0] is a layer of another chain, shown once under the layer that
	// branched off it (2.3). It counts for the positions only.
	Faint bool
	// Cut: there were more layers above than MaxStackLayers, not joined.
	Cut bool
	// Continues: the chain goes on from one that was cut, whose top layer is the node
	// Below: Layers[0] sits on it, though it is not shown.
	Continues bool
	Below     int
}

// LinkStacks joins nodes, the layers of one repository, into stacks (2.1・2.3): an upper
// layer's base is its lower layer's head. Of the layers on one lower layer one is joined:
// that next to it in the same GitHub stack, else the smallest pull request number, else
// the oldest change; each of the others starts a chain of its own with the lower layer
// shown faint under it. Following the bases back to a layer already walked stops there (a
// ring), and so does the layer after MaxStackLayers. Of two nodes with one head the first
// is the one others sit on. Chains of one layer are left out. The chains are in the order
// of their first real layer in nodes.
func LinkStacks(nodes []StackNode) []StackChain {
	ok := make([]bool, len(nodes))
	byHead := map[string]int{}
	for i, n := range nodes {
		ok[i] = !n.Fork && ValidRef(n.Head) && ValidRef(n.Base) && n.Head != n.Base
		if !ok[i] {
			continue
		}
		if _, dup := byHead[n.Head]; !dup {
			byHead[n.Head] = i
		}
	}
	lower := make([]int, len(nodes))
	next := make([]int, len(nodes))
	for i := range nodes {
		lower[i], next[i] = -1, -1
	}
	for i, n := range nodes {
		if !ok[i] {
			continue
		}
		if l, found := byHead[n.Base]; found && l != i {
			lower[i] = l
		}
	}
	better := func(l, a, b int) bool {
		na, nb := nodes[a], nodes[b]
		if ga, gb := nodes[l].Stack.Below(na.Stack), nodes[l].Stack.Below(nb.Stack); ga != gb {
			return ga
		}
		if na.Gone != nb.Gone {
			return nb.Gone
		}
		if (na.Number > 0) != (nb.Number > 0) {
			return na.Number > 0
		}
		if na.Number != nb.Number {
			return na.Number < nb.Number
		}
		if !na.CreatedAt.Equal(nb.CreatedAt) {
			return na.CreatedAt.Before(nb.CreatedAt)
		}
		if na.ChangeID != nb.ChangeID {
			return na.ChangeID < nb.ChangeID
		}
		return a < b
	}
	for i := range nodes {
		l := lower[i]
		if l < 0 {
			continue
		}
		if next[l] < 0 || better(l, i, next[l]) {
			next[l] = i
		}
	}
	link := func(lo, up int) string {
		if nodes[lo].Stack.Below(nodes[up].Stack) {
			return StackLinkGitHub
		}
		return StackLinkBase
	}
	visited := make([]bool, len(nodes))
	var out []StackChain
	// walk makes the chain from root up. It loops in place of calling itself for the
	// layers beyond MaxStackLayers.
	walk := func(root int, faint bool) {
		below := -1 // the top of the chain cut that this one goes on from
		for root >= 0 {
			ch := StackChain{Continues: below >= 0, Below: max(below, 0)}
			// stop is the faint bottom: a ring that comes back to it ends there, so that no
			// layer is in one chain twice.
			stop := -1
			if faint {
				ch.Faint, stop = true, lower[root]
				ch.Layers, ch.Links = append(ch.Layers, lower[root]), append(ch.Links, "")
			}
			cur := root
			for cur >= 0 && cur != stop && !visited[cur] && len(ch.Layers) < MaxStackLayers {
				visited[cur] = true
				l := ""
				if len(ch.Layers) > 0 {
					l = link(ch.Layers[len(ch.Layers)-1], cur)
				}
				ch.Layers, ch.Links = append(ch.Layers, cur), append(ch.Links, l)
				cur = next[cur]
			}
			over := cur >= 0 && cur != stop && !visited[cur]
			ch.Cut = over
			if len(ch.Layers) >= 2 {
				out = append(out, ch)
			}
			root, faint = -1, false
			if over {
				root, below = cur, ch.Layers[len(ch.Layers)-1]
			}
		}
	}
	for i := range nodes {
		if ok[i] && !visited[i] && (lower[i] < 0 || next[lower[i]] != i) {
			walk(i, lower[i] >= 0)
		}
	}
	// What is left is rings: each is walked once from its first node.
	for i := range nodes {
		if ok[i] && !visited[i] {
			walk(i, false)
		}
	}
	return out
}

// Why a layer is to be stacked again on the one under it (design.md 3.1).
const (
	StaleLowerAdded     = "lower_added"     // commits were added to the lower layer
	StaleLowerRewritten = "lower_rewritten" // the lower layer was rewritten (rebase, amend)
	StaleLowerLanded    = "lower_landed"    // the lower layer went into the trunk, squashed or rebased
	StaleUnknownLower   = "unknown_lower"   // no lower head was ever recorded, and the lower layer is not where this one starts
	StaleTrunkMoved     = "trunk_moved"     // the trunk went ahead and GitHub asks to rebase the stack
)

// MergeStateBehind is GitHub's mergeStateStatus of a pull request whose head is behind its
// base.
const MergeStateBehind = "BEHIND"

// HeadPull is a pull request, open or merged, whose head is a branch asked of GitHub:
// what a merge reads of the branch it goes into (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 2 章). HeadOID is its head ("" when not known).
type HeadPull struct {
	Number  int
	Merged  bool
	HeadOID string
}

// HeadPulls are the pull requests whose head is a branch, the newest first, and the
// commit the branch is at on GitHub now ("" when it has none, or it is not known).
type HeadPulls struct {
	Pulls     []HeadPull
	BranchOID string
}

// StaleInput is what StaleOf compares: values of the store only.
type StaleInput struct {
	// HasLower: the layer has a lower layer, whose head is LowerHead ("" when not known:
	// nothing is told of it).
	HasLower  bool
	LowerHead string
	// BaseOID is the layer's merge-base with its base, UnderOID the lower layer's head last
	// seen in the layer's history ("" for none).
	BaseOID, UnderOID string
	// Rewritten: UnderOID is no longer in the lower layer's history (told with git by who
	// has one; false when not known, which reads as commits added).
	Rewritten bool
	// GitHubStack: the layer's pull request is in a GitHub stack; MergeState is its
	// mergeStateStatus as last synced.
	GitHubStack bool
	MergeState  string
}

// StaleOf is why the layer is to be stacked again ("" when it is not): by comparing what
// the store has, never by asking git.
func StaleOf(in StaleInput) string {
	switch {
	case in.HasLower && ValidOID(in.LowerHead):
		if in.UnderOID != "" {
			if in.LowerHead != in.UnderOID {
				if in.Rewritten {
					return StaleLowerRewritten
				}
				return StaleLowerAdded
			}
		} else if in.LowerHead != in.BaseOID {
			return StaleUnknownLower
		}
	case !in.HasLower && in.UnderOID != "" && in.BaseOID != in.UnderOID:
		return StaleLowerLanded
	}
	if in.GitHubStack && in.MergeState == MergeStateBehind {
		return StaleTrunkMoved
	}
	return ""
}
