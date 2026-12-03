package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const githubPath = modulePath + "/internal/github"

// TestOnlyTestsPointGitHubElsewhere checks that no production code uses
// github.WithEndpoint: the token goes to GitHub's API only, and only the tests (with a fake
// GitHub) point a client elsewhere. Test files and the test support packages may use it.
func TestOnlyTestsPointGitHubElsewhere(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") ||
				rel == "internal/testsupport" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, line := range endpointUses(fset, f, filepath.ToSlash(filepath.Dir(rel)) == "internal/github") {
			bad = append(bad, rel+":"+strconv.Itoa(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(bad)
	report(t, bad, "production code that uses github.WithEndpoint (only tests point the client away from api.github.com)")
}

// endpointUses are the lines of f that refer to WithEndpoint: through its import of
// internal/github (any name, or a dot import), or, in internal/github itself (inGitHub),
// anywhere but its declaration.
func endpointUses(fset *token.FileSet, f *ast.File, inGitHub bool) []int {
	names := map[string]bool{}
	dot := inGitHub
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != githubPath {
			continue
		}
		switch {
		case imp.Name == nil:
			names["github"] = true
		case imp.Name.Name == ".":
			dot = true
		case imp.Name.Name != "_":
			names[imp.Name.Name] = true
		}
	}
	var lines []int
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if inGitHub && n.Recv == nil && n.Name.Name == "WithEndpoint" {
				if n.Body != nil {
					ast.Inspect(n.Body, func(m ast.Node) bool {
						if id, ok := m.(*ast.Ident); ok && id.Name == "WithEndpoint" {
							lines = append(lines, fset.Position(id.Pos()).Line)
						}
						return true
					})
				}
				return false // its own name is its declaration
			}
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && names[x.Name] && n.Sel.Name == "WithEndpoint" {
				lines = append(lines, fset.Position(n.Pos()).Line)
			}
			return false
		case *ast.Ident:
			if dot && n.Name == "WithEndpoint" {
				lines = append(lines, fset.Position(n.Pos()).Line)
			}
		}
		return true
	})
	return lines
}

// The check finds the uses it should, on made-up files.
func TestEndpointUsesCatchesViolations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src      string
		inGitHub bool
		want     int
	}{
		{"call", `package x; import "` + githubPath + `"; var _ = github.New("t", github.WithEndpoint("http://x"))`, false, 1},
		{"renamed", `package x; import gh "` + githubPath + `"; var o = gh.WithEndpoint`, false, 1},
		{"dot", `package x; import . "` + githubPath + `"; var o = WithEndpoint("u")`, false, 1},
		{"other package's", `package x; import "example.com/github"; var o = github.WithEndpoint("u")`, false, 0},
		{"other option", `package x; import "` + githubPath + `"; var o = github.WithHTTPClient(nil)`, false, 0},
		{"blank", `package x; import _ "` + githubPath + `"; func WithEndpoint() {}`, false, 0},
		{"declaration", `package github; func WithEndpoint(u string) Option { return nil }`, true, 0},
		{"inside github", `package github; func Default() Option { return WithEndpoint("u") }`, true, 1},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := endpointUses(fset, f, tc.inGitHub); len(got) != tc.want {
			t.Errorf("%s: uses at %v, want %d", tc.name, got, tc.want)
		}
	}
}
