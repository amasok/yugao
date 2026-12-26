package outbox

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The merge of several pull requests of GitHub's stack at once (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3 章): one operation, approved once, of the changes of all its layers. All
// of what GitHub had is approved (the stack's number, its base, each layer's pull request,
// branch and head) and compared with GitHub again before it is asked; what came of it is
// always read off the pull requests, never taken from the answer to the asking alone.

// MaxMergeLayers is how many pull requests one approval merges.
const MaxMergeLayers = 10

// MergeLayer is one pull request of a stack's merge.
type MergeLayer struct {
	Number   int    `json:"number"`
	PRNodeID string `json:"pr_node_id"`
	Branch   string `json:"branch"`   // the head branch
	HeadOID  string `json:"head_oid"` // the head approved
	ChangeID string `json:"change_id"`
	// Cleanup is what is removed of the layer's once every layer is merged (nil: nothing).
	// The fast-forward of the base, once for all, goes with the last layer.
	Cleanup *MergeCleanup `json:"cleanup,omitempty"`
}

// MergeOf is the merge o as the merge of change id's pull request alone, for what is done
// for each once it is made (the cleanup): o's payload, or of a stack's the layer's part,
// with the base its pull request had (the branch of the layer below) and nothing of the
// stack. false: o does not merge that change.
func MergeOf(o Op, id string) (MergePayload, bool) {
	if o.Merge == nil {
		return MergePayload{}, false
	}
	p := *o.Merge
	if !p.IsStack() {
		return p, o.ChangeID == id
	}
	base := p.BaseBranch
	for _, l := range p.Layers {
		if l.ChangeID == id {
			p.Number, p.PRNodeID, p.Branch, p.HeadOID, p.BaseBranch, p.Cleanup = l.Number, l.PRNodeID, l.Branch, l.HeadOID, base, l.Cleanup
			p.Stack, p.Layers = 0, nil
			return p, true
		}
		base = l.Branch
	}
	return MergePayload{}, false
}

// IsStack reports whether p merges as a part of GitHub's stack.
func (p MergePayload) IsStack() bool { return p.Stack != 0 || len(p.Layers) > 0 }

// ErrBadLayers is a stack's merge not of its form.
var ErrBadLayers = i18n.Errorf(tBadLayers)

// checkLayers is ErrBadLayers for a stack's merge that is not of its form: 1 to
// MaxMergeLayers layers, no pull request, branch or change twice, the last the pull request
// asked for and the change the operation is of. What is cleaned up is each layer's, never
// the whole's (ErrBadCleanup for one not of its form: CleanupsValid).
func (p MergePayload) checkLayers(changeID string) error {
	if !p.IsStack() {
		return nil
	}
	n := len(p.Layers)
	if p.Stack <= 0 || n == 0 || n > MaxMergeLayers || p.Cleanup != nil {
		return ErrBadLayers
	}
	seen := map[string]bool{"branch " + p.BaseBranch: true}
	for _, l := range p.Layers {
		if l.Number <= 0 || l.PRNodeID == "" || l.Branch == "" || l.HeadOID == "" || l.ChangeID == "" {
			return ErrBadLayers
		}
		for _, k := range []string{fmt.Sprint("number ", l.Number), "pr " + l.PRNodeID, "branch " + l.Branch, "change " + l.ChangeID} {
			if seen[k] {
				return ErrBadLayers
			}
			seen[k] = true
		}
	}
	top := p.Layers[n-1]
	if top.Cleanup = nil; top != (MergeLayer{Number: p.Number, PRNodeID: p.PRNodeID, Branch: p.Branch, HeadOID: p.HeadOID, ChangeID: changeID}) {
		return ErrBadLayers
	}
	return nil
}

// CleanupsValid reports whether what p cleans up is of its form (MergeCleanup.Valid): of a
// stack's merge each layer's of its own branch, no worktree or local branch named by two,
// and the base moved by the last layer's only.
func (p MergePayload) CleanupsValid() bool {
	if !p.IsStack() {
		return p.Cleanup.Valid(p.Branch, p.BaseBranch)
	}
	if p.Cleanup != nil {
		return false
	}
	paths := map[string]bool{}
	for i, l := range p.Layers {
		c := l.Cleanup
		if c == nil {
			continue
		}
		if !c.Valid(l.Branch, p.BaseBranch) || c.Base != nil && i != len(p.Layers)-1 {
			return false
		}
		for _, t := range []*CleanupTree{c.Fix, c.Worktree} {
			if t == nil {
				continue
			}
			if paths[t.Path] {
				return false
			}
			paths[t.Path] = true
		}
	}
	return true
}

