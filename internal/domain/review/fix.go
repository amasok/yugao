package review

import (
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// A fix (@f, openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 5 章, design.md 7.4): yugao makes
// a worktree of one's own pull request's head on the branch yugao/fix-<PR>, the agent
// commits there, and what is pushed is only that branch's commits, checked from the common
// directory's objects (never the work tree). The rules here read no files and run no git.

// The fix's limits (design-agent.md 5.2, 5.4).
const (
	// MaxFixTreeCommits is the most commits a fix may have over the head it was asked on.
	MaxFixTreeCommits = 20
	// MaxFixFiles is the most files its diff may change.
	MaxFixFiles = 200
	// MaxFixDiffBytes is the most bytes its diff may be (git diff --binary).
	MaxFixDiffBytes = 2 << 20
	// MaxFixFileBytes is the size past which a file it writes is marked (⚠).
	MaxFixFileBytes = 1 << 20
	// FixBranchPrefix starts the branches of the fixes: they are never planned PRs.
	FixBranchPrefix = "yugao/fix-"
	// FixDirPrefix starts the folders of the fixes' worktrees.
	FixDirPrefix = "yugao-fix-"
)

var (
	tFixFork              = i18n.New("fork の PR は直せません", "a pull request from a fork cannot be fixed")
	ErrFixFork            = i18n.Errorf(tFixFork)
	tFixNoHead            = i18n.New("PR の head (%s) が手元にありません。先に取り込んでください", "the pull request's head (%s) is not here: sync it first")
	tFixNotDescendant     = i18n.New("修正のコミットが、頼んだときの head の子孫ではありません", "the fix's commit does not come after the head it was asked on")
	ErrFixNotDescendant   = i18n.Errorf(tFixNotDescendant)
	tFixNoCommits         = i18n.New("修正のコミットがありません", "the fix has no commit")
	ErrFixNoCommits       = i18n.Errorf(tFixNoCommits)
	tFixTooManyCommits    = i18n.New("修正のコミットは %d までです (%d あります)", "a fix has at most %d commits (it has %d)")
	tFixTooManyFiles      = i18n.New("修正で変わるファイルは %d までです (%d あります)", "a fix changes at most %d files (it changes %d)")
	tFixTooLarge          = i18n.New("修正の差分は %d バイトまでです", "a fix's diff is at most %d bytes")
	tFixNotBranch         = i18n.New("commit がブランチ %s の先ではありません", "commit is not where the branch %s is")
	tFixSettings          = i18n.New("外のコマンドを動かす git の設定 (%s) があるので worktree を使えません", "git's setting %s runs commands: the worktree is not used")
	tFixSettingsMoved     = i18n.New("worktree の設定が変わりました (%s)", "the worktree's settings changed (%s)")
	tFixPlaceTaken        = i18n.New("%s は yugao が作った worktree ではありません", "%s is not a worktree yugao made")
	tFixBranchMoved       = i18n.New("ブランチ %s が PR の head と違うコミットを指しています", "the branch %s is not at the pull request's head")
	tFixBare              = i18n.New("bare の形のリポジトリでは @f の worktree をまだ作れません", "a fix's worktree is not made in a bare repository yet")
	ErrFixBare            = i18n.Errorf(tFixBare)
	tFixNoWorktree        = i18n.New("この修正の worktree がありません", "this fix has no worktree")
	ErrFixNoWorktree      = i18n.Errorf(tFixNoWorktree)
	tFixPRMoved           = i18n.New("PR が先に進みました。@f を頼み直してください", "the pull request moved on: ask @f again")
	ErrFixPRMoved         = i18n.Errorf(tFixPRMoved)
	tFixNotAcceptable     = i18n.New("受け入れられるのは、終わった修正のコミットだけです", "only a finished fix's commit can be accepted")
	ErrFixNotAcceptable   = i18n.Errorf(tFixNotAcceptable)
	tFixDirty             = i18n.New("書きかけがあります (コミットしたものだけを使います)", "there are changes not committed (only what is committed is used)")
	ErrFixDirty           = i18n.Errorf(tFixDirty)
	tFixStillOpen         = i18n.New("agent が作業中の修正の worktree は捨てられません (先に c で取り消す)", "the worktree of a fix the agent is on is not thrown away (c cancels it first)")
	ErrFixStillOpen       = i18n.Errorf(tFixStillOpen)
	tFixNotFix            = i18n.New("修正 (@f) の頼みごとではありません", "not a fix request (@f)")
	ErrFixNotFix          = i18n.Errorf(tFixNotFix)
	tFixWorktreeUntracked = i18n.New(".worktrees/ を .gitignore に足してください (git add -A で巻き込みます)", "add .worktrees/ to .gitignore (git add -A would take it in)")
	// WarnFixNotIgnored is shown when .worktrees/ is not ignored by the user's repository.
	WarnFixNotIgnored = i18n.Errorf(tFixWorktreeUntracked)
)

// ErrFixNoHead is the pull request's head oid not being in the repository.
func ErrFixNoHead(oid string) error { return i18n.Errorf(tFixNoHead, ShortOID(oid)) }

// ErrFixNotBranch is commit not being the fix branch's tip.
func ErrFixNotBranch(branch string) error { return i18n.Errorf(tFixNotBranch, branch) }

// ErrFixSettings is a setting (its key) that would run a command in the worktree.
func ErrFixSettings(key string) error { return i18n.Errorf(tFixSettings, key) }

// ErrFixSettingsMoved is such a setting found after the worktree was made.
func ErrFixSettingsMoved(key string) error { return i18n.Errorf(tFixSettingsMoved, key) }

// ErrFixPlaceTaken is the fix's folder there and not the worktree yugao made.
func ErrFixPlaceTaken(path string) error { return i18n.Errorf(tFixPlaceTaken, path) }

// ErrFixBranchMoved is the fix's branch at another commit than the head asked on.
func ErrFixBranchMoved(branch string) error { return i18n.Errorf(tFixBranchMoved, branch) }

// ShortOID is the first 7 of oid (oid when shorter).
func ShortOID(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

// FixBranch is the branch of pull request pr's fix.
func FixBranch(pr int) string { return fmt.Sprintf("%s%d", FixBranchPrefix, pr) }

// IsFixBranch reports whether branch is a fix's (never a planned PR).
func IsFixBranch(branch string) bool { return strings.HasPrefix(branch, FixBranchPrefix) }

// FixDirName is the folder name of the worktree of pull request pr of owner/name: the
// names made of [a-z0-9-] only.
func FixDirName(owner, name string, pr int) string {
	return fmt.Sprintf("%s%s-%s-%d", FixDirPrefix, fixPart(owner), fixPart(name), pr)
}

func fixPart(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "x"
	}
	return b.String()
}

// FixFile is one file a fix changes, as git's objects have it.
type FixFile struct {
	Path    string
	Status  string // A, M, D, T (git diff --raw)
	OldMode string // "" when added
	NewMode string // "" when deleted
	Added   int
	Deleted int
	Binary  bool
	Size    int64  // the new blob's size (0 when deleted)
	NewOID  string // the new blob's id (git diff --raw)
}

// FixWhy is why a file is marked (⚠) on the confirmation screen (design-agent.md 5.4).
type FixWhy string

const (
	FixWhyGitHub        FixWhy = "github"        // under .github/
	FixWhyGitmodules    FixWhy = "gitmodules"    // .gitmodules
	FixWhyGitattributes FixWhy = "gitattributes" // .gitattributes
	FixWhyGitignore     FixWhy = "gitignore"     // .gitignore
	FixWhySymlink       FixWhy = "symlink"       // a symbolic link added or changed
	FixWhyExec          FixWhy = "exec"          // the executable bit changed
	FixWhyBinary        FixWhy = "binary"        // a binary file
	FixWhyLarge         FixWhy = "large"         // a file over MaxFixFileBytes
	FixWhySubmodule     FixWhy = "submodule"     // a submodule (gitlink)
)

// FixWarn is a mark on a file of a fix.
type FixWarn struct {
	Path string
	Why  FixWhy
}

// FixInfo is a fix's commit as checked: its commits over the head (oldest first), the files
// they change, the diff's size and the marks.
type FixInfo struct {
	Head      string // the head it was asked on
	OID       string // the fix's commit
	Commits   []Commit
	Files     []FixFile
	DiffBytes int
	Warns     []FixWarn
}

// CommitOIDs are the oids of the fix's commits, oldest first.
func (f FixInfo) CommitOIDs() []string {
	out := make([]string, 0, len(f.Commits))
	for _, c := range f.Commits {
		out = append(out, c.OID)
	}
	return out
}

// CheckFixSize refuses a fix past the limits: commits (1 to MaxFixTreeCommits), files and the
// diff's bytes.
func CheckFixSize(commits, files, diffBytes int) error {
	switch {
	case commits == 0:
		return ErrFixNoCommits
	case commits > MaxFixTreeCommits:
		return i18n.Errorf(tFixTooManyCommits, MaxFixTreeCommits, commits)
	case files > MaxFixFiles:
		return i18n.Errorf(tFixTooManyFiles, MaxFixFiles, files)
	case diffBytes > MaxFixDiffBytes:
		return i18n.Errorf(tFixTooLarge, MaxFixDiffBytes)
	}
	return nil
}

// FixWarnings are the marks of files (design-agent.md 5.4), in the files' order.
func FixWarnings(files []FixFile) []FixWarn {
	var out []FixWarn
	for _, f := range files {
		add := func(w FixWhy) { out = append(out, FixWarn{Path: f.Path, Why: w}) }
		p := f.Path
		switch {
		case p == ".github" || strings.HasPrefix(p, ".github/"):
			add(FixWhyGitHub)
		case p == ".gitmodules" || strings.HasSuffix(p, "/.gitmodules"):
			add(FixWhyGitmodules)
		case p == ".gitattributes" || strings.HasSuffix(p, "/.gitattributes"):
			add(FixWhyGitattributes)
		case p == ".gitignore" || strings.HasSuffix(p, "/.gitignore"):
			add(FixWhyGitignore)
		}
		switch {
		case f.NewMode == "120000":
			add(FixWhySymlink)
		case f.NewMode == "160000" || f.OldMode == "160000":
			add(FixWhySubmodule)
		case f.OldMode != "" && f.NewMode != "" && (f.OldMode == "100755") != (f.NewMode == "100755"):
			add(FixWhyExec)
		case f.OldMode == "" && f.NewMode == "100755":
			add(FixWhyExec)
		}
		if f.Binary {
			add(FixWhyBinary)
		}
		if f.Size > MaxFixFileBytes {
			add(FixWhyLarge)
		}
	}
	return out
}
