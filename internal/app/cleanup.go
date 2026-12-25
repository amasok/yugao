package app

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cleanup on this computer after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3 章). It removes a user's worktree and branch, so whatever is not
// certain stays:
//
//   - What to remove is read from the signed payload of the merge's approval only
//     (approvalCore.cleanupPayload), never from merge_cleanups, which says how it went.
//   - The approval was not thrown away, and GitHub merged the head approved: this process
//     made the merge (MergeProofs), or the pull request is read again. Not readable: the
//     steps stay pending.
//   - One process does a step (Tx.TakeCleanup).
//   - gitrepo looks at the worktree right before it removes it (gitrepo/cleanup.go).
//
// Only the user's own programs do it (wire makes none for the MCP server and the CLI).

// CleanupGit is git for the cleanup (gitrepo.Repo's).
type CleanupGit interface {
	Git
	FixTop() (string, error)
	BranchWorktree(ctx context.Context, branch string) (outbox.FFWorktree, error)
	CheckRemovable(ctx context.Context, path, branch, head string, keep ...string) (review.WorktreeCheck, error)
	RemoveWorktree(ctx context.Context, a review.RemoveAsk) (review.WorktreeCheck, error)
	WorktreeGone(path string) bool
	BranchMerged(ctx context.Context, branch, head string) (oid string, ok bool, err error)
	DeleteBranchIf(ctx context.Context, branch, oid string) (review.CleanupReason, error)
	// The base's fast-forward (cleanup_remote.go), as F's (FFGit).
	PushURL(ctx context.Context, remote, owner, name string) (string, error)
	FastForwardRuns(ctx context.Context, wt outbox.FFWorktree) ([]outbox.PushRun, error)
	WorktreeState(ctx context.Context, wt outbox.FFWorktree, runs []outbox.PushRun) error
	FastForward(ctx context.Context, req outbox.FFRequest) error
}

// MergeProofs are the merges this process made, by approval and head merged (a stack's merge
// has one a layer): the commit the merge made on the base ("" when GitHub did not say), as
// GitHub answered. In memory only: what the store says of a merge is not a proof.
type MergeProofs struct {
	mu   sync.Mutex
	made map[mergeKey]string
}

type mergeKey struct{ approval, head string }

type mergeMade struct{ head, commit string }

func (m *MergeProofs) add(approvalID, head, commit string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.made == nil {
		m.made = map[mergeKey]string{}
	}
	m.made[mergeKey{approvalID, head}] = commit
}

func (m *MergeProofs) has(approvalID, head string) bool {
	_, ok := m.of(approvalID, head)
	return ok
}

// of is the commit of approvalID's merge, made at head; ok: this process made it.
func (m *MergeProofs) of(approvalID, head string) (commit string, ok bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	commit, ok = m.made[mergeKey{approvalID, head}]
	return commit, ok && head != ""
}

// WithMergeProofs makes the merges p sends known to the cleanup of the same process.
func (p *Publish) WithMergeProofs(m *MergeProofs) *Publish {
	p.merged = m
	return p
}

// CleanupOptions are what the cleanup asks besides git and the store.
type CleanupOptions struct {
	// Places are the real folders the repository's worktrees are kept in, of its
	// registration (none: no worktree but @f's is removed).
	Places func(ctx context.Context) ([]string, error)
	// OpenAt reports whether a yugao TUI may have the work tree at path open (this process's
	// among them).
	OpenAt func(ctx context.Context, path string) bool
	// Watch is who waits on what (nil: nothing is known, and nothing kept for it).
	Watch WatchLog
	// Here is the work tree this process works in ("": none that may be removed). It is
	// removed only after the process has left it (CleanupResult.Move, Left).
	Here string
	// CanMove: the process can leave Here.
	CanMove bool
	// Steps are the steps chosen at first ([merge] cleanup; nil: all).
	Steps []string
	Home  string // the user's home folder, shown as ~
	// GitHub reads the branch on GitHub for its row (nil: the row has nothing to choose).
	GitHub BranchReader
}

// Cleanup is the use cases of the cleanup.
type Cleanup struct {
	deps
	git    CleanupGit
	signer Signer
	sync   *Sync
	proofs *MergeProofs
	opt    CleanupOptions
	owner  string

	run sync.Mutex // held by Run
	mu  sync.Mutex
	// left: the process is no longer in opt.Here.
	left bool
}

