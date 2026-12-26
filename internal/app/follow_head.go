package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Bringing the local branch to GitHub's head with no one asked, after "Update branch" was
// pressed there (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md 3・4 章): only for a change
// the user has just opened or asked to read again, only when every commit new on GitHub is
// a merge of the pull request's base (gitrepo.Repo.FollowPRHead), and only while nothing of
// the user's or the agent's is under way. It is the fast-forward (fastforward.go) without
// the user's y, under the same locks. Whatever is missing leaves the branch and the files
// as they are, and is told: F and @ are the ways on. Nothing is sent to GitHub.

// HeadFollower moves the local branch to GitHub's head with no one asked (gitrepo.Repo).
type HeadFollower interface {
	FollowPRHead(ctx context.Context, req outbox.HeadFollowRequest, again func(context.Context) error) (int, error)
}

// HeadStay is why a branch GitHub's is ahead of was left as it is.
type HeadStay string

const (
	// StayAgent: it is the agent's turn, or a request is under way.
	StayAgent HeadStay = "agent"
	// StayFix: a fix of the agent's on the commit here is neither pushed nor discarded.
	StayFix HeadStay = "fix"
	// StaySending: an operation approved is not finished (one held or failed too).
	StaySending HeadStay = "sending"
	// StayDirty: the work tree has changes or new files (Files of them).
	StayDirty HeadStay = "dirty"
	// StayDiverged: there are commits here GitHub has not, or its history was rewritten.
	StayDiverged HeadStay = "diverged"
	// StayOthers: what is new on GitHub is not merges of the base alone (Commits, Author).
	StayOthers HeadStay = "others"
	// StayLook: anything else F shows or stops at, or that could not be told.
	StayLook HeadStay = "look"
	// StayHalf: files are left that git had begun to write (Half names them).
	StayHalf HeadStay = "half"
)

// HeadFollowed is what FollowHeads did for one change.
type HeadFollowed struct {
	ChangeID string
	Number   int // the pull request's
	Base     termsafe.Text
	// From is the local branch's head before, To GitHub's.
	From, To string
	// Moved: the branch, and its files where it is checked out, are at To: Commits more.
	Moved   bool
	Commits int
	// Stay is why it did not move.
	Stay  HeadStay
	Files int
	// Author is who wrote the commits of StayOthers ("": several, or not known).
	Author termsafe.Text
	// Half is F's screen with what was left (StayHalf).
	Half *readmodel.FFPreview
	// Warnings: moved, and something after it did not go through.
	Warnings []termsafe.Text
}

// followAt names what was found of a change's branch: found again, GitHub is not asked again.
type followAt struct{ local, github string }

// headStop is a stay that depends on the commits alone.
type headStop struct {
	at  followAt
	out HeadFollowed
}

// WithHeadFollow lets FollowHeads move the branches with ff (the TUI's). on is the user's
// setting [github] follow_branch: false only tells that GitHub is ahead.
func (s *Sync) WithHeadFollow(ff *FastForward, on bool) *Sync {
	mustHave("WithHeadFollow", "the fast-forward", ff)
	s.ff, s.followHead = ff, on
	return s
}

// headHeld: what the store has under way, seen again before the move.
type headHeld struct{ why HeadStay }

func (e headHeld) Error() string { return "follow: under way: " + string(e.why) }

// FollowHeads brings the local branch of each of the changes changeIDs to GitHub's head,
// the lowest layer first, each on its own. It returns those moved, and those left whose
// reason the user is to know of; what passes by itself (GitHub not read, another process
// sending, a branch moving meanwhile) is left out. The TUI's user only, and only for the
// changes they opened or asked to read again.
func (s *Sync) FollowHeads(ctx context.Context, by actor.Actor, changeIDs []string) ([]HeadFollowed, error) {
	if err := actor.Check(by, actor.OpAutoFollow); err != nil {
		return nil, err
	}
	if s.ff == nil || s.signer == nil || s.store == nil {
		return nil, nil
	}
	ids, err := s.lowestFirst(ctx, changeIDs)
	if err != nil {
		return nil, err
	}
	var out []HeadFollowed
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if r, tell := s.followOne(ctx, by, id); tell {
			out = append(out, r)
		}
	}
	return out, nil
}

