package gitrepo

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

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