// NewCleanup makes the cleanup. signer, s, Places and OpenAt are required: each is a check
// that keeps a worktree.
func NewCleanup(store Store, git CleanupGit, clock Clock, signer Signer, s *Sync, proofs *MergeProofs, opt CleanupOptions) (*Cleanup, error) {
	mustHave("NewCleanup", "the signer", signer)
	mustHave("NewCleanup", "the sync", s)
	mustHave("NewCleanup", "the places", opt.Places)
	mustHave("NewCleanup", "the open work trees", opt.OpenAt)
	c := &Cleanup{deps: newDeps(store, git, clock), git: git, signer: signer, sync: s, proofs: proofs, opt: opt}
	var err error
	c.owner, err = c.newID("cl_")
	return c, err
}

// Left tells the cleanup that the process has left its work tree (Here).
func (u *Cleanup) Left() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.left = true
}

// Stay tells the cleanup that the process cannot leave its work tree (Here): it is kept as
// one in use.
func (u *Cleanup) Stay() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.opt.CanMove = false
}

func (u *Cleanup) canMove() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.opt.CanMove
}

// here reports whether path is the work tree this process is still in.
func (u *Cleanup) here(path string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.left && u.opt.Here != "" && u.opt.Here == path
}

// checkCleanup is who may see and do the cleanup: the user, at the TUI or on the page of
// yugao web. Seeing and doing approve nothing: what is done is only what an approval signed.
func checkCleanup(by actor.Actor) error {
	return actor.Check(by, actor.OpCleanup)
}

// Prepare is what may be removed after the merge pv shows, looked at now, with the settings'
// steps chosen.
func (u *Cleanup) Prepare(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) (*readmodel.CleanupPlan, error) {
	if err := checkCleanup(by); err != nil {
		return nil, err
	}
	if pv.Stack != nil {
		return u.prepareStack(ctx, pv)
	}
	id, err := u.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	at, err := u.around(ctx, id)
	if err != nil {
		return nil, err
	}
	tree, branch, fix := u.localItems(ctx, at, pv.HeadOID)
	return &readmodel.CleanupPlan{Items: []readmodel.CleanupItem{tree, branch, u.ghBranchItem(ctx, pv, false), u.shownPath(u.baseItem(ctx, at)), fix}}, nil
}

// prepareStack is Prepare of a stack's merge: the items of each layer that may go in
// (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.5), the same steps together, and the base
// once. What a layer above is based on may be chosen all the same: those that go in with it
// are based on nothing then, and the one that stays is waited for (waitsForUpper, holdBranch).
func (u *Cleanup) prepareStack(ctx context.Context, pv readmodel.MergePreview) (*readmodel.CleanupPlan, error) {
	s := pv.Stack
	if s.Max > len(s.Layers) || s.Merging > s.Max {
		return nil, ErrChanged
	}
	var ours []string
	for _, l := range s.Layers {
		ours = append(ours, l.Head.String())
	}
	var trees, branches, ghs, bases, fixes []readmodel.CleanupItem
	below := pv.Base
	for i, l := range s.Layers[:s.Max] {
		id, err := storedChange(l.ChangeID)
		if err != nil {
			return nil, ErrChanged
		}
		at, err := u.around(ctx, id)
		if err != nil {
			return nil, err
		}
		at.based = slices.DeleteFunc(at.based, func(o basedOn) bool { return !o.theirs && slices.Contains(ours, o.head) })
		one := pv
		one.Head, one.HeadOID, one.PRNodeID, one.Base = l.Head, l.HeadOID, l.PRNodeID, below
		tree, branch, fix := u.localItems(ctx, at, l.HeadOID)
		gh := u.ghBranchItem(ctx, one, i+1 < len(s.Layers))
		if i == 0 {
			bases = append(bases, u.shownPath(u.baseItem(ctx, at)))
		}
		for _, it := range []*readmodel.CleanupItem{&tree, &branch, &gh, &fix} {
			it.Layer, it.Number = i+1, l.Number
		}
		trees, branches, ghs, fixes = append(trees, tree), append(branches, branch), append(ghs, gh), append(fixes, fix)
		below = l.Head
	}
	return &readmodel.CleanupPlan{Items: slices.Concat(trees, branches, ghs, bases, fixes), In: s.Merging}, nil
}

func (u *Cleanup) shownPath(it readmodel.CleanupItem) readmodel.CleanupItem {
	if it.Path != "" {
		it.Shown = termsafe.PathText(tildePath(it.Path, u.opt.Home))
	}
	return it
}

