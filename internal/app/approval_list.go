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
	// noArtifacts: the settings turn the artifacts off (WithoutArtifacts).
	noArtifacts bool
}

// WithoutArtifacts leaves the artifact_pr items out ([github] artifacts = false): they are
// not counted as hidden either.
func (a *ApprovalList) WithoutArtifacts() *ApprovalList {
	a.noArtifacts = true
	return a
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
	return a.ListAt(ctx, repoFilter, readmodel.ApprovalListSchemaVersion, "")
}

// ListAt is List of schema version (1 to readmodel.ApprovalListSchemaVersion:
// readmodel.CheckSchemaVersion; anything else is refused before anything is read). Version
// 1 leaves the edit_pr items out (hidden). A lane (#221; "" for all) narrows the items to
// those whose lane (review.ItemLane) is it and the groups to its; one not of its form is
// refused before anything is read.
func (a *ApprovalList) ListAt(ctx context.Context, repoFilter string, version int, lane review.Lane) (readmodel.ApprovalList, error) {
	if err := readmodel.CheckSchemaVersion(version); err != nil {
		return readmodel.ApprovalList{}, &InputError{Field: "schema_version", Err: err}
	}
	if err := checkLane(lane); err != nil {
		return readmodel.ApprovalList{}, err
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
	var groups []readmodel.ApprovalGroupSummary
	groupsMore := 0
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
		groups = append(groups, got.groups...)
		groupsMore += got.groupsMore
		repos = append(repos, row)
	}
	return readmodel.ApprovalListInLane(version, lane, a.mode, a.clock.Now(), load.Note, items, repos, load.Unscoped,
		groups, groupsMore), nil
}

// listed is what was read of one repository.
type listed struct {
	items      []readmodel.ApprovalItem
	more       int
	groups     []readmodel.ApprovalGroupSummary
	groupsMore int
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
	views := make([]candView, len(cands.Changes))
	has := make([]bool, len(cands.Changes))
	gates := map[string][]gate{}
	for i, cd := range cands.Changes {
		cv, ok, err := candidateOf(metaRepo, cd)
		if err != nil {
			return listed{}, err
		}
		if ok {
			views[i], has[i] = cv, true
			gates[cd.ID] = cv.gates()
		}
	}
	listedGs, grouped := listedGroups(e.Scope, cands.Groups, gates)
	for _, g := range listedGs {
		out.groups = append(out.groups, g.Summary)
	}
	out.groupsMore = int(min(max(cands.GroupsMore, 0), 1<<31-1))
	for i, cd := range cands.Changes {
		if !has[i] {
			continue
		}
		if a.noArtifacts {
			cd.ArtifactDrafts, cd.ArtifactStuck = 0, 0
		}
		its, err := approvalItems(e, cd, views[i], grouped)
		if err != nil {
			return listed{}, err
		}
		out.items = append(out.items, its...)
	}
	return out, nil
}

// listedGroups are groups gs as the list shows them, with the state of each item judged on
// the store alone (gates: the screens of the changes read), and the screens that wait in
// one of them.
func listedGroups(scope string, gs []review.ApprovalGroupCandidate, gates map[string][]gate) ([]readmodel.ListedGroup,
	map[groupKey]groupMark) {
	var out []readmodel.ListedGroup
	grouped := map[groupKey]groupMark{}
	for _, g := range gs {
		var states []review.GroupItemState
		var items []readmodel.GroupItemIn
		for _, it := range g.Items {
			st := listedItemState(it, gates)
			states = append(states, st)
			items = append(items, readmodel.GroupItemIn{N: it.N, ChangeID: it.ChangeID, Kind: it.Kind, Label: it.Label,
				State: st})
		}
		lg, ok := readmodel.ListedGroupOf(readmodel.ApprovalGroupIn{Scope: scope, ID: g.ID,
			CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, Reason: g.Reason, States: states, Lane: g.Lane}, items)
		if !ok {
			continue // not listed: none of its items is in it as the list tells
		}
		out = append(out, lg)
		for _, it := range g.Items {
			k := groupKey{it.ChangeID, it.Kind}
			// The newest group first: an item of an older one of the same screen is not it.
			if _, seen := grouped[k]; !seen && !it.Excluded && !it.Approved && it.HeadOID == it.ChangeHeadOID {
				grouped[k] = groupMark{id: g.ID, label: it.Label, rationale: lg.Summary.HasRationale, lane: g.Lane}
			}
		}
	}
	return out, grouped
}