// headState is what the store has of a change to follow.
type headState struct {
	c     review.Change
	m     review.RepoMeta
	snap  review.PRSnapshot
	known bool // the base is another change's head, whose link checks out
	stay  bool // not one to follow at all: nothing to tell
	// held is what is under way, as of the branch at local (StayAgent, StayFix,
	// StaySending; "": nothing).
	held HeadStay
}

// headLocal reads headState of change id, whose branch is at local.
func (s *Sync) headLocal(ctx context.Context, id review.ChangeID, local string) (headState, error) {
	var h headState
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if h.c, err = tx.Change(id); err != nil {
			return err
		}
		if h.m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		var ok bool
		if h.snap, ok, err = tx.PRSnapshot(id); err != nil {
			return err
		}
		if _, moved := review.RemoteBase(h.c, h.snap, ok); !ok || moved || h.c.IsTheirs() || h.c.State != review.StatePublished ||
			h.snap.State != review.PROpen || !s.linkOK(h.c, h.m) {
			h.stay = true
			return nil
		}
		st, err := readOps(tx, id)
		if err != nil {
			return err
		}
		rs, err := tx.Requests(id)
		if err != nil {
			return err
		}
		switch h.held = agentHolds(rs, local); {
		case h.c.Turn == review.TurnAgent:
			h.held = StayAgent
		case h.held == "" && (st.blocking || st.unfinished()):
			h.held = StaySending
		}
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, d := range cs {
			if d.ID != id && !d.IsTheirs() && d.HeadRepo == "" && d.State == review.StatePublished && d.HeadBranch == h.c.BaseBranch && s.linkOK(d, h.m) {
				h.known = true
			}
		}
		return nil
	})
	return h, err
}

// agentHolds is the work of requests rs the branch must stay at local for ("": none): one
// queued or taken (StayAgent), or the latest fix, made on local, whose worktree is still
// there (DiscardFix takes it away) and which is not pushed yet, accepted or not (StayFix).
func agentHolds(rs []review.Request, local string) (why HeadStay) {
	fix := false
	for i := len(rs) - 1; i >= 0; i-- {
		r := rs[i]
		if r.State.Open() {
			return StayAgent
		}
		if r.Kind == review.RequestFix && !fix {
			fix = true
			if r.State == review.RequestDone && r.Worktree != "" && r.ResultOID != "" && r.PushedOID == "" && r.HeadOID == local {
				why = StayFix
			}
		}
	}
	return why
}