// localItems are the rows of the change's worktree, its local branch and @f's worktree;
// head is the head merged.
func (u *Cleanup) localItems(ctx context.Context, at cleanupAround, head string) (tree, branch, fix readmodel.CleanupItem) {
	c := at.change
	fix = readmodel.CleanupItem{Step: review.CleanupFix, Branch: review.FixBranch(c.PRNumber), None: true}
	if path, branch, err := fixPlace(u.git, c, at.meta); err == nil {
		if wt, err := u.git.BranchWorktree(ctx, branch); err == nil && wt.CheckedOut && wt.Path == path {
			fix.None, fix.Path = false, path
			u.look(ctx, &fix, at, "")
		}
	}
	tree = readmodel.CleanupItem{Step: review.CleanupWorktree, Branch: c.HeadBranch, None: true}
	if wt, err := u.git.BranchWorktree(ctx, c.HeadBranch); err != nil || wt.CheckedOut {
		tree.None, tree.Path = false, wt.Path
		switch {
		case err != nil:
			tree.Why = why(review.KeptOutside, review.WorktreeCheck{})
		case wt.Main:
			tree.Why = termsafe.TextOf(tCleanupMain.In(i18n.Default()))
		default:
			u.look(ctx, &tree, at, head)
		}
	}
	branch = readmodel.CleanupItem{Step: review.CleanupBranch, Branch: c.HeadBranch, Shown: termsafe.VisibleText(c.HeadBranch)}
	if r := at.branchKept(c.HeadBranch); r != "" {
		branch.Why = why(r, review.WorktreeCheck{})
	} else {
		branch.Can, branch.On = true, u.chosen(review.CleanupBranch)
	}
	return u.shownPath(tree), branch, u.shownPath(fix)
}

var tCleanupMain = i18n.New("メインの作業ツリーで開いています", "it is open in the main work tree")

func why(r review.CleanupReason, chk review.WorktreeCheck) termsafe.Text {
	return readmodel.CleanupWhy(i18n.Default(), r, chk)
}

func (u *Cleanup) chosen(s review.CleanupStep) bool {
	return u.opt.Steps == nil || slices.Contains(u.opt.Steps, string(s))
}

// look fills it, a worktree that is there, with whether it may be removed.
func (u *Cleanup) look(ctx context.Context, it *readmodel.CleanupItem, at cleanupAround, head string) {
	r := u.usable(ctx, it.Step, it.Path, at)
	if r == "" && (!outbox.CleanupPathOK(it.Path) || termsafe.String(it.Path) != it.Path) { // the store would change it
		r = review.KeptOutside
	}
	if r == "" && u.here(it.Path) && !u.canMove() {
		r = review.KeptBusy
	}
	if r != "" {
		it.Why = why(r, review.WorktreeCheck{})
		return
	}
	chk, err := u.git.CheckRemovable(ctx, it.Path, it.Branch, head, at.keep...)
	switch {
	case err != nil:
		it.Why = why(review.FailedStep, chk)
		return
	case chk.Reason != "":
		it.Why = why(chk.Reason, chk)
		return
	case chk.Ignored.TooMany:
		it.Why = why(review.KeptIgnored, chk)
		return
	}
	it.Can, it.Ignored = true, chk.Ignored
	for _, n := range chk.Ignored.Names {
		it.Names = append(it.Names, termsafe.PathText(n))
	}
	// Ignored files (a .env) go only when the user says so (Q9).
	it.On = chk.Ignored.Count == 0 && u.chosen(it.Step)
}

// cleanupOf is what the user chose on the screen, for the merge's payload (nil: nothing).
func cleanupOf(pv readmodel.MergePreview) *outbox.MergeCleanup { return cleanupOfLayer(pv, 0) }

// cleanupOfLayer is the same of a stack's layer (its place from the bottom, 1 the lowest);
// the base's goes with the last that goes in.
func cleanupOfLayer(pv readmodel.MergePreview, layer int) *outbox.MergeCleanup {
	if pv.Cleanup == nil {
		return nil
	}
	var out outbox.MergeCleanup
	for i, it := range pv.Cleanup.Items {
		of := it.Layer
		if layer > 0 && it.Step == review.CleanupBase {
			of = pv.Cleanup.In
		}
		if of != layer || !pv.Cleanup.Chosen(i) {
			continue
		}
		t := &outbox.CleanupTree{Path: it.Path, Branch: it.Branch}
		if it.Ignored.Count > 0 {
			t.Ignored = &outbox.CleanupIgnored{Count: it.Ignored.Count, Digest: it.Ignored.Digest}
		}
		switch it.Step {
		case review.CleanupFix:
			out.Fix = t
		case review.CleanupWorktree:
			out.Worktree = t
		case review.CleanupBranch:
			out.Branch = it.Branch
		case review.CleanupGHBranch:
			out.GHBranch = true
		case review.CleanupBase:
			out.Base = it.Base
		}
	}
	if len(out.Steps()) == 0 {
		return nil
	}
	return &out
}

