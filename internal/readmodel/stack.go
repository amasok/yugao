package readmodel

import (
	"strconv"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The stack a change is a layer of (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.2): the TUI,
// the CLI and the MCP server give the same type. Every text went through termsafe; the
// kinds and the reasons are values that do not change with the display's language.

// StackMarks are the marks of one file of a layer's diff (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 1 章). Lines has, by a line of the file at HeadOID: with the range all
// (the layer's own diff), the position of the layer over it for a line that layer removes
// or rewrites; with the range trunk, the position of the layer that put the line. A line
// with no mark is not in it. Shifted: none is told, because a layer does not sit on the
// one under it as the store has them.
type StackMarks struct {
	Range   string      `json:"range"`
	HeadOID string      `json:"head_oid"`
	Lines   map[int]int `json:"lines"`
	Shifted bool        `json:"shifted,omitempty"`
}

// Stack is a stack as seen from one of its layers.
type Stack struct {
	Trunk    termsafe.Text `json:"trunk"`    // the branch under the bottom layer
	Size     int           `json:"size"`     // how many layers (the faint ones too)
	Position int           `json:"position"` // the layer seen from (1 is the bottom)
	// GitHub is the number of the GitHub stack when every joint is of one (0 otherwise),
	// Loose how many joints are only a base naming the lower head.
	GitHub int `json:"github,omitempty"`
	Loose  int `json:"loose,omitempty"`
	// Cut: there were more layers above than review.MaxStackLayers, not joined.
	Cut    bool         `json:"cut,omitempty"`
	Layers []StackLayer `json:"layers"` // from the top down
	Next   StackNext    `json:"next"`
	// Restack is what is to be stacked again seen from the layer (restack.go; nil when
	// nothing is).
	Restack *StackRestack `json:"restack,omitempty"`
}

// The sections a layer is in.
const (
	StackSectionReview = "review" // another person's pull request
	StackSectionMine   = "mine"   // one's own pull request
	StackSectionLocal  = "local"  // one's own change before its pull request
)

// The states of a layer.
const (
	StackBeforePR         = "before_pr"
	StackOpen             = "open"
	StackApproved         = "approved"
	StackChangesRequested = "changes_requested"
	StackMerged           = "merged"
	StackClosed           = "closed"
)

// StackLayer is one layer of a Stack.
type StackLayer struct {
	Position int           `json:"position"`
	ChangeID string        `json:"change_id,omitempty"` // when it is a change here
	Number   int           `json:"number,omitempty"`    // the pull request's, when it has one
	Title    termsafe.Text `json:"title"`
	Head     termsafe.Text `json:"head"`
	Section  string        `json:"section"`
	// Link is how it is joined to the layer under it: review.StackLinkGitHub or
	// review.StackLinkBase ("" for the bottom).
	Link  string `json:"link,omitempty"`
	State string `json:"state"`
	CI    string `json:"ci,omitempty"`
	// Here: the layer seen from. Elsewhere: a layer of another section, or the layer a
	// branch left, shown faint. BaseMoved: GitHub changed its pull request's base (#367).
	Here      bool `json:"here,omitempty"`
	Elsewhere bool `json:"elsewhere,omitempty"`
	BaseMoved bool `json:"base_moved,omitempty"`
	// Stale is why it is to be stacked again on the layer under it (review.StaleOf; ""
	// when it is not).
	Stale string `json:"stale,omitempty"`
	// Yours is the viewer's own review of another person's layer taken in, as last
	// synced: StackYoursApproved, or "" (none, another state, or not the viewer's to
	// review). GitHub's decision (State) is everyone's.
	Yours string `json:"yours,omitempty"`
}

// StackYoursApproved: the viewer's latest review of the layer's pull request approves it.
const StackYoursApproved = "approved"

// The kinds of a StackNext, in the order they are looked for (design.md 3.2).
const (
	NextAlignBase   = "align_base"   // the layer's base changed on GitHub
	NextFixBase     = "fix_base"     // the layer's base is the branch of a merged pull request
	NextRestack     = "restack"      // the layer, or one of one's own under it, is to be stacked again
	NextReply       = "reply"        // the layer has comments not answered
	NextPublish     = "publish"      // the layer, or one under it, has no pull request yet
	NextWaitLower   = "wait_lower"   // a lower layer waits for its approval or checks
	NextMerge       = "merge"        // the layers from the bottom to this one can be merged
	NextReviewLower = "review_lower" // (another person's stack) a lower layer was not looked at yet
	NextNone        = "none"
)

// StackNext is what to do next, seen from the layer: the first kind that holds. The
// words are made by the entry point from Kind.
type StackNext struct {
	Kind   string `json:"kind"`
	Layer  int    `json:"layer,omitempty"`  // the position of the layer it is about
	Number int    `json:"number,omitempty"` // that layer's pull request (when it has one)
	Count  int    `json:"count,omitempty"`  // how many (reply)
}

// StackPos is the little of a Stack a row of a list shows: where the row's layer is, how
// it is joined to the one under it, and its marks.
type StackPos struct {
	Position, Size int
	Link           string
	Stale          bool
	BaseMoved      bool
}

// Pos is the place of the layer s is seen from (the zero value for nil).
func (s *Stack) Pos() StackPos {
	if s == nil {
		return StackPos{}
	}
	p := StackPos{Position: s.Position, Size: s.Size}
	for _, l := range s.Layers {
		if l.Here {
			p.Link, p.Stale, p.BaseMoved = l.Link, l.Stale != "", l.BaseMoved
		}
	}
	return p
}

// StackEntry is the material of one layer: a change of a store, or a pull request of
// GitHub's list not taken in. Its values are not trusted: StacksOf checks them.
type StackEntry struct {
	Node  review.StackNode
	Title string
	// Mine: one's own (a change of one's own branch, or the viewer's pull request).
	Mine bool
	// PRState is the pull request's state as last read (OPEN, CLOSED, MERGED; "" when not
	// read), Decision its review decision, CI its checks' state.
	PRState, Decision, CI string
	BaseMoved             bool
	// HeadOID, BaseOID, UnderOID and MergeState are what review.StaleOf compares ("" for a
	// pull request not taken in).
	HeadOID, BaseOID, UnderOID, MergeState string
	// UnderRewritten: the lower layer's history had UnderOID no more when a refresh last
	// looked (review.Change.UnderRewritten).
	UnderRewritten bool
	// Unread: the pull request's review and checks were not read (one of GitHub's list not
	// taken in): nothing says it waits for nothing.
	Unread bool
	// Awaiting is how many of GitHub's threads wait for the viewer's answer.
	Awaiting int
	// ViewerApproved: the viewer's latest review of the pull request, as last synced,
	// approves it (asked of another person's pull request taken in).
	ViewerApproved bool
}

// state is the layer's state.
func (e StackEntry) state() string {
	switch {
	case e.PRState == review.PRMerged:
		return StackMerged
	case e.PRState == review.PRClosed:
		return StackClosed
	case e.Node.Number <= 0:
		return StackBeforePR
	case e.Decision == "APPROVED":
		return StackApproved
	case e.Decision == "CHANGES_REQUESTED":
		return StackChangesRequested
	}
	return StackOpen
}

func (e StackEntry) section() string {
	switch {
	case !e.Mine:
		return StackSectionReview
	case e.Node.Number > 0:
		return StackSectionMine
	}
	return StackSectionLocal
}

// ready reports whether the layer's pull request waits for nothing: read and open,
// approved (or asked no review), its checks not failing nor running, and GitHub not
// saying it cannot be merged (as the merge's own check reads mergeStateStatus). A pull
// request not read is not ready: nothing says so.
func (e StackEntry) ready() bool {
	if e.Unread || e.Node.Number <= 0 || e.PRState != review.PROpen {
		return false
	}
	switch e.MergeState {
	case "BLOCKED", review.MergeStateBehind, "DIRTY", "DRAFT", "UNKNOWN":
		return false
	}
	if e.Decision != "" && e.Decision != "APPROVED" {
		return false
	}
	return e.ci() == "" || e.ci() == "SUCCESS"
}

func (e StackEntry) ci() string {
	return oneOf(e.CI, true, "SUCCESS", "FAILURE", "ERROR", "PENDING", "EXPECTED")
}

// gone reports whether the layer's pull request is merged or closed.
func (e StackEntry) gone() bool {
	return e.PRState == review.PRMerged || e.PRState == review.PRClosed
}

// StacksOf joins entries, the layers of one repository, by review.LinkStacks, and gives
// the stack of each change that is a layer of one, by the change's id: a change in no
// stack has none, but one alone that is to be stacked again (its lower layer went into
// the trunk squashed, design-base.md 5 章) has a stack of itself, which says so. Why a
// layer is to be stacked again is told from the entries' values only: nothing is asked
// of git here.
func StacksOf(entries []StackEntry) map[string]*Stack { return stacksOf(entries, false) }

// StackNumberKey is the key StacksWithLists gives the stack of pull request n by, when
// no change here is of it (no change's id begins with #).
func StackNumberKey(n int) string { return "#" + strconv.Itoa(n) }

// StacksWithLists is StacksOf with, by StackNumberKey, the stacks seen from the layers
// that are pull requests not taken in: a list's rows of them are layers too.
func StacksWithLists(entries []StackEntry) map[string]*Stack { return stacksOf(entries, true) }

// Chain names the stack among those of its repository: the same for every layer it is
// seen from ("" for nil).
func (s *Stack) Chain() string {
	if s == nil || len(s.Layers) == 0 {
		return ""
	}
	if top := s.Layers[0]; top.ChangeID != "" {
		return top.ChangeID
	} else if top.Number > 0 {
		return StackNumberKey(top.Number)
	}
	return ""
}

func stacksOf(entries []StackEntry, numbers bool) map[string]*Stack {
	nodes := make([]review.StackNode, len(entries))
	for i, e := range entries {
		nodes[i] = e.Node
		nodes[i].Stack = review.StackRefOf(e.Node.Stack.Number, e.Node.Stack.Position, e.Node.Stack.Size)
		nodes[i].Gone = e.gone()
	}
	out := map[string]*Stack{}
	inChain := make([]bool, len(entries))
	add := func(ch review.StackChain) {
		// The layers from the bottom up, as the chain has them.
		layers := make([]StackLayer, len(ch.Layers))
		// unders: the lower head each layer is known to sit on; can: one's own open changes
		// here (restackOf).
		unders, can := make([]string, len(ch.Layers)), make([]bool, len(ch.Layers))
		st := Stack{Size: len(ch.Layers), Cut: ch.Cut,
			Trunk: termsafe.VisibleText(nodes[ch.Layers[0]].Base).Clip(256)}
		github := nodes[ch.Layers[0]].Stack.Number
		for i, idx := range ch.Layers {
			e := entries[idx]
			faint := ch.Faint && i == 0
			l := StackLayer{Position: i + 1, Number: prNumber(int64(e.Node.Number)),
				Title:   termsafe.VisibleText(e.Title).Clip(256),
				Head:    termsafe.VisibleText(e.Node.Head).Clip(256),
				Section: e.section(), Link: ch.Links[i], State: e.state(), CI: e.ci(), BaseMoved: e.BaseMoved}
			if id := textfit.Clip(termsafe.Visible(e.Node.ChangeID), 64); review.ValidID(review.PrefixChange, id) {
				l.ChangeID = id
			}
			if e.ViewerApproved && !e.Mine && l.ChangeID != "" && e.PRState == review.PROpen {
				l.Yours = StackYoursApproved
			}
			switch ch.Links[i] {
			case review.StackLinkBase:
				st.Loose++
			}
			if !faint {
				inChain[idx] = true
			}
			if l.ChangeID != "" && !faint && !e.gone() {
				in := review.StaleInput{BaseOID: e.BaseOID, UnderOID: e.UnderOID, Rewritten: e.UnderRewritten,
					GitHubStack: nodes[idx].Stack.Valid(), MergeState: e.MergeState}
				below := -1
				switch {
				case i > 0:
					below = ch.Layers[i-1]
				case ch.Continues:
					below = ch.Below // the layer under it is the top of the chain cut
				}
				if below >= 0 {
					in.HasLower = true
					if lo := entries[below]; lo.Node.ChangeID != "" {
						// Only a change's head is compared: a pull request not taken in has
						// GitHub's, which this computer may not have fetched.
						in.LowerHead = lo.HeadOID
					}
				}
				l.Stale = review.StaleOf(in)
				can[i] = e.Mine
				under := e.UnderOID
				if under == "" && (!in.HasLower || in.LowerHead == e.BaseOID) {
					under = e.BaseOID // it starts where the layer under it (or the trunk) is
				}
				if review.ValidOID(under) {
					unders[i] = under
				}
			}
			layers[i] = l
		}
		if len(layers) == 1 && layers[0].Stale == "" {
			return
		}
		if st.Loose == 0 && len(layers) > 1 {
			st.GitHub = github
		}
		for i := range ch.Layers {
			key := layers[i].ChangeID
			if key == "" && numbers && layers[i].Number > 0 {
				key = StackNumberKey(layers[i].Number)
			}
			if (ch.Faint && i == 0) || key == "" {
				continue
			}
			if _, dup := out[key]; dup {
				continue
			}
			s := st
			s.Position = i + 1
			s.Layers = make([]StackLayer, 0, len(layers))
			for j := len(layers) - 1; j >= 0; j-- {
				l := layers[j]
				l.Here = j == i
				l.Elsewhere = (ch.Faint && j == 0) || l.Section != layers[i].Section
				s.Layers = append(s.Layers, l)
			}
			s.Next = stackNext(entries, ch, layers, i, st.GitHub != 0)
			s.Restack = restackOf(entries, ch, layers, unders, can, i)
			out[key] = &s
		}
	}
	for _, ch := range review.LinkStacks(nodes) {
		add(ch)
	}
	// A change alone: it has a stack only when it is to be stacked again. One whose base
	// is a layer's head is not alone (the one layer left over a cut chain): nothing is
	// told of it. A fork's head is no layer to sit on, whatever its name.
	heads := map[string]bool{}
	for _, n := range nodes {
		if !n.Fork {
			heads[n.Head] = true
		}
	}
	for i := range entries {
		if !inChain[i] && !entries[i].gone() && !nodes[i].Fork && !heads[nodes[i].Base] {
			add(review.StackChain{Layers: []int{i}, Links: []string{""}})
		}
	}
	return out
}

// stackNext is what to do next seen from layer h of the chain ch (layers from the bottom
// up, as ch.Layers): the first kind that holds (design.md 3.2).
func stackNext(entries []StackEntry, ch review.StackChain, layers []StackLayer, h int, github bool) StackNext {
	at := func(kind string, i int) StackNext {
		return StackNext{Kind: kind, Layer: i + 1, Number: layers[i].Number}
	}
	e := func(i int) StackEntry { return entries[ch.Layers[i]] }
	here := e(h)
	if layers[h].BaseMoved {
		return at(NextAlignBase, h)
	}
	if !here.Mine {
		if here.Awaiting > 0 {
			n := at(NextReply, h)
			n.Count = min(here.Awaiting, MaxCount+1)
			return n
		}
		for i := 0; i < h; i++ {
			if !e(i).Mine && layers[i].ChangeID == "" && !e(i).gone() {
				return at(NextReviewLower, i)
			}
		}
		return StackNext{Kind: NextNone}
	}
	if h > 0 && layers[h-1].State == StackMerged {
		return at(NextFixBase, h)
	}
	for i := 0; i <= h; i++ {
		if e(i).Mine && layers[i].Stale != "" {
			return at(NextRestack, i)
		}
	}
	if here.Awaiting > 0 {
		n := at(NextReply, h)
		n.Count = min(here.Awaiting, MaxCount+1)
		return n
	}
	for i := 0; i <= h; i++ {
		if e(i).Mine && layers[i].State == StackBeforePR {
			return at(NextPublish, i)
		}
	}
	lowest := -1 // the lowest layer not merged
	for i := 0; i <= h; i++ {
		if layers[i].State == StackMerged {
			continue
		}
		if i < h && e(i).gone() {
			// A lower pull request closed without merging: nothing above goes in through it.
			return StackNext{Kind: NextNone}
		}
		if lowest < 0 {
			lowest = i
		}
		if i < h && !e(i).ready() {
			return at(NextWaitLower, i)
		}
	}
	if here.ready() && (github || lowest == h) {
		return at(NextMerge, h)
	}
	return StackNext{Kind: NextNone}
}

// StackEntriesOfLists are the layers GitHub's lists give for the registered repository
// key: the viewer's own pull requests and the other people's, those of numbers (the pull
// requests the store's changes already are) left out. The lists were read for the
// dashboard: nothing more is asked of GitHub.
func StackEntriesOfLists(key string, others Others, numbers map[int]bool) []StackEntry {
	var out []StackEntry
	seen := map[int]bool{}
	for _, p := range others.Mine {
		if p.RepoKey() != key || p.Number <= 0 || numbers[p.Number] || seen[p.Number] {
			continue
		}
		seen[p.Number] = true
		out = append(out, StackEntry{Mine: true, Unread: true, Title: string(p.Title), PRState: review.PROpen, HeadOID: p.HeadOID,
			Node: review.StackNode{Number: p.Number, Head: string(p.Head), Base: string(p.Base), Fork: p.Fork, Stack: p.Stack}})
	}
	for _, p := range others.PRs {
		if p.RepoKey() != key || p.Number <= 0 || numbers[p.Number] || seen[p.Number] {
			continue
		}
		seen[p.Number] = true
		out = append(out, StackEntry{Unread: true, Title: string(p.Title), PRState: review.PROpen, HeadOID: p.HeadOID,
			Node: review.StackNode{Number: p.Number, Head: string(p.Head), Base: string(p.Base), Fork: p.Fork, Stack: p.Stack}})
	}
	return out
}

// StackRepos puts on the rows of repos the stacks their changes are layers of: from the
// layers each repository's store gave (CrossRepo.StackEntries) and, when others is not
// nil, the pull requests of GitHub's lists not taken in. A change in no stack has none.
func StackRepos(repos []CrossRepo, others *Others) {
	for i := range repos {
		r := &repos[i]
		if r.Status != CrossOK || len(r.StackEntries) == 0 {
			continue
		}
		stacks := StacksOf(stackEntriesWith(r.StackEntries, r.RepoKey(), others))
		for j := range r.Rows {
			r.Rows[j].Stack = stacks[r.Rows[j].ChangeID]
		}
	}
}
