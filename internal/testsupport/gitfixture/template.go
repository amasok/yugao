package gitfixture

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

// template is the repository New copies (Issue #149), made once for an environment.
type template struct {
	once sync.Once
	dir  string // its working tree; "" when it could not be made
}

// templates are the templates made so far, by the environment they were made in (envKey).
var (
	templatesMu sync.Mutex
	templates   = map[string]*template{}
)

// envKey is the part of the environment that makes git's init, add and commit come out
// differently: every GIT_ variable (the author, the dates, the settings), and HOME,
// XDG_CONFIG_HOME and PATH. A test that changes one of them (with t.Setenv) gets a template
// of its own. ok is false when one of the variables that point git at another repository
// (unset) is set: New then runs git as it always did.
func envKey() (key string, ok bool) {
	for _, k := range unset {
		if _, set := os.LookupEnv(k); set {
			return "", false
		}
	}
	var kv []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "GIT_") || k == "HOME" || k == "XDG_CONFIG_HOME" || k == "PATH" {
			kv = append(kv, e)
		}
	}
	sort.Strings(kv)
	return strings.Join(kv, "\x00"), true
}

// templateFor is the working tree of the template for the current environment, made on
// the first call. It lives in testguard's private directory, which the test binary removes
// when its tests are done (testguard.Run), not in a test's TempDir. ok is false when there
// is none (no private directory, or git failed): New then makes the repository itself.
func templateFor() (dir string, ok bool) {
	base := testguard.Dir()
	if base == "" {
		return "", false
	}
	key, ok := envKey()
	if !ok {
		return "", false
	}
	templatesMu.Lock()
	t := templates[key]
	if t == nil {
		t = &template{}
		templates[key] = t
	}
	templatesMu.Unlock()
	t.once.Do(func() { t.dir = makeTemplate(base) })
	return t.dir, t.dir != ""
}

// prepared are the repositories Prepared made so far, by name and environment.
var (
	preparedMu sync.Mutex
	prepared   = map[string]*template{}
)

// Prepared is New with build run on it, for a fixture whose commits many tests make the
// same (Issue #149): the first test that asks for name builds it on its own New and gets
// that, and a copy of it is kept (in testguard's private directory) for the later tests,
// which get a copy of the copy with its index refreshed, as New does. A repository is kept
// per environment, as New's template is (envKey); without one (or when build failed) each
// test builds its own.
//
// build must make the same repository whatever test runs it, from nothing but r: commits
// at the fixed dates (or r.Date), no path of the test's in what it writes.
func Prepared(tb testing.TB, name string, build func(r *Repo)) *Repo {
	tb.Helper()
	key, ok := envKey()
	base := testguard.Dir()
	if !ok || base == "" {
		r := New(tb)
		build(r)
		return r
	}
	preparedMu.Lock()
	p := prepared[name+"\x00"+key]
	if p == nil {
		p = &template{}
		prepared[name+"\x00"+key] = p
	}
	preparedMu.Unlock()
	var built *Repo
	p.once.Do(func() {
		built = New(tb)
		build(built)
		p.dir = keep(base, built.Dir)
	})
	switch {
	case built != nil:
		return built
	case p.dir == "":
		r := New(tb)
		build(r)
		return r
	}
	Env(tb)
	dir, err := filepath.EvalSymlinks(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	r := &Repo{tb: tb, Dir: filepath.Join(dir, "repo")}
	if err := copyTree(p.dir, r.Dir); err != nil {
		tb.Fatal(err)
	}
	r.Git("update-index", "-q", "--refresh")
	return r
}

// keep copies the repository at dir under base, and returns the copy's working tree ("" on
// an error, or when a file of the repository names dir: a copy elsewhere would be wrong).
func keep(base, dir string) string {
	tmp, err := os.MkdirTemp(base, "prepared-")
	if err != nil {
		return ""
	}
	to := filepath.Join(tmp, "repo")
	if copyTree(dir, to) != nil {
		return ""
	}
	named := false
	err = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(string(b), dir) {
			named = true
		}
		return err
	})
	if err != nil || named {
		return ""
	}
	return to
}

// makeTemplate makes the template under base as New made every repository before: git
// init on main, README, git add -A and git commit of "init". It returns "" on an error.
func makeTemplate(base string) string {
	tmp, err := os.MkdirTemp(base, "gitfixture-")
	if err != nil {
		return ""
	}
	if tmp, err = filepath.EvalSymlinks(tmp); err != nil {
		return ""
	}
	dir := filepath.Join(tmp, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		return ""
	}
	run := func(stdin string, args ...string) error {
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Stdin = strings.NewReader(stdin)
		return c.Run()
	}
	if run("", "init", "-q", "-b", "main") != nil {
		return ""
	}
	if os.WriteFile(filepath.Join(dir, "README"), []byte("readme\n"), 0o644) != nil {
		return ""
	}
	if run("", "add", "-A") != nil || run("init", "commit", "-q", "--allow-empty", "-F", "-") != nil {
		return ""
	}
	return dir
}

// CopyTree copies the folder src to dst (which must not exist), keeping the files' and
// folders' permissions and the symbolic links as they are, in the test's process (no cp):
// for a test's fixture made once and copied (Issue #149). Other kinds of files (a FIFO, a
// socket) are left out. The files' times are not kept: refresh a repository's index after.
func CopyTree(src, dst string) error { return copyTree(src, dst) }

// copyTree is CopyTree.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.Mkdir(to, info.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		case d.Type().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return writeFile(to, data, info.Mode().Perm())
		default:
			return nil
		}
	})
}

// writeFile writes a new file. One that may be run (the hooks) is written holding
// syscall.ForkLock for reading, as testenv.WriteFile does (Issue #127): a child forked
// while it is open for writing would hold it until it execs, and running it would fail
// with ETXTBSY on Linux in the meantime.
func writeFile(path string, data []byte, perm os.FileMode) error {
	if perm&0o111 != 0 {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err1 := f.Close(); err == nil {
		err = err1
	}
	return err
}