// recordCleanup writes the steps of the merge sent, as the merge of change, as to be done,
// in the transaction that records it. otherHead: the pull request was merged at another head
// than the one approved, so nothing is removed.
func recordCleanup(tx Tx, sent outbox.Op, change string, otherHead bool, now time.Time) error {
	p, ok := outbox.MergeOf(sent, change)
	if !ok {
		return nil
	}
	id, err := storedChange(change)
	if err != nil {
		return nil
	}
	for _, s := range p.Cleanup.Steps() {
		r := review.CleanupRow{ChangeID: id, ApprovalID: sent.ApprovalID, Step: s, State: review.CleanupPending, UpdatedAt: now}
		if otherHead {
			r.State, r.Reason = review.CleanupKept, review.KeptMoved
		}
		if err := tx.PutCleanup(r); err != nil {
			return err
		}
	}
	return nil
}

// cleanupAround is what the store and git say around a change when its cleanup is looked at.
type cleanupAround struct {
	change review.Change
	meta   review.RepoMeta
	// keep are the branches never removed, nor a worktree on them: the base and the
	// repository's default branch.
	keep []string
	// based are the repository's other open changes.
	based []basedOn
	taken bool // an agent works on a request of the change
}

// basedOn is an open change: its base, its branch, and whether it is another person's.
type basedOn struct {
	base, head string
	theirs     bool
}

func (u *Cleanup) around(ctx context.Context, id review.ChangeID) (cleanupAround, error) {
	var at cleanupAround
	err := u.store.View(ctx, func(tx ReadTx) error {
		var err error
		if at.change, err = tx.Change(id); err != nil {
			return err
		}
		if at.meta, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, o := range all {
			if o.ID != id && o.State != review.StateClosed {
				at.based = append(at.based, basedOn{o.BaseBranch, o.HeadBranch, o.IsTheirs()})
			}
		}
		rs, err := tx.Requests(id)
		if err != nil {
			return err
		}
		at.taken = slices.ContainsFunc(rs, func(r review.Request) bool { return r.State == review.RequestTaken })
		return nil
	})
	if err != nil {
		return at, err
	}
	at.keep = []string{at.change.BaseBranch, u.git.DefaultBranch(ctx, at.meta.Remote)}
	return at, nil
}

// branchKept is why local branch is not removed, whatever commit it is at.
func (at cleanupAround) branchKept(branch string) review.CleanupReason {
	switch {
	case slices.Contains(at.keep, branch), at.isBase(branch):
		return review.KeptBaseBranch
	case slices.ContainsFunc(at.based, func(o basedOn) bool { return !o.theirs && o.head == branch }):
		return review.KeptBusy
	}
	return ""
}

// isBase reports whether another open change is based on branch.
func (at cleanupAround) isBase(branch string) bool {
	return slices.ContainsFunc(at.based, func(o basedOn) bool { return o.base == branch })
}

// usable is why the worktree at path is not removed, apart from what gitrepo looks at: it
// is not where the repository's worktrees are kept (@f's is where yugao makes it), or an
// agent or another yugao is in it.
func (u *Cleanup) usable(ctx context.Context, step review.CleanupStep, path string, at cleanupAround) review.CleanupReason {
	if step == review.CleanupFix {
		if p, _, err := fixPlace(u.git, at.change, at.meta); err != nil || p != path {
			return review.KeptOutside
		}
	} else {
		places, err := u.opt.Places(ctx)
		if err != nil || !slices.ContainsFunc(places, func(d string) bool { return below(d, path) }) {
			return review.KeptOutside
		}
	}
	if at.taken || u.watched(at) {
		return review.KeptBusy
	}
	// This process's own work tree is left first, and looked at then.
	if !u.here(path) && u.opt.OpenAt(ctx, path) {
		return review.KeptBusy
	}
	return ""
}