// followOne is FollowHeads for change id; tell is false for nothing to say.
func (s *Sync) followOne(ctx context.Context, by actor.Actor, id review.ChangeID) (out HeadFollowed, tell bool) {
	h, err := s.headLocal(ctx, id, "")
	if err != nil || h.stay || !review.ValidOID(h.snap.HeadOID) {
		return out, false
	}
	local, err := s.git.BranchOID(ctx, h.c.HeadBranch)
	if err != nil || local == h.snap.HeadOID {
		return out, false
	}
	out = HeadFollowed{ChangeID: string(id), Number: h.c.PRNumber, Base: termsafe.VisibleText(h.c.BaseBranch).Clip(256), From: local, To: h.snap.HeadOID}
	stays := func(why HeadStay) (HeadFollowed, bool) {
		out.Stay = why
		return out, true
	}
	if has, err := s.git.HasCommit(ctx, h.snap.HeadOID); err != nil {
		return out, false
	} else if has {
		if in, err := s.git.IsAncestor(ctx, h.snap.HeadOID, local); err != nil || in {
			return out, false // only commits not pushed yet
		}
		if behind, err := s.git.IsAncestor(ctx, local, h.snap.HeadOID); err != nil {
			return out, false
		} else if !behind {
			return stays(StayDiverged)
		}
	}
	// The agent's requests again, now that the branch's head is known.
	if h, err = s.headLocal(ctx, id, local); err != nil || h.stay {
		return out, false
	}
	switch {
	case !s.followHead:
		return stays(StayLook)
	case h.held != "":
		return stays(h.held)
	}
	at := followAt{local, h.snap.HeadOID}
	s.mu.Lock()
	was, ok := s.headStops[id]
	s.mu.Unlock()
	if ok && was.at == at {
		return was.out, true
	}
	if err = s.moveHead(ctx, by, id, h, &out); err == nil {
		return out, out.Moved
	}
	var stop *outbox.FFStop
	var held headHeld
	switch {
	case errors.As(err, &held):
		return stays(held.why)
	case errors.Is(err, errHeadUnknown):
		return stays(StayLook)
	case !errors.As(err, &stop) || headPasses(stop.Reason):
		return out, false
	}
	switch stop.Reason {
	case outbox.FFDirty:
		out.Files = stop.Files
		return stays(StayDirty)
	case outbox.FFHalfMoved:
		out.Half = s.halfMoved(ctx, h, out, stop)
		return stays(StayHalf)
	case outbox.FFDiverged:
		out.Stay = StayDiverged
	case outbox.FFNotOnlyBase:
		out.Stay = StayOthers
		s.whoseCommits(ctx, h, &out)
	default:
		return stays(StayLook)
	}
	// What the commits are does not change: GitHub is not asked again till they do, or the
	// user reads again (retryFollow).
	s.mu.Lock()
	defer s.mu.Unlock()
	if out.To == at.github {
		if s.headStops == nil {
			s.headStops = map[review.ChangeID]headStop{}
		}
		s.headStops[id] = headStop{at: at, out: out}
	}
	return out, true
}

// headPasses reports whether a follow stopped by r may go through the next time as it is.
func headPasses(r outbox.FFReason) bool {
	return r == outbox.FFRemoteMoved || r == outbox.FFLocalMoved || r == outbox.FFRunsChanged
}

// errHeadUnknown: the base is not one whose files are taken in with no one asked, or
// GitHub did not say what it is.
var errHeadUnknown = errors.New("follow: not a base known")

// moveHead reads GitHub again and moves the branch of h, at out.From, to its head (out.To
// from then on), under the fast-forward's locks, held till that is recorded: Stop, and the
// store's end after it, wait for all of it. out.Moved is false when it is there already.
func (s *Sync) moveHead(ctx context.Context, by actor.Actor, id review.ChangeID, h headState, out *HeadFollowed) error {
	mover, ok := s.ff.git.(HeadFollower)
	if !ok {
		return errHeadUnknown
	}
	ctx, release, err := s.ff.hold(ctx)
	if err != nil {
		return err
	}
	defer release()
	c, m, target, _, paused, err := s.alignLocal(ctx, by, id)
	switch {
	case errors.Is(err, ErrAlignUnregistered), errors.Is(err, ErrAlignUnverified):
		return errHeadUnknown
	case err != nil:
		return err
	case paused > 0:
		return &BackoffError{RetryAfter: paused}
	}
	read, err := s.readAlign(ctx, c, m, target)
	if err != nil {
		return err
	}
	if review.BaseDiffers(c.BaseBranch, read.base) {
		return ErrChanged // the next sync's
	}
	if read.headOID == out.From {
		return nil
	}
	remote, err := s.remote(ctx)
	if err != nil {
		return err
	}
	// The base from GitHub as read now, never from the repository's or the store's word:
	// what is taken in is written to the user's files. The remote is the pull request's
	// repository: its tracking refs are moved to what that has.
	if read.base != read.defaultBranch && !h.known || !review.ValidOID(read.headOID) || !review.ValidOID(read.baseOID) ||
		!review.ValidRef(read.base) || s.git.CheckBranch(ctx, read.base) != nil || remote == "" {
		return errHeadUnknown
	}
	if _, err := s.ff.git.PushURL(ctx, remote, m.Owner, m.Name); err != nil {
		return errHeadUnknown
	}
	out.To = read.headOID
	if err := s.ff.git.CleanFastForward(ctx); err != nil {
		return err
	}
	url, allowed := fetchURL(ctx, s.ff.git, m, PRLink{Owner: m.Owner, Name: m.Name})
	n, err := mover.FollowPRHead(ctx, outbox.HeadFollowRequest{ChangeID: string(id), Remote: remote, Branch: c.HeadBranch, Base: read.base,
		URL: url, Allowed: allowed, LocalOID: out.From, HeadOID: read.headOID, BaseOID: read.baseOID}, func(ctx context.Context) error {
		now, err := s.headLocal(ctx, id, out.From)
		switch {
		case err != nil:
			return err
		case now.stay || now.c.HeadBranch != c.HeadBranch || now.c.BaseBranch != c.BaseBranch:
			return ErrChanged
		case now.held != "":
			return headHeld{now.held}
		case read.base != read.defaultBranch && !now.known:
			return errHeadUnknown
		}
		return nil
	})
	if err != nil || n == 0 {
		return err
	}
	out.Moved, out.Commits = true, n
	s.followedHead(ctx, by, id, out)
	return nil
}

