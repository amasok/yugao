package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/safefile"
)

// The git directory yugao makes for a git that reads or writes a work tree's files, or
// writes a ref (ADR 0118). The sandbox can write the repository's configuration at any time,
// so looking at it and then running git on the repository leaves a time in between. Here the
// two see the same thing:
//
//   - The settings are read once (readSettings, includes expanded), and what is checked is
//     what was read.
//   - git runs on a git directory in yugao's temporary folder whose config is written from
//     those same settings: of the repository's own, only the ones named in repoKeys, none of
//     which names a command; the user's as they are, without another read of their files
//     (one may include a file in the repository).
//   - The rest of the git directory is copied (tree), or, for a ref, is the repository's own
//     behind links (refs). The objects are the repository's.
//
// The repository's own config file is read by no git that runs filters or hooks, so nothing
// written to it after the read has an effect.

// setting is one setting as git config --list says it.
type setting struct {
	scope, origin, key, value string
	valued                    bool // "key = value", not the bare "key"
	inRepo                    bool // set in the repository (or by a file in it, included from outside)
}

// settings are git's settings for a git directory, read once.
type settings struct {
	gitDir string // the repository's git directory they were read for
	list   []setting
}

// readSettings reads the settings git has for gitDir (the common directory, or a worktree's,
// whose config.worktree is among them), includes expanded, in git's order. w is the work
// tree ("" for none): a file in it is the repository's.
func (r *Repo) readSettings(ctx context.Context, gitDir, w string) (*settings, error) {
	out, err := run(ctx, r.env, r.common, maxOutput, "--git-dir="+gitDir, "config", "--list", "--includes", "--show-scope", "--show-origin", "-z")
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(f)%3 != 0 {
		return nil, errors.New("cannot read the output of git config")
	}
	dirs := []string{r.common, r.dir}
	if filepath.Base(r.common) == ".git" {
		dirs = append(dirs, filepath.Dir(r.common))
	}
	if w != "" {
		dirs = append(dirs, w)
	}
	dirs = append(dirs, r.linkedTrees()...)
	s := &settings{gitDir: gitDir}
	inRepo := map[string]bool{}
	for i := 0; i < len(f); i += 3 {
		x := setting{scope: f[i], origin: f[i+1]}
		if x.scope == "command" {
			continue // yugao's own -c, given to each git again
		}
		x.key, x.value, x.valued = strings.Cut(f[i+2], "\n")
		x.inRepo = x.scope != "global" && x.scope != "system"
		if file, ok := strings.CutPrefix(x.origin, "file:"); ok && !x.inRepo {
			in, seen := inRepo[file]
			if !seen {
				in = !filepath.IsAbs(file) || inAny(file, dirs)
				inRepo[file] = in
			}
			x.inRepo = in
		}
		s.list = append(s.list, x)
	}
	return s, nil
}

// linkedTrees are the places of the repository's linked worktrees, as its record of them
// says: a file in one is the repository's.
func (r *Repo) linkedTrees() []string {
	es, _ := os.ReadDir(filepath.Join(r.common, "worktrees"))
	var out []string
	for _, e := range es {
		g := filepath.Join(r.common, "worktrees", e.Name())
		p, err := readPointer(filepath.Join(g, "gitdir"))
		if err == nil && !filepath.IsAbs(p) {
			p = filepath.Join(g, p) // worktree.useRelativePaths (git 2.48)
		}
		if err == nil && filepath.Base(p) == ".git" {
			out = append(out, filepath.Dir(p))
		}
	}
	return out
}

// commandSetting reports whether a setting runs a command in a work tree: a filter, lfs, a
// hook of the configuration, or an fsmonitor that is a command.
func commandSetting(key, value string) bool {
	k := strings.ToLower(key)
	switch {
	case strings.HasPrefix(k, "filter."), strings.HasPrefix(k, "lfs."), strings.HasPrefix(k, "hook."):
		return true
	case k == "core.fsmonitor":
		v := strings.ToLower(strings.TrimSpace(value))
		_, err := strconv.ParseBool(v)
		return err != nil && !slicesHas([]string{"", "yes", "no", "on", "off"}, v)
	}
	return false
}

// repoStop is the first setting of the repository's own that runs a command in a work tree;
// "" when none. The user's own (~/.gitconfig: git-lfs) are the user's word.
func (s *settings) repoStop() string {
	for _, x := range s.list {
		if x.inRepo && commandSetting(x.key, x.value) {
			return x.key
		}
	}
	return ""
}

// anyStop is the first setting that runs a command in a work tree, wherever it is set.
func (s *settings) anyStop() string {
	for _, x := range s.list {
		if commandSetting(x.key, x.value) {
			return x.key
		}
	}
	return ""
}