// below reports whether path is inside folder dir (both real and clean), not dir itself.
func below(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsAbs(dir) && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// watched reports whether an agent waits on this very change, or did in the last two
// minutes (an end that was never written counts from when it was to end). One that watches
// the lane or the repository works in no worktree of the change.
func (u *Cleanup) watched(at cleanupAround) bool {
	if u.opt.Watch == nil {
		return false
	}
	now := u.now()
	return slices.ContainsFunc(u.opt.Watch.Watches(), func(w Watch) bool {
		if w.Change != at.change.ID || !SameScope(w.Scope, at.meta.Repo()) {
			return false
		}
		return WatchState(w, now) != "" || w.Ended.IsZero() && now.Sub(w.Until) <= WatchReplying
	})
}

// Run does what is to be done of the cleanups of the merges of the last CleanupAuto: right
// after a merge, and again for what a process that stopped, or GitHub not answering, left.
func (u *Cleanup) Run(ctx context.Context, by actor.Actor) (readmodel.CleanupResult, error) {
	var res readmodel.CleanupResult
	if err := checkCleanup(by); err != nil {
		return res, err
	}
	u.run.Lock()
	defer u.run.Unlock()
	jobs, err := u.jobs(ctx)
	if err != nil {
		return res, err
	}
	whole := map[string]bool{} // the approvals every layer of which is merged
	for _, j := range jobs {
		if err := u.change(ctx, j, whole, &res); err != nil {
			return res, err
		}
	}
	return res, u.settle(ctx)
}

// cleanJob is what waits of the cleanup of one change by one approval.
type cleanJob struct {
	rows  []review.CleanupRow
	ops   []outbox.Op // the approval's
	layer int         // the change's place in the merge, from the bottom
}

// jobs are what there is to do, the changes of one stack's merge from the bottom.
func (u *Cleanup) jobs(ctx context.Context) ([]cleanJob, error) {
	var out []cleanJob
	err := u.store.View(ctx, func(tx ReadTx) error {
		out = nil
		rows, err := tx.CleanupsToDo()
		if err != nil {
			return err
		}
		first := map[string]int{} // the approvals, in the order they are met
		for len(rows) > 0 {
			n := 1
			for n < len(rows) && rows[n].ChangeID == rows[0].ChangeID && rows[n].ApprovalID == rows[0].ApprovalID {
				n++
			}
			j := cleanJob{rows: rows[:n]}
			rows = rows[n:]
			ap := j.rows[0].ApprovalID
			if j.ops, err = tx.OpsOfApproval(ap); err != nil {
				return err
			}
			if i := mergeAmong(j.ops); i >= 0 {
				j.layer = slices.Index(outbox.ChangesOf(j.ops[i]), string(j.rows[0].ChangeID))
			}
			if _, ok := first[ap]; !ok {
				first[ap] = len(out)
			}
			out = append(out, j)
		}
		slices.SortStableFunc(out, func(a, b cleanJob) int {
			return cmp.Or(cmp.Compare(first[a.rows[0].ApprovalID], first[b.rows[0].ApprovalID]), cmp.Compare(a.layer, b.layer))
		})
		return nil
	})
	return out, err
}

// mergeAmong is the place of the merge in ops, an approval's (-1: none).
func mergeAmong(ops []outbox.Op) int {
	return slices.IndexFunc(ops, func(o outbox.Op) bool { return o.Kind == outbox.KindMerge })
}

// mergedIn is what is known of the merge p of change id, approved by apID: this process made
// it, or GitHub says so now (asked too when commit, the merge's on the base, is needed). ok
// false: it is not known to be merged, with err when GitHub could not be asked.
func (u *Cleanup) mergedIn(ctx context.Context, id review.ChangeID, apID string, p outbox.MergePayload, commit bool) (made mergeMade, ok bool, err error) {
	c, proven := u.proofs.of(apID, p.HeadOID)
	if proven && (c != "" || !commit) {
		return mergeMade{head: p.HeadOID, commit: c}, true, nil
	}
	read, merged, err := u.sync.mergedHead(ctx, id, p)
	switch {
	case err == nil && merged:
		return read, true, nil
	case proven:
		return mergeMade{head: p.HeadOID}, true, nil
	}
	return mergeMade{}, false, err
}

// allIn reports whether every pull request of merge o is merged, but change id's, which the
// caller asks of: until all are, nothing is cleaned up of any (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3.5). The store's word that the merge is done is not enough (mergedIn).
func (u *Cleanup) allIn(ctx context.Context, o outbox.Op, id review.ChangeID) (bool, error) {
	for _, x := range outbox.ChangesOf(o) {
		if x == string(id) {
			continue
		}
		p, ok := outbox.MergeOf(o, x)
		of, err := storedChange(x)
		if !ok || err != nil {
			return false, nil
		}
		if _, in, err := u.mergedIn(ctx, of, o.ApprovalID, p, false); err != nil || !in {
			return false, err
		}
	}
	return true, nil
}

// Wait waits for a Run under way to end: before the store is closed and the process ends,
// so that a worktree being removed goes whole and is recorded.
func (u *Cleanup) Wait() {
	u.run.Lock()
	defer u.run.Unlock()
}

// change does the waiting steps of j. whole has the approvals already found merged whole.
func (u *Cleanup) change(ctx context.Context, j cleanJob, whole map[string]bool, res *readmodel.CleanupResult) error {
	rows, ops := j.rows, j.ops
	id, apID := rows[0].ChangeID, rows[0].ApprovalID
	todo := func(step review.CleanupStep) bool {
		return slices.ContainsFunc(rows, func(r review.CleanupRow) bool { return r.Step == step })
	}
	if len(rows) == 1 && todo(review.CleanupGHBranch) {
		return nil // GitHub's branch goes by the outbox (sendDeleteBranch)
	}
	i := mergeAmong(ops)
	if i < 0 || ops[i].State != outbox.Done || u.now().Sub(ops[i].UpdatedAt) > review.CleanupAuto {
		return nil // no merge made, or one too long ago to act on by itself
	}
	p, err := (approvalCore{store: u.store, signer: u.signer}).cleanupPayload(ops, string(id))
	if errors.Is(err, outbox.ErrBadSignature) || errors.Is(err, outbox.ErrRevoked) {
		return nil // not the user's word: nothing is removed, and nothing said of it
	}
	if err != nil {
		return err
	}
	at, err := u.around(ctx, id)
	if err != nil {
		return ignoreNotFound(err)
	}
	if !sameChange(at, p) {
		return nil
	}
	if !whole[apID] {
		if in, err := u.allIn(ctx, ops[i], id); err != nil || !in {
			res.Left = true
			return ctx.Err()
		}
	}
	made, in, err := u.mergedIn(ctx, id, apID, p, todo(review.CleanupBase))
	if err != nil || !in {
		res.Left = true
		return ctx.Err()
	}
	whole[apID] = true
	otherHead, commit := made.head != p.HeadOID, made.commit
	out := readmodel.CleanupChange{ChangeID: id, Number: p.Number}
	for _, step := range p.Cleanup.Steps() {
		if step == review.CleanupGHBranch || !todo(step) {
			continue // the outbox's; or done, or another process's
		}
		if step == review.CleanupBranch && !otherHead && ops[i].Merge.IsStack() && at.isBase(p.Cleanup.Branch) {
			// The layer that stayed is based on it here till the user aligns it (b): tried again
			// till then, and left for the user (X) after review.CleanupAuto.
			res.Left = true
			continue
		}
		if step == review.CleanupBase && !otherHead && commit == "" {
			res.Left = true // GitHub has not said yet where to
			continue
		}
		if step == review.CleanupWorktree && !otherHead && u.moveFirst(ctx, p, at) {
			res.Move, res.Left = true, true
			break
		}
		done, waits, err := u.step(ctx, id, apID, step, p, commit, otherHead, false)
		if err != nil {
			return err
		}
		if waits {
			res.Left = true
			if step == review.CleanupBase && ctx.Err() == nil {
				continue // nothing else waits for the base
			}
			break
		}
		if done != nil {
			out.Steps = append(out.Steps, *done)
		}
	}
	if len(out.Steps) > 0 {
		res.Changes = append(res.Changes, out)
	}
	return nil
}

// sameChange reports whether the change is the one the payload p merged.
func sameChange(at cleanupAround, p outbox.MergePayload) bool {
	return !at.change.IsTheirs() && at.change.PRNumber == p.Number && at.change.HeadBranch == p.Branch && SameScope(at.meta.Repo(), p.Owner+"/"+p.Name)
}

// moveFirst reports whether this process has to leave its work tree, which is to be
// removed: only when nothing else keeps it, so that it is not left for nothing.
func (u *Cleanup) moveFirst(ctx context.Context, p outbox.MergePayload, at cleanupAround) bool {
	if !u.here(p.Cleanup.Worktree.Path) || !u.canMove() || u.usable(ctx, review.CleanupWorktree, p.Cleanup.Worktree.Path, at) != "" {
		return false
	}
	t := p.Cleanup.Worktree
	chk, err := u.git.CheckRemovable(ctx, t.Path, t.Branch, p.HeadOID, append(slices.Clone(at.keep), p.BaseBranch)...)
	return err == nil && chk.Reason == "" && ignoredAsApproved(chk.Ignored, t)
}

func ignoredAsApproved(now review.IgnoredFiles, t *outbox.CleanupTree) bool {
	if now.Count == 0 && !now.TooMany {
		return true
	}
	return t.Ignored != nil && !now.TooMany && t.Ignored.Count == now.Count && t.Ignored.Digest == now.Digest
}

// step takes one step, does it and records how it went. nil: another process has it, or did
// it. waits: another process is doing it or what it waits for (the worktree), or the run
// was stopped. commit is the merge's on the base. again: the user asked for it once more
// (RetryCleanup), so one kept or failed is done too, and is as it was if the run is stopped.
func (u *Cleanup) step(ctx context.Context, id review.ChangeID, apID string, step review.CleanupStep, p outbox.MergePayload, commit string, otherHead, again bool) (_ *readmodel.CleanupDone, waits bool, _ error) {
	taken, tree := false, review.CleanupRow{}
	was := review.CleanupRow{State: review.CleanupPending} // what a run stopped puts back
	now := u.now()
	if err := u.store.Update(ctx, func(tx Tx) error {
		taken, waits = false, false
		take := tx.TakeCleanup
		if again {
			take = tx.RetakeCleanup
			rows, err := tx.Cleanups(id)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if r.Step == step && r.ApprovalID == apID && (r.State == review.CleanupKept || r.State == review.CleanupFailed) {
					was = r
				}
			}
		}
		if step == review.CleanupBranch && p.Cleanup.Worktree != nil {
			rows, err := tx.Cleanups(id)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(rows, func(r review.CleanupRow) bool { return r.Step == review.CleanupWorktree && r.ApprovalID == apID })
			if i < 0 || rows[i].State == review.CleanupPending || rows[i].State == review.CleanupRunning {
				waits = true
				return nil
			}
			tree = rows[i]
		}
		var err error
		if taken, err = take(id, apID, step, u.owner, now, now.Add(review.CleanupLease)); err != nil || taken {
			return err
		}
		// Another process has it: looked at again later, in case that one stopped.
		rows, err := tx.Cleanups(id)
		waits = slices.ContainsFunc(rows, func(r review.CleanupRow) bool {
			return r.Step == step && r.ApprovalID == apID && r.State == review.CleanupRunning
		})
		return err
	}); err != nil || !taken {
		return nil, waits, err
	}
	row := review.CleanupRow{ChangeID: id, ApprovalID: apID, Step: step}
	var chk review.WorktreeCheck
	var err error
	switch {
	case otherHead:
		row.Reason = review.KeptMoved
	case tree.State == review.CleanupKept || tree.State == review.CleanupFailed:
		row.Reason = tree.Reason // the branch stays with its worktree
	default:
		row.Reason, chk, err = u.do(ctx, id, step, p, commit)
	}
	row.State = review.CleanupDone
	// A git stopped halfway may read as a reason to keep it (a branch that could not be read
	// as one that moved): what a stopped run found is not gone by.
	stopped := errors.Is(err, errStepLater) || ctx.Err() != nil && (err != nil || row.Reason != "") && !chk.Half
	switch {
	case stopped:
		row.State, row.Reason = was.State, was.Reason // stopped, not failed: again later
	case err != nil:
		row.State, row.Reason = review.CleanupFailed, review.FailedStep
	case row.Reason != "":
		row.State = review.CleanupKept
	}
	row.UpdatedAt = u.now()
	// Recorded even when the run is stopped: the folder may be gone already.
	ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := u.store.Update(ectx, func(tx Tx) error {
		_, err := tx.EndCleanup(row, u.owner)
		return err
	}); err != nil {
		return nil, false, err
	}
	if stopped {
		return nil, true, nil
	}
	return &readmodel.CleanupDone{Step: step, State: row.State, Reason: row.Reason, Shown: u.shown(step, p), Why: stepWhy(step, row.Reason, chk), Half: chk.Half}, false, nil
}

