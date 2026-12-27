package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// The fast-forward (design.md 5.7, ADR 0110): GitHub's branch has commits the local one
// has not, and the user approved taking them in. With Docker Sandboxes the agent can
// write the whole repository (.git/config, .git/hooks, .gitattributes,
// .git/worktrees/*/gitdir, the work tree) while yugao runs on the host, so:
//
//   - The fetch runs only in a bare repository of yugao's own, in a temporary folder
//     outside the repository, which borrows the local objects (alternates). No setting
//     of the repository's is read there; the ones of one value the screen showed are
//     given with -c.
//   - The commits reach the local repository as a pack (index-pack), and refs are
//     written naming the oid the screen showed. git fetch never runs on the local
//     repository (its url.*.insteadOf would apply even to a local path).
//   - No hook runs in any step (core.hooksPath is an empty folder of yugao's), and the
//     settings that name commands are turned off with -c.
//   - The work tree moves only when it is clean, nothing is under way, no path the
//     commits add is already there, and no filter, lfs or hook setting is in the
//     repository. Its place is checked (the .git file and gitdir pointing at each other,
//     the owner, no links) and given to git with --work-tree.
//   - The gits that look at the work tree, move it and write refs read the settings that
//     were checked, not the repository's files again: they run on a git directory of
//     yugao's own (shadow.go, ADR 0118).

const (
	ffFetchTimeout = 120 * time.Second
	ffPackTimeout  = 120 * time.Second
	ffLocalTimeout = 30 * time.Second
	// ffMoveTimeout bounds git writing the files (a filter of the user's, git-lfs, may
	// fetch them). It is at most what is left of the caller's time, and the move does not
	// begin with less than ffLocalTimeout left: the cleanup's step (internal/app's
	// baseMoveLimit, within review.CleanupLease) ends in time, putting the files back
	// included.
	ffMoveTimeout = 75 * time.Second
	// maxFFPack is the most bytes of the pack moved to the local repository.
	maxFFPack = 1 << 30
	// maxPointer is the most bytes read of a .git file, gitdir or commondir.
	maxPointer = 4 << 10
	// staleFFTemp is how old a temporary folder of a fast-forward must be to be removed
	// when yugao opens one (another yugao may be using a newer one).
	staleFFTemp  = time.Hour
	ffTempPrefix = "yugao-ff-"
	// IncomingRefs is where a fast-forward keeps the commits it took in until the branch
	// is moved: refs/yugao/incoming/<change id>.
	IncomingRefs = "refs/yugao/incoming/"
)

// ffConfig matches the settings the confirmation screen shows (lowercase): those of the
// connection, the filters and lfs (commands run when files are written), the hooks set in
// the configuration, and the sparse checkout.
const ffConfig = `^(core\.(sshcommand|askpass|sparsecheckout|sparsecheckoutcone)|credential\..*|url\..*\.insteadof|http\..*|ssh\..*|protocol\..*|filter\..*|lfs\..*|hook\..*)$`

// ffFixed are given to every git a fast-forward runs (after core.hooksPath): what would
// run a command of the repository's, or reach out, is turned off.
var ffFixed = []string{
	"-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "submodule.recurse=false",
	"-c", "fetch.recurseSubmodules=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0",
	"-c", "merge.verifySignatures=false", "-c", "core.protectHFS=true", "-c", "core.protectNTFS=true",
	"-c", "core.symlinks=true", "-c", "core.quotepath=off", "-c", "color.ui=false", "-c", "log.showSignature=false",
	"-c", "transfer.fsckObjects=true", "-c", "core.untrackedCache=false", "-c", "core.splitIndex=false",
}

// inProgress are the files in a work tree's git directory that say an operation is under
// way.
var inProgress = []string{"MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG"}

var changeIDRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func stop(reason outbox.FFReason, detail string) error {
	return &outbox.FFStop{Reason: reason, Detail: clipMsg(detail)}
}

// BranchWorktree is where branch is checked out (`git worktree list --porcelain`), with
// that place checked (design.md 5.7 の 5 の a). A branch checked out in a place that does
// not check out is CheckedOut with an *outbox.FFStop (FFUnsafeWorktree).
func (r *Repo) BranchWorktree(ctx context.Context, branch string) (outbox.FFWorktree, error) {
	if !validRef(branch) {
		return outbox.FFWorktree{}, fmt.Errorf("%w: the branch", ErrInvalid)
	}
	// A branch being rebased or bisected has a detached HEAD: git lists no branch for it,
	// and moving the ref under it would break the rebase (git's is_worktree_being_rebased).
	if what := r.branchUnderWay(branch); what != "" {
		return outbox.FFWorktree{}, stop(outbox.FFInProgress, what)
	}
	// git reads these files of every linked work tree: one that is not a plain file (a FIFO)
	// would keep it waiting until its timeout.
	if what := r.oddWorktreeFile(); what != "" {
		return outbox.FFWorktree{}, stop(outbox.FFUnsafeWorktree, what+" is not a plain file")
	}
	// -z (git 2.36): a path with a line break in it (a gitdir an agent wrote) cannot pass
	// for another work tree's lines. An older git (which refuses the option) reads lines.
	// Asked of the common directory, not from the directory yugao started in: that one may be
	// the worktree a merge's cleanup has just removed (#258).
	sep, field := "\x00\x00", "\x00"
	out, err := r.git(ctx, "worktree", "list", "--porcelain", "-z")
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 129 {
		out, err = r.git(ctx, "worktree", "list", "--porcelain")
		sep, field = "\n\n", "\n"
	}
	if err != nil {
		return outbox.FFWorktree{}, err
	}
	var paths []string
	for _, block := range strings.Split(out, sep) {
		var path, ref string
		for _, line := range strings.Split(block, field) {
			if p, ok := strings.CutPrefix(line, "worktree "); ok {
				path = p
			} else if b, ok := strings.CutPrefix(line, "branch "); ok {
				ref = b
			}
		}
		if ref == "refs/heads/"+branch {
			paths = append(paths, path)
		}
	}
	switch len(paths) {
	case 0:
		return outbox.FFWorktree{}, nil
	case 1:
	default:
		return outbox.FFWorktree{CheckedOut: true}, stop(outbox.FFUnsafeWorktree, "checked out in more than one work tree")
	}
	wt, err := r.checkWorktree(paths[0])
	wt.CheckedOut = true
	return wt, err
}