// ffStop is what the fast-forward's rules (outbox.FFStopped) say of the settings: the
// setting that keeps the work tree from moving, or "".
func (s *settings) ffStop() string {
	runs := make([]outbox.PushRun, 0, len(s.list))
	for _, x := range s.list {
		runs = append(runs, outbox.PushRun{Kind: outbox.RunConfig, Name: x.key, Value: x.value, Scope: x.scope, InRepo: x.inRepo})
	}
	all, w := outbox.FFStopped(runs)
	return firstOf(all, w)
}

// get is the last value of key (lowercase), "" when it is not set.
func (s *settings) get(key string) string {
	v := ""
	for _, x := range s.list {
		if strings.ToLower(x.key) == key {
			v = x.value
		}
	}
	return v
}

// forNewWorktree are the settings a worktree made now has, for its git directory gitDir:
// git worktree add gives it the config.worktree of where it runs, but for what says where
// the work tree is.
func (s *settings) forNewWorktree(gitDir string) *settings {
	out := &settings{gitDir: gitDir}
	for _, x := range s.list {
		if k := strings.ToLower(x.key); x.scope != "worktree" || k != "core.bare" && k != "core.worktree" {
			out.list = append(out.list, x)
		}
	}
	return out
}

// worktreeText is the config.worktree a worktree made now gets, "" for none: of the settings
// of s, which were checked, those the repository's own config.worktree says itself, and of
// them only the ones named in repoKeys. What it includes is not among them. The file is read
// here, without following a link, and git reads the bytes read, so where a setting is from
// does not rest on git's word for its file's name.
func (f *ffRun) worktreeText(ctx context.Context, s *settings) (string, error) {
	if !slices.ContainsFunc(s.list, func(x setting) bool { return x.scope == "worktree" }) {
		return "", nil // none, or git does not read the file (extensions.worktreeConfig)
	}
	own := map[string]bool{}
	if err := f.ownSettings(ctx, own, f.r.common, "config.worktree"); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, x := range s.list {
		if x.scope == "worktree" && own[x.listed()] && repoKeys.MatchString(strings.ToLower(x.key)) {
			writeSetting(&b, x)
		}
	}
	return b.String(), nil
}

// listed is x as git config --list -z has it.
func (x setting) listed() string {
	if x.valued {
		return x.key + "\n" + x.value
	}
	return x.key
}

// ownSettings adds to own the settings (listed) that the config file name of git directory
// dir says itself, those it includes left out: none when it is not there or is a link.
func (f *ffRun) ownSettings(ctx context.Context, own map[string]bool, dir, name string) error {
	raw, _, err := readOwn(dir, name, maxOutput)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, safefile.ErrLink) {
		return nil
	} else if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	out, err := f.git(ctx, ffLocalTimeout, f.r.common, "", true, bytes.NewReader(raw), "config", "--file", "-", "--no-includes", "--list", "-z")
	if err != nil {
		return err
	}
	for _, kv := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		own[kv] = true
	}
	return nil
}

// identityKeys are the settings that say who the user is: git writes them in the reflogs.
var identityKeys = regexp.MustCompile(`^(user|author|committer)\.`)

// ownIdentity is s, read for git directory gitDir, with who the user is only as the user's
// own settings or the repository's config files themselves say it, not a file those include.
func (f *ffRun) ownIdentity(ctx context.Context, s *settings, gitDir string) (*settings, error) {
	other := func(x setting) bool { return x.inRepo && identityKeys.MatchString(strings.ToLower(x.key)) }
	if !slices.ContainsFunc(s.list, other) {
		return s, nil
	}
	own := map[string]bool{}
	if err := errors.Join(f.ownSettings(ctx, own, f.r.common, "config"), f.ownSettings(ctx, own, gitDir, "config.worktree")); err != nil {
		return nil, err
	}
	out := &settings{gitDir: s.gitDir}
	for _, x := range s.list {
		if !other(x) || own[x.listed()] {
			out.list = append(out.list, x)
		}
	}
	return out, nil
}

// committer are the variables that say who s says commits, but for one the user's
// environment has. A git that git worktree add runs in the new worktree reads the
// repository's settings, not s: it goes by these. One s does not say is given empty (git
// takes the login name then, and no address).
func (f *ffRun) committer(s *settings) []string {
	var vars []string
	for _, x := range []struct{ name, value string }{
		{"GIT_COMMITTER_NAME", firstOf(s.get("committer.name"), s.get("user.name"))},
		{"GIT_COMMITTER_EMAIL", firstOf(firstOf(s.get("committer.email"), s.get("user.email")), env.Get(f.env, "EMAIL"))},
	} {
		if _, ok := f.env.Lookup(x.name); !ok {
			vars = append(vars, x.name+"="+x.value)
		}
	}
	return vars
}