func (u *Cleanup) shown(step review.CleanupStep, p outbox.MergePayload) termsafe.Text {
	switch step {
	case review.CleanupFix:
		return termsafe.PathText(tildePath(p.Cleanup.Fix.Path, u.opt.Home))
	case review.CleanupWorktree:
		return termsafe.PathText(tildePath(p.Cleanup.Worktree.Path, u.opt.Home))
	case review.CleanupBase:
		return termsafe.VisibleText(p.Cleanup.Base.Branch)
	}
	return termsafe.VisibleText(p.Branch)
}

// do does step, a step this process has taken. A reason: it was kept.
func (u *Cleanup) do(ctx context.Context, id review.ChangeID, step review.CleanupStep, p outbox.MergePayload, commit string) (review.CleanupReason, review.WorktreeCheck, error) {
	var chk review.WorktreeCheck
	at, err := u.around(ctx, id)
	if err != nil {
		return "", chk, err
	}
	at.keep = append(at.keep, p.BaseBranch)
	switch step {
	case review.CleanupBase:
		r, err := u.forwardBase(ctx, id, p, commit, at)
		return r, chk, err
	case review.CleanupFix:
		t := p.Cleanup.Fix
		if t.Branch != review.FixBranch(p.Number) {
			return review.KeptOutside, chk, nil
		}
		// Its commits stay on its branch, which goes only when the merge has them.
		if r, chk, err := u.remove(ctx, step, t, "", at); r != "" || err != nil {
			return r, chk, err
		}
		if oid, ok, err := u.git.BranchMerged(ctx, t.Branch, p.HeadOID); err != nil || !ok || oid == "" || at.branchKept(t.Branch) != "" {
			return "", chk, err
		} else if _, err := u.git.DeleteBranchIf(ctx, t.Branch, oid); err != nil {
			return "", chk, err
		}
		return "", chk, nil
	case review.CleanupWorktree:
		return u.remove(ctx, step, p.Cleanup.Worktree, p.HeadOID, at)
	case review.CleanupBranch:
		if r := at.branchKept(p.Cleanup.Branch); r != "" {
			return r, chk, nil
		}
		oid, ok, err := u.git.BranchMerged(ctx, p.Cleanup.Branch, p.HeadOID)
		if err != nil {
			return "", chk, err
		}
		if !ok {
			return review.KeptMoved, chk, nil
		}
		if oid == "" {
			return "", chk, nil // gone already
		}
		r, err := u.git.DeleteBranchIf(ctx, p.Cleanup.Branch, oid)
		return r, chk, err
	}
	return review.KeptOutside, chk, nil
}