// oddWorktreeFile is the first of <common>/worktrees/*/{gitdir,commondir,HEAD,locked} that
// is there and is not a plain file, or "".
func (r *Repo) oddWorktreeFile() string {
	es, err := os.ReadDir(filepath.Join(r.common, "worktrees"))
	if err != nil {
		return ""
	}
	for _, e := range es {
		for _, name := range []string{"gitdir", "commondir", "HEAD", "locked"} {
			p := filepath.Join(r.common, "worktrees", e.Name(), name)
			if fi, err := os.Lstat(p); err == nil && !fi.Mode().IsRegular() {
				return filepath.Join("worktrees", e.Name(), name)
			}
		}
	}
	return ""
}

// branchUnderWay is what is under way on branch in any work tree's git directory (the
// common directory and <common>/worktrees/*): "rebase" when rebase-merge/head-name or
// rebase-apply/head-name names it, "bisect" when BISECT_START does; else "".
func (r *Repo) branchUnderWay(branch string) string {
	dirs := []string{r.common}
	if es, err := os.ReadDir(filepath.Join(r.common, "worktrees")); err == nil {
		for _, e := range es {
			dirs = append(dirs, filepath.Join(r.common, "worktrees", e.Name()))
		}
	}
	for _, g := range dirs {
		for _, f := range []string{"rebase-merge/head-name", "rebase-apply/head-name"} {
			if s, err := readPointer(filepath.Join(g, f)); err == nil && strings.TrimSpace(s) == "refs/heads/"+branch {
				return "rebase"
			}
		}
		if s, err := readPointer(filepath.Join(g, "BISECT_START")); err == nil {
			if s = strings.TrimSpace(s); s == branch || s == "refs/heads/"+branch {
				return "bisect"
			}
		}
	}
	return ""
}

// checkWorktree checks the place of a work tree W that git listed (the .git/worktrees/*
// files it read can be written by an agent): W absolute, without links, the user's; its
// .git the common directory itself (the main work tree), or a file naming G in
// <common>/worktrees whose gitdir names W's .git back and whose commondir is the common
// directory; G and the common directory's objects and refs plain folders of the user's.
func (r *Repo) checkWorktree(w string) (outbox.FFWorktree, error) {
	bad := func(why string) (outbox.FFWorktree, error) {
		return outbox.FFWorktree{Path: w}, stop(outbox.FFUnsafeWorktree, why)
	}
	if w == "" || !filepath.IsAbs(w) || filepath.Clean(w) != w {
		return bad("the work tree's path is not absolute")
	}
	if real, err := filepath.EvalSymlinks(w); err != nil || real != w {
		return bad("the work tree's path has a symbolic link")
	}
	if !plainDir(w) {
		return bad("the work tree is not a folder of the user's")
	}
	if err := r.checkStore(); err != nil {
		return bad(err.Error())
	}
	dotgit := filepath.Join(w, ".git")
	fi, err := os.Lstat(dotgit)
	if err != nil {
		return bad("the work tree has no .git")
	}
	if fi.IsDir() {
		if real, err := filepath.EvalSymlinks(dotgit); err != nil || real != r.common {
			return bad("the work tree's .git is not the repository's")
		}
		return outbox.FFWorktree{Path: w, GitDir: r.common, Main: true}, nil
	}
	if !fi.Mode().IsRegular() || !safefile.OwnedByMe(fi) {
		return bad("the work tree's .git is not a file of the user's")
	}
	s, err := readPointer(dotgit)
	if err != nil {
		return bad("the work tree's .git cannot be read")
	}
	g, ok := strings.CutPrefix(s, "gitdir: ")
	if !ok {
		return bad("the work tree's .git names no git directory")
	}
	if !filepath.IsAbs(g) {
		g = filepath.Join(w, g)
	}
	g = filepath.Clean(g)
	if filepath.Dir(g) != filepath.Join(r.common, "worktrees") {
		return bad("the work tree's git directory is not in the repository's worktrees")
	}
	if real, err := filepath.EvalSymlinks(g); err != nil || real != g || !plainDir(g) {
		return bad("the work tree's git directory is not a folder of the user's")
	}
	back, err := readPointer(filepath.Join(g, "gitdir"))
	if err != nil || filepath.Clean(back) != dotgit {
		return bad("the git directory's gitdir does not name the work tree")
	}
	common, err := readPointer(filepath.Join(g, "commondir"))
	if err != nil {
		return bad("the git directory has no commondir")
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(g, common)
	}
	if real, err := filepath.EvalSymlinks(common); err != nil || real != r.common {
		return bad("the git directory's commondir is not the repository's")
	}
	return outbox.FFWorktree{Path: w, GitDir: g}, nil
}

// checkStore: the common directory's objects and refs are plain folders of the user's
// (index-pack and update-ref write there).
func (r *Repo) checkStore() error {
	for _, d := range []string{"", "objects", "objects/pack", "refs", "refs/heads"} {
		if !plainDir(filepath.Join(r.common, d)) {
			return fmt.Errorf("the repository's %s is not a plain folder of the user's", "./"+d)
		}
	}
	return nil
}

