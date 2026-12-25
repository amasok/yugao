package app

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The fast-forward (design.md 5.7, ADR 0110): GitHub's branch of a published change has
// commits the local one has not (a suggestion applied on GitHub). The user's F opens the
// confirmation screen (PrepareFastForward), y runs it (RunFastForward). It writes nothing
// to GitHub, so it is no operation of the outbox; it holds the send lock so that it never
// runs while a push does.

// FFGit is what the fast-forward reads and does of git (gitrepo.Repo).
type FFGit interface {
	BranchOID(ctx context.Context, name string) (string, error)
	HasCommit(ctx context.Context, oid string) (bool, error)
	IsAncestor(ctx context.Context, a, b string) (bool, error)
	PushURL(ctx context.Context, remote, owner, name string) (string, error)
	BranchWorktree(ctx context.Context, branch string) (outbox.FFWorktree, error)
	FastForwardRuns(ctx context.Context, wt outbox.FFWorktree) ([]outbox.PushRun, error)
	WorktreeState(ctx context.Context, wt outbox.FFWorktree, runs []outbox.PushRun) error
	FastForward(ctx context.Context, req outbox.FFRequest) error
	CleanFastForward(ctx context.Context) error
}

// PRLink is a change's pull request, from its link whose signature checked out (ADR 0108
// の 7, design.md 2.5).
type PRLink struct {
	Owner, Name string
	Number      int
}

// PRLinks reads a change's signed PR link. A link that is missing or whose signature does
// not check out is an error (ErrNoPRLink, or the checker's).
type PRLinks interface {
	LinkedPR(ctx context.Context, changeID review.ChangeID) (PRLink, error)
}

// FFRemote reads a pull request on GitHub again (read only; ghsync.Sender).
type FFRemote interface {
	PRHead(ctx context.Context, owner, name string, number int) (outbox.FFHead, error)
}

var (
	// ErrNoPRLink is a change without a signed link to its pull request.
	ErrNoPRLink = i18n.Errorf(tNoPRLink)
	// ErrPRClosed is a pull request that is not open.
	ErrPRClosed = i18n.Errorf(tPRClosed)
	// ErrNothingToFastForward is a local branch that has every commit of GitHub's.
	ErrNothingToFastForward = i18n.Errorf(tNothingToFF)
	// ErrHeadBranchDiffers is a pull request whose head branch is not the change's.
	ErrHeadBranchDiffers = i18n.Errorf(tHeadBranchDiffer)
	// ErrNotPublished is a change that has no pull request yet.
	ErrNotPublished = i18n.Errorf(tNotPublished)
)

// FastForward is the fast-forward's use cases.
type FastForward struct {
	deps
	git    FFGit
	remote FFRemote
	links  PRLinks
	lock   SendLock
	home   string
	// run is held by a RunFastForward under way, whose ctx ends with quit (Stop).
	run  sync.Mutex
	quit context.Context
	end  context.CancelFunc
}

// Stop stops a RunFastForward that has not begun to move the work tree and waits for one
// that has: before the store is closed and the process ends, so that the branch, the index
// and the files are not left apart. None runs after it.
func (f *FastForward) Stop() {
	f.end()
	f.run.Lock()
	defer f.run.Unlock()
}

// hold takes what one move of a branch needs, till release: no other under way, the send
// lock, and a ctx that ends with Stop, which waits for release. Nothing is taken with an
// error.
func (f *FastForward) hold(ctx context.Context) (_ context.Context, release func(), err error) {
	f.run.Lock()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(f.quit, cancel)
	undo := func() {
		stop()
		cancel()
		f.run.Unlock()
	}
	if err := f.quit.Err(); err != nil {
		undo()
		return nil, nil, err
	}
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		undo()
		return nil, nil, err
	}
	return ctx, func() {
		unlock()
		undo()
	}, nil
}

// NewFastForward makes the fast-forward's use cases. home: paths under it are shown as ~.
func NewFastForward(store Store, git Git, ffGit FFGit, clock Clock, remote FFRemote, links PRLinks, lock SendLock, home string) *FastForward {
	mustHave("NewFastForward", "the send lock", lock)
	quit, end := context.WithCancel(context.Background())
	return &FastForward{deps: newDeps(store, git, clock), git: ffGit, remote: remote, links: links, lock: lock, home: home, quit: quit, end: end}
}

