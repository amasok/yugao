package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// review.PRRead's RawTitle and RawBody are a pull request's title and body exactly as
// GitHub gave them (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 4.1): not made safe for a
// terminal. The read adapter (ghsync) fills them, the use cases (app) copy and compare
// them through review's functions; the read models and the entry points never read them,
// so that they are not shown without termsafe.

// rawTextDirs are the production directories that may name RawTitle and RawBody.
var rawTextDirs = []string{"internal/domain/review/", "internal/ghsync/", "internal/app/"}

// rawTextFields are the fields.
var rawTextFields = map[string]bool{"RawTitle": true, "RawBody": true}

func TestRawPRTextStaysInside(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	found := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			n := d.Name()
			if d.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			uses := rawTextUses(f)
			allowed := false
			for _, d := range rawTextDirs {
				allowed = allowed || strings.HasPrefix(rel, d)
			}
			if allowed {
				if strings.HasPrefix(rel, "internal/app/") {
					found += len(uses)
				}
				return nil
			}
			for _, u := range uses {
				bad = append(bad, rel+": "+u)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(bad)
	report(t, bad, "a pull request's raw title or body (review.PRRead.RawTitle, RawBody) is named outside ghsync and app")
	if found == 0 {
		t.Error("app names RawTitle and RawBody nowhere: the check looks at nothing")
	}
}

// TestRawTextUsesFinds checks the check.
func TestRawTextUsesFinds(t *testing.T) {
	for src, want := range map[string]int{
		`package x
func f(r review.PRRead) string { return r.RawBody }`: 1,
		`package x
func f(r review.PRRead) { g(r.RawTitle, r.RawBody) }`: 2,
		`package x
var r = review.PRRead{RawTitle: "t"}`: 1,
		`package x
func f(r review.PRRead) string { return r.Snapshot.Body }`: 0,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(rawTextUses(f)); got != want {
			t.Errorf("%q: %d found, want %d", src, got, want)
		}
	}
}

// rawTextUses are the selections of RawTitle and RawBody in f, and the keys of a
// composite literal of those names.
func rawTextUses(f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if rawTextFields[n.Sel.Name] {
				out = append(out, "."+n.Sel.Name)
			}
		case *ast.KeyValueExpr:
			if id, ok := n.Key.(*ast.Ident); ok && rawTextFields[id.Name] {
				out = append(out, id.Name+":")
			}
		}
		return true
	})
	return out
}