// plainDir: p is a folder (not a link to one) of the user's.
func plainDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 && safefile.OwnedByMe(fi)
}

// readPointer reads a small file of one line (a .git file, gitdir, commondir) without
// following a link or waiting on a FIFO.
func readPointer(p string) (string, error) {
	notSmall := errors.New("not a small plain file")
	b, _, err := safefile.Read(p, safefile.Policy{
		Max: maxPointer,
		Errors: safefile.Errors{
			Link: notSmall, NotRegular: notSmall, Swapped: notSmall, TooLarge: notSmall,
		},
	})
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(string(b), "\r\n")
	if strings.ContainsAny(s, "\x00\n\r") {
		return "", errors.New("not one line")
	}
	return s, nil
}

// FastForwardRuns are the settings of git's configuration the fast-forward shows and
// compares (design.md 5.7 の 3), with where they are set: read for the work tree wt
// (its config.worktree included) when the branch is checked out in a place that checked
// out, else for the common directory. A checked-out work tree's info/sparse-checkout is
// among them (its SHA-256).
func (r *Repo) FastForwardRuns(ctx context.Context, wt outbox.FFWorktree) ([]outbox.PushRun, error) {
	top, err := TopLevel(ctx, r.env, r.dir)
	if err != nil {
		return nil, err
	}
	gitDir := r.common
	repoDirs := append([]string{top, r.common}, r.linkedTrees()...)
	if wt.CheckedOut && wt.GitDir != "" {
		gitDir = wt.GitDir
		repoDirs = append(repoDirs, wt.Path)
	}
	runs := []outbox.PushRun{}
	out, err := run(ctx, r.env, r.common, maxOutput, "--git-dir="+gitDir, "config", "--show-scope", "--show-origin", "-z", "--get-regexp", ffConfig)
	var ge *Error
	switch {
	case errors.As(err, &ge) && ge.Exit == 1: // no setting matched
	case err != nil:
		return nil, err
	default:
		cfg, err := parseConfigZ(string(out), top, repoDirs)
		if err != nil {
			return nil, err
		}
		runs = append(runs, cfg...)
	}
	if wt.CheckedOut && wt.GitDir != "" {
		p := filepath.Join(wt.GitDir, "info", "sparse-checkout")
		if _, err := os.Lstat(p); err == nil {
			sum, n, err := hashFile(p)
			if err != nil {
				return nil, i18n.Errorf(tFileUnreadable, p, err)
			}
			runs = append(runs, outbox.PushRun{Kind: outbox.RunFile, Name: short(p, top),
				Value: fmt.Sprintf("sha256:%s, %d バイト", sum, n), InRepo: true})
		}
	}
	return runs, nil
}

// WorktreeState is nil when the checked-out work tree wt may be moved: no filter, lfs or
// hook setting in the repository among runs, nothing under way, and no change not
// committed. Otherwise an *outbox.FFStop (FFSettings, FFInProgress, FFDirty).
func (r *Repo) WorktreeState(ctx context.Context, wt outbox.FFWorktree, runs []outbox.PushRun) error {
	if !wt.CheckedOut {
		return nil
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return err
	}
	defer done()
	_, _, err = f.worktreeState(ctx, wt, runs)
	return err
}

// ffRun is one fast-forward's temporary folder: root (git's working directory, above
// which it looks for no repository), an empty hooks folder, and the bare repository the
// fetch runs in.
type ffRun struct {
	r     *Repo
	env   env.Env // r's: where git is found and what it runs with (narrowed, Environ's Net)
	root  string
	hooks string
	tmp   string
	// vars are the variables given besides to a git on one of the git directories made here
	// (shadow.go), and refDirs the one made for the refs of a git directory (refs).
	vars    map[string][]string
	refDirs map[string]string
	// strict: no one asked for the move, so a new file or one git does not look at stops it
	// too (untouched). noAttrs is an empty file, for git to read no attributes of the user's.
	strict  bool
	noAttrs string
}

func (r *Repo) newFFRun() (*ffRun, func(), error) { return r.newTempRun(ffTempPrefix) }

// newTempRun is a temporary folder of yugao's for git, named with prefix (ffTempPrefix
// for a fast-forward, prTempPrefix for fetching a pull request).
func (r *Repo) newTempRun(prefix string) (*ffRun, func(), error) {
	root, err := os.MkdirTemp("", prefix)
	if err != nil {
		return nil, nil, err
	}
	done := func() { os.RemoveAll(root) }
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	top, _ := TopLevel(context.Background(), r.env, r.dir)
	for _, d := range []string{top, r.common} {
		if d != "" && inAny(root, []string{d}) {
			done()
			return nil, nil, i18n.Errorf(tTempInRepo, root)
		}
	}
	f := &ffRun{r: r, env: r.env, root: root, hooks: filepath.Join(root, "hooks"), tmp: filepath.Join(root, "repo.git")}
	if err := os.Mkdir(f.hooks, 0o700); err != nil {
		done()
		return nil, nil, err
	}
	return f, done, nil
}

// gitErr is git failing in a fast-forward: its words, terminal-safe, on one line.
type gitErr struct {
	exit int
	msg  string
	// short says that git failed without its words, when msg has them.
	short string
}

func (e *gitErr) Error() string { return e.msg }

// LogCause is e for a log (Error.LogCause).
func (e *gitErr) LogCause() string { return exitCause("", e.exit) }

// withoutWords is err without what git wrote, for an error an agent is shown or the store
// keeps: which command failed, and its exit code.
func withoutWords(err error) error {
	var ge *gitErr
	if errors.As(err, &ge) && ge.short != "" {
		return &gitErr{exit: ge.exit, msg: ge.short}
	}
	var e *Error
	if errors.As(err, &e) {
		return &Error{Args: firstOf(e.name, e.Args), Msg: fmt.Sprintf("exit status %d", e.Exit), Exit: e.Exit, NotFetched: e.NotFetched}
	}
	return err
}