// PrepareFastForward is the fast-forward's confirmation screen (design.md 5.7 の 1〜3), or
// a guide (Guide set) when it cannot be done. It refuses when the screen may not open: no
// signed PR link, the PR not open, nothing only on GitHub, an operation not finished.
func (f *FastForward) PrepareFastForward(ctx context.Context, by actor.Actor, changeRef string) (readmodel.FFPreview, error) {
	var out readmodel.FFPreview
	if err := actor.Check(by, actor.OpFastForward); err != nil {
		return out, err
	}
	id, err := f.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, err := f.loadFF(ctx, id)
	if err != nil {
		return out, err
	}
	link, err := f.links.LinkedPR(ctx, id)
	if err != nil {
		return out, err
	}
	head, err := f.remote.PRHead(ctx, link.Owner, link.Name, link.Number)
	if err != nil {
		return out, err
	}
	if !head.Open {
		return out, ErrPRClosed
	}
	if head.HeadBranch != c.HeadBranch {
		return out, ErrHeadBranchDiffers
	}
	if !review.ValidOID(head.HeadOID) {
		return out, i18n.Errorf(tHeadNotOID)
	}
	local, err := f.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return out, err
	}
	if has, err := f.git.HasCommit(ctx, head.HeadOID); err != nil {
		return out, err
	} else if has {
		if anc, err := f.git.IsAncestor(ctx, head.HeadOID, local); err != nil {
			return out, err
		} else if anc {
			return out, ErrNothingToFastForward
		}
	}
	url, allowed := fetchURL(ctx, f.git, m, link)
	wt, wtErr := f.git.BranchWorktree(ctx, c.HeadBranch)
	shownWT := wt
	if wtErr != nil {
		shownWT = outbox.FFWorktree{}
	}
	runs, err := f.git.FastForwardRuns(ctx, shownWT)
	if err != nil {
		return out, err
	}
	out = readmodel.FFPreview{
		ChangeID: string(c.ID), Repo: termsafe.VisibleText(link.Owner + "/" + link.Name), PRNumber: link.Number,
		Branch: termsafe.TextOf(c.HeadBranch), LocalOID: local, RemoteOID: head.HeadOID, URL: termsafe.VisibleText(url),
		CheckedOut: wt.CheckedOut, Commits: []readmodel.FFCommit{},
		Request: outbox.FFRequest{ChangeID: string(c.ID), Branch: c.HeadBranch, URL: url, Allowed: allowed,
			RemoteOID: head.HeadOID, LocalOID: local, Runs: runs, CheckedOut: wt.CheckedOut, Worktree: wt.Path},
	}
	if wt.CheckedOut && wtErr == nil {
		out.Worktree = termsafe.VisibleText(tildePath(wt.Path, f.home))
	}
	shownAt := string(out.Worktree) // the guides' words (GuideFor makes it safe again)
	out.Runs, out.MoreRuns = readmodel.FromFFRuns(runs, f.home)
	out.Commits, out.More = onlyOnGitHub(head, local)
	switch {
	case out.MoreRuns > 0:
		out.Guide = readmodel.GuideFor(outbox.FFSettings, shownAt, c.HeadBranch,
			tTooManySettings.F(i18n.Default(), readmodel.MaxPushRuns))
	case diverged(head, local):
		out.Guide = readmodel.GuideFor(outbox.FFDiverged, shownAt, c.HeadBranch, "")
	case len(out.Commits)+out.More > outbox.MaxFFCommits:
		out.Guide = readmodel.GuideFor(outbox.FFTooMany, shownAt, c.HeadBranch, "")
	}
	if out.Guide != nil {
		return out, nil
	}
	if all, _ := outbox.FFStopped(runs); all != "" {
		out.Guide = readmodel.GuideFor(outbox.FFSettings, shownAt, c.HeadBranch, all)
		return out, nil
	}
	if wtErr != nil {
		out.Guide = guideOf(wtErr, shownAt, c.HeadBranch)
		return out, nil
	}
	if err := f.git.WorktreeState(ctx, wt, runs); err != nil {
		var s *outbox.FFStop
		if !errors.As(err, &s) {
			return out, err
		}
		out.Guide = guideOf(err, shownAt, c.HeadBranch)
	}
	return out, nil
}

// loadFF reads a published change and the repository, refusing one with an operation of
// the outbox not finished.
func (f *FastForward) loadFF(ctx context.Context, id review.ChangeID) (review.Change, review.RepoMeta, error) {
	var c review.Change
	var m review.RepoMeta
	err := f.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if err := c.CheckOp(actor.OpFastForward); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		if s.blocking || s.unfinished() {
			return unfinishedFF(s)
		}
		return nil
	})
	if err != nil {
		return c, m, err
	}
	switch c.State {
	case review.StatePublished:
	case review.StateClosed:
		return c, m, review.ErrChangeClosed
	default:
		return c, m, ErrNotPublished
	}
	return c, m, nil
}

