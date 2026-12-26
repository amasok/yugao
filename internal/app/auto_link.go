package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Linking a change to the user's own pull request without asking (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md). The caller says only which change to look at:
// the pull request is what the conditions (review.AutoLinkMisses) decide, on GitHub's
// reading of the registered repository, git and the store. It is the TUI's alone: it signs
// with the approvals' key. Nothing is written on GitHub.

// autoLinkGap is how soon the pull requests of one change's head are not read again.
const autoLinkGap = 5 * time.Minute

// AutoLinkResult is what AutoLink did, or why it linked nothing.
type AutoLinkResult struct {
	Linked bool
	// Number and Title are of the pull request linked, or of the one found and not linked
	// (0: none was found).
	Number int
	Title  termsafe.Text
	// Misses are the conditions that do not hold of the one found.
	Misses []review.AutoLinkMiss
	// Sync is the sync just after the link, and SyncErr why it failed: the link stays.
	Sync    readmodel.SyncResult
	SyncErr error
}

// Found reports whether a pull request was found that was not linked.
func (r AutoLinkResult) Found() bool { return !r.Linked && r.Number > 0 }

// autoTry is the last look at a change's pull requests: what it was of, when, and what came
// of it.
type autoTry struct {
	at         time.Time
	head, base string
	proposal   string // the proposal looked at (proposalKey)
	read       bool   // GitHub was read
	res        AutoLinkResult
}

// autoStore is what the store says for the conditions.
type autoStore struct {
	c          review.Change
	m          review.RepoMeta
	proposal   *review.LinkProposal // the change's live one
	unfinished bool
	paused     time.Duration
}

func (s *Sync) readAutoStore(tx ReadTx, id review.ChangeID) (autoStore, error) {
	var a autoStore
	var err error
	if a.c, err = tx.Change(id); err != nil {
		return a, err
	}
	if a.m, _, err = tx.RepoMeta(); err != nil {
		return a, err
	}
	p, ok, err := tx.LinkProposal(id)
	if err != nil {
		return a, err
	}
	if ok && p.Live(a.c) {
		a.proposal = &p
	}
	if a.unfinished, err = unfinishedOps(tx, id); err != nil {
		return a, err
	}
	a.paused, err = s.pause(tx, s.now())
	return a, err
}

// proposalKey is what tells one proposal from another.
func proposalKey(p *review.LinkProposal) string {
	if p == nil {
		return ""
	}
	return strings.Join([]string{p.Repo, p.NodeID, p.HeadBranch, p.BaseBranch, p.HeadOID, p.ProposedAt.UTC().Format(time.RFC3339Nano)}, "\x00")
}

