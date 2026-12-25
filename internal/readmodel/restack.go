package readmodel

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Stacking layers again on a lower layer that changed (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 7 章). yugao runs no rebase and no push: what is here is read only, for
// the screen (b), `yugao review restack` and the agents (a change's stack.restack).

// StackRestack is what is to be stacked again, seen from a layer of one's own stack: told
// from the store's values only (StacksOf). nil when nothing is.
type StackRestack struct {
	// Reason is why: the review.Stale… of the lowest layer to stack again.
	Reason string `json:"reason"`
	// Layers are the layers to stack again, the lowest first: that one and one's own
	// layers over it, one on another. Another person's layer, and those over it, are not
	// in it.
	Layers []RestackLayer `json:"layers"`
}

// RestackLayer is one layer to stack again.
type RestackLayer struct {
	Position int           `json:"position"`
	Number   int           `json:"number,omitempty"`
	Head     termsafe.Text `json:"head"`
	// Onto is the branch it goes on: its base, the head of the layer under it (the trunk
	// for the bottom one).
	Onto termsafe.Text `json:"onto"`
	// UnderOID is the lower layer's head it was last known to sit on ("" when it was never
	// recorded: every commit since the merge-base is put again then).
	UnderOID string `json:"under_oid,omitempty"`
}

// restackOf is what is to be stacked again seen from layer h of a chain (layers from the
// bottom up): from the lowest layer of one's own at or under h that is to be, up through
// one's own layers. unders are the lower heads the layers sit on, can the layers that are
// one's own open changes here.
func restackOf(entries []StackEntry, ch review.StackChain, layers []StackLayer, unders []string, can []bool, h int) *StackRestack {
	if !can[h] {
		return nil
	}
	from := -1
	for j := 0; j <= h; j++ {
		if can[j] && layers[j].Stale != "" {
			from = j
			break
		}
	}
	if from < 0 {
		return nil
	}
	r := &StackRestack{Reason: layers[from].Stale}
	for j := from; j < len(layers) && can[j]; j++ {
		r.Layers = append(r.Layers, RestackLayer{Position: j + 1, Number: layers[j].Number, Head: layers[j].Head,
			Onto: termsafe.PathText(entries[ch.Layers[j]].Node.Base).Clip(256), UnderOID: unders[j]})
	}
	return r
}

// Restack is the screen of stacking layers again (Query.Restack): StackRestack with what
// git and the store tell more, and the commands made of them. Reason "" : nothing is to
// be stacked again.
type Restack struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo,omitempty"` // owner/name
	Number   int           `json:"number,omitempty"`
	Head     termsafe.Text `json:"head"`
	Base     termsafe.Text `json:"base"`
	Reason   string        `json:"reason,omitempty"`
	// Stack is the stack the change is a layer of, as its overview has it.
	Stack *Stack `json:"stack,omitempty"`
	// Lower is the layer that changed under the lowest one to stack again (nil when that
	// one has no layer under it: the lower layer went into the trunk, or the trunk moved).
	Lower *RestackLower `json:"lower,omitempty"`
	// Commits are the commits that came into the lower layer since (the oldest first, at
	// most MaxRestackCommits; MoreCommits more), when commits were added to it.
	Commits     []Commit `json:"commits,omitempty"`
	MoreCommits int      `json:"more_commits,omitempty"`
	// Conflicts are the files both the lower layer's new commits and a layer to stack
	// again change (by name only: no merge is tried).
	Conflicts []RestackConflict `json:"conflicts,omitempty"`
	// Remote is the remote's name the commands use ("" when it has none of a form to use).
	Remote string `json:"remote,omitempty"`
	// Fetch: the commands begin with a fetch (the branch to go on is the remote's).
	Fetch bool          `json:"fetch,omitempty"`
	Steps []RestackStep `json:"steps,omitempty"`
	// Push is the command that sends the layers stacked again ("" when none has a pull
	// request whose head on GitHub is known). It is the user's to run, and is not one of
	// Commands: an agent that runs those in turn stops before it.
	Push string `json:"push,omitempty"`
	// Commands are the commands in the order to run them: the fetch, then each step's
	// rebase. Made only of names and object ids that passed their checks, each quoted as
	// one word of a POSIX shell. Empty when a name did not pass.
	Commands []string `json:"commands,omitempty"`
	// GitHubAhead are the positions of the layers whose pull request's head on GitHub is
	// not in the branch's history here (commits pushed there, not pulled in yet): no
	// command is made while there is one, since stacking again would lose them.
	GitHubAhead []int `json:"github_ahead,omitempty"`
	// GitHub is the number of the GitHub stack when the layers are of one (0 otherwise):
	// GitHub can rebase it.
	GitHub int `json:"github,omitempty"`
}

// RestackResult is the result of `yugao review restack --json`.
type RestackResult struct {
	Restack Restack `json:"restack"`
}

// MaxRestackCommits and MaxRestackConflicts are how many a Restack lists.
const (
	MaxRestackCommits   = 20
	MaxRestackConflicts = 20
)

// RestackLower is the lower layer that changed: its head as the layer over it last knew
// it (From, "" when never recorded) and now (To).
type RestackLower struct {
	Position int           `json:"position"`
	Number   int           `json:"number,omitempty"`
	Head     termsafe.Text `json:"head"`
	From     string        `json:"from,omitempty"`
	To       string        `json:"to"`
}

// RestackConflict is a file the lower layer's new commits and layers to stack again both
// change.
type RestackConflict struct {
	Path   termsafe.Text `json:"path"`
	Layers []int         `json:"layers"` // the positions of the layers to stack again that change it
}

// RestackStep is the rebase of one layer.
type RestackStep struct {
	RestackLayer
	// Onto (of RestackLayer) is the name the command goes on: the branch, or
	// <remote>/<branch> when the branch here is not the lower layer's head.
	// GitHubOID is the layer's head on GitHub as last synced ("" without a pull request):
	// what the push expects there.
	GitHubOID string `json:"github_oid,omitempty"`
	// Command is the rebase ("" when a name or an object id did not pass its check).
	Command string `json:"command,omitempty"`
}
