package gitrepo

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Every read runs with GIT_NO_LAZY_FETCH=1 and GIT_ALLOW_PROTOCOL=none, whatever this
// process's environment says (#49).
func TestNoLazyFetchInEnvironment(t *testing.T) {
	r := gitfixture.New(t)
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh")
	for _, v := range []struct{ name, want string }{{"GIT_NO_LAZY_FETCH", "1\n"}, {"GIT_ALLOW_PROTOCOL", "none\n"}} {
		pe := []string{"-c", "alias.pe=!printenv " + v.name, "pe"}
		if out, err := run(ctx, osEnv, r.Dir, maxOutput, pe...); err != nil || string(out) != v.want {
			t.Errorf("run: %s = %q, %v; want %q", v.name, out, err, v.want)
		}
		if out, err := runC(ctx, osEnv, r.Dir, maxOutput, pe...); err != nil || string(out) != v.want {
			t.Errorf("runC: %s = %q, %v; want %q", v.name, out, err, v.want)
		}
	}
}

// In a partial clone, File, FileSize and Diff do not fetch a blob the clone left out from
// its remote (with any git: GIT_ALLOW_PROTOCOL=none stops the fetch where
// GIT_NO_LAZY_FETCH is not read); they say it must be fetched first.
func TestFileDoesNotFetchInPartialClone(t *testing.T) {
	src := gitfixture.New(t)
	src.Write("a.txt", "secret\n")
	oid := src.Commit("a")
	src.Git("config", "uploadpack.allowFilter", "true")
	dst := filepath.Join(t.TempDir(), "clone")
	src.Git("clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+src.Dir, dst)
	repo, err := Open(ctx, osEnv, dst)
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
	// A diff does not fetch what it needs either.
	if files, err := repo.Diff(ctx, src.OID(oid+"^"), oid); !errors.Is(err, ErrNotFetched) {
		t.Errorf("Diff in the partial clone = %+v, %v; want ErrNotFetched", files, err)
	}
	missing, err := run(ctx, osEnv, dst, maxOutput, "rev-list", "--objects", "--missing=print", oid)
	if err != nil || !strings.Contains(string(missing), "?") {
		t.Errorf("rev-list --missing=print = %q, %v; want the blob missing", missing, err)
	}
}

func TestFileReadsTheBlobAsGitKeepsIt(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("docs/a.md", "# a\r\n\r\nb\n")
	// A filter and a text conversion the repository asks for are not run.
	r.Write(".gitattributes", "*.md filter=evil diff=evil\n")
	r.Git("config", "filter.evil.smudge", "echo SMUDGED")
	r.Git("config", "diff.evil.textconv", "echo TEXTCONV")
	oid := r.Commit("docs")
	repo, err := Open(ctx, osEnv, r.Dir)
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
	repo, err := Open(ctx, osEnv, r.Dir)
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
