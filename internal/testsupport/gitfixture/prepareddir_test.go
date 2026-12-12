package gitfixture_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// buildFolder is a build for PreparedDir: two files, one of them naming root.
func buildFolder(root string, runs *atomic.Int32) func() string {
	return func() string {
		runs.Add(1)
		os.MkdirAll(filepath.Join(root, "a", "logs"), 0o755)
		os.WriteFile(filepath.Join(root, "a", "plain"), []byte("plain\n"), 0o644)
		os.WriteFile(filepath.Join(root, "a", "logs", "HEAD"), []byte("from "+root+"/x\n"), 0o600)
		return "meta"
	}
}

func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// filesOf are the files under root with their modes and contents, root's path written as
// ROOT.
func filesOf(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fi, _ := d.Info()
		b, _ := os.ReadFile(p)
		out[rel] = fi.Mode().String() + " " + strings.ReplaceAll(string(b), root, "ROOT")
		return nil
	})
	return out
}

// The build runs once; a later test's folder holds the same files with the same modes,
// the relocated one naming its own folder, and the build's meta; a change in one copy
// reaches no other.
func TestPreparedDirIsTheBuild(t *testing.T) {
	var runs atomic.Int32
	first := realTemp(t)
	meta, copied := gitfixture.PreparedDir(t, t.Name(), first, []string{"a/logs/"}, buildFolder(first, &runs))
	if meta != "meta" || copied {
		t.Fatalf("first = %q, copied %v", meta, copied)
	}
	want := filesOf(t, first)
	var copies []string
	for range 2 {
		root := realTemp(t)
		meta, copied := gitfixture.PreparedDir(t, t.Name(), root, []string{"a/logs/"}, buildFolder(root, &runs))
		if meta != "meta" || !copied {
			t.Fatalf("copy = %q, copied %v", meta, copied)
		}
		got := filesOf(t, root)
		if len(got) != len(want) {
			t.Fatalf("files = %v, want %v", got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %q, want %q", k, got[k], v)
			}
		}
		if b, _ := os.ReadFile(filepath.Join(root, "a", "logs", "HEAD")); strings.Contains(string(b), first) {
			t.Errorf("the copy names the build's folder: %q", b)
		}
		os.WriteFile(filepath.Join(root, "a", "plain"), []byte("changed\n"), 0o644)
		copies = append(copies, root)
	}
	if runs.Load() != 1 {
		t.Errorf("build ran %d times", runs.Load())
	}
	if b, _ := os.ReadFile(filepath.Join(first, "a", "plain")); string(b) != "plain\n" {
		t.Errorf("the build's folder changed: %q", b)
	}
	if copies[0] == copies[1] {
		t.Error("two tests share a folder")
	}
}

// A file that names the build's folder and is not to be relocated: nothing is kept, and
// each test runs the build itself.
func TestPreparedDirNotKeptWhenAFileNamesTheFolder(t *testing.T) {
	var runs atomic.Int32
	for range 3 {
		root := realTemp(t)
		if _, copied := gitfixture.PreparedDir(t, t.Name(), root, []string{"a/other"}, buildFolder(root, &runs)); copied {
			t.Fatal("copied although a/logs/HEAD names the build's folder")
		}
	}
	if runs.Load() != 3 {
		t.Errorf("build ran %d times, want 3", runs.Load())
	}
}

// A link into the build's folder is not copied for another test: it would lead there.
func TestPreparedDirNotKeptWithALinkIntoTheFolder(t *testing.T) {
	var runs atomic.Int32
	for range 2 {
		root := realTemp(t)
		build := func() string {
			buildFolder(root, &runs)()
			if err := os.Symlink(filepath.Join(root, "a", "plain"), filepath.Join(root, "link")); err != nil {
				t.Fatal(err)
			}
			return ""
		}
		if _, copied := gitfixture.PreparedDir(t, t.Name(), root, []string{"a/logs/"}, build); copied {
			t.Fatal("copied a link into the build's folder")
		}
	}
	if runs.Load() != 2 {
		t.Errorf("build ran %d times, want 2", runs.Load())
	}
}