// cmd is git run on gitDir (and work tree w, when not ""), from the temporary folder,
// with the hooks folder emptied and ffFixed, in Environ(f.env, Net, …). local: the command needs no
// network (no protocol is allowed). git is the one in f.env's PATH.
func (f *ffRun) cmd(ctx context.Context, gitDir, w string, local bool, args ...string) (*exec.Cmd, error) {
	full := []string{"--git-dir=" + gitDir}
	if w != "" {
		full = append(full, "--work-tree="+w)
	}
	full = append(full, "-c", "core.hooksPath="+f.hooks)
	full = append(append(full, ffFixed...), args...)
	repo := ""
	if f.r != nil {
		repo = f.r.dir
		if f.r.beforeGit != nil {
			f.r.beforeGit(args)
		}
	}
	vars := append(testExtra(repo), "GIT_CEILING_DIRECTORIES="+filepath.Dir(f.root), "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0")
	if w != "" {
		vars = append(vars, "GIT_WORK_TREE="+w)
	}
	if local {
		vars = append(vars, "GIT_ALLOW_PROTOCOL=none")
	}
	vars = append(vars, f.vars[gitDir]...)
	c, err := gitCmd(ctx, f.env, Net, vars, full...)
	if err != nil {
		return nil, err
	}
	c.Dir = f.root
	detach(c)
	// Asked to end first: git takes its locks (index.lock) away then. Windows has no such
	// signal.
	c.Cancel = func() error {
		if err := c.Process.Signal(syscall.SIGTERM); err != nil {
			return c.Process.Kill()
		}
		return nil
	}
	c.WaitDelay = 2 * time.Second
	return c, nil
}

// git runs f.cmd with stdin, its output capped, stopped after timeout.
func (f *ffRun) git(ctx context.Context, timeout time.Duration, gitDir, w string, local bool, stdin io.Reader, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := f.cmd(ctx, gitDir, w, local, args...)
	if err != nil {
		return "", &gitErr{exit: -1, msg: clipMsg("git " + subcommand(args) + ": " + oneLine(err.Error()))}
	}
	c.Stdin = stdin
	out := &capped{max: maxNetStdout}
	errOut := &capped{max: maxNetStderr}
	c.Stdout, c.Stderr = out, errOut
	err = c.Run()
	if out.over {
		return "", &gitErr{exit: -1, msg: clipMsg(fmt.Sprintf("git %s printed more than %d bytes", subcommand(args), maxNetStdout))}
	}
	if err != nil {
		msg, short := oneLine(errOut.buf.String()), ""
		if ctx.Err() != nil {
			msg = ctx.Err().Error()
		} else if msg == "" {
			msg = err.Error()
		} else {
			short = clipMsg("git " + subcommand(args) + ": " + err.Error())
		}
		return out.buf.String(), &gitErr{exit: exitCode(err), msg: clipMsg("git " + subcommand(args) + ": " + msg), short: short}
	}
	return out.buf.String(), nil
}

// local runs git on the local repository (no network).
func (f *ffRun) local(ctx context.Context, gitDir string, args ...string) (string, error) {
	return f.git(ctx, ffLocalTimeout, gitDir, "", true, nil, args...)
}

func failed(err error) error {
	var fs *outbox.FFStop
	if errors.As(err, &fs) {
		return err
	}
	return stop(outbox.FFFailed, err.Error())
}

// FastForward moves the local branch req.Branch from req.LocalOID to req.RemoteOID, the
// head of GitHub's branch the user saw (req.Within: a commit that branch has), fetching its
// commits from req.URL (design.md 5.7 の 4 と 5). It stops with an *outbox.FFStop, the branch
// and the work tree as they were, when anything is not as the screen showed it or cannot be
// done safely.
func (r *Repo) FastForward(ctx context.Context, req outbox.FFRequest) error {
	if err := checkFFRequest(req); err != nil {
		return err
	}
	if req.LocalOID == req.RemoteOID {
		return nil
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return err
	}
	defer done()

	wt, wtErr := r.BranchWorktree(ctx, req.Branch)
	if wtErr != nil && !wt.CheckedOut {
		return wtErr
	}
	// The work tree the screen showed (or none): one checked out or moved since is not
	// what the user saw.
	if wt.CheckedOut != req.CheckedOut || wt.Path != req.Worktree {
		return stop(outbox.FFRunsChanged, "the work tree changed")
	}
	shown := outbox.PushRunsDigest(req.Runs)
	same := func() error {
		w := wt
		if wtErr != nil {
			w = outbox.FFWorktree{}
		}
		runs, err := r.FastForwardRuns(ctx, w)
		if err != nil {
			return err
		}
		if outbox.PushRunsDigest(runs) != shown {
			return stop(outbox.FFRunsChanged, "")
		}
		return nil
	}
	if err := same(); err != nil {
		return err
	}
	if all, _ := outbox.FFStopped(req.Runs); all != "" {
		return stop(outbox.FFSettings, all)
	}
	if err := r.checkStore(); err != nil {
		return stop(outbox.FFUnsafeWorktree, err.Error())
	}
	if oid, err := r.BranchOID(ctx, req.Branch); err != nil || oid != req.LocalOID {
		return stop(outbox.FFLocalMoved, "")
	}
	pins := outbox.FFPins(req.Runs)
	var pinArgs []string
	for _, p := range pins {
		pinArgs = append(pinArgs, "-c", p)
	}

	// 4. The fetch, in the temporary repository.
	if err := f.fetch(ctx, req, pinArgs); err != nil {
		return failed(err)
	}
	if err := same(); err != nil {
		return err
	}
	if err := f.movePack(ctx, req.RemoteOID+"\n^"+req.LocalOID+"\n", nil, maxFFPack); err != nil {
		return failed(err)
	}
	ref := IncomingRefs + req.ChangeID
	if err := f.updateRef(ctx, r.common, "-m", "yugao: fast-forward", "--", ref, req.RemoteOID, ""); err != nil {
		return failed(err)
	}
	defer f.updateRef(context.WithoutCancel(ctx), r.common, "-d", "--", ref, req.RemoteOID)
	if oid, err := r.BranchOID(ctx, req.Branch); err != nil || oid != req.LocalOID {
		return stop(outbox.FFLocalMoved, "")
	}
	if ok, err := r.IsAncestor(ctx, req.LocalOID, req.RemoteOID); err != nil {
		return failed(err)
	} else if !ok {
		return stop(outbox.FFDiverged, "")
	}

	// 5. The move.
	if err := same(); err != nil {
		return err
	}
	if !wt.CheckedOut {
		if err := f.updateRef(ctx, r.common, "-m", "yugao: fast-forward", "--", "refs/heads/"+req.Branch, req.RemoteOID, req.LocalOID); err != nil {
			return failed(err)
		}
	} else {
		if wtErr != nil {
			return wtErr
		}
		if err := f.moveWorktree(ctx, wt, req, pinArgs); err != nil {
			return failed(err)
		}
	}
	// Moved: seen to its end though the caller stopped waiting meanwhile.
	ctx = context.WithoutCancel(ctx)
	if oid, err := r.BranchOID(ctx, req.Branch); err != nil || oid != req.RemoteOID {
		return stop(outbox.FFFailed, "the branch did not move to the commit")
	}
	return nil
}