// ListedGroups are the groups of a store's candidates cands as the list shows them, each
// with its items' states as the list judges them on the store alone (the TUI's
// dashboard, design-ui.md 1.1). scope is the repository's owner/name ("" none).
func ListedGroups(scope string, cands review.ApprovalCandidates) ([]readmodel.ListedGroup, error) {
	metaRepo := ""
	if cands.Owner != "" && cands.Name != "" {
		metaRepo = cands.Owner + "/" + cands.Name
	}
	gates := map[string][]gate{}
	for _, cd := range cands.Changes {
		cv, ok, err := candidateOf(metaRepo, cd)
		if err != nil {
			return nil, err
		}
		if ok {
			gates[cd.ID] = cv.gates()
		}
	}
	out, _ := listedGroups(scope, cands.Groups, gates)
	return out, nil
}

// ListedReviews are the marks of the reviews of every other person's open change among the
// candidates cands, by the change's id (the TUI's dashboard, openspec/changes/
// archive/2026-12-23-approval-marks design.md 7.1): as approval list marks them, those with no item there too.
func ListedReviews(cands review.ApprovalCandidates) (map[string]readmodel.ReviewMark, error) {
	out := map[string]readmodel.ReviewMark{}
	for _, cd := range cands.Changes {
		cv, ok, err := candidateOf("", cd) // (the repository is of the link proposals of one's own)
		if err != nil {
			return nil, err
		}
		if !ok || !cv.c.IsTheirs() {
			continue
		}
		mark := candidateMark(cd)
		out[cd.ID] = readmodel.ReviewMarkOf(reviewMarks(cv.c, cd), cd.HeadBranch, cd.AgentDrafts, mark, readmodel.NeedsYou(mark))
	}
	return out, nil
}

// candidateMark is the mark of cd's row in the cross-repo view.
func candidateMark(cd review.ApprovalCandidate) string {
	return readmodel.MarkOf(review.CrossChange{ID: cd.ID, Turn: cd.Turn, State: cd.State, PRState: cd.PRState,
		OpsPending: cd.OpsPending, OpsHeld: cd.OpsHeld, OpsFailed: cd.OpsFailed})
}

// groupKey is a screen: a change and the kind of its screen.
type groupKey struct{ change, kind string }

// groupMark is the group a screen waits in, as the list tells it.
type groupMark struct {
	id, label string
	rationale bool
	lane      review.Lane
}

// listedItemState is item it's state as the list judges it on the store alone
// (design-ui.md 4.1): its change's head against the one the group was made on, and its
// screen's gate when the change is among those read (gates).
func listedItemState(it review.ApprovalGroupItemCandidate, gates map[string][]gate) review.GroupItemState {
	s := groupItemSeen{excluded: it.Excluded, approved: it.Approved, linkKind: it.Kind == readmodel.ScreenLink,
		ops: it.Ops, done: it.OpsDone, held: it.OpsHeld, failed: it.OpsFailed, discarded: it.OpsDiscarded,
		live: liveChange(it.ChangeState, it.ChangeRole), headSame: it.HeadOID == it.ChangeHeadOID}
	gs, judged := gates[it.ChangeID]
	s.seenGate(gs, judged, it.Kind)
	return groupItemState(s)
}

