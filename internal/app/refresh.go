package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// errRetry is why a refresh reads again: the change or its threads changed while it read git.
var errRetry = errors.New("refresh: read again")

// Refresh reads the change's head (refs/heads/<head>) and merge-base again and, when they
// moved, writes them with the threads moved to the new head (spec local-review: 位置の当て
// 直しと outdated) and the fix commits the trailers of the change's commits name (修正コミッ
// トの結び付け). It returns warnings: trailers that were not linked. A closed change is left
// as it is. A published one is read too (its fix commits come after the pull request), but
// its GitHub threads are not moved: their positions are GitHub's, written by the sync
// (openspec/changes/archive/2026-12-04-review-response design.md 2.4 の 4).
func (r *Review) Refresh(ctx context.Context, by actor.Actor, changeRef string) ([]string, error) {
	if err := actor.Check(by, actor.OpRefresh); err != nil {
		return nil, err
	}
	// Not the table's, which lets user:web do OpRefresh: the browser's screens read the head
	// again inside Prepare* (OpPrepare), never through here.
	if by.IsUser() && by != actor.UserTUI {
		return nil, actor.ErrTUIOnly
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	return r.refresh(ctx, by, id)
}

// refresh is Refresh on the change id. It writes only over the head and merge-base it
// began reading from (design.md 4 章): when another writer moved them, or made a line
// thread, meanwhile, it reads again.
func (d *deps) refresh(ctx context.Context, by actor.Actor, id review.ChangeID) ([]string, error) {
	return d.refreshTo(ctx, by, id, nil)
}

// refreshStored is refresh of the change an approved operation names (as text).
func (d *deps) refreshStored(ctx context.Context, by actor.Actor, changeID string) ([]string, error) {
	id, err := storedChange(changeID)
	if err != nil {
		return nil, err
	}
	return d.refresh(ctx, by, id)
}

// headTo is the head another person's pull request moves to (fetched by the sync): from
// the head the change had, to head with merge-base base.
type headTo struct{ from, head, base string }

// refreshTo is refresh. Another person's pull request has no branch to read: its head
// moves only to what the sync fetched (to), from the head it had, and the trailers of its
// author's commits link nothing (they are not trusted). With to nil it is left as it is.
func (d *deps) refreshTo(ctx context.Context, by actor.Actor, id review.ChangeID, to *headTo) ([]string, error) {
	var remote string
	if to == nil {
		var err error
		if remote, err = d.remote(ctx); err != nil {
			return nil, err
		}
	}
	for range 3 {
		p, err := refreshPlan(ctx, d.store, d.git, remote, id, to)
		if err != nil {
			return nil, err
		}
		if !p.write {
			if p.under.dirty() {
				// Only the lower layer's head moved. A value read off the store and git:
				// when it cannot be written now, the next refresh writes it.
				d.writeUnder(ctx, p.under, p.from)
			}
			if !p.read {
				return nil, nil
			}
			return p.w.List(), nil
		}
		err = d.writeRefresh(ctx, by, p)
		if errors.Is(err, errRetry) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return p.w.List(), nil
	}
	return nil, ErrHeadMoved
}

// headPlan is what a refresh of a change would write, computed from the store and git
// without writing (refreshPlan): the head and merge-base read, the threads' places on
// them, and the trailers of the commits between them.
type headPlan struct {
	id     review.ChangeID
	from   review.Change // the change as read: the head and merge-base the plan began from
	theirs bool
	// read: the change's head was read (it is not closed, nor another person's pull request
	// not moving). write: the head or merge-base moved, so there is something to write.
	// When read but not write, w holds what a refresh warns of.
	read     bool
	write    bool
	head     string
	base     string
	commits  []review.LogCommit
	refs     []review.TrailerRef
	complete bool // all the trailers were read
	moved    map[review.ThreadID]placement
	// touch is what the check of the local line threads' commits found (scanTouched).
	touch map[review.ThreadID]touchResult
	w     review.Warnings
	// links is what the refresh would change of the fix links (one's own change, when
	// write): the TUI writes it again in its write transaction, a screen that writes
	// nothing lays it over the links it reads (linkPlan.overlay).
	links *linkPlan
	// under is what the refresh would leave of the lower layer's head (underPlan).
	under underPlanned
}

// on is change c with the head and merge-base p would write (c itself when p writes
// nothing): what a screen that does not write reads the change as.
func (p *headPlan) on(c review.Change) review.Change {
	if p != nil && p.id == c.ID {
		if p.write {
			c.HeadOID, c.BaseOID = p.head, p.base
		}
		if p.under.set {
			c.UnderOID, c.UnderRewritten = p.under.under, p.under.rewritten
		}
	}
	return c
}

// underPlanned is what a refresh leaves of the lower layer's head a change records
// (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1): under and whether the lower layer was
// rewritten away from it, set when either is another than the change has; and uppers,
// the changes stacked on this one whose mark of rewritten the change's new head changes.
type underPlanned struct {
	under     string
	rewritten bool
	set       bool
	uppers    []upperMark
}

type upperMark struct {
	id        review.ChangeID
	under     string
	rewritten bool
}

func (u underPlanned) dirty() bool { return u.set || len(u.uppers) > 0 }

// write writes u for change id, whose head is head, in tx.
func (u underPlanned) write(tx Tx, id review.ChangeID, head string) error {
	if u.set {
		ok, err := tx.SetChangeUnder(id, head, u.under)
		if err != nil {
			return err
		}
		if ok {
			if err := tx.SetUnderRewritten(id, u.under, u.rewritten); err != nil {
				return err
			}
		}
	}
	for _, up := range u.uppers {
		if err := tx.SetUnderRewritten(up.id, up.under, up.rewritten); err != nil {
			return err
		}
	}
	return nil
}

// underPlan is what a refresh of change c that read head and the merge-base base leaves
// of the lower layer's head (design.md 3.1). With a lower layer (a live change of this
// store whose head branch is c's base) whose head is in c's history, it is that head;
// else what c has stays, marked rewritten when the lower layer's history has it no more.
// With none, what c has is emptied when c's history no longer has it (c was stacked
// again) or the base has it (it went into the trunk as it was); a base that is also the
// branch of a change closed here may be a lower layer merged and not yet changed for the
// trunk, so there only the first empties it. The changes stacked on c are marked by c's
// new head the same way. What git cannot tell (a commit not here) changes nothing.
func underPlan(ctx context.Context, st ReadStore, git Git, c review.Change, head, base string) underPlanned {
	keep := underPlanned{under: c.UnderOID, rewritten: c.UnderRewritten}
	var lower review.Change
	var live, was bool
	var uppers []review.Change
	err := st.View(ctx, func(tx ReadTx) error {
		cs, err := tx.ChangesByHead(c.BaseBranch)
		if err != nil {
			return err
		}
		for _, x := range cs {
			if x.ID == c.ID || x.HeadRepo != "" {
				continue
			}
			if x.State == review.StateClosed {
				was = true
				continue
			}
			// One's own before another person's of the same branch name.
			if !live || (lower.IsTheirs() && !x.IsTheirs()) {
				lower, live = x, true
			}
		}
		if c.HeadRepo != "" {
			return nil
		}
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, x := range all {
			if x.ID != c.ID && x.State != review.StateClosed && x.BaseBranch == c.HeadBranch && x.UnderOID != "" {
				uppers = append(uppers, x)
			}
		}
		return nil
	})
	if err != nil {
		return keep
	}
	// gone reports whether tip's history has oid no more (was: what is known when git
	// cannot tell).
	gone := func(oid, tip string, was bool) bool {
		if oid == tip {
			return false
		}
		in, err := git.IsAncestor(ctx, oid, tip)
		if err != nil {
			return was
		}
		return !in
	}
	out := keep
	switch {
	case live:
		if !review.ValidOID(lower.HeadOID) {
			break
		}
		if in, err := git.IsAncestor(ctx, lower.HeadOID, head); err == nil && in {
			out.under = lower.HeadOID
		}
		out.rewritten = out.under != "" && gone(out.under, lower.HeadOID, out.under == c.UnderOID && c.UnderRewritten)
	case out.under != "":
		out.rewritten = false
		in, err := git.IsAncestor(ctx, out.under, head)
		if err != nil {
			break
		}
		if !in {
			out.under = ""
			break
		}
		if was {
			break
		}
		if landed, err := git.IsAncestor(ctx, out.under, base); err == nil && landed {
			out.under = ""
		}
	}
	out.set = out.under != c.UnderOID || out.rewritten != c.UnderRewritten
	for _, x := range uppers {
		if r := gone(x.UnderOID, head, x.UnderRewritten); r != x.UnderRewritten {
			out.uppers = append(out.uppers, upperMark{id: x.ID, under: x.UnderOID, rewritten: r})
		}
	}
	return out
}

// recordUnder writes what underPlan leaves for change id as the store has it, its head
// not read again: for a change just made, and for another person's pull request whose
// head did not move. A value read off the store and git: a failure is left to the next
// refresh.
func (d *deps) recordUnder(ctx context.Context, id review.ChangeID) {
	var c review.Change
	if err := d.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(id)
		return err
	}); err != nil || c.State == review.StateClosed {
		return
	}
	if u := underPlan(ctx, d.store, d.git, c, c.HeadOID, c.BaseOID); u.dirty() {
		d.writeUnder(ctx, u, c)
	}
}