// followedHead records the move out of change id's branch, and reads the change again. The
// branch has moved: this is seen to its end though the caller stopped waiting.
func (s *Sync) followedHead(ctx context.Context, by actor.Actor, id review.ChangeID, out *HeadFollowed) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), headAfter)
	defer cancel()
	err := s.store.Update(ctx, func(tx Tx) error {
		return tx.AddAutoFollow(review.AutoFollow{ChangeID: id, Kind: review.FollowHead, From: out.From, To: out.To, Commits: out.Commits, At: s.now()})
	})
	if _, rerr := s.refreshStored(ctx, by, string(id)); err == nil {
		err = rerr
	}
	if err != nil {
		out.Warnings = append(out.Warnings, termsafe.TextOf(tFFRefreshFailed.F(i18n.Default(), readmodel.MessageText(i18n.Default(), err))))
	}
}

// headAfter is the most the record and the reading after a move take.
const headAfter = 20 * time.Second

// whoseCommits counts the pull request's commits that are not here, and names their author
// when they have one: only for the words (StayOthers). Failing, both stay empty.
func (s *Sync) whoseCommits(ctx context.Context, h headState, out *HeadFollowed) {
	head, err := s.ff.remote.PRHead(ctx, h.m.Owner, h.m.Name, h.c.PRNumber)
	if err != nil || head.HeadOID != out.To {
		return
	}
	cs, more := onlyOnGitHub(head, out.From)
	out.Commits = len(cs) + more
	if more > 0 || len(cs) == 0 {
		return
	}
	for _, c := range cs {
		if !strings.EqualFold(string(c.Author), string(cs[0].Author)) {
			return
		}
	}
	out.Author = cs[0].Author
}

// halfMoved is F's screen for a move that stopped with files left (stop), naming them.
func (s *Sync) halfMoved(ctx context.Context, h headState, out HeadFollowed, stop *outbox.FFStop) *readmodel.FFPreview {
	pv := &readmodel.FFPreview{ChangeID: out.ChangeID, Repo: termsafe.VisibleText(h.m.Repo()), PRNumber: out.Number,
		Branch: termsafe.TextOf(h.c.HeadBranch), LocalOID: out.From, RemoteOID: out.To, Commits: []readmodel.FFCommit{}}
	if wt, err := s.ff.git.BranchWorktree(ctx, h.c.HeadBranch); err == nil && wt.CheckedOut {
		pv.CheckedOut, pv.Worktree = true, termsafe.VisibleText(tildePath(wt.Path, s.ff.home))
	}
	pv.Guide = readmodel.GuideFor(stop.Reason, string(pv.Worktree), h.c.HeadBranch, stop.Detail)
	return pv
}
