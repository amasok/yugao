package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Taking the base GitHub changed as the change's with no one asked (#419,
// openspec/changes/archive/2026-12-26-send-all design-follow.md 1・2・4 章): after a sync of the TUI's found
// the base moved. It goes the whole way of align_base (align_base.go) — the link signed
// before checked, the registered repository, GitHub read again just before the write, the
// same transaction — with one thing more in the place of the user's y: no approval is
// thrown away (0 of them, asked again in the transaction). What cannot be checked is not
// aligned: why is told, and b opens the screen. Nothing is sent to GitHub, and no branch
// of the user's nor the work tree moves; only the remote-tracking ref of the new base does,
// forward.

// errAlignFetched: the new base was fetched for openAlign, which took a while: GitHub is to
// be read once more before anything is written.
var errAlignFetched = errors.New("align: the base was fetched, read again")

// errAutoRevoke: aligning with no one asked throws no approval away.
var errAutoRevoke = errors.New("align: an approval would be thrown away with no one asked")

// alignApprovalsError: n approvals not sent would be thrown away.
type alignApprovalsError struct{ n int }

func (*alignApprovalsError) Error() string { return "align: approvals not sent would be thrown away" }

// ErrFollowNoBase: the new base cannot be brought up to GitHub's here.
var ErrFollowNoBase = errors.New("follow: the new base is not as on GitHub here")

// BaseFetcher fetches a base branch from GitHub with no one asked, moving its
// remote-tracking ref only (gitrepo.Repo).
type BaseFetcher interface {
	FetchBase(ctx context.Context, req outbox.BaseFetchRequest) error
}

// AutoFollowed is what AutoFollow did for one change.
type AutoFollowed struct {
	ChangeID string
	Number   int // the pull request's
	// From and To are the base recorded and GitHub's.
	From, To termsafe.Text
	// Aligned: the base is GitHub's now. Mixed: commits of the layer under it are in the
	// diff now (b shows how to stack it again).
	Aligned, Mixed bool
	// Approvals: not aligned, as that would throw away so many approvals not sent (b asks).
	Approvals int
	// Err: not aligned, and why (nil with Approvals).
	Err error
}

// AutoFollow takes the base GitHub changed for each of the changes changeIDs a sync found
// moved, the lowest layer first, each on its own: one that stops leaves the others to go
// on. It returns those aligned and those stopped by what the user is to know of; what may
// pass by itself (GitHub not read, another process sending, an operation under way) is
// left out, and tried again at the next call. A stop told once is left out too until the
// bases, the head or why change. The TUI's user only.
func (s *Sync) AutoFollow(ctx context.Context, by actor.Actor, changeIDs []string) ([]AutoFollowed, error) {
	if err := actor.Check(by, actor.OpAutoFollow); err != nil {
		return nil, err
	}
	if s.signer == nil || s.store == nil {
		return nil, ErrNoSigner
	}
	ids, err := s.lowestFirst(ctx, changeIDs)
	if err != nil {
		return nil, err
	}
	var out []AutoFollowed
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if r, tell := s.autoAlign(ctx, by, id); tell {
			out = append(out, r)
		}
	}
	return out, nil
}

// lowestFirst are the open changes among ids, a layer after the ones under it (the change
// whose head is its recorded base).
func (s *Sync) lowestFirst(ctx context.Context, ids []string) ([]review.ChangeID, error) {
	var cs []review.Change
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		cs, err = tx.Changes()
		return err
	}); err != nil {
		return nil, err
	}
	byHead := map[string]review.Change{}
	for _, c := range cs {
		if c.State != review.StateClosed && c.HeadRepo == "" {
			byHead[c.HeadBranch] = c
		}
	}
	depth := func(c review.Change) int {
		n := 0
		for n <= len(cs) { // (a circle of bases ends)
			under, ok := byHead[c.BaseBranch]
			if !ok {
				break
			}
			c = under
			n++
		}
		return n
	}
	type layer struct {
		id review.ChangeID
		n  int
	}
	var ls []layer
	for _, c := range cs {
		if c.State != review.StateClosed && slices.Contains(ids, string(c.ID)) {
			ls = append(ls, layer{c.ID, depth(c)})
		}
	}
	slices.SortStableFunc(ls, func(a, b layer) int { return cmp.Compare(a.n, b.n) })
	out := make([]review.ChangeID, len(ls))
	for i, l := range ls {
		out[i] = l.id
	}
	return out, nil
}