func checkFFRequest(req outbox.FFRequest) error {
	if !validRef(req.Branch) || !validOID(req.RemoteOID) || !validOID(req.LocalOID) || !changeIDRE.MatchString(req.ChangeID) {
		return fmt.Errorf("%w: the fast-forward", ErrInvalid)
	}
	if !validURL(req.URL) || len(req.Allowed) == 0 {
		return fmt.Errorf("%w: the URL to fetch from", ErrInvalid)
	}
	if _, _, ok := GitHubRepoOf(req.URL); !ok {
		return stop(outbox.FFNotTheRepository, redactURL(req.URL))
	}
	for _, p := range outbox.FFPins(req.Runs) {
		if !outbox.FFPinnable(p) {
			return fmt.Errorf("%w: a setting to pin", ErrInvalid)
		}
	}
	return nil
}

// fetch makes the temporary repository (borrowing the local objects), checks where git
// would go for req.URL, and fetches GitHub's branch into refs/incoming, which must be
// req.RemoteOID, with req.LocalOID among its ancestors and at most MaxFFCommits new. For a
// req Within, GitHub's branch only has to have req.RemoteOID, however many are new.
func (f *ffRun) fetch(ctx context.Context, req outbox.FFRequest, pinArgs []string) error {
	// The user's settings are read once more here (prepare); what was shown is compared with
	// what the repository has after it.
	if err := f.prepare(ctx, req.URL, req.Allowed, pinArgs); err != nil {
		return err
	}
	args := append(append([]string{}, pinArgs...), "fetch", "-q", "--no-tags", "--no-recurse-submodules",
		"--no-write-fetch-head", "--no-auto-maintenance", "--", testTarget(f.r.dir, req.URL), "+refs/heads/"+req.Branch+":refs/incoming")
	if _, err := f.git(ctx, ffFetchTimeout, f.tmp, "", false, nil, args...); err != nil {
		return err
	}
	in, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-parse", "-q", "--verify", "--end-of-options", "refs/incoming^{commit}")
	var ge *gitErr
	if req.Within && err == nil {
		// The commit wanted, which GitHub's branch has at its head or before it (1: it has
		// not; 128: there is no such commit).
		_, err = f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "merge-base", "--is-ancestor", "--end-of-options", req.RemoteOID, strings.TrimSpace(in))
		if errors.As(err, &ge) && (ge.exit == 1 || ge.exit == 128) {
			return stop(outbox.FFRemoteMoved, "")
		} else if err != nil {
			return err
		}
	} else if err != nil || strings.TrimSpace(in) != req.RemoteOID {
		return stop(outbox.FFRemoteMoved, "")
	}
	_, err = f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "merge-base", "--is-ancestor", "--end-of-options", req.LocalOID, req.RemoteOID)
	if errors.As(err, &ge) && ge.exit == 1 {
		return stop(outbox.FFDiverged, "")
	} else if err != nil {
		return err
	}
	if req.Within {
		return nil
	}
	n, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-list", "--count", "--end-of-options", req.RemoteOID, "^"+req.LocalOID)
	if err != nil {
		return err
	}
	if c, err := strconv.Atoi(strings.TrimSpace(n)); err != nil || c > outbox.MaxFFCommits {
		return stop(outbox.FFTooMany, strings.TrimSpace(n))
	}
	return nil
}

