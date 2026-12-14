package workspace

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
)

// The forms of a repository (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 0・1 章), found
// with Lstat and the reading of small files only: no git runs, nothing is made.

// Form is how a repository's folder P holds its git directory G.
type Form int

const (
	// FormNormal: P/.git is a folder, not bare. G = P/.git; P is the main work tree.
	FormNormal Form = iota
	// FormDotGit (form 1): P/.git is a bare repository (core.bare true), its worktrees
	// right under P. G = P/.git.
	FormDotGit
	// FormDotBare (form 2): P/.git is the gitfile "gitdir: <one name>" naming a bare
	// repository right under P (P/.bare), its worktrees right under P. G = P/<name>.
	FormDotBare
	// FormNameGit (form 3): P (name.git) is itself a bare repository (ghq get --bare). G = P.
	FormNameGit
)

// Bare reports whether the form has no main work tree.
func (f Form) Bare() bool { return f != FormNormal }

// Found is a repository found at Dir (P) of a form, its git directory Common (G): the
// path as FindRepo checked it with Lstat (not a link, the user's, without commondir), its
// links not resolved (repopath.FoundCommon). The zero Common when none was found.
type Found struct {
	Form   Form
	Dir    string
	Common repopath.Common
}

// foundCommon is the git folder p (never "") FindRepo checked.
func foundCommon(p string) repopath.Common {
	c, _ := repopath.FoundCommon(p)
	return c
}

// maxGitfileForm is the most bytes of a form 2 gitfile (design-bare.md 1 章).
const maxGitfileForm = 1024

// FindRepo finds the form of the repository at dir (design-bare.md 1 章). Nothing at dir
// is ErrMissing; a folder that may not be read is a *RepoError (its Why says why).
func FindRepo(dir string) (Found, error) { return osProbe().findRepo(dir) }

func (p *probe) findRepo(dir string) (Found, error) {
	out := Found{Dir: dir}
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, ErrMissing
	}
	if err != nil {
		return out, err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return out, &RepoError{tRepoSymlink}
	case !fi.IsDir():
		return out, &RepoError{tRepoNotDir}
	case !p.mine(fi):
		return out, &RepoError{tRepoNotMine}
	}
	dotgit := filepath.Join(dir, ".git")
	gi, err := os.Lstat(dotgit)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return p.findNameGit(out, fi)
	case err != nil:
		return out, err
	case gi.Mode()&fs.ModeSymlink != 0:
		return out, &RepoError{tGitSymlink}
	case gi.IsDir():
		if err := p.checkGitDir(gi, dotgit, tGitNotMine, tGitWritable); err != nil {
			return out, err
		}
		core, err := p.readCore(filepath.Join(dotgit, "config"))
		if err != nil {
			return out, err
		}
		out.Common = foundCommon(dotgit)
		if core.bare {
			out.Form = FormDotGit
		}
		return out, nil
	case gi.Mode().IsRegular():
		return p.findDotBare(out, dotgit, gi)
	}
	return out, &RepoError{tGitFile}
}