// outsideText is a config file of the user's settings alone: none of the repository's, nor
// of a file in it that the user's include.
func (s *settings) outsideText() string {
	var b strings.Builder
	for _, x := range s.list {
		if !x.inRepo && !notCopied.MatchString(strings.ToLower(x.key)) {
			writeSetting(&b, x)
		}
	}
	return b.String()
}

// repoKeys are the settings of the repository's own that git is given (lowercase): how files
// are compared and written, the sparse checkout, how refs and reflogs are written, who the
// user is, and where git-lfs of the user's asks for its files. None names a command, a
// credential helper or another place for the work tree. One not here is not used.
var repoKeys = regexp.MustCompile(`^(` +
	`core\.(autocrlf|eol|safecrlf|checkroundtripencoding|filemode|ignorecase|precomposeunicode|trustctime|checkstat|bare|` +
	`sparsecheckout|sparsecheckoutcone|excludesfile|attributesfile|bigfilethreshold|longpaths|logallrefupdates|sharedrepository)` +
	`|index\.(sparse|version|threads|skiphash)|sparse\.expectfilesoutsideofpatterns` +
	`|(user|author|committer)\.(name|email|useconfigonly)` +
	`|(?s:branch\..*)\.(remote|merge)|(?s:remote\..*)\.(url|lfsurl)|remote\.lfsdefault)$`)

// notCopied are the user's settings not given: expanded already, or about another git
// directory than the one yugao makes.
var notCopied = regexp.MustCompile(`^(include\.|includeif\.|extensions\.|core\.(repositoryformatversion|worktree)$)`)

// writeSetting writes x as a config file has it.
func writeSetting(b *strings.Builder, x setting) {
	first, last := strings.IndexByte(x.key, '.'), strings.LastIndexByte(x.key, '.')
	if first < 0 {
		return
	}
	b.WriteString("[" + x.key[:first])
	if first != last {
		b.WriteString(` "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(x.key[first+1:last]) + `"`)
	}
	b.WriteString("]\n\t" + x.key[last+1:])
	if x.valued {
		b.WriteString(` = "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(x.value) + `"`)
	}
	b.WriteString("\n")
}

// text is the config file git is given. common is the repository's common directory.
func (s *settings) text(common string) string {
	var b strings.Builder
	line := func(x setting) { writeSetting(&b, x) }
	version := "0"
	for _, x := range []struct{ key, value string }{{"extensions.objectformat", "sha256"}, {"extensions.refstorage", "reftable"}} {
		if strings.EqualFold(s.get(x.key), x.value) {
			version = "1"
			line(setting{key: x.key, value: x.value, valued: true})
		}
	}
	line(setting{key: "core.repositoryformatversion", value: version, valued: true})
	storage := filepath.Join(common, "lfs")
	for _, x := range s.list {
		k := strings.ToLower(x.key)
		if notCopied.MatchString(k) || x.inRepo && !repoKeys.MatchString(k) {
			continue
		}
		if k == "lfs.storage" && x.value != "" {
			if storage = x.value; !filepath.IsAbs(storage) && !strings.HasPrefix(storage, "~") {
				storage = filepath.Join(common, storage)
			}
			continue
		}
		line(x)
	}
	// git-lfs keeps its files in the git directory unless told: the repository's, not the one
	// made here.
	line(setting{key: "lfs.storage", value: storage, valued: true})
	return b.String()
}

const (
	maxInfoFile  = 64 << 20 // info/exclude and the like
	maxIndexFile = 1 << 30
)

// copyIn copies the file at src, which may not be there, to dst with its time: git tells by
// the index's time which files to read again. A link is followed as git does: dst is only
// for a file in yugao's temporary folder that git does not copy on (readOwn is for the rest).
func copyIn(src, dst string, limit int64) error {
	_, err := copyRead(src, dst, limit)
	return err
}

// copyRead is copyIn, and gives what was copied (nil when src is not there).
func copyRead(src, dst string, limit int64) ([]byte, error) {
	b, fi, err := safefile.Read(src, safefile.Policy{Max: limit, FollowLink: true, Retry: 2})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(src), err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return nil, err
	}
	return b, os.Chtimes(dst, fi.ModTime(), fi.ModTime())
}

// readOwn reads the file name (with slashes) of git directory dir when it is a plain file in
// dir: a link is safefile.ErrLink, and a folder on the way that leads out of dir is an error
// too. It is for what is written in the repository again.
func readOwn(dir, name string, limit int64) ([]byte, os.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return safefile.ReadIn(root, filepath.FromSlash(name), safefile.Policy{Max: limit, Retry: 2})
}

// sharedIndexes are the names among es of the shared index that index, a split one, is over:
// its "link" extension has the oid (four letters, the size, the oid's bytes). Those letters
// may be in a file's name too: then nothing, or one more of the names, is found by it.
func sharedIndexes(index []byte, es []os.DirEntry) []string {
	there := map[string]bool{}
	for _, e := range es {
		if oid, ok := strings.CutPrefix(e.Name(), "sharedindex."); ok && validOID(oid) {
			there[oid] = true
		}
	}
	var out []string
	for len(there) > 0 {
		i := bytes.Index(index, []byte("link"))
		if i < 0 {
			break
		}
		index = index[i+4:]
		for _, n := range []int{20, 32} {
			if len(index) < 4+n {
				continue
			}
			if oid := hex.EncodeToString(index[4 : 4+n]); there[oid] {
				delete(there, oid)
				out = append(out, "sharedindex."+oid)
			}
		}
	}
	return out
}

// newGitDir makes a git directory with s's config and HEAD head ("ref: refs/…" or an oid).
func (f *ffRun) newGitDir(s *settings, head string) (string, error) {
	empty := filepath.Join(f.root, "no-config")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(f.root, "git-")
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(filepath.Join(dir, "info"), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(s.text(f.r.common)), 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "HEAD"), []byte(head+"\n"), 0o600); err != nil {
		return "", err
	}
	f.setVars(dir, onlyItsConfig(filepath.Join(f.r.common, "objects"), empty))
	return dir, nil
}

