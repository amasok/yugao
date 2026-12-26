package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fileSeenNames are where the files marked seen (openspec/changes/archive/2026-12-26-diff-reading
// design-seen.md 4 章) are named, the only files: a bookmark, which no approval, sending or
// turn may come to read.
var fileSeenNames = map[string][]string{
	"SeenFiles":      {"internal/app/app.go", "internal/app/file_seen.go", "internal/store/file_seen.go"},
	"PutSeenFile":    {"internal/app/app.go", "internal/app/file_seen.go", "internal/store/file_seen.go"},
	"DeleteSeenFile": {"internal/app/app.go", "internal/app/file_seen.go", "internal/store/file_seen.go"},
	"FileSeen":       {"internal/app/file_seen.go", "internal/readmodel/readmodel.go", "internal/tui/*"},
	"fillSeen":       {"internal/app/file_seen.go", "internal/app/diff.go"},
	"seenFiles":      {"internal/app/file_seen.go"},
	"file_seen":      {"internal/store/file_seen.go", "internal/store/schema.go"}, // in the SQL
}

func TestFileSeenIsReadForTheDiffOnly(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string]bool{}
	for _, top := range []string{"cmd", "internal"} {
		if err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/testsupport/") {
				return nil // storefile's undoing of the migration
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, name := range fileSeenNamed(f) {
				found[name] = true
				if ok := fileSeenNames[name]; !slices.Contains(ok, rel) && !slices.Contains(ok, filepath.ToSlash(filepath.Dir(rel))+"/*") {
					t.Errorf("%s names %s: the files marked seen are a bookmark, read for the diff only (%v)", rel, name, ok)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name := range fileSeenNames {
		if !found[name] {
			t.Errorf("nothing names %s: the table here is old", name)
		}
	}
}

// fileSeenNamed are the names of fileSeenNames that f has, in its code or in its texts.
func fileSeenNamed(f *ast.File) (names []string) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if _, ok := fileSeenNames[n.Name]; ok {
				names = append(names, n.Name)
			}
		case *ast.BasicLit:
			// (mark_file_seen is the operation's name.)
			if n.Kind == token.STRING && strings.Contains(strings.ReplaceAll(n.Value, "mark_file_seen", ""), "file_seen") {
				names = append(names, "file_seen")
			}
		}
		return true
	})
	return names
}

// The check finds a reading in code and in SQL.
func TestFileSeenNamed(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
func f(tx T) { tx.SeenFiles("c"); q("SELECT 1 FROM file_seen"); op("mark_file_seen") }`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileSeenNamed(f); !slices.Equal(got, []string{"SeenFiles", "file_seen"}) {
		t.Errorf("found %v", got)
	}
}