// remove removes worktree t when nothing uses it and gitrepo finds nothing lost.
func (u *Cleanup) remove(ctx context.Context, step review.CleanupStep, t *outbox.CleanupTree, head string, at cleanupAround) (review.CleanupReason, review.WorktreeCheck, error) {
	if r := u.usable(ctx, step, t.Path, at); r != "" {
		return r, review.WorktreeCheck{}, nil
	}
	if u.here(t.Path) { // not left: never removed, and kept for what the user can do about it
		chk, err := u.git.CheckRemovable(ctx, t.Path, t.Branch, head, at.keep...)
		switch {
		case err != nil:
			return "", chk, err
		case chk.Reason != "":
			return chk.Reason, chk, nil
		case !ignoredAsApproved(chk.Ignored, t):
			return review.KeptIgnored, chk, nil
		}
		return review.KeptBusy, review.WorktreeCheck{}, nil
	}
	ask := review.RemoveAsk{Path: t.Path, Branch: t.Branch, Head: head, Keep: at.keep}
	if t.Ignored != nil {
		ask.IgnoredCount, ask.IgnoredDigest = t.Ignored.Count, t.Ignored.Digest
	}
	chk, err := u.git.RemoveWorktree(ctx, ask)
	return chk.Reason, chk, err
}

// mergedHead reads the pull request p merged on GitHub again, for the cleanup of its closed
// change id (a sync refuses it): the head it was merged at, and the merge's commit. merged is
// false while it is not merged. The link's signature, the number and the node id are the ones
// approved, and the pause after GitHub's limit is kept to.
func (s *Sync) mergedHead(ctx context.Context, id review.ChangeID, p outbox.MergePayload) (made mergeMade, merged bool, err error) {
	var c review.Change
	var m review.RepoMeta
	var paused time.Duration
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		paused, err = s.pause(tx, s.now())
		return err
	}); err != nil {
		return made, false, err
	}
	link := review.LinkOf(c, m)
	if !s.linkOK(c, m) || link.NodeID != p.PRNodeID || link.Number != p.Number || !SameScope(link.Owner+"/"+link.Name, p.Owner+"/"+p.Name) {
		return made, false, review.ErrLinkUnverified
	}
	if paused > 0 {
		return made, false, &BackoffError{RetryAfter: paused}
	}
	read, _, err := s.reader.ReadPR(ctx, link)
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return made, false, s.paused(ctx, rl.Until)
	}
	if err != nil {
		return made, false, err
	}
	if read.Snapshot.NodeID != p.PRNodeID || read.Snapshot.Number != p.Number {
		return made, false, review.ErrLinkUnverified
	}
	return mergeMade{head: read.Snapshot.HeadOID, commit: read.MergeCommit}, read.Snapshot.State == review.PRMerged, nil
}
