package app

import (
	"context"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A fix (@f, openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 5 章, design.md 7.4): asking for
// one makes the worktree <top>/.worktrees/yugao-fix-<owner>-<name>-<PR> on yugao/fix-<PR>
// at the pull request's head (Request); the agent finishes it with the commit, which yugao
// checks from the common directory's objects before recording it (Finish); the user
// accepts it (AcceptFix: a mark only) and the confirmation to respond pushes it with the
// replies (fixToPush); thrown away (DiscardFix), the worktree yugao made and its branch go.

// FixGit is git for the fixes' worktrees (gitrepo.Repo's).
type FixGit interface {
	// FixTop is the main work tree the worktrees are made under (review.ErrFixBare for a
	// bare repository).
	FixTop() (string, error)
	// FixIgnored reports whether .worktrees/ is ignored there.
	FixIgnored(ctx context.Context) bool
	// AddFixWorktree makes the worktree path on branch at oid, or uses again the one yugao
	// made there when known (the store records it); again: asked again, the branch may be
	// at another commit. branchMade: the branch was not there and was made now.
	AddFixWorktree(ctx context.Context, path, branch, oid string, known, again bool) (branchMade bool, err error)
	// RemoveFixWorktree removes the worktree yugao made at path and, unless keepBranch,
	// the branch; madeAt (when not ""): only while the branch is still at the commit it was
	// made at.
	RemoveFixWorktree(ctx context.Context, path, branch string, keepBranch bool, madeAt string) error
	// FixDirty reports whether the worktree has changes not committed.
	FixDirty(ctx context.Context, path string) (bool, error)
	// FixState checks commit, where branch is, over head (design-agent.md 5.2).
	FixState(ctx context.Context, head, commit, branch string) (review.FixInfo, error)
}

var (
	tFixNoGit     = i18n.New("この入り口では @f の worktree を扱えません", "a fix's worktree cannot be handled here")
	errFixNoGit   = i18n.Errorf(tFixNoGit)
	tFixRefused   = i18n.New("yugao が修正のコミットを確かめられませんでした: %s", "yugao could not check the fix's commit: %s")
	tFixNoteAfter = i18n.New("%s\n\nagent の申告: %s", "%s\n\nthe agent's word: %s")

	// The marks (⚠) of a fix's files, put among the confirmation's warnings
	// (design-agent.md 5.4): they stop nothing.
	tFixWarnGitHub        = i18n.New("⚠ @f の修正が .github/ の下を変えます: %s", "⚠ the fix (@f) changes a file under .github/: %s")
	tFixWarnGitmodules    = i18n.New("⚠ @f の修正が .gitmodules を変えます: %s", "⚠ the fix (@f) changes .gitmodules: %s")
	tFixWarnGitattributes = i18n.New("⚠ @f の修正が .gitattributes を変えます: %s", "⚠ the fix (@f) changes .gitattributes: %s")
	tFixWarnGitignore     = i18n.New("⚠ @f の修正が .gitignore を変えます: %s", "⚠ the fix (@f) changes .gitignore: %s")
	tFixWarnSymlink       = i18n.New("⚠ @f の修正がシンボリックリンクを足すか変えます: %s", "⚠ the fix (@f) adds or changes a symbolic link: %s")
	tFixWarnExec          = i18n.New("⚠ @f の修正が実行の印を変えます: %s", "⚠ the fix (@f) changes the executable bit: %s")
	tFixWarnBinary        = i18n.New("⚠ @f の修正が 2 進のファイルを変えます: %s", "⚠ the fix (@f) changes a binary file: %s")
	tFixWarnLarge         = i18n.New("⚠ @f の修正が 1 MiB を超えるファイルを変えます: %s", "⚠ the fix (@f) changes a file over 1 MiB: %s")
	tFixWarnSubmodule     = i18n.New("⚠ @f の修正がサブモジュールを変えます: %s", "⚠ the fix (@f) changes a submodule: %s")
	tFixWarnDirty         = i18n.New("⚠ @f の worktree に書きかけがあります (コミットしたものだけを push します)",
		"⚠ the fix's worktree has changes not committed (only what is committed is pushed)")
	tFixWarnUnchecked = i18n.New("⚠ @f の worktree の書きかけを確かめられません: %s",
		"⚠ the fix's worktree could not be looked at for changes not committed: %s")
)

// fixWarnings are the warnings of fix f the confirmation to respond shows first.
func fixWarnings(f *fixPush) []string {
	var out []string
	l := i18n.Default()
	for _, w := range f.info.Warns {
		var t i18n.Text
		switch w.Why {
		case review.FixWhyGitHub:
			t = tFixWarnGitHub
		case review.FixWhyGitmodules:
			t = tFixWarnGitmodules
		case review.FixWhyGitattributes:
			t = tFixWarnGitattributes
		case review.FixWhyGitignore:
			t = tFixWarnGitignore
		case review.FixWhySymlink:
			t = tFixWarnSymlink
		case review.FixWhyExec:
			t = tFixWarnExec
		case review.FixWhyBinary:
			t = tFixWarnBinary
		case review.FixWhyLarge:
			t = tFixWarnLarge
		default:
			t = tFixWarnSubmodule
		}
		out = append(out, termsafe.String(t.F(l, termsafe.Visible(w.Path))))
	}
	if f.dirty {
		out = append(out, tFixWarnDirty.In(l))
	}
	if f.dirtyErr != nil {
		out = append(out, termsafe.String(tFixWarnUnchecked.F(l, i18n.Message(l, f.dirtyErr))))
	}
	return out
}

// WithFixTrees lets the user ask for fixes (@f) and the agents finish them, with g.
func (r *Review) WithFixTrees(g FixGit) *Review {
	r.fix = g
	return r
}

// WithFixTrees lets the confirmation to respond push an accepted fix, read with g.
func (p *Publish) WithFixTrees(g FixGit) *Publish {
	p.fix = g
	return p
}

// fixPlace is the worktree of change c's fix: its path (made of the signed repository and
// the pull request's number only) and its branch.
func fixPlace(g interface{ FixTop() (string, error) }, c review.Change, m review.RepoMeta) (path, branch string, err error) {
	top, err := g.FixTop()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(top, ".worktrees", review.FixDirName(m.Owner, m.Name, c.PRNumber)), review.FixBranch(c.PRNumber), nil
}

// checkFixChange refuses a fix of a pull request from a fork (design-agent.md 5.1 の 1).
func checkFixChange(c review.Change, m review.RepoMeta) error {
	if c.HeadRepo != "" && !strings.EqualFold(c.HeadRepo, m.Repo()) {
		return review.ErrFixFork
	}
	if m.Owner == "" || m.Name == "" {
		return review.ErrFixFork
	}
	return nil
}

// makeFixWorktree makes (or uses again) the worktree of a fix asked on change id, before
// the request is written (design-agent.md 3 章: not made, not asked). It gives the path and
// what was made now (to be removed should the request not be written), and the head it
// was made at.
func (r *Review) makeFixWorktree(ctx context.Context, by actor.Actor, id review.ChangeID, ths []review.ThreadID,
	note string) (path string, made fixMade, head string, err error) {
	if r.fix == nil {
		return "", fixMade{}, "", errFixNoGit
	}
	var c review.Change
	var m review.RepoMeta
	var have []review.Request
	err = r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		// The request's own checks first: no worktree for one that would be refused.
		if _, err := review.NewRequest("req_check", c, by, review.RequestFix, ths, note, r.now()); err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if have, err = tx.Requests(id); err != nil {
			return err
		}
		if err := review.CheckOpenRequests(have, review.RequestFix); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	})
	if err != nil {
		return "", fixMade{}, "", err
	}
	if c.PRNumber <= 0 {
		return "", fixMade{}, "", ErrChanged // (its worktree is named by the pull request)
	}
	if err := checkFixChange(c, m); err != nil {
		return "", fixMade{}, "", err
	}
	path, branch, err := fixPlace(r.fix, c, m)
	if err != nil {
		return "", fixMade{}, "", err
	}
	known, again := false, false
	for _, q := range have {
		if q.Kind == review.RequestFix && q.Worktree != "" {
			// (One with no worktree, asked before the pull request, made no branch: a branch of
			// the fix's name at another commit is then not yugao's to use. Nor does one whose worktree was
			// thrown away, its branch with it.)
			again = true
			known = known || q.Worktree == path
		}
	}
	if !review.ValidOID(c.HeadOID) {
		return "", fixMade{}, "", review.ErrFixNoHead(c.HeadOID)
	}
	branchMade, err := r.fix.AddFixWorktree(ctx, path, branch, c.HeadOID, known, again)
	if err != nil {
		return "", fixMade{}, "", err
	}
	return path, fixMade{tree: !known, branch: !known && branchMade}, c.HeadOID, nil
}