// approvalItems are the screens of candidate cd the user is to approve (design.md 4.1):
// one's own change on a row ●, ⏸ or ✗ of the cross-repo view, another person's open change
// of the same marks; and the rewrite of one's own published change that has a proposal,
// whatever its row (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章). None else.
// cv is cd as the gates look at it (candidateOf); grouped the screens waiting in a group.
func approvalItems(e ApprovalListEntry, cd review.ApprovalCandidate, cv candView,
	grouped map[groupKey]groupMark) ([]readmodel.ApprovalItem, error) {
	c, s, es, ls, pr := cv.c, cv.s, cv.es, cv.ls, cv.pr
	needs := readmodel.NeedsYou(candidateMark(cd))
	// The rewrite's item shows whatever the row's mark, as approval show's screen does: with
	// a proposal, or with a rewrite held or failed (editShown).
	edited := c.Role == review.RoleMine && c.State == review.StatePublished && editShown(es, s)
	// The link's item shows whatever the turn (openspec/changes/archive/2026-12-15-link-own-pr design.md 10 章
	// の 2): nothing is sent, no code is touched.
	// The artifacts' item shows whatever the turn too, one a change: with a proposal, or
	// with an operation of artifact_pr held or failed (openspec/changes/archive/2026-12-25-pr-artifacts
	// design-write.md 8 章).
	ag, artifact := artifactGate(c, s, pr, artifactSeen{drafts: int(min(cd.ArtifactDrafts, review.MaxArtifactDrafts)),
		stuck: cd.ArtifactStuck > 0})
	if !needs && !edited && !ls.live && !artifact {
		return nil, nil
	}
	since := cd.HandedOffAt
	if since.IsZero() {
		since = cd.CreatedAt
	}
	gates := gatesOf(c, s, pr, es, ls)
	if artifact {
		gates = append(gates, ag)
	}
	var out []readmodel.ApprovalItem
	for _, g := range gates {
		if !needs && g.kind != readmodel.ScreenEdit && g.kind != readmodel.ScreenLink && g.kind != readmodel.ScreenArtifact {
			continue
		}
		in := readmodel.ApprovalItemIn{Scope: e.Scope, Bare: e.Bare, ChangeID: cd.ID, Kind: g.kind, Summary: cd.Title,
			CreatedBy: cd.CreatedBy, CreatedAt: since, AsOf: g.asOf, PRNumber: cd.PRNumber}
		if g.kind == readmodel.ScreenReview {
			in.Review = reviewMarks(c, cd)
		}
		m, inGroup := grouped[groupKey{cd.ID, g.kind}]
		if inGroup {
			in.GroupID, in.GroupLabel, in.HasRationale = m.id, m.label, m.rationale
		}
		in.Lane = review.ItemLane(m.lane, inGroup, cd.Lane)
		switch {
		case g.kind == readmodel.ScreenEdit && cd.HasEdit:
			// The proposal's writer and when it was last written (the store's columns).
			in.CreatedBy, in.CreatedAt = cd.EditBy, cd.EditAt
		case g.kind == readmodel.ScreenLink:
			// "PR #42 を取り込む", by the proposal's writer when it was proposed.
			in.Summary = tLinkItem.F(i18n.Default(), ls.number)
			in.CreatedBy, in.CreatedAt = ls.by, ls.at
			in.PRNumber = ls.number
		case g.kind == readmodel.ScreenArtifact:
			// How many proposals wait, by the writer of the one last written.
			n := int(min(max(cd.ArtifactDrafts, 0), review.MaxArtifactDrafts))
			in.Summary = tArtifactItem.N(i18n.Default(), n, n)
			if n > 0 {
				in.CreatedBy, in.CreatedAt = cd.ArtifactBy, cd.ArtifactAt
			}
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

// reviewMarks are the marks of the review of c (candidate cd), another person's pull request
// (openspec/changes/archive/2026-12-23-approval-marks design.md 2.1, 2.2): the kind proposed, unless a review
// was approved after it, whether it is of another head than the pull request's as last
// synced, and the drafts counted. When the proposal was put goes with it, of one with no
// kind too (openspec/changes/archive/2026-12-25-approval-times design.md 2 章).
func reviewMarks(c review.Change, cd review.ApprovalCandidate) readmodel.ReviewMarksIn {
	in := readmodel.ReviewMarksIn{Drafts: cd.Drafts}
	if p := cd.Proposal; cd.HasProposal && !sentAfter(p, cd.ReviewApprovedAt) {
		in.Event, in.ProposedAt = p.Event, p.ProposedAt
		in.Old = !p.Current(c) || review.FetchNeeded(cd.PRState, cd.PRHeadOID, c.HeadOID)
	}
	return in
}

// candView is a candidate as the gates look at it.
type candView struct {
	c  review.Change
	s  opsState
	es editSeen
	ls linkSeen
	pr prSeen
}

// candidateOf is candidate cd as the gates look at it; ok false for a change that has no
// screens to approve (one's own, or another person's open). metaRepo is the store's
// repo_meta owner/name ("" before it is known).
func candidateOf(metaRepo string, cd review.ApprovalCandidate) (candView, bool, error) {
	id, err := review.ParseChangeID(cd.ID)
	if err != nil {
		return candView{}, false, err
	}
	c := review.Change{ID: id, Role: review.Role(cd.Role), State: review.State(cd.State),
		Turn: review.Turn(cd.Turn), HeadOID: cd.HeadOID, BaseBranch: cd.BaseBranch}
	switch {
	case c.Role == review.RoleMine:
	case c.IsTheirs() && c.State == review.StateOpen:
	default:
		return candView{}, false, nil
	}
	cv := candView{c: c, s: candidateOps(cd),
		es: editSeen{has: cd.HasEdit, staleTitle: cd.EditStaleTitle, staleBody: cd.EditStaleBody, bodyCut: cd.EditBodyCut},
		pr: prSeen{synced: cd.PRSynced, state: cd.PRState, headOID: cd.PRHeadOID, base: cd.PRBase, syncedAt: cd.PRSyncedAt}}
	if cd.HasLink && c.Role == review.RoleMine {
		p := review.LinkProposal{ChangeID: id, Repo: cd.LinkRepo, Number: cd.LinkNumber, HeadBranch: cd.LinkHead,
			BaseBranch: cd.LinkBase, ProposedBy: actor.Actor(cd.LinkBy), ProposedAt: cd.LinkAt}
		cv.c.HeadBranch, cv.c.BaseBranch = cd.HeadBranch, cd.BaseBranch
		cv.ls = linkSeenOf(cv.c, p, true, metaRepo)
	}
	return cv, true, nil
}

// gates are cv's screens as the store judges them.
func (cv candView) gates() []gate { return gatesOf(cv.c, cv.s, cv.pr, cv.es, cv.ls) }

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