// checkGitDir checks a git directory dir looked at as fi (a folder, not a link): the
// user's, that neither the group nor others may write, without commondir.
func (p *probe) checkGitDir(fi fs.FileInfo, dir string, notMine, writable i18n.Text) error {
	switch {
	case !p.mine(fi):
		return &RepoError{notMine}
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return &RepoError{writable}
	}
	if _, err := os.Lstat(filepath.Join(dir, "commondir")); err == nil {
		return &RepoError{tGitCommondir}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// findDotBare is form 2: the gitfile P/.git names one folder right under P, a bare
// repository. Any other gitfile (a linked worktree, a submodule, one naming elsewhere) is
// not a candidate.
func (p *probe) findDotBare(out Found, dotgit string, gi fs.FileInfo) (Found, error) {
	if gi.Size() > maxGitfileForm || !p.mine(gi) {
		return out, &RepoError{tGitFile}
	}
	b, err := p.readSmall(dotgit, gi, maxGitfileForm)
	if err != nil {
		return out, &RepoError{tGitFile}
	}
	name, ok := oneLine(b, "gitdir: ")
	if !ok {
		return out, &RepoError{tGitFile}
	}
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		return out, &RepoError{tGitFile}
	}
	name = filepath.Clean(filepath.FromSlash(name))
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.EqualFold(name, ".git") || !ValidName(name) {
		return out, &RepoError{tGitFile}
	}
	q := filepath.Join(out.Dir, name)
	qi, err := os.Lstat(q)
	if err != nil || qi.Mode()&fs.ModeSymlink != 0 || !qi.IsDir() {
		return out, &RepoError{tGitFile}
	}
	if err := p.checkGitDir(qi, q, tGitNotMine, tGitWritable); err != nil {
		return out, err
	}
	core, err := p.readCore(filepath.Join(q, "config"))
	if err != nil {
		return out, err
	}
	if !core.bare {
		return out, &RepoError{tGitFile}
	}
	out.Form, out.Common = FormDotBare, foundCommon(q)
	return out, nil
}

// findNameGit is form 3: P itself, named name.git, a bare repository.
func (p *probe) findNameGit(out Found, fi fs.FileInfo) (Found, error) {
	dir := out.Dir
	if len(filepath.Base(dir)) <= len(".git") || !strings.EqualFold(filepath.Ext(dir), ".git") {
		return out, &RepoError{tRepoNotGit}
	}
	if hi, err := os.Lstat(filepath.Join(dir, "HEAD")); err != nil || !hi.Mode().IsRegular() {
		return out, &RepoError{tRepoNotGit}
	}
	for _, d := range []string{"objects", "refs"} {
		if di, err := os.Lstat(filepath.Join(dir, d)); err != nil || di.Mode()&fs.ModeSymlink != 0 || !di.IsDir() {
			return out, &RepoError{tRepoNotGit}
		}
	}
	if err := p.checkGitDir(fi, dir, tRepoNotMine, tGitWritable); err != nil {
		return out, err
	}
	core, err := p.readCore(filepath.Join(dir, "config"))
	if err != nil {
		return out, err
	}
	if !core.bare {
		return out, &RepoError{tRepoNotGit}
	}
	out.Form, out.Common = FormNameGit, foundCommon(dir)
	return out, nil
}

// readSmall reads p, looked at as fi: not a link (nor a FIFO waited on), the same regular
// file of the user's, at most max bytes, with no NUL.
func (pr *probe) readSmall(p string, fi fs.FileInfo, max int64) ([]byte, error) {
	b, _, err := safefile.ReadSeen(p, fi, pr.smallPolicy(max, errSwapped))
	return b, err
}

// smallPolicy is how a small file of git's is read: the user's regular file, at most max
// bytes, with no NUL. Every refusal is refused.
func (pr *probe) smallPolicy(max int64, refused error) safefile.Policy {
	return safefile.Policy{
		Max:   max,
		Owner: pr.mine,
		NoNUL: true,
		Errors: safefile.Errors{
			Link: refused, NotRegular: refused, Swapped: refused, NotMine: refused,
			Writable: refused, TooLarge: refused, NUL: refused,
		},
	}
}

// coreConfig is what yugao reads of a git config's [core] section.
type coreConfig struct {
	bare     bool // core.bare is true (the last one)
	badBare  bool // a core.bare is not a boolean git reads (git stops on it)
	worktree bool // core.worktree is set
}

var (
	anySection = regexp.MustCompile(`^\[\s*([A-Za-z0-9.-]+)(\s+"(?:[^"\\]|\\.)*")?\s*\]\s*(.*)$`)
	keyLine    = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*)\s*(?:=\s*(.*))?$`)
)

// readCore reads the [core] section of the git config at path as readGitHub reads one
// (at most 64 KiB, the user's regular file, no include followed). No config is an empty
// one; one that is there but cannot be read (a link, a FIFO, too large, another user's),
// a core.bare that is not a boolean and a core.worktree are a *RepoError: a config git
// reads otherwise would make the form found here wrong.
func (p *probe) readCore(path string) (coreConfig, error) {
	var out coreConfig
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxGitConfig {
		return out, &RepoError{tGitConfig}
	}
	b, err := p.readSmall(path, fi, maxGitConfig)
	if err != nil {
		return out, &RepoError{tGitConfig}
	}
	out = parseCore(b)
	switch {
	case out.worktree:
		return out, &RepoError{tCoreWorktree}
	case out.badBare:
		return out, &RepoError{tGitConfig}
	}
	return out, nil
}

// parseCore is the [core] section of a git config (design-bare.md 1 章): bare is true as
// git reads it (no value, true, yes, on, 1, in any case), the last one counting.
func parseCore(b []byte) coreConfig {
	var out coreConfig
	inCore := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 4096), maxGitConfig+1)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			m := anySection.FindStringSubmatch(line)
			inCore = m != nil && strings.EqualFold(m[1], "core") && m[2] == ""
			if m == nil || m[3] == "" {
				continue
			}
			line = m[3] // a key on the section's line
		}
		if !inCore {
			continue
		}
		m := keyLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		switch strings.ToLower(m[1]) {
		case "bare":
			if !strings.Contains(line, "=") {
				out.bare = true
				continue
			}
			v, ok := gitBool(configValue(m[2]))
			out.bare = v
			out.badBare = out.badBare || !ok // git stops on any one of them
		case "worktree":
			out.worktree = true
		}
	}
	return out
}

// gitBool reads a config value as git's git_config_bool does: true, yes, on and false,
// no, off, "" in any case, or else an integer (strtoimax's base 0: decimal, 0x hex, 0
// octal, a sign, and a unit k, m or g) that fits git's int, true when it is not 0. ok is
// false for any other value (git stops on it).
func gitBool(v string) (val, ok bool) {
	switch strings.ToLower(v) {
	case "true", "yes", "on":
		return true, true
	case "", "false", "no", "off":
		return false, true
	}
	factor := int64(1)
	switch v[len(v)-1] {
	case 'k', 'K':
		factor = 1 << 10
	case 'm', 'M':
		factor = 1 << 20
	case 'g', 'G':
		factor = 1 << 30
	}
	if factor > 1 {
		v = v[:len(v)-1]
	}
	digits := strings.TrimLeft(v, "+-")
	if len(v)-len(digits) > 1 || strings.ContainsRune(v, '_') || len(digits) > 1 && digits[0] == '0' && strings.ContainsAny(digits[1:2], "bBoO") {
		return false, false // strconv's base 0 reads these; strtoimax does not
	}
	n, err := strconv.ParseInt(v, 0, 64)
	if err != nil {
		return false, false
	}
	const maxInt = 1<<31 - 1
	if n > maxInt/factor || n < -maxInt/factor {
		return false, false
	}
	return n != 0, true
}

// CheckRepo checks name right under the folder as FindRepo does: only the normal form is a
// repository of a folder's registration (the bare forms are read through repos.toml). A
// name with nothing there is ErrMissing; one that may not be read a *RepoError.
func (f *Folder) CheckRepo(name string) error {
	if !ValidName(name) {
		return &RepoError{tRepoBadName}
	}
	r, err := f.p.findRepo(filepath.Join(f.path, name))
	if err != nil {
		return err
	}
	if r.Form != FormNormal {
		return &RepoError{tRepoBare}
	}
	return nil
}