// fixMade is what makeFixWorktree made now: the worktree, and its branch. A branch there
// before (one the user made, or one of a fix asked before) is never removed with it.
type fixMade struct{ tree, branch bool }

// FixNotIgnored reports whether the fixes' folder .worktrees/ is not ignored by the
// repository (the screen to ask says to add it: git add -A would take the worktree in).
func (r *Review) FixNotIgnored(ctx context.Context) bool {
	return r.fix != nil && !r.fix.FixIgnored(ctx)
}

// checkFinishFix checks the commit an agent finishes fix request req with
// (design-agent.md 5.2): "" when it checks out, else why (the request then fails).
func (r *Review) checkFinishFix(ctx context.Context, req review.Request, commit string) (string, error) {
	if r.fix == nil {
		return "", errFixNoGit
	}
	if !review.ValidOID(commit) {
		return "", inputErr("commit", review.ErrFixNotDescendant)
	}
	var c review.Change
	var m review.RepoMeta
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(req.ChangeID); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	}); err != nil {
		return "", err
	}
	path, branch, err := fixPlace(r.fix, c, m)
	if err != nil {
		return i18n.Message(i18n.Default(), err), nil
	}
	if req.Worktree != path {
		return i18n.Message(i18n.Default(), review.ErrFixNoWorktree), nil
	}
	if _, err := r.fix.FixState(ctx, req.HeadOID, commit, branch); err != nil {
		return i18n.Message(i18n.Default(), err), nil
	}
	return "", nil
}