// autoAlign aligns change id if it may be with no one asked. tell is false for nothing to
// say (AutoFollow).
func (s *Sync) autoAlign(ctx context.Context, by actor.Actor, id review.ChangeID) (out AutoFollowed, tell bool) {
	var c review.Change
	var snap review.PRSnapshot
	var to string
	var moved bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var ok bool
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if snap, ok, err = tx.PRSnapshot(id); err != nil {
			return err
		}
		to, moved = review.RemoteBase(c, snap, ok)
		return nil
	}); err != nil || !moved {
		return out, false
	}
	out = AutoFollowed{ChangeID: string(id), Number: c.PRNumber,
		From: termsafe.VisibleText(c.BaseBranch).Clip(256), To: termsafe.VisibleText(to).Clip(256)}
	o, err := s.alignWithNoOne(ctx, by, id, to)
	if err == nil {
		s.mu.Lock()
		delete(s.followSaid, id)
		delete(s.followStops, id)
		s.mu.Unlock()
		out.Aligned, out.Mixed, out.To = true, o.pv.Mixed, o.pv.To
		if o.c.IsTheirs() && o.seen.GitHubOID != o.c.HeadOID {
			// The author's push is followed only on the base the change records (theirs.go):
			// now it is. Failing, the next sync does.
			_, _ = s.syncPR(ctx, by, id)
		}
		return out, true
	}
	var drops *alignApprovalsError
	if errors.As(err, &drops) {
		out.Approvals = drops.n
	} else if out.Err = err; !followTells(err) {
		return out, false
	}
	key := strings.Join([]string{c.BaseBranch, to, snap.HeadOID, i18n.Message(i18n.En, err), strconv.Itoa(out.Approvals)}, "\x00")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.followSaid[id] == key {
		return out, false
	}
	if s.followSaid == nil {
		s.followSaid = map[review.ChangeID]string{}
	}
	s.followSaid[id] = key
	return out, true
}

// followTells reports whether err, why a base was not aligned, stays until the user does
// something: it is told. The others pass by themselves.
func followTells(err error) bool {
	for _, e := range []error{ErrAlignUnverified, ErrAlignUnregistered, ErrAlignOtherPR, ErrAlignBadBase, ErrAlignNoBase, ErrFollowNoBase} {
		if errors.Is(err, e) {
			return true
		}
	}
	var stop *FetchStopError
	return errors.As(err, &stop) && !fetchPasses(stop.Reason)
}

// fetchPasses reports whether a fetch stopped by r may work the next time as it is.
func fetchPasses(r outbox.FFReason) bool { return r == outbox.FFRemoteMoved || r == outbox.FFFailed }

// A fetch that failed is tried again after followRetry, twice as long each time up to
// followRetryMax, and is told once it failed followFails times in a row.
const (
	followRetry    = 4 * time.Minute
	followRetryMax = time.Hour
	followFails    = 3
)

// followStop is why the new base `to` could not be had for a change: a fetch takes the
// connection and the send lock, so it is not tried again at every sync. It holds till the
// base is another, the remote-tracking ref moves (the user ran git fetch), until passes
// (zero: it does not pass by itself), or the user asks for a sync (retryFollow).
type followStop struct {
	to, here string // the base, and its remote-tracking ref then ("": none)
	err      error
	fails    int // the fetches that failed in a row
	until    time.Time
}

// trackingHere is where the remote-tracking ref of the base to is ("": none, or not read:
// openAlign says why).
func (s *Sync) trackingHere(ctx context.Context, to string) string {
	remote, err := s.remote(ctx)
	if err != nil || remote == "" {
		return ""
	}
	oid, _, err := s.git.TrackingOID(ctx, remote, to)
	if err != nil {
		return ""
	}
	return oid
}