// prepare makes the temporary bare repository, borrowing the local objects (alternates),
// and checks that git would go for url to one of allowed (after the rewriting rules git
// reads outside the repository, and those of pinArgs). The gits on it have the user's
// settings as read here once, without those of a file in the repository that the user's
// include (outsideText): they do not read the user's files again.
func (f *ffRun) prepare(ctx context.Context, url string, allowed []string, pinArgs []string) error {
	r := f.r
	s, err := r.readSettings(ctx, r.common, "")
	if err != nil {
		return err
	}
	// It may hold a secret of the user's: 0600, in the temporary folder, gone with it.
	user := filepath.Join(f.root, "user-config")
	if err := os.WriteFile(user, []byte(s.outsideText()), 0o600); err != nil {
		return err
	}
	f.setVars(f.tmp, onlyUsersConfig(user))
	format, err := r.git(ctx, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	format = strings.TrimSpace(format)
	if format != "sha1" && format != "sha256" {
		return fmt.Errorf("object format %q", clipMsg(format))
	}
	if _, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "init", "-q", "--bare", "--template=", "--object-format="+format); err != nil {
		return err
	}
	objects := filepath.Join(r.common, "objects")
	if strings.ContainsAny(objects, "\n\r") {
		return errors.New("the repository's path has a line break")
	}
	if err := os.WriteFile(filepath.Join(f.tmp, "objects", "info", "alternates"), []byte(objects+"\n"), 0o600); err != nil {
		return err
	}
	args := append(append([]string{}, pinArgs...), "ls-remote", "--get-url", "--", url)
	out, err := f.git(ctx, ffLocalTimeout, f.tmp, "", false, nil, args...)
	if err != nil {
		return err
	}
	got := strings.TrimSpace(out)
	ok := false
	for _, a := range allowed {
		ok = ok || got == a
	}
	if !ok {
		return stop(outbox.FFNotTheRepository, redactURL(got))
	}
	return nil
}

// movePack streams the commits the local repository lacks from the temporary repository
// (pack-objects, revs being its --revs input, with extra options) into the local one
// (index-pack), at most limit bytes: no network, no ref written. A pack past limit is
// errPackTooLarge.
func (f *ffRun) movePack(ctx context.Context, revs string, extra []string, limit int64) error {
	ctx, cancel := context.WithTimeout(ctx, ffPackTimeout)
	defer cancel()
	args := append([]string{"pack-objects", "--revs", "--thin", "--stdout", "-q", "--delta-base-offset"}, extra...)
	pack, err := f.cmd(ctx, f.tmp, "", true, args...)
	if err != nil {
		return err
	}
	pack.Stdin = strings.NewReader(revs)
	index, err := f.cmd(ctx, f.r.common, "", true, "index-pack", "--stdin", "--fix-thin", "--strict")
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	pack.Stdout = pw
	lim := &limitReader{r: pr, n: limit}
	index.Stdin = lim
	packErr, indexErr := &capped{max: maxNetStderr}, &capped{max: maxNetStderr}
	pack.Stderr, index.Stderr = packErr, indexErr
	index.Stdout = &capped{max: maxNetStdout}
	if err := pack.Start(); err != nil {
		return err
	}
	if err := index.Start(); err != nil {
		pw.CloseWithError(err)
		pack.Wait()
		return err
	}
	// index-pack may stop first (it refused the pack, or the pack was too large): the pipe
	// is closed then, so that pack-objects stops writing instead of waiting for the timeout.
	indexDone := make(chan error, 1)
	go func() {
		err := index.Wait()
		pr.CloseWithError(io.ErrClosedPipe)
		indexDone <- err
	}()
	perr := pack.Wait()
	pw.CloseWithError(perr)
	ierr := <-indexDone
	switch {
	case lim.over:
		return fmt.Errorf("%w (%d bytes)", errPackTooLarge, limit)
	case ierr != nil:
		return &gitErr{exit: exitCode(ierr), msg: clipMsg("git index-pack: " + firstOf(oneLine(indexErr.buf.String()), ierr.Error()))}
	case perr != nil:
		return &gitErr{exit: exitCode(perr), msg: clipMsg("git pack-objects: " + firstOf(oneLine(packErr.buf.String()), perr.Error()))}
	}
	return nil
}

