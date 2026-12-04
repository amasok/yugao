package gitrepo

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A file's blob is read with GIT_NO_LAZY_FETCH=1, whatever this process's environment
// says; the other reads leave it as it is.
func TestNoLazyFetchInEnvironment(t *testing.T) {
	r := gitfixture.New(t)
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	pe := []string{"-c", "alias.pe=!printenv GIT_NO_LAZY_FETCH", "pe"}
	if out, err := runNoFetch(ctx, r.Dir, maxOutput, pe...); err != nil || string(out) != "1\n" {
		t.Errorf("file read: GIT_NO_LAZY_FETCH = %q, %v; want 1", out, err)
	}
	if out, err := run(ctx, r.Dir, maxOutput, pe...); err != nil || string(out) != "0\n" {
		t.Errorf("other read: GIT_NO_LAZY_FETCH = %q, %v; want the environment's 0", out, err)
	}
}

// In a partial clone, File and FileSize do not fetch a blob the clone left out from its
// remote (git 2.44 and later read GIT_NO_LAZY_FETCH); a diff still does (it needs the
// merge-base's blobs, which a blob:none clone did not check out).
func TestFileDoesNotFetchInPartialClone(t *testing.T) {
	if !gitAtLeast(t, 2, 44) {
		t.Skip("git before 2.44 does not read GIT_NO_LAZY_FETCH")
	}
	src := gitfixture.New(t)
	src.Write("a.txt", "secret\n")
	oid := src.Commit("a")
	src.Git("config", "uploadpack.allowFilter", "true")
	dst := filepath.Join(t.TempDir(), "clone")
	src.Git("clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+src.Dir, dst)
	repo, err := Open(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := repo.File(ctx, oid, "a.txt", 100); err == nil {
		t.Fatalf("File fetched the blob from the remote: %q", b)
	}
	if n, err := repo.FileSize(ctx, oid, "a.txt"); err == nil {
		t.Fatalf("FileSize fetched the blob from the remote: %d", n)
	}
	// The blob is still not in the clone.
	missing, err := runNoFetch(ctx, dst, maxOutput, "rev-list", "--objects", "--missing=print", oid)
	if err != nil || !strings.Contains(string(missing), "?") {
		t.Errorf("rev-list --missing=print = %q, %v; want the blob missing", missing, err)
	}
	// A diff fetches what it needs.
	files, err := repo.Diff(ctx, src.OID(oid+"^"), oid)
	if err != nil || len(files) != 1 || files[0].Path != "a.txt" {
		t.Errorf("Diff in the partial clone = %+v, %v", files, err)
	}
}

// gitAtLeast reports whether the git on PATH is at least major.minor.
func gitAtLeast(t *testing.T, major, minor int) bool {
	t.Helper()
	out, err := run(ctx, "", maxOutput, "version")
	if err != nil {
		t.Fatal(err)
	}
	var ma, mi int
	if _, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimSpace(string(out)), "git version "), "%d.%d", &ma, &mi); err != nil {
		t.Fatalf("git version %q: %v", out, err)
	}
	return ma > major || ma == major && mi >= minor
}

func TestFileReadsTheBlobAsGitKeepsIt(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("docs/a.md", "# a\r\n\r\nb\n")
	// A filter and a text conversion the repository asks for are not run.
	r.Write(".gitattributes", "*.md filter=evil diff=evil\n")
	r.Git("config", "filter.evil.smudge", "echo SMUDGED")
	r.Git("config", "diff.evil.textconv", "echo TEXTCONV")
	oid := r.Commit("docs")
	repo, err := Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	n, err := repo.FileSize(ctx, oid, "docs/a.md")
	if err != nil || n != 9 {
		t.Fatalf("FileSize = %d, %v", n, err)
	}
	b, err := repo.File(ctx, oid, "docs/a.md", 9)
	if err != nil || string(b) != "# a\r\n\r\nb\n" {
		t.Fatalf("File = %q, %v", b, err)
	}
	if _, err := repo.File(ctx, oid, "docs/a.md", 8); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("File over the limit: %v", err)
	}
	// A directory is not a file.
	if _, err := repo.File(ctx, oid, "docs", 1<<20); err == nil {
		t.Error("File of a directory worked")
	}
	if _, err := repo.File(ctx, oid, "missing.md", 1<<20); err == nil {
		t.Error("File of a missing path worked")
	}
}

func TestFileRefusesBadSpecs(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.md", "a\n")
	oid := r.Commit("a")
	repo, err := Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ oid, path string }{
		{"HEAD", "a.md"},
		{oid, ""},
		{oid, "./a.md"},
		{oid, "../a.md"},
		{oid, "/a.md"},
		{oid, "."},
		{oid, "a.md\nb"},
		{oid, "a\x00.md"},
		{"--output=/tmp/x", "a.md"},
	} {
		if _, err := repo.File(ctx, c.oid, c.path, 1<<20); err == nil || !strings.Contains(err.Error(), "正しくありません") {
			t.Errorf("File(%q, %q) = %v", c.oid, c.path, err)
		}
		if _, err := repo.FileSize(ctx, c.oid, c.path); err == nil || !strings.Contains(err.Error(), "正しくありません") {
			t.Errorf("FileSize(%q, %q) = %v", c.oid, c.path, err)
		}
	}
}