// heldFollow is why the base to of change id is not to be tried yet (nil: it is).
func (s *Sync) heldFollow(id review.ChangeID, to, here string) error {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.followStops[id]
	switch {
	case !ok:
		return nil
	case st.to != to || st.here != here:
		delete(s.followStops, id)
		return nil
	case st.until.IsZero() || now.Before(st.until):
		return st.err
	}
	return nil
}

// holdFollow keeps err, why the base to of change id was not had, when it is one a next try
// would only run into again, and gives back what is to be told of it.
func (s *Sync) holdFollow(id review.ChangeID, to, here string, err error) error {
	reason, stopped := fetchStopped(err)
	failed := stopped && reason == outbox.FFFailed
	if !failed && !errors.Is(err, ErrFollowNoBase) && (!stopped || fetchPasses(reason)) {
		return err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := followStop{to: to, here: here, err: err}
	if failed {
		if was, ok := s.followStops[id]; ok {
			st.fails = was.fails
		}
		st.fails++
		wait := followRetryMax
		if n := st.fails - 1; n < 4 {
			wait = followRetry << n
		}
		st.until = now.Add(wait)
		if st.fails >= followFails {
			st.err = followNoBase(to)
		}
	}
	if s.followStops == nil {
		s.followStops = map[review.ChangeID]followStop{}
	}
	s.followStops[id] = st
	return st.err
}

// retryFollow has the base and the head of change id tried again at once: the user asked for
// a sync.
func (s *Sync) retryFollow(id review.ChangeID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.headStops, id)
	st, ok := s.followStops[id]
	switch {
	case !ok:
	case st.fails == 0:
		delete(s.followStops, id)
	default: // (how often it failed is still counted; until is past, not zero)
		st.until = time.Unix(0, 0)
		s.followStops[id] = st
	}
}

// fetchStopped is why a fetch stopped, when err is that.
func fetchStopped(err error) (outbox.FFReason, bool) {
	var ff *outbox.FFStop
	if errors.As(err, &ff) {
		return ff.Reason, true
	}
	var theirs *FetchStopError
	if errors.As(err, &theirs) {
		return theirs.Reason, true
	}
	return "", false
}

// followNoBase is ErrFollowNoBase of base, which says what to do.
func followNoBase(base string) error {
	return &keyedError{ErrFollowNoBase, i18n.Errorf(tFollowNoBase, termsafe.VisibleText(base).Clip(256))}
}

// alignWithNoOne is approveAlign without the user's y: openAlign's checks, no approval
// thrown away, and the record of it (auto_follows) in the same transaction.
// to is the base the last sync read: what stopped it before is looked up by it.
func (s *Sync) alignWithNoOne(ctx context.Context, by actor.Actor, id review.ChangeID, to string) (alignOpened, error) {
	none := func(ids []string) error {
		if len(ids) > 0 {
			return &alignApprovalsError{n: len(ids)}
		}
		return nil
	}
	// The store's stage first, with nothing asked of GitHub when it stops there.
	_, _, _, drop, _, err := s.alignLocal(ctx, by, id)
	if err != nil {
		return alignOpened{}, err
	}
	if _, ids := droppedApprovals(drop); len(ids) > 0 {
		return alignOpened{}, none(ids)
	}
	here := s.trackingHere(ctx, to)
	if err := s.heldFollow(id, to, here); err != nil {
		return alignOpened{}, err
	}
	o, err := s.openAlign(ctx, by, id, alignAuto)
	if errors.Is(err, errAlignFetched) {
		// (Moved again meanwhile, it is the next sync's.)
		o, err = s.openAlign(ctx, by, id, alignAuto)
	}
	if err != nil {
		return alignOpened{}, s.holdFollow(id, to, here, err)
	}
	defer o.release()
	if o.plan == nil {
		return alignOpened{}, ErrFollowNoBase
	}
	if err := none(o.pv.DroppedIDs); err != nil {
		return alignOpened{}, err
	}
	err = s.writeAlign(ctx, by, &o, func(_ string, ids []string) error { return none(ids) },
		func(string) error { return errAutoRevoke },
		func(tx Tx, _ string, at time.Time) error {
			return tx.AddAutoFollow(review.AutoFollow{ChangeID: id, Kind: review.FollowBase, From: o.seen.From, To: o.seen.To, At: at})
		})
	return o, err
}