// fixFailNote is the note of a fix yugao could not check: why, then the agent's own word,
// within the result's limit.
func fixFailNote(why, note string) string {
	s := tFixRefused.F(i18n.Default(), why)
	if note != "" {
		s = tFixNoteAfter.F(i18n.Default(), s, note)
	}
	for len(s) > review.MaxRequestResultBytes {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// fixOf is change id's fix request reqID with its change and repository: ErrFixNotFix
// when it is not a fix.
func (r *Review) fixOf(ctx context.Context, reqID string) (review.Request, review.Change, review.RepoMeta, error) {
	var req review.Request
	var c review.Change
	var m review.RepoMeta
	if !review.ValidID(review.PrefixRequest, reqID) {
		return req, c, m, inputErr("request", review.ErrNoRequest)
	}
	err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if req, err = requestOf(tx, reqID); err != nil {
			return err
		}
		if req.Kind != review.RequestFix {
			return inputErr("request", review.ErrFixNotFix)
		}
		if c, err = tx.Change(req.ChangeID); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	})
	return req, c, m, err
}

// AcceptFix marks the commit of fix request reqID accepted (the user's a, design-agent.md
// 4 章): it is pushed only from the confirmation to respond. The commit is checked again
// (5.2); dirty says the worktree has changes not committed (only the commit is used).
func (r *Review) AcceptFix(ctx context.Context, by actor.Actor, reqID string) (dirty bool, err error) {
	if err := actor.Check(by, actor.OpAcceptProposal); err != nil {
		return false, err
	}
	if r.fix == nil {
		return false, errFixNoGit
	}
	req, c, m, err := r.fixOf(ctx, reqID)
	if err != nil {
		return false, err
	}
	if req.State != review.RequestDone || req.ResultOID == "" {
		return false, review.ErrFixNotAcceptable
	}
	path, branch, err := fixPlace(r.fix, c, m)
	if err != nil {
		return false, err
	}
	if req.Worktree != path {
		return false, review.ErrFixNoWorktree
	}
	if _, err := r.fix.FixState(ctx, req.HeadOID, req.ResultOID, branch); err != nil {
		return false, err
	}
	if dirty, err = r.fix.FixDirty(ctx, path); err != nil {
		return false, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		ok, err := tx.AcceptFix(req.ID, req.ResultOID, r.now())
		if err != nil {
			return err
		}
		if !ok {
			return review.ErrFixNotAcceptable
		}
		return nil
	})
	return dirty, err
}

// DiscardFix throws away the worktree of fix request reqID's change (the user's x): the
// worktree yugao made and its branch go, and no fix of the change stays accepted.
func (r *Review) DiscardFix(ctx context.Context, by actor.Actor, reqID string) error {
	if err := actor.Check(by, actor.OpDiscardProposal); err != nil {
		return err
	}
	if r.fix == nil {
		return errFixNoGit
	}
	req, c, m, err := r.fixOf(ctx, reqID)
	if err != nil {
		return err
	}
	// The worktree is the change's, shared by the fixes asked again: none may be open (the
	// agent works there; canceled first, the worktree stays).
	if err := r.store.View(ctx, func(tx ReadTx) error {
		rs, err := tx.Requests(c.ID)
		for _, x := range rs {
			if x.Kind == review.RequestFix && (x.State == review.RequestQueued || x.State == review.RequestTaken) {
				return review.ErrFixStillOpen
			}
		}
		return err
	}); err != nil {
		return err
	}
	path, branch, err := fixPlace(r.fix, c, m)
	if err != nil {
		return err
	}
	// Only the place made of the signed repository, and only when the store says yugao
	// made it there: never a path read from the store.
	if req.Worktree != path {
		return review.ErrFixNoWorktree
	}
	if err := r.fix.RemoveFixWorktree(ctx, path, branch, false, ""); err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error { return tx.DropFixWorktree(c.ID, path, r.now()) })
}