// AutoLink links the change changeRef names to its pull request when every condition of
// design-link.md 1 章 holds, and says why not when one was found that it did not link. It
// reads GitHub at most once in autoLinkGap a change, and one proposal once until its
// contents change; force (the user's ctrl+r, P and S) reads now. What it cannot do now (a
// pause, a repository not registered, a change not open) is an empty result, no error; an
// error is GitHub, git or the store not read, for the caller to pass over.
func (s *Sync) AutoLink(ctx context.Context, by actor.Actor, changeRef string, force bool) (AutoLinkResult, error) {
	var none AutoLinkResult
	if err := actor.Check(by, actor.OpAutoLink); err != nil {
		return none, err
	}
	if s.signer == nil {
		return none, ErrNoSigner
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return none, err
	}
	var st autoStore
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		st, err = s.readAutoStore(tx, id)
		return err
	}); err != nil {
		return none, err
	}
	if st.c.IsTheirs() || st.c.State != review.StateOpen || st.c.PRNumber != 0 || st.unfinished {
		return none, nil
	}
	if last, ok := s.lastAutoTry(id, st); ok && !force {
		return last, nil
	}
	target, err := s.linkTarget(ctx, by)
	if errors.Is(err, ErrLinkUnregistered) {
		return none, nil
	}
	if err != nil {
		return none, err
	}
	// The repository read is the registered one, never repo_meta's.
	if !strings.EqualFold(st.m.Repo(), target) || st.paused > 0 {
		return none, nil
	}
	try := autoTry{at: s.now(), head: st.c.HeadBranch, base: st.c.BaseBranch, proposal: proposalKey(st.proposal)}
	s.putAutoTry(id, try) // not read again soon, though the reading fails
	facts, res, err := s.readAutoFacts(ctx, target, st)
	if err != nil {
		return none, err
	}
	try.read, try.res = true, res
	s.putAutoTry(id, try)
	if res.Number == 0 || len(res.Misses) > 0 {
		return res, nil
	}
	if s.beforeApply != nil {
		s.beforeApply()
	}
	err = s.store.Update(ctx, func(tx Tx) error {
		if err := s.judgeAgain(ctx, tx, id, &facts); err != nil {
			return err
		}
		if err := s.link(tx, facts.Change, facts.Meta, openPROf(facts.Read)); err != nil {
			return err
		}
		return tx.PutAutoLink(facts.record(s.now()))
	})
	var miss *AutoLinkMissError
	if errors.As(err, &miss) {
		// It changed since it was read. A change linked meanwhile (another TUI) or closed has
		// nothing to tell.
		if missed(miss.Misses, review.MissChange) {
			return none, nil
		}
		res.Misses = miss.Misses
		try.res = res
		s.putAutoTry(id, try)
		return res, nil
	}
	if err != nil {
		return none, err
	}
	s.forgetTries(id)
	res.Linked = true
	res.Sync, _, res.SyncErr = s.syncRead(ctx, by, id, syncRun{expect: onlyRepo(target)})
	return res, nil
}

// AutoLinkMissError is a pull request not linked (nor started from) without asking: the
// conditions that do not hold. Nothing was written.
type AutoLinkMissError struct {
	Number int
	Misses []review.AutoLinkMiss
}

func (e *AutoLinkMissError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *AutoLinkMissError) Localize(l i18n.Lang) string {
	why := make([]string, len(e.Misses))
	for i, m := range e.Misses {
		why[i] = m.In(l)
	}
	return tAutoMissed.F(l, e.Number, strings.Join(why, tListJoin.In(l)))
}

// judgeAgain judges f again in tx, on the store and the branch as they are now: change id,
// repo_meta, the other changes and proposals, what was taken off, and the commit here. An
// *AutoLinkMissError when a condition no longer holds.
func (s *Sync) judgeAgain(ctx context.Context, tx Tx, id review.ChangeID, f *autoFacts) error {
	st, err := s.readAutoStore(tx, id)
	if err != nil {
		return err
	}
	f.setStore(st)
	f.LocalOID = s.branchOID(ctx, st.c.HeadBranch)
	if err := f.setElsewhere(tx); err != nil {
		return err
	}
	if misses := review.AutoLinkMisses(f.AutoLinkFacts); len(misses) > 0 {
		return &AutoLinkMissError{Number: f.Read.Number, Misses: misses}
	}
	return nil
}

// record is the row of the link made of f at now.
func (f *autoFacts) record(now time.Time) review.AutoLink {
	a := review.AutoLink{ChangeID: f.Change.ID, PRNodeID: f.Read.NodeID, PRNumber: f.Read.Number, HeadOID: f.Read.HeadOID, LinkedAt: now}
	if f.Proposal != nil {
		a.ProposedBy = f.Proposal.ProposedBy
	}
	return a
}