// setVars gives vars to every git on git directory dir from now on.
func (f *ffRun) setVars(dir string, vars []string) {
	if f.vars == nil {
		f.vars = map[string][]string{}
	}
	f.vars[dir] = vars
}

// tree makes the git directory for a git on a work tree whose git directory is s.gitDir,
// with HEAD at commit head and copies of the index and of what says which files are looked
// at. What git writes there (HEAD, the index) does not reach the repository.
func (f *ffRun) tree(s *settings, head string) (string, error) {
	if !validOID(head) {
		return "", fmt.Errorf("%w: the work tree's commit", ErrInvalid)
	}
	dir, err := f.newGitDir(s, head)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(dir, "refs", "heads"), 0o700); err != nil {
		return "", err
	}
	for _, x := range []struct {
		from, name string
		limit      int64
	}{
		// The attributes choose only among the filters of the config made here.
		{f.r.common, "info/exclude", maxInfoFile}, {f.r.common, "info/attributes", maxInfoFile}, {f.r.common, "shallow", maxInfoFile},
		{s.gitDir, "info/sparse-checkout", maxInfoFile},
	} {
		name := filepath.FromSlash(x.name)
		if err := copyIn(filepath.Join(x.from, name), filepath.Join(dir, name), x.limit); err != nil {
			return "", err
		}
	}
	index, err := copyRead(filepath.Join(s.gitDir, "index"), filepath.Join(dir, "index"), maxIndexFile)
	if err != nil {
		return "", err
	}
	// A split index's other half: the one it names (git keeps older ones for two weeks), all
	// that is copied within one bound.
	es, err := os.ReadDir(s.gitDir)
	if err != nil {
		return "", err
	}
	left := int64(maxIndexFile)
	for _, name := range sharedIndexes(index, es) {
		b, err := copyRead(filepath.Join(s.gitDir, name), filepath.Join(dir, name), max(left, 1))
		if err != nil {
			return "", err
		}
		left -= int64(len(b))
	}
	return dir, nil
}

// useIndex makes the gits on git directory dir (tree's) read and write the index at path,
// under git's own lock (path.lock).
func (f *ffRun) useIndex(dir, path string) {
	f.vars[dir] = append(f.vars[dir], indexAt(path))
}

