package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// ApprovalList reads the approvals waiting across the registration, or in one repository
// (`yugao approval list`, MCP list_approvals; openspec/changes/archive/2026-12-14-approval-list design.md).
// It only reads the stores (no git, no GitHub, no key, no writer): whether a screen opens
// is told as far as the store tells (checked_git false).
type ApprovalList struct {
	mode    string
	repos   ApprovalListRepos
	clock   Clock
	allWait time.Duration
}

// ApprovalListRepos are the repositories a list reads: the registration, or the one
// repository it runs in.
type ApprovalListRepos interface {
	// Load reads the registration, its entries narrowed to the one repo names ("" all):
	// a registration key, a name no other entry has, or a scope (owner/name, any case).
	// It refuses repo with ErrStatusRepoUnknown, ErrStatusRepoAmbiguous or
	// ErrScopeDuplicated before any store is read.
	Load(ctx context.Context, repo string) (ApprovalListLoad, error)
}

// ApprovalListLoad is a registration as the list reads it.
type ApprovalListLoad struct {
	Entries []ApprovalListEntry
	// Note is about the registration ("" when none): it cannot be used, or the repository
	// the list runs in is not registered.
	Note termsafe.Text
	// Unscoped is how many entries have no owner/name.
	Unscoped int
}

// ApprovalListEntry is one repository of the list. Nothing of where it is goes out: the
// store is read through Store only.
type ApprovalListEntry struct {
	Scope string // its owner/name ("" when it has none to show)
	// Status is why it is not read (readmodel.CrossMissing, CrossDuplicate, ...: "" when
	// it is), Reason in words of a fixed set.
	Status string
	Reason termsafe.Text
	Bare   bool
	Store  ApprovalCandidateStore // nil when Status is set
}

// ApprovalCandidateStore reads one store's candidates. An error of the store is a
// *StoreStateError in words of a fixed set (it never carries a path); ctx's are returned
// as they are.
type ApprovalCandidateStore interface {
	ApprovalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error)
}

// ErrScopeDuplicated is --repo naming a scope registered more than once.
var ErrScopeDuplicated = i18n.Errorf(tScopeDuplicated)

// approvalListWait bounds one list (design.md 3 章).
const approvalListWait = 20 * time.Second

// NewApprovalList reads the approvals of repos; mode is readmodel.StatusFolder or
// StatusRepo.
func NewApprovalList(mode string, repos ApprovalListRepos, clock Clock) *ApprovalList {
	return &ApprovalList{mode: mode, repos: repos, clock: clock, allWait: approvalListWait}
}

// List is the list (of the one repository repoFilter names, "" all). A repository that
// cannot be read is a row of repos; the others are still read. Only a refused repoFilter
// or ctx's end is an error.
func (a *ApprovalList) List(ctx context.Context, repoFilter string) (readmodel.ApprovalList, error) {
	return a.ListAt(ctx, repoFilter, readmodel.ApprovalListSchemaVersion)
}

// ListAt is List of schema version (1 or 2: readmodel.CheckSchemaVersion; anything else is
// refused before anything is read). Version 1 leaves the edit_pr items out (hidden).
func (a *ApprovalList) ListAt(ctx context.Context, repoFilter string, version int) (readmodel.ApprovalList, error) {
	if err := readmodel.CheckSchemaVersion(version); err != nil {
		return readmodel.ApprovalList{}, &InputError{Field: "schema_version", Err: err}
	}
	if repoFilter != "" && a.mode != readmodel.StatusFolder {
		return readmodel.ApprovalList{}, ErrStatusRepoInRepo
	}
	load, err := a.repos.Load(ctx, repoFilter)
	if err != nil {
		return readmodel.ApprovalList{}, err
	}
	all, cancel := context.WithTimeout(ctx, a.allWait)
	defer cancel()
	var items []readmodel.ApprovalItem
	var repos []readmodel.ApprovalListRepo
	for _, e := range load.Entries {
		row := readmodel.ApprovalListRepo{Scope: termsafe.Visible(e.Scope), Status: readmodel.CrossOK, Bare: e.Bare}
		got, err := a.read(all, e)
		if err != nil {
			if ctx.Err() != nil {
				return readmodel.ApprovalList{}, ctx.Err()
			}
			row.Status, row.Reason = readmodel.CrossUnreadable, termsafe.TextOf(tListUnreadable.In(i18n.Default()))
			var se *StoreStateError
			switch {
			case errors.As(err, &se) && (e.Status != "" || all.Err() == nil):
				row.Status, row.Reason = se.Status, se.Reason
			case all.Err() != nil:
				row.Reason = termsafe.TextOf(tListTimedOut.In(i18n.Default()))
			}
			repos = append(repos, row)
			continue
		}
		row.Approvals, row.More = len(got.items), got.more
		items = append(items, got.items...)
		repos = append(repos, row)
	}
	return readmodel.ApprovalListAt(version, a.mode, a.clock.Now(), load.Note, items, repos, load.Unscoped), nil
}

// listed is what was read of one repository.
type listed struct {
	items []readmodel.ApprovalItem
	more  int
}