// writeUnder writes u, read for change c as it was, unless its base was changed meanwhile
// (SetBase: u is of the lower layer before). A failure is left to the next refresh.
func (d *deps) writeUnder(ctx context.Context, u underPlanned, c review.Change) {
	_ = d.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Change(c.ID)
		if err != nil || cur.BaseBranch != c.BaseBranch {
			return err
		}
		return u.write(tx, c.ID, c.HeadOID)
	})
}

// linksOf is the fix links of thread threadID as p would leave them.
func (p *headPlan) linksOf(threadID review.ThreadID, links []review.FixLink) []review.FixLink {
	if p == nil || !p.write {
		return links
	}
	return p.links.overlay(threadID, links)
}

// refreshPlan reads change id, its head (refs/heads/<head>, or to for another person's
// pull request) and merge-base with remote's base, and computes what refresh would write
// (openspec/changes/archive/2026-12-07-approval-show design.md 3.1). It reads the store and git only: it
// writes nothing.
func refreshPlan(ctx context.Context, st ReadStore, git Git, remote string, id review.ChangeID, to *headTo) (*headPlan, error) {
	return refreshPlanOn(ctx, st, git, remote, id, to, "")
}

// refreshPlanOn is refreshPlan with the merge-base of one's own change read against the
// branch onBase in place of the base the change records ("": the change's): what aligning
// the base to GitHub's would write (#367, align_base.go). onBase must have passed
// CheckBranch.
func refreshPlanOn(ctx context.Context, st ReadStore, git Git, remote string, id review.ChangeID, to *headTo, onBase string) (*headPlan, error) {
	p := &headPlan{id: id, complete: true}
	var ths []review.Thread
	if err := st.View(ctx, func(tx ReadTx) error {
		var err error
		if p.from, err = tx.Change(id); err != nil {
			return err
		}
		ths, err = tx.Threads(id)
		return err
	}); err != nil {
		return nil, err
	}
	c := p.from
	if c.State == review.StateClosed {
		return p, nil
	}
	p.theirs = c.IsTheirs()
	if p.theirs && (to == nil || c.HeadOID != to.from) {
		return p, nil
	}
	if !p.theirs && to != nil {
		return nil, errors.New("refresh: a head to move to is for another person's pull request only")
	}
	if p.theirs {
		p.head, p.base = to.head, to.base
	} else {
		var err error
		if p.head, err = git.BranchOID(ctx, c.HeadBranch); err != nil {
			return nil, err
		}
		base := c.BaseBranch
		if onBase != "" {
			base = onBase
		}
		if p.base, err = git.MergeBase(ctx, remote, base, p.head); err != nil {
			return nil, err
		}
		if p.commits, err = git.Log(ctx, p.base, p.head); err != nil {
			return nil, err
		}
		p.refs, p.complete = review.TrailerRefs(p.commits, &p.w)
	}
	if onBase == "" {
		// Aligning the base leaves the lower layer's head as it is (design-base.md 5 章).
		p.under = underPlan(ctx, st, git, c, p.head, p.base)
	}
	if p.theirs && p.head == c.HeadOID && p.base == c.BaseOID {
		return p, nil
	}
	p.read = true
	if p.head == c.HeadOID && p.base == c.BaseOID {
		// Nothing to move or link (an earlier reading did), but the trailers that were
		// not linked are still worth a warning.
		err := st.View(ctx, func(tx ReadTx) error {
			_, err := ownRefs(tx, id, p.refs, &p.w)
			return err
		})
		if err != nil {
			return nil, err
		}
		return p, nil
	}
	moved, err := remap(ctx, git, ths, p.base, p.head)
	if err != nil {
		return nil, err
	}
	p.moved, p.write = moved, true
	if p.touch, err = touchLocal(ctx, st, git, id, ths, p.head); err != nil {
		return nil, err
	}
	if !p.theirs {
		// What the links would become (its warnings are the write's, not said twice).
		var w review.Warnings
		err := st.View(ctx, func(tx ReadTx) error {
			lp, err := planLinks(tx, id, p.commits, p.refs, p.complete, &w)
			p.links = &lp
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// writeRefresh writes p (p.write): only over the head and merge-base p began from, else
// errRetry (another writer moved them, or made a line thread, meanwhile).
func (d *deps) writeRefresh(ctx context.Context, by actor.Actor, p *headPlan) error {
	return d.store.Update(ctx, func(tx Tx) error { return p.apply(tx, by, d.now()) })
}

// apply is writeRefresh's work in tx at now (also a part of aligning the base, #367).
func (p *headPlan) apply(tx Tx, by actor.Actor, now time.Time) error {
	id, c := p.id, p.from
	cur, err := tx.Change(id)
	if err != nil {
		return err
	}
	// (The base too: SetBase may have changed it and left the merge base as it was.)
	if cur.HeadOID != c.HeadOID || cur.BaseOID != c.BaseOID || cur.BaseBranch != c.BaseBranch {
		return errRetry
	}
	if cur.State == review.StateClosed {
		return nil
	}
	if ok, err := tx.SetChangeHead(review.HeadMove{ID: id, FromHead: c.HeadOID, Head: p.head, Base: p.base}, now); err != nil {
		return err
	} else if !ok {
		return errRetry
	}
	if err := p.under.write(tx, id, p.head); err != nil {
		return err
	}
	ths, err := tx.Threads(id)
	if err != nil {
		return err
	}
	for _, th := range ths {
		// A GitHub thread's position and outdated are GitHub's: only the sync
		// writes them (design.md 2.4 の 4).
		if th.Anchor == nil || th.Outdated || th.IsGitHub() {
			continue
		}
		pl, ok := p.moved[th.ID]
		if !ok {
			return errRetry // made while git was read
		}
		if r, ok := p.touch[th.ID]; ok && r.checked != "" {
			if err := tx.PutTouched(th.ID, r.touched, r.checked); err != nil {
				return err
			}
		}
		if !pl.place(&th) {
			continue
		}
		if err := tx.UpdateThread(th); err != nil {
			return err
		}
	}
	if p.theirs {
		return nil
	}
	return syncLinks(tx, by, id, p.commits, p.refs, p.complete, &p.w, now)
}

// touchLocal checks the commits of change id's local line threads (ths) that are not
// resolved nor outdated against head (scanTouched), from the head each was checked up to.
func touchLocal(ctx context.Context, st ReadStore, git Git, id review.ChangeID, ths []review.Thread, head string) (map[review.ThreadID]touchResult, error) {
	targets := map[review.ThreadID]touchTarget{}
	for _, th := range ths {
		if !th.IsGitHub() && !th.Outdated && th.State != review.ThreadResolved && touchable(th.Anchor) {
			targets[th.ID] = touchTarget{anchor: *th.Anchor}
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	if err := st.View(ctx, func(tx ReadTx) error {
		marks, err := tx.ThreadMarks(id)
		for tid, m := range marks {
			if t, ok := targets[tid]; ok {
				t.checked = m.CheckedOID
				targets[tid] = t
			}
		}
		return err
	}); err != nil {
		return nil, err
	}
	return scanTouched(ctx, git, targets, head)
}

// placement is where a line thread points on the new head, or that it is outdated.
type placement struct {
	outdated bool
	pos      review.Position
}

// place writes p into th and reports whether th changed. An outdated thread stays so
// (ADR 0105 の 4).
func (p placement) place(th *review.Thread) bool {
	if p.outdated {
		th.Outdated, th.Current = true, nil
		return true
	}
	if th.Current != nil && *th.Current == p.pos {
		return false
	}
	pos := p.pos
	th.Current = &pos
	return true
}

// remap is where each line thread of ths that is not outdated points on head (whose
// merge-base is base), by its id (ADR 0105 の 3). It runs git; it writes nothing.
func remap(ctx context.Context, git Git, ths []review.Thread, base, head string) (map[review.ThreadID]placement, error) {
	diffs := map[[2]string][]anchor.File{}
	diff := func(from, to string) ([]anchor.File, error) {
		k := [2]string{from, to}
		if f, ok := diffs[k]; ok {
			return f, nil
		}
		f, err := git.Diff(ctx, from, to)
		if err != nil {
			return nil, err
		}
		diffs[k] = f
		return f, nil
	}
	have := map[string]bool{}
	exists := func(oid string) (bool, error) {
		if ok, seen := have[oid]; seen {
			return ok, nil
		}
		ok, err := git.HasCommit(ctx, oid)
		if err != nil {
			return false, err
		}
		have[oid] = ok
		return ok, nil
	}
	out := map[review.ThreadID]placement{}
	for _, th := range ths {
		if th.Anchor == nil || th.Outdated || th.IsGitHub() {
			continue
		}
		// The change's diff, read only when there is a line thread to move. A diff too
		// large to read (#53) cannot place the line, which is then outdated: refusing would
		// stop the change from moving on for good, as the diff only grows.
		current, err := diff(base, head)
		if errors.Is(err, anchor.ErrDiffTooLarge) {
			out[th.ID] = placement{outdated: true}
			continue
		}
		if err != nil {
			return nil, err
		}
		m, ok, err := follow(th, base, head, diff, exists)
		if errors.Is(err, anchor.ErrDiffTooLarge) {
			ok, err = false, nil
		}
		if err != nil {
			return nil, err
		}
		if ok {
			// The lines must still be lines of the change's diff (ADR 0105 の 3).
			ok = anchor.Validate(m, current) == nil
		}
		if !ok {
			out[th.ID] = placement{outdated: true}
			continue
		}
		out[th.ID] = placement{pos: review.Position{Path: m.Path, StartLine: m.StartLine, Line: m.Line}}
	}
	return out, nil
}

// follow moves th's original position to head, whose merge-base is base: false when the
// lines changed or are gone. A RIGHT line moves through the diff of the commit it was made
// on to head; a LEFT line is a line of the merge-base, and moves only when the merge-base
// moved, through the diff of the old one to the new one. Its path is then the file's path
// on head (the diff's new side).
func follow(th review.Thread, base, head string,
	diff func(from, to string) ([]anchor.File, error), exists func(string) (bool, error)) (anchor.Anchor, bool, error) {
	a := *th.Anchor
	if a.Side == anchor.Right {
		if a.CommitOID == head {
			return a, true, nil
		}
		if ok, err := exists(a.CommitOID); err != nil || !ok {
			return a, false, err
		}
		files, err := diff(a.CommitOID, head)
		if err != nil {
			return a, false, err
		}
		m, outdated := anchor.Follow(a, files)
		return m, !outdated, nil
	}
	if th.BaseOID == "" {
		return a, false, nil
	}
	for _, oid := range []string{th.BaseOID, a.CommitOID} {
		if ok, err := exists(oid); err != nil || !ok {
			return a, false, err
		}
	}
	// The line's file on the merge-base: a renamed file's old name.
	orig, err := diff(th.BaseOID, a.CommitOID)
	if err != nil {
		return a, false, err
	}
	m := a
	m.Path = anchor.OldPath(a.Path, orig)
	if th.BaseOID != base {
		files, err := diff(th.BaseOID, base)
		if err != nil {
			return a, false, err
		}
		var outdated bool
		if m, outdated = anchor.Follow(m, files); outdated {
			return a, false, nil
		}
	}
	current, err := diff(base, head)
	if err != nil {
		return a, false, err
	}
	f := anchor.NewSide(m.Path, current)
	if f == nil {
		return a, false, nil
	}
	m.Path = f.Path
	return m, true, nil
}

// ownRefs are the refs that name a thread of the change; the others (a thread that is not
// there, or another change's) go to w.
func ownRefs(tx ReadTx, changeID review.ChangeID, refs []review.TrailerRef, w *review.Warnings) ([]review.TrailerRef, error) {
	ours := map[review.ThreadID]bool{}
	var out []review.TrailerRef
	for _, ref := range refs {
		ok, seen := ours[ref.ThreadID]
		if !seen {
			th, err := tx.Thread(ref.ThreadID)
			switch {
			case errors.Is(err, review.ErrNotFound):
			case err != nil:
				return nil, err
			default:
				ok = th.ChangeID == changeID
			}
			ours[ref.ThreadID] = ok
		}
		if !ok {
			w.AddText(tWarnNotOurThread, review.Short(ref.OID), review.TrailerKey, ref.ThreadID)
			continue
		}
		out = append(out, ref)
	}
	return out, nil
}

// trailerLinkers finds who linked a fix commit by its trailer: the agent that wrote the
// commit, not whoever read the history again (the user's refresh in the TUI). The commit
// does not say which agent wrote it, so it is, in order: by when by is an agent (its own
// call read its commits); the agent that last wrote on the thread; the agent that last
// wrote on the change; the agent that started the change; and by when no agent ever wrote
// (someone outside yugao wrote the trailer). It is a guess (the user may have written the
// commit), kept only as a record: no permission and no screen reads linked_by.
type trailerLinkers struct {
	tx       Tx
	changeID review.ChangeID
	by       actor.Actor
	byThread map[review.ThreadID]actor.Actor
	change   *actor.Actor // the change's linker, once found
}

func (t *trailerLinkers) of(threadID review.ThreadID) (actor.Actor, error) {
	if t.by.IsAgent() {
		return t.by, nil
	}
	if a, ok := t.byThread[threadID]; ok {
		return a, nil
	}
	if t.byThread == nil {
		t.byThread = map[review.ThreadID]actor.Actor{}
	}
	a, _, err := t.lastAgent(threadID)
	if err != nil {
		return "", err
	}
	if a == "" {
		if a, err = t.ofChange(); err != nil {
			return "", err
		}
	}
	t.byThread[threadID] = a
	return a, nil
}

// ofChange is the linker for a thread no agent wrote on.
func (t *trailerLinkers) ofChange() (actor.Actor, error) {
	if t.change != nil {
		return *t.change, nil
	}
	ths, err := t.tx.Threads(t.changeID)
	if err != nil {
		return "", err
	}
	var last actor.Actor
	var at time.Time
	for _, th := range ths {
		a, when, err := t.lastAgent(th.ID)
		if err != nil {
			return "", err
		}
		if a != "" && (last == "" || when.After(at)) {
			last, at = a, when
		}
	}
	if last == "" {
		c, err := t.tx.Change(t.changeID)
		if err != nil {
			return "", err
		}
		last = t.by
		if c.CreatedBy.IsAgent() {
			last = c.CreatedBy
		}
	}
	t.change = &last
	return last, nil
}

// lastAgent is the agent that last wrote a comment on the thread, and when ("" if none).
func (t *trailerLinkers) lastAgent(threadID review.ThreadID) (actor.Actor, time.Time, error) {
	cms, err := t.tx.Comments(threadID)
	if err != nil {
		return "", time.Time{}, err
	}
	var last actor.Actor
	var at time.Time
	for _, cm := range cms {
		if cm.Author.IsAgent() && (last == "" || !cm.CreatedAt.Before(at)) {
			last, at = cm.Author, cm.CreatedAt
		}
	}
	return last, at, nil
}

// syncLinks makes the change's fix links what the commits of its range say (ADR 0102 の 2・5):
// a trailer link for each thread of the change a commit's trailer names (the others go to
// w), no trailer link a trailer no longer names (the history was rewritten), and the
// explicit links whose commit left the range marked lost.
func syncLinks(tx Tx, by actor.Actor, changeID review.ChangeID, commits []review.LogCommit, refs []review.TrailerRef,
	complete bool, w *review.Warnings, now time.Time) error {
	lp, err := planLinks(tx, changeID, commits, refs, complete, w)
	if err != nil {
		return err
	}
	return applyLinks(tx, by, changeID, lp, now)
}

// linkPlan is what syncLinks would change of a change's fix links (planLinks): computed in
// a read transaction, written by applyLinks, or laid over the links read (overlay) by a
// screen that writes nothing (openspec/changes/archive/2026-12-07-approval-show design.md 3.1).
type linkPlan struct {
	del  map[review.TrailerRef]bool // the trailer links to delete
	lost map[review.TrailerRef]bool // the explicit links whose lost changes, to this value
	add  []review.TrailerRef        // the trailer links to make, in order
}

// planLinks computes what syncLinks changes (ADR 0102 の 2・5), reading only: a trailer
// link for each thread of the change a commit's trailer names (the others go to w), no
// trailer link a trailer no longer names (the history was rewritten), and the explicit
// links whose commit left the range marked lost.
func planLinks(tx ReadTx, changeID review.ChangeID, commits []review.LogCommit, refs []review.TrailerRef,
	complete bool, w *review.Warnings) (linkPlan, error) {
	lp := linkPlan{del: map[review.TrailerRef]bool{}, lost: map[review.TrailerRef]bool{}}
	inRange := map[string]bool{}
	for _, c := range commits {
		if !c.IsMerge() {
			inRange[c.OID] = true
		}
	}
	wanted, err := ownRefs(tx, changeID, refs, w)
	if err != nil {
		return lp, err
	}
	want := map[review.TrailerRef]bool{}
	for _, ref := range wanted {
		want[ref] = true
	}
	links, err := tx.FixLinksOfChange(changeID)
	if err != nil {
		return lp, err
	}
	have := map[review.TrailerRef]bool{}
	count := map[review.ThreadID]int{}
	for _, l := range links {
		k := review.TrailerRef{ThreadID: l.ThreadID, OID: l.OID}
		switch l.Source {
		case review.LinkTrailer:
			// Not all the trailers were read: one missing from refs may still be there.
			if !want[k] && (complete || !inRange[l.OID]) {
				lp.del[k] = true
				continue
			}
		case review.LinkExplicit:
			if lost := !inRange[l.OID]; lost != l.Lost {
				lp.lost[k] = lost
			}
		}
		have[k] = true
		count[l.ThreadID]++
	}
	for _, ref := range wanted {
		if have[ref] {
			continue
		}
		if count[ref.ThreadID] >= review.MaxLinksPerThread {
			w.AddText(tWarnTooManyFixes, ref.ThreadID, review.Short(ref.OID))
			continue
		}
		have[ref] = true
		lp.add = append(lp.add, ref)
		count[ref.ThreadID]++
	}
	return lp, nil
}

// applyLinks writes lp, the links made by who trailerLinkers finds.
func applyLinks(tx Tx, by actor.Actor, changeID review.ChangeID, lp linkPlan, now time.Time) error {
	for k := range lp.del {
		if err := tx.DeleteFixLink(k.ThreadID, k.OID); err != nil {
			return err
		}
	}
	for k, lost := range lp.lost {
		if err := tx.SetFixLinkLost(k.ThreadID, k.OID, lost); err != nil {
			return err
		}
	}
	linkers := &trailerLinkers{tx: tx, changeID: changeID, by: by}
	for _, ref := range lp.add {
		linker, err := linkers.of(ref.ThreadID)
		if err != nil {
			return err
		}
		l := review.FixLink{ThreadID: ref.ThreadID, OID: ref.OID, Source: review.LinkTrailer, LinkedBy: linker, LinkedAt: now}
		if err := tx.InsertFixLink(l); err != nil {
			return err
		}
	}
	return nil
}

// overlay is links, thread threadID's as read (in the order linked), as they would be once
// lp is written: nil lp leaves them as they are.
func (lp *linkPlan) overlay(threadID review.ThreadID, links []review.FixLink) []review.FixLink {
	if lp == nil {
		return links
	}
	var out []review.FixLink
	for _, l := range links {
		k := review.TrailerRef{ThreadID: l.ThreadID, OID: l.OID}
		if lp.del[k] {
			continue
		}
		if lost, ok := lp.lost[k]; ok {
			l.Lost = lost
		}
		out = append(out, l)
	}
	for _, ref := range lp.add {
		if ref.ThreadID == threadID {
			out = append(out, review.FixLink{ThreadID: ref.ThreadID, OID: ref.OID, Source: review.LinkTrailer})
		}
	}
	return out
}