// errPackTooLarge is a pack past the bound movePack was given.
var errPackTooLarge = errors.New("the pack is larger than allowed")

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// limitReader reads at most n bytes of r and then fails, noting that more came.
type limitReader struct {
	r    io.Reader
	n    int64
	over bool
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		var one [1]byte
		if k, _ := l.r.Read(one[:]); k > 0 {
			l.over = true
			return 0, errors.New("too large")
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	k, err := l.r.Read(p)
	l.n -= int64(k)
	return k, err
}

// worktreeState: see WorktreeState. It gives the git directory made from the settings it
// checked (tree), for the move, and the commit the work tree is at.
func (f *ffRun) worktreeState(ctx context.Context, wt outbox.FFWorktree, runs []outbox.PushRun) (dir, head string, err error) {
	if _, w := outbox.FFStopped(runs); w != "" {
		return "", "", stop(outbox.FFSettings, w)
	}
	// The settings of that work tree itself (its config.worktree) are among those read here,
	// and are the ones git runs with from now on.
	s, err := f.r.readSettings(ctx, wt.GitDir, wt.Path)
	if err != nil {
		return "", "", err
	}
	if key := s.ffStop(); key != "" {
		return "", "", stop(outbox.FFSettings, key)
	}
	if key := s.lfsPlace(); f.strict && key != "" {
		return "", "", stop(outbox.FFNeedsConfirm, key)
	}
	for _, name := range inProgress {
		if _, err := os.Lstat(filepath.Join(wt.GitDir, name)); err == nil {
			return "", "", stop(outbox.FFInProgress, name)
		}
	}
	head, err = f.local(ctx, wt.GitDir, "rev-parse", "--verify", "-q", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return "", "", err
	}
	head = strings.TrimSpace(head)
	if dir, err = f.tree(s, head); err != nil {
		return "", "", err
	}
	if f.strict {
		if err := f.untouched(ctx, dir, wt.Path); err != nil {
			return "", "", err
		}
		return dir, head, nil
	}
	st, err := f.ffStatus(ctx, dir, wt.Path)
	if err != nil {
		return "", "", err
	}
	if st != "" {
		return "", "", stop(outbox.FFDirty, "")
	}
	return dir, head, nil
}

// ffStatus is what git status says of the tracked files of work tree w. A submodule is
// looked at for its commit only (dirty): for the changes in it git would run git status in
// the submodule, with the submodule's own settings, which are not checked. The fast-forward
// does not write in a submodule.
func (f *ffRun) ffStatus(ctx context.Context, dir, w string) (string, error) {
	return f.git(ctx, ffLocalTimeout, dir, w, true, nil, "status", "--porcelain=v2", "-z", "--untracked-files=no", "--ignore-submodules=dirty")
}

// moveWorktree fast-forwards the branch checked out in wt (design.md 5.7 の 5 の c). git merge
// runs on the git directory worktreeState made, with the repository's own index: it moves
// the files and the index, and a branch of that directory's only. The repository's branch
// is moved by yugao, its lock held from before the files are touched, so that a branch that
// moved meanwhile stops it with nothing changed, and nothing moves the branch meanwhile.
func (f *ffRun) moveWorktree(ctx context.Context, wt outbox.FFWorktree, req outbox.FFRequest, pinArgs []string) error {
	// The place again, right before it is written.
	again, err := f.r.checkWorktree(wt.Path)
	if err != nil {
		return err
	}
	if again.GitDir != wt.GitDir {
		return stop(outbox.FFUnsafeWorktree, "the work tree's git directory changed")
	}
	dir, at, err := f.worktreeState(ctx, wt, req.Runs)
	if err != nil {
		return err
	}
	branch := "refs/heads/" + req.Branch
	head, err := f.local(ctx, wt.GitDir, "symbolic-ref", "-q", "HEAD")
	if err != nil || strings.TrimSpace(head) != branch {
		return stop(outbox.FFUnsafeWorktree, "the work tree is not on the branch")
	}
	if at != req.LocalOID {
		return stop(outbox.FFLocalMoved, "")
	}
	added, err := f.local(ctx, f.r.common, "diff", "--no-ext-diff", "--no-textconv", "--name-only", "-z", "--no-renames",
		"--diff-filter=AT", "--end-of-options", req.LocalOID, req.RemoteOID)
	if err != nil {
		return err
	}
	for _, p := range strings.Split(added, "\x00") {
		if p == "" {
			continue
		}
		if err := checkAdded(wt.Path, p); err != nil {
			return err
		}
	}
	// The place once more, as the last thing before git writes: what is left between this
	// and git opening the folder is a known limit (docs/github.md, 残るもの).
	if again, err := f.r.checkWorktree(wt.Path); err != nil {
		return err
	} else if again.GitDir != wt.GitDir {
		return stop(outbox.FFUnsafeWorktree, "the work tree's git directory changed")
	}
	if err := f.onBranch(dir, branch, req.LocalOID); err != nil {
		return err
	}
	f.useIndex(dir, filepath.Join(wt.GitDir, "index"))
	if err := ctx.Err(); err != nil {
		return err
	}
	limit := ffMoveTimeout
	if d, ok := ctx.Deadline(); ok {
		if limit = min(limit, time.Until(d)); limit < ffLocalTimeout {
			return context.DeadlineExceeded
		}
	}
	if f.r.moveTimeout > 0 {
		limit = f.r.moveTimeout
	}
	// Once begun it is not stopped by the caller: git killed while it writes the files would
	// leave the work tree half moved.
	ctx = context.WithoutCancel(ctx)
	// The reflog's words are git merge's own.
	held, err := f.holdRef(ctx, limit+2*ffLocalTimeout, wt.GitDir, "merge "+req.RemoteOID+": Fast-forward", branch, req.RemoteOID, req.LocalOID)
	if err != nil {
		if oid, oerr := f.r.BranchOID(ctx, req.Branch); oerr != nil || oid != req.LocalOID {
			return stop(outbox.FFLocalMoved, "")
		}
		return err
	}
	// The work tree stays on the branch: git merge looks at the HEAD of the directory made
	// here, so the repository's is held too, and looked at once it is.
	unlock, err := lockHead(wt.GitDir)
	if err != nil {
		held.drop()
		return err
	}
	defer unlock()
	onIt := func() bool {
		head, err := f.local(ctx, wt.GitDir, "symbolic-ref", "-q", "HEAD")
		return err == nil && strings.TrimSpace(head) == branch
	}
	if !onIt() {
		held.drop()
		return stop(outbox.FFUnsafeWorktree, "the work tree is not on the branch")
	}
	// The repository's credential helpers are not in the settings made for this git, and the
	// user's are: a filter of ~/.gitconfig (git-lfs) that asks `git credential fill` gets only
	// those.
	args := append(slices.Clone(pinArgs), "merge", "--ff-only", "--no-stat", "--no-edit",
		"--no-verify-signatures", "--no-autostash", "--end-of-options", req.RemoteOID)
	if _, err := f.git(ctx, limit, dir, wt.Path, true, nil, args...); err != nil {
		held.drop()
		if left := f.leftBehind(ctx, dir, wt, strings.Split(added, "\x00"), err); left != "" {
			return stop(outbox.FFHalfMoved, clipMsg(left+" ("+err.Error()+")"))
		}
		return err
	}
	if !onIt() { // only where lockHead does not hold it (Windows, reftable)
		held.drop()
		err = stop(outbox.FFUnsafeWorktree, "the work tree is not on the branch")
	} else if err = held.commit(); err != nil {
		if oid, oerr := f.r.BranchOID(ctx, req.Branch); oerr == nil && oid == req.RemoteOID {
			err = nil
		}
	}
	if err != nil {
		// The branch is where it was: the files and the index go back to it.
		if _, berr := f.git(ctx, ffLocalTimeout, dir, wt.Path, true, nil, "read-tree", "-m", "-u", req.RemoteOID, req.LocalOID); berr != nil {
			names, _ := f.local(ctx, f.r.common, "diff", "--no-ext-diff", "--no-textconv", "--name-only", "-z", "--no-renames",
				"--end-of-options", req.LocalOID, req.RemoteOID)
			return stop(outbox.FFHalfMoved, clipMsg(someNames(strings.Split(names, "\x00"))+" ("+err.Error()+")"))
		}
		return err
	}
	// Where the branch was, as git merge leaves it for git reset ORIG_HEAD. Not being able to
	// write it is no failure of the move.
	_ = putLine(wt.GitDir, filepath.Join(wt.GitDir, "ORIG_HEAD"), req.LocalOID)
	return nil
}

// lockHead takes git's lock on HEAD of git directory g (HEAD.lock), so that no git moves the
// work tree to another branch till unlock. A lock already there, another git's or one left
// by a program that was killed, is an operation under way: it is never taken away. On
// Windows git itself holds it with the branch (refs), and a reftable repository does not
// use it: HEAD is only looked at again there.
func lockHead(g string) (unlock func(), err error) {
	if runtime.GOOS == "windows" {
		return func() {}, nil
	}
	p := filepath.Join(g, "HEAD.lock")
	l, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil, stop(outbox.FFInProgress, "HEAD.lock")
	} else if err != nil {
		return nil, err
	}
	l.Close()
	return func() { os.Remove(p) }, nil
}

