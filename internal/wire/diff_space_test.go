package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The changes of spaces alone (openspec/changes/archive/2026-12-26-diff-reading design-space.md) of the lines
// the real git gives.
func TestDiffSpacesOfGit(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	body := "one\ntwo\nthree\n"
	put := strings.ReplaceAll("\t"+strings.TrimSuffix(body, "\n"), "\n", "\n\t") + "\n"
	files := []struct{ path, old, new string }{
		{"crlf.py", body, strings.ReplaceAll(body, "\n", "\r\n")},
		{"eol.go", body, strings.TrimSuffix(body, "\n")},
		{"in.go", body, put},
		{"in.py", body, put},
		{"nbsp.go", "a b\n", "a\u00a0b\n"},
	}
	r.Switch("main")
	for _, f := range files {
		r.Write(f.path, f.old)
	}
	r.Write("old.go", strings.Repeat("same\n", 20)+body)
	r.Write("link.go", "x")
	if err := os.Remove(filepath.Join(r.Dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("x", filepath.Join(r.Dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	r.Commit("before")
	r.Switch("feat/x")
	r.Git("rebase", "main")
	for _, f := range files {
		r.Write(f.path, f.new)
	}
	r.Git("mv", "old.go", "renamed.go")
	r.Write("renamed.go", strings.Repeat("same\n", 20)+put)
	if err := os.Remove(filepath.Join(r.Dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(" x", filepath.Join(r.Dir, "link.go")); err != nil {
		t.Fatal(err)
	}
	r.Commit("spaces")

	c := start(t, s)
	d := wholeDiff(t, s, c.ID)
	in := app.DiffSpacesInput{DiffInput: app.DiffInput{Change: string(c.ID)}, Base: d.BaseOID, Head: d.HeadOID}
	sp, err := s.Query.DiffSpaces(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Files) != len(d.Files) {
		t.Fatalf("%d files of %d", len(sp.Files), len(d.Files))
	}
	got := map[string]readmodel.FileSpaces{}
	for i, f := range d.Files {
		got[string(f.Path)] = sp.Files[i]
	}
	for path, want := range map[string]struct {
		hidden, kept int
		only         bool
	}{
		"crlf.py":    {3, 0, true},
		"eol.go":     {0, 0, false},
		"in.go":      {3, 0, true},
		"in.py":      {0, 3, false},
		"nbsp.go":    {0, 0, false},
		"renamed.go": {3, 0, true},
		"link.go":    {0, 0, false},
	} {
		if f, ok := got[path]; !ok || f.Hidden != want.hidden || f.Kept != want.kept || f.Only != want.only {
			t.Errorf("%s: %+v, want %+v", path, f, want)
		}
	}
	// A commit since: the diff asked for is another.
	r.Write("in.go", body)
	r.Commit("back")
	wholeDiff(t, s, c.ID)
	if _, err := s.Query.DiffSpaces(ctx, user, in); !errors.Is(err, app.ErrChanged) {
		t.Errorf("of the head before: %v", err)
	}
}