// read reads entry e: its items, or why it was not read.
func (a *ApprovalList) read(ctx context.Context, e ApprovalListEntry) (listed, error) {
	var out listed
	if e.Status != "" {
		return out, &StoreStateError{Status: e.Status, Reason: e.Reason}
	}
	if e.Store == nil {
		return out, &StoreStateError{Status: readmodel.CrossUnreadable, Reason: termsafe.TextOf(tListUnreadable.In(i18n.Default()))}
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	cands, err := e.Store.ApprovalCandidates(ctx, review.MaxApprovalCandidates)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	out.more = int(min(max(cands.More, 0), 1<<31-1))
	metaRepo := ""
	if cands.Owner != "" && cands.Name != "" {
		metaRepo = cands.Owner + "/" + cands.Name
	}
	for _, cd := range cands.Changes {
		its, err := approvalItems(e, metaRepo, cd)
		if err != nil {
			return listed{}, err
		}
		out.items = append(out.items, its...)
	}
	return out, nil
}

// approvalItems are the screens of candidate cd the user is to approve (design.md 4.1):
// one's own change on a row ●, ⏸ or ✗ of the cross-repo view, another person's open change
// of the same marks; and the rewrite of one's own published change that has a proposal,
// whatever its row (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章). None else.
// metaRepo is the store's repo_meta owner/name ("" before it is known).
func approvalItems(e ApprovalListEntry, metaRepo string, cd review.ApprovalCandidate) ([]readmodel.ApprovalItem, error) {
	id, err := review.ParseChangeID(cd.ID)
	if err != nil {
		return nil, err
	}
	c := review.Change{ID: id, Role: review.Role(cd.Role), State: review.State(cd.State),
		Turn: review.Turn(cd.Turn), HeadOID: cd.HeadOID}
	switch {
	case c.Role == review.RoleMine:
	case c.IsTheirs() && c.State == review.StateOpen:
	default:
		return nil, nil
	}
	mark := readmodel.MarkOf(review.CrossChange{ID: cd.ID, Turn: cd.Turn, State: cd.State, PRState: cd.PRState,
		OpsPending: cd.OpsPending, OpsHeld: cd.OpsHeld, OpsFailed: cd.OpsFailed})
	needs := readmodel.NeedsYou(mark)
	s := candidateOps(cd)
	es := editSeen{has: cd.HasEdit, staleTitle: cd.EditStaleTitle, staleBody: cd.EditStaleBody, bodyCut: cd.EditBodyCut}
	// The rewrite's item shows whatever the row's mark, as approval show's screen does: with
	// a proposal, or with a rewrite held or failed (editShown).
	edited := c.Role == review.RoleMine && c.State == review.StatePublished && editShown(es, s)
	// The link's item shows whatever the turn (openspec/changes/archive/2026-12-15-link-own-pr design.md 10 章
	// の 2): nothing is sent, no code is touched.
	var ls linkSeen
	if cd.HasLink && c.Role == review.RoleMine {
		p := review.LinkProposal{ChangeID: id, Repo: cd.LinkRepo, Number: cd.LinkNumber, HeadBranch: cd.LinkHead,
			BaseBranch: cd.LinkBase, ProposedBy: actor.Actor(cd.LinkBy), ProposedAt: cd.LinkAt}
		c.HeadBranch, c.BaseBranch = cd.HeadBranch, cd.BaseBranch
		ls = linkSeenOf(c, p, true, metaRepo)
	}
	if !needs && !edited && !ls.live {
		return nil, nil
	}
	pr := prSeen{synced: cd.PRSynced, state: cd.PRState, headOID: cd.PRHeadOID, syncedAt: cd.PRSyncedAt}
	since := cd.HandedOffAt
	if since.IsZero() {
		since = cd.CreatedAt
	}
	var out []readmodel.ApprovalItem
	for _, g := range gatesOf(c, s, pr, es, ls) {
		if !needs && g.kind != readmodel.ScreenEdit && g.kind != readmodel.ScreenLink {
			continue
		}
		in := readmodel.ApprovalItemIn{Scope: e.Scope, Bare: e.Bare, ChangeID: cd.ID, Kind: g.kind, Summary: cd.Title,
			CreatedBy: cd.CreatedBy, CreatedAt: since, AsOf: g.asOf}
		switch {
		case g.kind == readmodel.ScreenEdit && cd.HasEdit:
			// The proposal's writer and when it was last written (the store's columns).
			in.CreatedBy, in.CreatedAt = cd.EditBy, cd.EditAt
		case g.kind == readmodel.ScreenLink:
			// "PR #42 を取り込む", by the proposal's writer when it was proposed.
			in.Summary = tLinkItem.F(i18n.Default(), ls.number)
			in.CreatedBy, in.CreatedAt = ls.by, ls.at
		}
		if g.err != nil {
			why, err := whyNot(g.err)
			if err != nil {
				return nil, err
			}
			in.WhyNot = why
			if len(in.WhyNot) == 0 {
				in.WhyNot = []string{tListUnreadable.In(i18n.Default())}
			}
		}
		out = append(out, readmodel.ApprovalItemOf(in))
	}
	return out, nil
}

// candidateOps is the state of cd's operations as the store counted them, for gatesOf to
// judge as approval show judges the operations read: one stand-in operation of each state
// counted, of the rewrites (edit_pr) and of the other approvals (an approval discards the
// earlier unfinished operations of its own side, so those counted are its latest's);
// whether one blocks, and whether one is unfinished, as counted.
func candidateOps(cd review.ApprovalCandidate) opsState {
	var ops []outbox.Op
	add := func(id string, kind outbox.ApprovalKind, n int64, st outbox.State) {
		if n > 0 {
			ops = append(ops, outbox.Op{ApprovalID: id, ApprovalKind: kind, State: st})
		}
	}
	add("other", outbox.ApprovalPublish, cd.OtherOnTheWay, outbox.Pending)
	add("other", outbox.ApprovalPublish, cd.OtherStuck, outbox.Held)
	add("edit", outbox.ApprovalEdit, cd.EditOnTheWay, outbox.Pending)
	add("edit", outbox.ApprovalEdit, cd.EditStuck, outbox.Held)
	s := opsStateOf(ops)
	s.blocking, s.counted = cd.Blocking, cd.Unfinished > 0
	return s
}