// leftBehind names what a git merge that failed with err left in work tree wt: files of
// the commits it wrote (added: those the commits add, none of which was there before),
// files that differ from the branch, and its lock on the index when it was killed. ""
// when nothing.
func (f *ffRun) leftBehind(ctx context.Context, dir string, wt outbox.FFWorktree, added []string, err error) string {
	var names []string
	var ge *gitErr
	if strings.Contains(err.Error(), "would be overwritten by merge") {
		return "" // git's look before it writes: the files are the user's, and it wrote none
	}
	if lock := filepath.Join(wt.GitDir, "index.lock"); errors.As(err, &ge) && ge.exit < 0 {
		if _, err := os.Lstat(lock); err == nil {
			names = append(names, lock)
		}
	}
	st, serr := f.ffStatus(ctx, dir, wt.Path)
	if serr != nil {
		names = append(names, "?")
	}
	for _, rec := range strings.Split(st, "\x00") {
		// "1 XY sub mH mI mW hH hI path"
		if x := strings.SplitN(rec, " ", 9); len(x) == 9 {
			names = append(names, x[8])
		}
	}
	for _, p := range added {
		if _, err := os.Lstat(filepath.Join(wt.Path, filepath.FromSlash(p))); p != "" && err == nil && !slices.Contains(names, p) {
			names = append(names, p)
		}
	}
	return someNames(names)
}

// someNames are the first few of names, and how many more there are.
func someNames(names []string) string {
	names = slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s == "" })
	const most = 3
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + fmt.Sprintf(" +%d", len(names)-most)
}

// onBranch puts HEAD of git directory dir (tree's) on ref, at oid: dir's own ref.
func (f *ffRun) onBranch(dir, ref, oid string) error {
	p := filepath.Join(dir, filepath.FromSlash(ref))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(oid+"\n"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: "+ref+"\n"), 0o600)
}

// putLine writes a file of one line at p, in the repository, by a new file in folder dir
// (of the same disk) renamed over it: a link at p is replaced, not followed.
func putLine(dir, p, line string) error {
	t, err := os.CreateTemp(dir, "yugao-")
	if err != nil {
		return err
	}
	_, err = t.WriteString(line + "\n")
	err = errors.Join(err, t.Chmod(0o644), t.Close())
	if err == nil {
		err = os.Rename(t.Name(), p)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

// checkAdded: path p, which the commits add (or change the kind of), is not in work tree
// w yet, and each folder on its way is a plain folder or not there. git overwrites an
// ignored file (.env) and removes an ignored file in the way of a folder (build for
// build/x).
func checkAdded(w, p string) error {
	if !filepath.IsLocal(filepath.FromSlash(p)) || strings.ContainsAny(p, "\x00\\") {
		return stop(outbox.FFPathExists, p)
	}
	parts := strings.Split(p, "/")
	cur := w
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || i == len(parts)-1 || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return stop(outbox.FFPathExists, p)
		}
	}
	return nil
}

// CleanFastForward removes what an earlier fast-forward left (design.md 5.7 の 6): the
// refs under refs/yugao/incoming/, and the temporary folders yugao-ff-* that are the
// user's, not links, and older than an hour.
func (r *Repo) CleanFastForward(ctx context.Context) error {
	out, err := r.git(ctx, "for-each-ref", "--format=%(refname)", IncomingRefs)
	if err != nil {
		return err
	}
	var refs []string
	for _, ref := range strings.Split(out, "\n") {
		if id, ok := strings.CutPrefix(ref, IncomingRefs); ok && changeIDRE.MatchString(id) {
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		f, done, err := r.newFFRun()
		if err != nil {
			return err
		}
		defer done()
		for _, ref := range refs {
			if err := f.updateRef(ctx, r.common, "-d", "--", ref); err != nil {
				return err
			}
		}
	}
	tmp := os.TempDir()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ffTempPrefix) && !strings.HasPrefix(e.Name(), prTempPrefix) {
			continue
		}
		p := filepath.Join(tmp, e.Name())
		fi, err := os.Lstat(p)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || !safefile.OwnedByMe(fi) || time.Since(fi.ModTime()) < staleFFTemp {
			continue
		}
		os.RemoveAll(p)
	}
	return nil
}
