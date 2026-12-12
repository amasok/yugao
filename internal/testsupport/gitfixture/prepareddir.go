package gitfixture

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

// preparedDir is a folder PreparedDir keeps: its copy and what the build gave.
type preparedDir struct {
	once  sync.Once
	dir   string   // the copy; "" when there is none
	from  string   // the root it was built in
	named []string // the copy's files that name from, relative to it with /
	meta  string
}

var (
	preparedDirsMu sync.Mutex
	preparedDirs   = map[string]*preparedDir{}
)

// PreparedDir is Prepared for a folder of the test's own that holds more than a repository
// (a repository with its remote and a clone of it, say), for a fixture many tests build
// the same (Issue #149). root is the test's empty folder (its real path). The first test
// that asks for name runs build, which makes the state under root and returns what the
// test needs to know of it (meta: the oids it made, say), and a copy is kept in
// testguard's private directory; a later test gets a copy of it under its root, with the
// files that named the build's root rewritten to name its root, and the build's meta. It
// returns meta, and whether root got a copy: then the caller refreshes the indexes of the
// copy's repositories, as Prepared does, since the files' times and inodes are new.
//
// relocate are the files that may name the build's root (text files: a clone's config and
// its reflogs, say), relative to root with /; one ending with / covers the files under
// that folder. A copy is kept per environment, as Prepared's (envKey), and only when no
// other file names the build's root: otherwise (and without a private directory, or when
// build failed) each test runs build itself. build must make the same state whatever test
// runs it, from nothing but root.
func PreparedDir(tb testing.TB, name, root string, relocate []string, build func() string) (meta string, copied bool) {
	tb.Helper()
	key, ok := envKey()
	base := testguard.Dir()
	if !ok || base == "" {
		return build(), false
	}
	preparedDirsMu.Lock()
	p := preparedDirs[name+"\x00"+key]
	if p == nil {
		p = &preparedDir{}
		preparedDirs[name+"\x00"+key] = p
	}
	preparedDirsMu.Unlock()
	ran := false
	p.once.Do(func() {
		ran = true
		p.meta = build()
		p.from = root
		var err error
		if p.dir, p.named, err = keepDir(base, root, relocate); err != nil {
			tb.Logf("gitfixture: %s not kept, every test builds its own: %v", name, err)
		}
	})
	switch {
	case ran:
		return p.meta, false
	case p.dir == "":
		return build(), false
	}
	if err := copyInto(p.dir, root); err != nil {
		tb.Fatal(err)
	}
	for _, rel := range p.named {
		path := filepath.Join(root, filepath.FromSlash(rel))
		fi, err := os.Lstat(path)
		if err != nil {
			tb.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(path, bytes.ReplaceAll(b, []byte(p.from), []byte(root)), fi.Mode().Perm()); err != nil {
			tb.Fatal(err)
		}
	}
	return p.meta, true
}

// keepDir copies root under base, and returns the copy and its files that name root (an
// error when it could not copy, or when a file that relocate does not cover names root).
func keepDir(base, root string, relocate []string) (string, []string, error) {
	tmp, err := os.MkdirTemp(base, "prepared-dir-")
	if err != nil {
		return "", nil, err
	}
	to := filepath.Join(tmp, "root")
	if err := os.Mkdir(to, 0o700); err != nil {
		return "", nil, err
	}
	if err := copyInto(root, to); err != nil {
		return "", nil, err
	}
	var named []string
	err = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// A link into the build's folder would lead a copy back there.
			link, err := os.Readlink(p)
			if err == nil && strings.Contains(link, root) {
				return errors.New(p + " links into the build's folder")
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(to, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte(root)) {
			return err
		}
		if !slices.ContainsFunc(relocate, func(r string) bool {
			return r == rel || strings.HasSuffix(r, "/") && strings.HasPrefix(rel, r)
		}) {
			return errors.New(rel + " names the build's folder")
		}
		named = append(named, rel)
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return to, named, nil
}

// copyInto copies what is in the folder src into the folder dst, which exists.
func copyInto(src, dst string) error {
	es, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range es {
		if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