// ChangesOf are the changes o is of as its payload says: its own, or those of the layers it
// merges or makes the pull requests of, from the bottom.
func ChangesOf(o Op) []string {
	if p := o.PublishStack; p != nil && len(p.Layers) > 0 {
		out := make([]string, len(p.Layers))
		for i, l := range p.Layers {
			out[i] = l.ChangeID
		}
		return out
	}
	if o.Merge == nil || len(o.Merge.Layers) == 0 {
		return []string{o.ChangeID}
	}
	out := make([]string, len(o.Merge.Layers))
	for i, l := range o.Merge.Layers {
		out[i] = l.ChangeID
	}
	return out
}

// OfLayers reports whether o is an operation of several changes (a stack's merge, or the
// making of several pull requests): only one has rows of the changes it is of.
func OfLayers(o Op) bool { return o.Merge != nil && o.Merge.IsStack() || o.PublishStack != nil }

// LayersMatch reports whether the store's rows of the changes o is of say what its payload
// (which the signature covers) does. An operation whose rows do not is never sent, and is
// not taken for another change's: rows written from elsewhere bind no change to it.
func LayersMatch(o Op) bool {
	if o.PublishStack != nil {
		return slices.Equal(o.LayerChanges, ChangesOf(o)) && o.PublishStack.check(o.ChangeID) == nil
	}
	if o.Merge == nil || !o.Merge.IsStack() {
		return len(o.LayerChanges) == 0
	}
	return slices.Equal(o.LayerChanges, ChangesOf(o)) && o.Merge.checkLayers(o.ChangeID) == nil
}

// StackPull is a pull request of a stack as GitHub has it. A value not of its form is "".
type StackPull struct {
	NodeID      string
	Number      int
	Title       string // terminal-safe
	Author      string
	State       string // OPEN, CLOSED or MERGED
	Draft       bool
	Mine        bool // the viewer made it
	Queued      bool // in the merge queue
	Branch      string
	HeadOID     string
	BaseBranch  string
	BaseRepo    string // owner/name
	MergeCommit string // of a merged one
	Position    int    // in the stack, 1 the bottom (0 of one in StackState.Asked)
}

// StackState is a stack and the layers of a merge as read on GitHub, in one answer.
type StackState struct {
	Failed *Report // the read failed: not reached, or another error
	// Asked are the pull requests asked for by their ids that are there.
	Asked []StackPull
	// Number and Base are the stack's the pull request asked for is in (0: in none), and
	// Pulls its pull requests from the bottom; Size how many GitHub says it has; Whole:
	// all of them were read.
	Number int
	Size   int
	Base   string
	Pulls  []StackPull
	Whole  bool
	At     time.Time
}

// AskStatus is what GitHub says of a merge asked for.
type AskStatus int

const (
	AskPending   AskStatus = iota // GitHub is at it
	AskMerged                     // it says all are in (never taken for done: StackMerged)
	AskQueued                     // in the merge queue
	AskFailed                     // it says none is in
	AskForgotten                  // GitHub has no such request (24 hours after its last change)
)

// AskedMerge is GitHub's answer to the asking for a stack's merge, or to the asking after it.
type AskedMerge struct {
	Failed  *Report // not asked, refused, or no answer read
	Status  AskStatus
	Ref     string // GitHub's id of it (AskPending)
	Message string // GitHub's text (terminal-safe)
}

// MergedLayer is a layer GitHub merged.
type MergedLayer struct {
	MergeLayer
	MergedOID string // the head that went in ("" when not known)
	Commit    string // on the base ("" when not said)
}

// StackResult are the layers GitHub merged, whatever became of the whole (memory only: the
// changes of these are closed).
type StackResult struct{ Merged []MergedLayer }

// OtherHead reports whether another head than the one approved went in.
func (m MergedLayer) OtherHead() bool { return m.MergedOID != m.HeadOID }

// layersIn tells p's layers apart as GitHub has them: those merged, those there and not
// merged, and those not there.
func (p MergePayload) layersIn(s StackState) (merged []MergedLayer, out, gone []MergeLayer, queued bool) {
	for _, l := range p.Layers {
		i := slices.IndexFunc(s.Asked, func(x StackPull) bool { return x.NodeID == l.PRNodeID })
		switch {
		case i < 0:
			gone = append(gone, l)
		case s.Asked[i].State == "MERGED":
			merged = append(merged, MergedLayer{MergeLayer: l, MergedOID: s.Asked[i].HeadOID, Commit: s.Asked[i].MergeCommit})
		default:
			out = append(out, l)
			queued = queued || s.Asked[i].Queued
		}
	}
	return merged, out, gone, queued
}

func numbers(l i18n.Lang, ls []MergeLayer) string {
	out := make([]string, len(ls))
	for i, x := range ls {
		out[i] = fmt.Sprintf("#%d", x.Number)
	}
	return strings.Join(out, tNumberSep.In(l))
}

