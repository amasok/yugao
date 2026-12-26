package review

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// Linking an open change to the user's own pull request without asking (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md 1 章): only when every condition holds, each
// judged on GitHub's reading, the local branch and the store, never on a value the
// proposal's row or repo_meta gives alone. In doubt nothing is linked, and why is said.

// HeadPRs are the open pull requests of one head branch of the repository's own (a fork's
// branch of the same name is not among them), into any base.
type HeadPRs struct {
	PRs []LinkRead
	// Complete: every one was read. Otherwise nothing is linked by them alone.
	Complete bool
}

// Pick is the pull request of h a change into base would be linked to: of its base before
// another's, then the viewer's before another person's, then the first read (false: none).
func (h HeadPRs) Pick(base string) (LinkRead, bool) {
	var best LinkRead
	rank := -1
	for _, r := range h.PRs {
		n := 0
		if r.BaseBranch == base {
			n += 2
		}
		if r.ViewerDidAuthor {
			n++
		}
		if n > rank {
			best, rank = r, n
		}
	}
	return best, rank >= 0
}

// AutoLink is a row of auto_links: a change linked without asking. It guards nothing: it
// says what the screen tells, and which pull requests the user took off (UndoneAt), which
// are not linked without asking again, whichever change they would be linked to.
type AutoLink struct {
	ChangeID   ChangeID
	PRNodeID   string
	PRNumber   int
	HeadOID    string      // the head when it was linked
	ProposedBy actor.Actor // who proposed it ("" when it began from no proposal)
	LinkedAt   time.Time
	UndoneAt   time.Time // zero: it was not taken off
}

// Undone reports whether the user took the link off.
func (a AutoLink) Undone() bool { return !a.UndoneAt.IsZero() }

// AutoLinkMiss is a condition of design-link.md 1 章 that does not hold.
type AutoLinkMiss string

// The conditions, in the order they are told.
const (
	MissUnregistered      AutoLinkMiss = "unregistered"       // 1: no repository is registered (told by the caller)
	MissRepo              AutoLinkMiss = "repo"               // 1: not the registered repository
	MissNotOpen           AutoLinkMiss = "not_open"           // 2
	MissFork              AutoLinkMiss = "fork"               // 2
	MissTooLarge          AutoLinkMiss = "too_large"          // 2
	MissNotYours          AutoLinkMiss = "not_yours"          // 3
	MissHead              AutoLinkMiss = "head"               // 4
	MissBase              AutoLinkMiss = "base"               // 4
	MissCommit            AutoLinkMiss = "commit"             // 5
	MissMany              AutoLinkMiss = "many"               // 6: another open one of the head
	MissUnread            AutoLinkMiss = "unread"             // 6: not all of them were read
	MissLinkedElsewhere   AutoLinkMiss = "linked_elsewhere"   // 7
	MissProposedElsewhere AutoLinkMiss = "proposed_elsewhere" // 7: another change's proposal points at it
	MissProposal          AutoLinkMiss = "proposal"           // the change's proposal is of another one
	MissChange            AutoLinkMiss = "change"             // 8: the change is not one's own open one
	MissUnfinished        AutoLinkMiss = "unfinished"         // 8
	MissUndone            AutoLinkMiss = "undone"             // 8: the user took it off
)

var missTexts = map[AutoLinkMiss]i18n.Text{
	MissUnregistered:      tMissUnregistered,
	MissRepo:              tMissRepo,
	MissNotOpen:           tMissNotOpen,
	MissFork:              tMissFork,
	MissTooLarge:          tMissTooLarge,
	MissNotYours:          tMissNotYours,
	MissHead:              tMissHead,
	MissBase:              tMissBase,
	MissCommit:            tMissCommit,
	MissMany:              tMissMany,
	MissUnread:            tMissUnread,
	MissLinkedElsewhere:   tMissLinkedElsewhere,
	MissProposedElsewhere: tMissProposedElsewhere,
	MissProposal:          tMissProposal,
	MissChange:            tMissChange,
	MissUnfinished:        tMissUnfinished,
	MissUndone:            tMissUndone,
}

// In writes the condition that does not hold in l, as a clause.
func (m AutoLinkMiss) In(l i18n.Lang) string {
	if t, ok := missTexts[m]; ok {
		return t.In(l)
	}
	return string(m)
}

