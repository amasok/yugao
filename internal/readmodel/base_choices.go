package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// The base a change may be stacked on (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章,
// design-tui.md 11 章): read from git and the store, for the screens of starting a planned
// branch and of changing the base, and (Near) for the agents.

// BaseCandidate is one branch a change may be stacked on. Its JSON is the agents'
// base_candidates; the rest is the TUI's.
type BaseCandidate struct {
	Branch termsafe.Text `json:"branch"`
	// Commits is how many commits the change has on it.
	Commits int `json:"commits"`

	// Added and Removed are the diff's lines on it (Sized: they were read).
	Added, Removed int  `json:"-"`
	Sized          bool `json:"-"`
	// Title is the title of the branch's change or pull request, else its newest commit's
	// subject.
	Title termsafe.Text `json:"-"`
	// ChangeID and Number are the branch's change in yugao and its pull request, when it
	// has one ("" and 0). PR: it has an open one.
	ChangeID string `json:"-"`
	Number   int    `json:"-"`
	// Under is the branch it sits on itself: its change's or pull request's base, else the
	// nearest candidate under it, else the trunk.
	Under termsafe.Text `json:"-"`
	// Trunk is the repository's default branch; Current the change's base now.
	Trunk   bool `json:"-"`
	Current bool `json:"-"`
	// Far: the change's base now, with no head in the middle of its history: the lower
	// layer was rebased, or (InHistory) it has nothing past the trunk.
	Far, InHistory bool `json:"-"`
	// Unpushed: the branch was rewritten here and not pushed. Commits and the lines are
	// over the local branch; until the push the diff begins further down.
	Unpushed bool `json:"-"`
}

// Known reports whether the branch is a change of yugao or has a pull request: it is not
// started together with the one over it.
func (c BaseCandidate) Known() bool { return c.ChangeID != "" || c.Number > 0 }

// BaseChoices are what a head may be stacked on, the nearest first, then the base now when
// it is none of them, and the trunk last.
type BaseChoices struct {
	Head    termsafe.Text
	HeadOID string
	Title   termsafe.Text // the newest commit's subject
	List    []BaseCandidate
}

// Near are the candidates found in the head's history, nearest first, without the trunk:
// what the agents are told (nil for none).
func (b BaseChoices) Near() []BaseCandidate {
	var out []BaseCandidate
	for _, c := range b.List {
		if !c.Trunk && !c.Far {
			out = append(out, c)
		}
	}
	return out
}

// Nearer is the candidate nearer than the base now (ok false when none is).
func (b BaseChoices) Nearer() (near BaseCandidate, ok bool) {
	cands := b.Near()
	if len(cands) == 0 {
		return BaseCandidate{}, false
	}
	for _, c := range b.List {
		if c.Current {
			return cands[0], cands[0].Commits < c.Commits
		}
	}
	return BaseCandidate{}, false
}

// Below are the branches under base that yugao does not have and that have no pull
// request, base first: those that can be started together with a change put on base.
func (b BaseChoices) Below(base termsafe.Text) []BaseCandidate {
	var out []BaseCandidate
	seen := map[termsafe.Text]bool{}
	for !seen[base] {
		seen[base] = true
		c, ok := b.Of(base)
		if !ok || c.Trunk || c.Far || c.Known() {
			break
		}
		out = append(out, c)
		base = c.Under
	}
	return out
}

// Of is the candidate of branch.
func (b BaseChoices) Of(branch termsafe.Text) (BaseCandidate, bool) {
	for _, c := range b.List {
		if c.Branch == branch {
			return c, true
		}
	}
	return BaseCandidate{}, false
}

// StackEntriesWithLists are the layers entries of the repository of key with, when others
// is not nil, the pull requests of GitHub's lists that entries have not.
func StackEntriesWithLists(entries []StackEntry, key string, others *Others) []StackEntry {
	return stackEntriesWith(entries, key, others)
}

// SetBaseResult is the result of set_base (review base --set).
type SetBaseResult struct {
	Change ChangeSummary `json:"change"`
}