// startMineAuto starts a review of the viewer's pull request in without asking (StartMine's
// Auto): the pull request read of target, the registered repository, is in's and every
// condition holds of the change it makes. An *AutoLinkMissError when one does not: the
// caller asks the user.
func (s *Sync) startMineAuto(ctx context.Context, by actor.Actor, in StartMineInput, owner, name string) (review.Change, readmodel.SyncResult, error) {
	fail := func(err error) (review.Change, readmodel.SyncResult, error) {
		return review.Change{}, readmodel.SyncResult{}, err
	}
	target, err := s.linkTarget(ctx, by)
	if errors.Is(err, ErrLinkUnregistered) {
		return fail(&AutoLinkMissError{Number: in.Number, Misses: []review.AutoLinkMiss{review.MissUnregistered}})
	}
	if err != nil {
		return fail(err)
	}
	if !strings.EqualFold(target, owner+"/"+name) {
		return fail(&AutoLinkMissError{Number: in.Number, Misses: []review.AutoLinkMiss{review.MissRepo}})
	}
	if !review.ValidRef(in.Head) || !review.ValidRef(in.Base) {
		return fail(&MineStartError{Reason: MineChanged, Number: in.Number, Head: in.Head})
	}
	// The change to be made: nothing of the store is known of it yet.
	st := autoStore{c: review.Change{Role: review.RoleMine, State: review.StateOpen, HeadBranch: in.Head, BaseBranch: in.Base},
		m: review.RepoMeta{Owner: owner, Name: name}}
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		st.paused, err = s.pause(tx, s.now())
		return err
	}); err != nil {
		return fail(err)
	}
	if st.paused > 0 {
		return fail(&BackoffError{RetryAfter: st.paused})
	}
	f, res, err := s.readAutoFacts(ctx, target, st)
	switch {
	case err != nil:
		return fail(err)
	case res.Number == 0:
		return fail(&MineStartError{Reason: MineNotOpen, Number: in.Number, Head: in.Head})
	case res.Number != in.Number && !missed(res.Misses, review.MissMany), missed(res.Misses, review.MissBase), missed(res.Misses, review.MissNotYours):
		// Not the one the view read: the user's yes could not start it either.
		return fail(&MineStartError{Reason: MineChanged, Number: in.Number, Head: in.Head})
	case f.localErr != nil:
		return fail(f.localErr)
	case f.LocalOID == "":
		return fail(&MineStartError{Reason: MineNoBranch, Number: in.Number, Head: in.Head})
	case len(res.Misses) > 0:
		return fail(&AutoLinkMissError{Number: in.Number, Misses: res.Misses})
	}
	return s.startFromPR(ctx, by, openPROf(f.Read), onlyRepo(target), &f)
}

func missed(ms []review.AutoLinkMiss, m review.AutoLinkMiss) bool {
	for _, x := range ms {
		if x == m {
			return true
		}
	}
	return false
}

// openPROf is the pull request read as the link takes it.
func openPROf(r review.LinkRead) review.OpenPR {
	return review.OpenPR{NodeID: r.NodeID, Number: r.Number, Title: r.Title, Head: r.HeadBranch, Base: r.BaseBranch,
		AuthorLogin: r.AuthorLogin, ByViewer: r.ViewerDidAuthor}
}

// autoFacts are the facts judged, and how the store's part of them is filled in.
type autoFacts struct {
	review.AutoLinkFacts
	localErr error // why git could not tell LocalOID ("" then too)
}

func (f *autoFacts) setStore(st autoStore) {
	f.Change, f.Meta, f.Proposal, f.Unfinished = st.c, st.m, st.proposal, st.unfinished
}

// setElsewhere reads whether the pull request read is another change's, or was taken off.
func (f *autoFacts) setElsewhere(tx ReadTx) error {
	f.LinkedElsewhere, f.ProposedElsewhere = false, false
	others, err := tx.LiveChangesOfPR(f.Read.Number)
	if err != nil {
		return err
	}
	for _, o := range others {
		f.LinkedElsewhere = f.LinkedElsewhere || o.ID != f.Change.ID
	}
	if _, ok, err := tx.LiveTheirs(f.Read.Number); err != nil {
		return err
	} else if ok {
		f.LinkedElsewhere = true
	}
	ps, err := tx.LiveLinkProposalsOfPR(f.Read.Number)
	if err != nil {
		return err
	}
	for _, p := range ps {
		f.ProposedElsewhere = f.ProposedElsewhere || p.ChangeID != f.Change.ID
	}
	f.Undone, err = tx.AutoLinkUndone(f.Read.NodeID)
	return err
}