// fetchURL is where to fetch from (design.md 5.7 の 2): the repository of the PR's signed
// link on github.com, over ssh when the push remote's URL is ssh, else https; and the two
// URLs git's rewriting rules may leave it as.
func fetchURL(ctx context.Context, git interface {
	PushURL(ctx context.Context, remote, owner, name string) (string, error)
}, m review.RepoMeta, link PRLink) (string, []string) {
	https := "https://github.com/" + link.Owner + "/" + link.Name + ".git"
	ssh := "git@github.com:" + link.Owner + "/" + link.Name + ".git"
	url := https
	if m.Remote != "" && m.Owner != "" && m.Name != "" {
		if u, err := git.PushURL(ctx, m.Remote, m.Owner, m.Name); err == nil &&
			(strings.HasPrefix(u, "git@") || strings.HasPrefix(strings.ToLower(u), "ssh://")) {
			url = ssh
		}
	}
	return url, []string{https, ssh}
}

// onlyOnGitHub are the PR's commits after the local head (all of the listed ones when the
// local head is not among them), newest first, and how many more there are than listed.
func onlyOnGitHub(head outbox.FFHead, local string) ([]readmodel.FFCommit, int) {
	start := 0
	for i, c := range head.Commits {
		if c.OID == local {
			start = i + 1
		}
	}
	listed := head.Commits[start:]
	out := make([]readmodel.FFCommit, 0, len(listed))
	for i := len(listed) - 1; i >= 0; i-- {
		c := listed[i]
		out = append(out, readmodel.FFCommit{OID: c.OID, Headline: termsafe.TextOf(c.Headline), Author: termsafe.VisibleText(c.Author)})
	}
	more := 0
	if start == 0 && head.Total > len(head.Commits) {
		more = head.Total - len(head.Commits)
	}
	return out, more
}

// diverged: the local head is not among the PR's commits, all of which are listed (it has
// commits GitHub's branch has not). With more than are listed, the fetch tells.
func diverged(head outbox.FFHead, local string) bool {
	if head.Total > len(head.Commits) {
		return false
	}
	for _, c := range head.Commits {
		if c.OID == local {
			return false
		}
	}
	return true
}

func guideOf(err error, worktree, branch string) *readmodel.FFGuide {
	var s *outbox.FFStop
	if errors.As(err, &s) {
		return readmodel.GuideFor(s.Reason, worktree, branch, s.Detail)
	}
	return readmodel.GuideFor(outbox.FFFailed, worktree, branch, err.Error())
}

func tildePath(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + p[len(home):]
	}
	return p
}

// RunFastForward runs the fast-forward the user approved on screen p (design.md 5.7 の 4〜6),
// with the values p holds only. A stop leaves the branch and the work tree as they were and
// is a result with a guide; the settings changed is a result with the FFRunsChanged guide
// (the screen opens again). Done, the change's head is read again (Refresh).
func (f *FastForward) RunFastForward(ctx context.Context, by actor.Actor, p readmodel.FFPreview) (readmodel.FFResult, error) {
	var res readmodel.FFResult
	if err := actor.Check(by, actor.OpFastForward); err != nil {
		return res, err
	}
	if p.Guide != nil || p.MoreRuns > 0 || p.Request.ChangeID == "" || p.Request.ChangeID != p.ChangeID {
		return res, i18n.Errorf(tNotFFScreen)
	}
	ctx, release, err := f.hold(ctx)
	if err != nil {
		return res, err
	}
	defer release()
	id, err := storedChange(p.ChangeID)
	if err != nil {
		return res, err
	}
	if _, _, err := f.loadFF(ctx, id); err != nil {
		return res, err
	}
	if err := f.git.CleanFastForward(ctx); err != nil {
		res.Warnings = append(res.Warnings, termsafe.TextOf(tFFCleanFailed.F(i18n.Default(), readmodel.MessageText(i18n.Default(), err))))
	}
	if err := f.git.FastForward(ctx, p.Request); err != nil {
		var s *outbox.FFStop
		if !errors.As(err, &s) {
			return res, err
		}
		res.Guide = readmodel.GuideFor(s.Reason, string(p.Worktree), string(p.Branch), s.Detail)
		return res, nil
	}
	res.Done = true
	if _, err := f.refreshStored(ctx, by, p.ChangeID); err != nil {
		res.Warnings = append(res.Warnings, termsafe.TextOf(tFFRefreshFailed.F(i18n.Default(), readmodel.MessageText(i18n.Default(), err))))
	}
	return res, nil
}