// refs is the git directory for writing the refs of gitDir (the common directory or a
// worktree's): its config is made from the settings read once, and its refs and reflogs are
// links to the repository's own, locked and written as ever. A hook of the repository's
// configuration (hook.<name>.command, git 2.54) is not in that config, so none runs.
//
// Windows lets only some users make links: git runs on gitDir itself there.
func (f *ffRun) refs(ctx context.Context, gitDir string) (string, error) {
	if runtime.GOOS == "windows" || f.r.noLinks {
		return gitDir, nil
	}
	head, err := readPointer(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", fmt.Errorf("HEAD: %w", err)
	}
	if ref, ok := strings.CutPrefix(head, "ref: "); !validOID(head) && !(ok && strings.HasPrefix(ref, "refs/")) {
		return "", errors.New("HEAD names no ref and no commit")
	}
	if dir := f.refDirs[gitDir]; dir != "" {
		// HEAD as it is now: git writes its reflog too when it is on the branch moved.
		return dir, os.WriteFile(filepath.Join(dir, "HEAD"), []byte(head+"\n"), 0o600)
	}
	s, err := f.r.readSettings(ctx, gitDir, "")
	if err != nil {
		return "", err
	}
	if s, err = f.ownIdentity(ctx, s, gitDir); err != nil {
		return "", err
	}
	dir, err := f.newGitDir(s, head)
	if err != nil {
		return "", err
	}
	f.vars[dir] = append(f.vars[dir], f.committer(s)...)
	common := f.r.common
	for _, d := range []string{filepath.Join(common, "logs", "refs"), filepath.Join(gitDir, "logs"), filepath.Join(dir, "logs")} {
		if err := os.MkdirAll(d, 0o777); err != nil {
			return "", err
		}
	}
	for name, to := range map[string]string{
		"refs": filepath.Join(common, "refs"), "packed-refs": filepath.Join(common, "packed-refs"),
		"reftable": filepath.Join(common, "reftable"), "shallow": filepath.Join(common, "shallow"),
		"logs/refs": filepath.Join(common, "logs", "refs"), "logs/HEAD": filepath.Join(gitDir, "logs", "HEAD"),
	} {
		if err := os.Symlink(to, filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			return "", err
		}
	}
	if f.refDirs == nil {
		f.refDirs = map[string]string{}
	}
	f.refDirs[gitDir] = dir
	return dir, nil
}

// updateRef runs git update-ref with args on the refs of gitDir (refs): the one way yugao
// writes a ref of the repository, but for a push.
func (f *ffRun) updateRef(ctx context.Context, gitDir string, args ...string) error {
	dir, err := f.refs(ctx, gitDir)
	if err != nil {
		return err
	}
	_, err = f.local(ctx, dir, append([]string{"update-ref"}, args...)...)
	return err
}

// heldRef is a move of a ref that is prepared: git holds the ref's lock, with its old value
// checked, until commit or drop.
type heldRef struct {
	in     io.WriteCloser
	out    *bufio.Reader
	wait   func() error
	errOut *capped
	cancel context.CancelFunc
}

// holdRef prepares the move of ref from old to oid, with msg in the reflog. Nothing else can
// move ref until commit or drop, one of which must be called; limit bounds the whole.
func (f *ffRun) holdRef(ctx context.Context, limit time.Duration, gitDir, msg, ref, oid, old string) (*heldRef, error) {
	dir, err := f.refs(ctx, gitDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	c, err := f.cmd(ctx, dir, "", true, "update-ref", "-m", msg, "--stdin")
	if err != nil {
		cancel()
		return nil, err
	}
	h := &heldRef{errOut: &capped{max: maxNetStderr}, wait: c.Wait, cancel: cancel}
	c.Stderr = h.errOut
	if h.in, err = c.StdinPipe(); err != nil {
		cancel()
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	h.out = bufio.NewReader(io.LimitReader(out, maxPointer))
	if err := c.Start(); err != nil {
		cancel()
		return nil, err
	}
	if err := h.say("start\nupdate "+ref+" "+oid+" "+old+"\nprepare\n", "start: ok", "prepare: ok"); err != nil {
		return nil, h.end(err)
	}
	return h, nil
}

// say writes to git and reads the answers wanted.
func (h *heldRef) say(words string, want ...string) error {
	if _, err := io.WriteString(h.in, words); err != nil {
		return err
	}
	for _, w := range want {
		if got, err := h.out.ReadString('\n'); err != nil {
			return err
		} else if strings.TrimSpace(got) != w {
			return fmt.Errorf("git update-ref said %q", clipMsg(oneLine(got)))
		}
	}
	return nil
}

// end closes git's input (what is not committed is dropped) and waits for it. The error is
// git's words when err is not nil.
func (h *heldRef) end(err error) error {
	defer h.cancel()
	h.in.Close()
	werr := h.wait()
	if err == nil {
		err = werr
	}
	if err == nil {
		return nil
	}
	return &gitErr{exit: exitCode(werr), msg: clipMsg("git update-ref: " + firstOf(oneLine(h.errOut.buf.String()), err.Error()))}
}

func (h *heldRef) commit() error { return h.end(h.say("commit\n", "commit: ok")) }

func (h *heldRef) drop() { _ = h.end(nil) }