// allMerged is the report of a merge all of whose layers are in: done, with a warning for
// each that went in at another head than the approved one (GitHub holds the top's alone).
func allMerged(merged []MergedLayer, at time.Time) Report {
	l := i18n.Default()
	r := Report{Outcome: Sent, Stack: &StackResult{merged}, MergeCommit: merged[len(merged)-1].Commit, Result: Result{At: at}}
	var other []string
	for _, m := range merged {
		if m.OtherHead() {
			r.OtherHead = true
			other = append(other, tStackOtherAt.F(l, m.Number, ShortLabel(l, m.HeadOID), ShortLabel(l, m.MergedOID)))
		}
	}
	r.Result.Warning = clipMsg(strings.Join(other, tNumberSep.In(l)))
	return r
}

// StackMerged is what the layers of p as read say before anything is asked: done when all
// are in. Otherwise decided is false, and StackCheck says whether it may be asked.
func StackMerged(p MergePayload, s StackState) (r Report, decided bool) {
	merged, out, gone, _ := p.layersIn(s)
	if len(merged) == 0 || len(out)+len(gone) > 0 {
		return Report{}, false
	}
	return allMerged(merged, s.At), true
}

// StackCheck compares the approved p with GitHub's stack: a report (Moved, or BaseMoved when
// only a layer's base is another) when it is not what was approved, and nothing is asked.
func StackCheck(p MergePayload, s StackState) (r Report, decided bool) {
	l := i18n.Default()
	moved := func(what string) (Report, bool) {
		return Report{Outcome: Moved, Message: tStackMoved.F(l, what)}, true
	}
	if _, _, gone, _ := p.layersIn(s); len(gone) > 0 {
		return Report{Outcome: Moved, Message: tStackGone.In(l)}, true
	}
	if s.Number != p.Stack || s.Base != p.BaseBranch || !s.Whole {
		return moved(tStackOther.In(l))
	}
	// The layers merged or closed before stay in the stack, and the screen leaves them out;
	// a closed one of p's is told below.
	left := slices.DeleteFunc(slices.Clone(s.Pulls), func(x StackPull) bool {
		return x.State == "MERGED" || x.State != "OPEN" && !slices.ContainsFunc(p.Layers, func(l MergeLayer) bool { return l.PRNodeID == x.NodeID })
	})
	if len(left) < len(p.Layers) {
		return moved(tStackOther.In(l))
	}
	base, otherBase := p.BaseBranch, 0
	for i, a := range p.Layers {
		x := left[i]
		switch {
		case x.NodeID != a.PRNodeID || x.Number != a.Number || x.Branch != a.Branch || !strings.EqualFold(x.BaseRepo, p.BaseRepo):
			return moved(tStackOther.In(l))
		case x.State != "OPEN":
			return moved(tStackNotOpen.F(l, a.Number))
		case x.HeadOID != a.HeadOID:
			return moved(tStackHead.F(l, a.Number))
		case x.Draft:
			return moved(tStackDraft.F(l, a.Number))
		case x.BaseBranch != base && otherBase == 0:
			otherBase = a.Number
		}
		base = a.Branch
	}
	if otherBase != 0 {
		return Report{Outcome: BaseMoved, Message: tStackMoved.F(l, tStackBase.F(l, otherBase))}, true
	}
	return Report{}, false
}

// StackEnd is what became of p's merge once GitHub is no longer at it, read off its pull
// requests (s): done when all are in; failed when none is (said: GitHub's words, "" for
// none), or only some (their changes are closed all the same); held, to be thrown away,
// when the pull requests are not there to be read. It never takes GitHub's word for the
// merge: a merge said to have failed that is in is done.
func StackEnd(p MergePayload, s StackState, said string) Report {
	l := i18n.Default()
	merged, out, gone, _ := p.layersIn(s)
	switch {
	case len(out)+len(gone) == 0 && len(merged) > 0:
		return allMerged(merged, s.At)
	case len(gone) > 0:
		return Report{Outcome: Moved, Message: tStackGone.In(l), Stack: &StackResult{merged}}
	case len(merged) > 0:
		return Report{Outcome: Refused, Message: clipMsg(tStackHalf.F(l, numbers(l, out))), Stack: &StackResult{merged}}
	case said != "":
		return Report{Outcome: Refused, Message: clipMsg(tStackNotInWhy.F(l, said))}
	}
	return Report{Outcome: Refused, Message: tStackNotIn.In(l)}
}

// StackQueued reports whether a layer of p not merged yet is in the merge queue.
func StackQueued(p MergePayload, s StackState) bool {
	_, _, _, queued := p.layersIn(s)
	return queued
}