// fixPush is the accepted fix the confirmation to respond pushes.
type fixPush struct {
	req   review.Request
	info  review.FixInfo
	path  string
	dirty bool
	// settings: the worktree's settings keep git from running there (shown, not pushed
	// otherwise).
	dirtyErr error
}

// fixToPush is change c's accepted fix (nil when none), checked again from the objects
// (design-agent.md 5.3): its worktree is the one yugao made for c, its commit is where the
// branch is and comes after the head it was asked on, within the limits.
func fixToPush(ctx context.Context, g FixGit, store ReadStore, c review.Change, m review.RepoMeta) (*fixPush, error) {
	if g == nil || c.PRNumber <= 0 {
		return nil, nil
	}
	var rs []review.Request
	if err := store.View(ctx, func(tx ReadTx) error {
		var err error
		rs, err = tx.Requests(c.ID)
		return err
	}); err != nil {
		return nil, err
	}
	return fixToPushOf(ctx, g, rs, c, m)
}

// fixToPushTx is fixToPush with the requests read in tx.
func fixToPushTx(ctx context.Context, g FixGit, tx ReadTx, c review.Change, m review.RepoMeta) (*fixPush, error) {
	if g == nil || c.PRNumber <= 0 {
		return nil, nil
	}
	rs, err := tx.Requests(c.ID)
	if err != nil {
		return nil, err
	}
	return fixToPushOf(ctx, g, rs, c, m)
}

// acceptedFixOf is the fix of requests rs accepted and not pushed yet (nil: none). The
// latest fix only: one asked again since (e) puts the earlier aside.
func acceptedFixOf(rs []review.Request) *review.Request {
	for i := len(rs) - 1; i >= 0; i-- {
		if r := &rs[i]; r.Kind == review.RequestFix {
			if r.AcceptedOID == "" || r.State != review.RequestDone || r.PushedOID != "" {
				return nil
			}
			return r
		}
	}
	return nil
}

// fixToPushOf is fixToPush among change c's requests rs.
func fixToPushOf(ctx context.Context, g FixGit, rs []review.Request, c review.Change, m review.RepoMeta) (*fixPush, error) {
	req := acceptedFixOf(rs)
	if req == nil {
		// None accepted, or pushed already: nothing to push (nor to check again).
		return nil, nil
	}
	if err := checkFixChange(c, m); err != nil {
		return nil, err
	}
	path, branch, err := fixPlace(g, c, m)
	if err != nil {
		return nil, err
	}
	if req.Worktree != path {
		return nil, review.ErrFixNoWorktree
	}
	info, err := g.FixState(ctx, req.HeadOID, req.AcceptedOID, branch)
	if err != nil {
		return nil, err
	}
	f := &fixPush{req: *req, info: info, path: path}
	f.dirty, f.dirtyErr = g.FixDirty(ctx, path)
	return f, nil
}

// fixWasPushed reports whether change c's fix request id was pushed with commit oid.
func fixWasPushed(ctx context.Context, store ReadStore, c review.Change, id, oid string) (bool, error) {
	if id == "" || oid == "" {
		return false, nil
	}
	var done bool
	err := store.View(ctx, func(tx ReadTx) error {
		rs, err := tx.Requests(c.ID)
		for _, r := range rs {
			if r.ID == id && r.PushedOID == oid {
				done = true
			}
		}
		return err
	})
	return done, err
}

// fixPushed reports whether GitHub's head gh has fix oid already (pushed, and maybe more
// after it): the fix is then not pushed again.
func fixPushed(ctx context.Context, g Git, oid, gh string) (bool, error) {
	if gh == oid {
		return true, nil
	}
	has, err := g.HasCommit(ctx, gh)
	if err != nil || !has {
		return false, err
	}
	return g.IsAncestor(ctx, oid, gh)
}

// FixDiff is the diff of change changeRef's accepted fix (its commits over the head it was
// asked on), read from git's objects for the confirmation to respond (d).
func (p *Publish) FixDiff(ctx context.Context, changeRef string) (readmodel.Diff, error) {
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Diff{}, err
	}
	var c review.Change
	var m review.RepoMeta
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		m, _, err = tx.RepoMeta()
		return err
	}); err != nil {
		return readmodel.Diff{}, err
	}
	fx, err := fixToPush(ctx, p.fix, p.store, c, m)
	if err != nil {
		return readmodel.Diff{}, err
	}
	if fx == nil {
		return readmodel.Diff{}, review.ErrFixNotAcceptable
	}
	files, err := p.git.Diff(ctx, fx.req.HeadOID, fx.info.OID)
	if err != nil {
		return readmodel.Diff{}, err
	}
	return readmodel.Diff{BaseOID: fx.req.HeadOID, HeadOID: fx.info.OID, Files: readmodel.FromDiff(files)}, nil
}
