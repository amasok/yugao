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

// A repository's common directory reaches the store as a repopath.Common (Issue #154 段
// c), which only the functions that checked the path make: ResolveCommon (every link
// resolved) only in gitrepo, on the directory git names; FoundCommon (kept as it is) only
// in workspace, on the git folder it looked at with Lstat. Resolving a folder an agent may
// have made a link anywhere else would follow the link; keeping an unchecked path as it is
// would hand the store a path nobody checked.

// repoPathMakers are, for each constructor of repopath.Common, the production packages
// allowed to call it.
var repoPathMakers = map[string]string{
	"ResolveCommon": "internal/gitrepo",
	"FoundCommon":   "internal/workspace",
}

func TestOnlyCheckersMakeRepoPaths(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	found := map[string]int{}
	for _, dir := range []string{"cmd", "internal", "scripts"} {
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
			for _, c := range repoPathCalls(f) {
				if pkg, ok := repoPathMakers[c]; ok && filepath.ToSlash(filepath.Dir(rel)) == pkg {
					found[c]++
					continue
				}
				bad = append(bad, rel+": repopath."+c)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(bad)
	report(t, bad, "a repopath.Common is made outside the package that checks it")
	for c, pkg := range repoPathMakers {
		if found[c] == 0 {
			t.Errorf("%s calls repopath.%s nowhere: the check looks at nothing", pkg, c)
		}
	}
}

// TestRepoPathCallsFinds checks the check.
func TestRepoPathCallsFinds(t *testing.T) {
	for src, want := range map[string]int{
		`package x
func f() { repopath.ResolveCommon(p) }`: 1,
		`package x
func f() { c, _ := repopath.FoundCommon(p); _ = c }`: 1,
		`package x
var g = repopath.FoundCommon`: 1,
		`package x
func f() { repopath.ResolveTop(p) }`: 0,
		`package x
func f() { other.ResolveCommon(p) }`: 0,
		`package x
import rp "github.com/amasok/yugao/internal/repopath"
func f() { rp.ResolveCommon(p); rp.FoundCommon(p) }`: 2,
		`package x
import . "github.com/amasok/yugao/internal/repopath"
func f() { ResolveCommon(p) }`: 1,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(repoPathCalls(f)); got != want {
			t.Errorf("%q: %d found, want %d", src, got, want)
		}
	}
}

// repoPathPath is the import path of the repopath package.
const repoPathPath = "github.com/amasok/yugao/internal/repopath"

// repoPathCalls are the uses of repopath's constructors of a Common in f (a call, or the
// function as a value), under whatever name f imports repopath; a dot import of repopath
// counts as one use of each.
func repoPathCalls(f *ast.File) []string {
	names := map[string]bool{"repopath": true}
	var out []string
	for _, im := range f.Imports {
		if strings.Trim(im.Path.Value, "`\"") != repoPathPath || im.Name == nil {
			continue
		}
		if im.Name.Name == "." {
			out = append(out, "import . repopath")
		}
		names[im.Name.Name] = true
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if _, maker := repoPathMakers[sel.Sel.Name]; !maker {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && names[x.Name] {
			out = append(out, sel.Sel.Name)
		}
		return true
	})
	return out
}