// AutoLinkFacts are what the conditions are judged on: Change, Meta and the booleans of
// the store, LocalOID of git, Target of the registration (outside the repository), and
// Read and Heads of GitHub.
type AutoLinkFacts struct {
	Target   string // the registered owner/name
	Meta     RepoMeta
	Change   Change
	LocalOID string // the commit of the change's head branch here, now
	Read     LinkRead
	Heads    HeadPRs // the open pull requests of the change's head
	// Proposal is the change's live proposal (nil: none).
	Proposal *LinkProposal
	// LinkedElsewhere and ProposedElsewhere: another change not closed is linked to the
	// pull request, or has a live proposal of it.
	LinkedElsewhere, ProposedElsewhere bool
	Unfinished                         bool // the change has a send that is not finished
	Undone                             bool // the user took the pull request off a change
}

// AutoLinkMisses are all the conditions that do not hold on f, in their order (none: the
// change may be linked without asking).
func AutoLinkMisses(f AutoLinkFacts) []AutoLinkMiss {
	r, c := f.Read, f.Change
	var out []AutoLinkMiss
	miss := func(m AutoLinkMiss, missing bool) {
		if missing {
			out = append(out, m)
		}
	}
	others, found := 0, false
	for _, p := range f.Heads.PRs {
		if p.NodeID == r.NodeID && p.Number == r.Number {
			found = true
			continue
		}
		others++
	}
	miss(MissRepo, !ValidRepoName(f.Target) || !strings.EqualFold(f.Meta.Repo(), f.Target) || !strings.EqualFold(r.Repo, f.Target))
	miss(MissNotOpen, r.State != PROpen)
	miss(MissFork, r.CrossRepository)
	miss(MissTooLarge, r.Commits > MaxPRCommits)
	miss(MissNotYours, !r.ViewerDidAuthor)
	miss(MissHead, r.HeadBranch != c.HeadBranch || !ValidRef(r.HeadBranch))
	miss(MissBase, r.BaseBranch != c.BaseBranch || r.BaseBranch == r.HeadBranch)
	miss(MissCommit, !ValidOID(r.HeadOID) || r.HeadOID != f.LocalOID)
	miss(MissMany, others > 0)
	// The one read is not in the list: the list is of another moment.
	miss(MissUnread, !f.Heads.Complete || !found)
	miss(MissLinkedElsewhere, f.LinkedElsewhere)
	miss(MissProposedElsewhere, f.ProposedElsewhere)
	p := f.Proposal
	miss(MissProposal, p != nil && (p.Number != r.Number || p.NodeID != r.NodeID || !strings.EqualFold(p.Repo, f.Target)))
	miss(MissChange, c.IsTheirs() || c.State != StateOpen || c.PRNumber != 0)
	miss(MissUnfinished, f.Unfinished)
	miss(MissUndone, f.Undone)
	return out
}

// Unlinking a change from the pull request it was linked to without asking (design-link.md
// 5.2): the change is open again, with nothing left of the pull request on it.

// UnlinkCounts are how many of each thing unlinking discards: the drafts and proposals made
// for the pull request. The user says yes to them, and they are counted again in the
// transaction.
type UnlinkCounts struct {
	Replies   int // the drafts of replies
	Edits     int // the proposal of the title and body
	Artifacts int // the proposals of artifacts
	Reviewers int // the proposal of reviewers
	Group     int // the items waiting in groups
}

// Any reports whether something is discarded (then it is asked).
func (u UnlinkCounts) Any() bool { return u != UnlinkCounts{} }

// UnlinkBlock is why a link is not taken off.
type UnlinkBlock string

// Why a link is not taken off.
const (
	UnlinkNotAuto    UnlinkBlock = "not_auto"   // it was not linked without asking (or is not linked)
	UnlinkUnfinished UnlinkBlock = "unfinished" // a send is not finished
	UnlinkSent       UnlinkBlock = "sent"       // something was sent to it
)

// UnlinkBlockedError is a link that is not taken off, and why.
type UnlinkBlockedError struct{ Why UnlinkBlock }

func (e *UnlinkBlockedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *UnlinkBlockedError) Localize(l i18n.Lang) string {
	switch e.Why {
	case UnlinkUnfinished:
		return tUnlinkUnfinished.In(l)
	case UnlinkSent:
		return tUnlinkSent.In(l)
	}
	return tUnlinkNotAuto.In(l)
}