// bringBase makes sure the new base of one's own pull request is here as GitHub has it
// (read's baseOID, in the remote-tracking ref the diff is read from), fetching it with no
// setting of the repository's: errAlignFetched once it did. It is ErrFollowNoBase when it
// cannot be: the diff would be read from an old base.
func (s *Sync) bringBase(ctx context.Context, m review.RepoMeta, remote string, read alignRead) error {
	stale := func() error { return followNoBase(read.base) }
	if !review.ValidOID(read.baseOID) {
		return stale()
	}
	here, ok, err := s.git.TrackingOID(ctx, remote, read.base)
	if err != nil {
		return err
	}
	if ok {
		if here == read.baseOID {
			return nil
		}
		if has, err := s.git.HasCommit(ctx, read.baseOID); err != nil {
			return err
		} else if has {
			if in, err := s.git.IsAncestor(ctx, read.baseOID, here); err != nil {
				return err
			} else if in {
				return nil
			}
		}
	}
	// A repository whose remote's branches are read from the local ones: the user's own
	// branch would be the one to move.
	lb, isLB := s.git.(localBaseGit)
	f, canFetch := s.git.(BaseFetcher)
	if !isLB || !canFetch || s.theirs == nil || remote == "" {
		return stale()
	}
	if localOnly, err := lb.LocalBase(ctx, remote); err != nil {
		return err
	} else if localOnly {
		return stale()
	}
	// The remote is the pull request's repository: its tracking ref is moved to what that
	// has.
	if _, err := s.theirs.git.PushURL(ctx, remote, m.Owner, m.Name); err != nil {
		return stale()
	}
	url, allowed := fetchURL(ctx, s.theirs.git, m, PRLink{Owner: m.Owner, Name: m.Name})
	unlock, err := s.theirs.lock.LockSend(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	err = f.FetchBase(ctx, outbox.BaseFetchRequest{Remote: remote, Branch: read.base, URL: url, Allowed: allowed, OID: read.baseOID})
	var stop *outbox.FFStop
	switch {
	case err == nil:
		return errAlignFetched
	case errors.As(err, &stop) && !fetchPasses(stop.Reason):
		return stale()
	}
	return err
}

// baseFollowed is yugao having taken base as the base of change id by itself, when that was
// the last it did to it (nil: it was not), for the screen to merge.
func baseFollowed(ctx context.Context, st ReadStore, id review.ChangeID, base string) (*readmodel.AutoFollow, error) {
	var fs []readmodel.AutoFollow
	if err := st.View(ctx, func(tx ReadTx) error {
		var err error
		fs, err = readAutoFollows(tx, id)
		return err
	}); err != nil {
		return nil, err
	}
	for i, f := range fs {
		if f.Kind != string(review.FollowBase) {
			continue
		}
		if f.To != termsafe.VisibleText(base).Clip(256) {
			return nil, nil
		}
		return &fs[i], nil
	}
	return nil, nil
}

// readAutoFollows are what yugao moved by itself for change id, for the user's screens (tx).
func readAutoFollows(tx ReadTx, id review.ChangeID) ([]readmodel.AutoFollow, error) {
	fs, err := tx.AutoFollows(id)
	if err != nil {
		return nil, err
	}
	var out []readmodel.AutoFollow
	for _, f := range fs {
		out = append(out, readmodel.AutoFollow{ID: f.ID, Kind: string(f.Kind), From: termsafe.VisibleText(f.From).Clip(256),
			To: termsafe.VisibleText(f.To).Clip(256), Commits: min(max(f.Commits, 0), readmodel.MaxCount), At: f.At})
	}
	return out, nil
}