// branchOID is the commit of branch here ("" when there is none, or it cannot be read: then
// it is no pull request's).
func (s *Sync) branchOID(ctx context.Context, branch string) string {
	oid, _ := s.branchHere(ctx, branch)
	return oid
}

// branchHere is the commit of branch here, "" when there is none (or git refuses its name),
// or the error of a git that failed, which does not say the branch is not here.
func (s *Sync) branchHere(ctx context.Context, branch string) (string, error) {
	err := s.git.CheckBranch(ctx, branch)
	var oid string
	if err == nil {
		oid, err = s.git.BranchOID(ctx, branch)
	}
	var gone *review.NoBranchError
	if errors.Is(err, review.ErrBadBranch) || errors.As(err, &gone) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return oid, nil
}

// readAutoFacts reads the open pull requests of st's head in target (registered), judges
// the one to link, and reads it again when every condition holds. The result has its number
// and title and the conditions that do not hold (Number 0: the head has none).
func (s *Sync) readAutoFacts(ctx context.Context, target string, st autoStore) (autoFacts, AutoLinkResult, error) {
	var f autoFacts
	var res AutoLinkResult
	owner, name, _ := strings.Cut(target, "/")
	heads, err := s.readHeadPRs(ctx, owner, name, st.c.HeadBranch)
	if err != nil {
		return f, res, err
	}
	read, ok := heads.Pick(st.c.BaseBranch)
	if !ok {
		return f, res, nil
	}
	f.Target, f.Heads = target, heads
	f.setStore(st)
	judge := func(read review.LinkRead) error {
		f.Read = read
		f.LocalOID, f.localErr = s.branchHere(ctx, st.c.HeadBranch)
		if err := s.store.View(ctx, func(tx ReadTx) error { return f.setElsewhere(tx) }); err != nil {
			return err
		}
		res.Number, res.Title, res.Misses = read.Number, termsafe.TextOf(review.CutLinkTitle(read.Title)), review.AutoLinkMisses(f.AutoLinkFacts)
		return nil
	}
	if err := judge(read); err != nil || len(res.Misses) > 0 {
		return f, res, err
	}
	again, err := s.readLinkPR(ctx, owner, name, read.Number)
	if err != nil {
		return f, AutoLinkResult{}, err
	}
	return f, res, judge(again)
}

// readHeadPRs reads the open pull requests of branch head of owner/name, keeping GitHub's
// points and pausing on its rate limit as the other reads do.
func (s *Sync) readHeadPRs(ctx context.Context, owner, name, head string) (review.HeadPRs, error) {
	heads, rate, err := s.reader.OpenPRsOfHead(ctx, owner, name, head)
	if rate.Known {
		s.mu.Lock()
		s.rate = rate
		s.mu.Unlock()
	}
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return heads, s.paused(ctx, rl.Until)
	}
	return heads, err
}

// lastAutoTry is the last look at change id when GitHub is not to be read again yet: of the
// same branches, and of the same proposal, or without one in autoLinkGap.
func (s *Sync) lastAutoTry(id review.ChangeID, st autoStore) (AutoLinkResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.autoTries[id]
	if !ok || t.head != st.c.HeadBranch || t.base != st.c.BaseBranch {
		return AutoLinkResult{}, false
	}
	switch key := proposalKey(st.proposal); {
	case key != "" && key != t.proposal:
		return AutoLinkResult{}, false // a proposal not looked at yet
	case key != "" && t.read:
		return t.res, true
	}
	return t.res, s.now().Before(t.at.Add(autoLinkGap))
}

func (s *Sync) putAutoTry(id review.ChangeID, t autoTry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoTries == nil {
		s.autoTries = map[review.ChangeID]autoTry{}
	}
	s.autoTries[id] = t
}

// forgetTries forgets the last sync and the last look at change id: what they were of is
// no more.
func (s *Sync) forgetTries(id review.ChangeID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.last, id)
	delete(s.autoTries, id)
}
