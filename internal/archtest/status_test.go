package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The status (openspec/changes/archive/2026-12-05-status-jsondesign.md 6・6a 章): its building opens no
// store to write, makes no GitHub client and loads no approval key; the MCP server's
// (RepoStatus) reads no registration.
func TestStatusOnlyReads(t *testing.T) {
	path := filepath.Join("..", "wire", "status.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		for _, bad := range []string{"/internal/store", "/internal/github", "/internal/ghsync", "/internal/approvalkey"} {
			if strings.HasSuffix(p, bad) {
				t.Errorf("internal/wire/status.go imports %s", p)
			}
		}
	}
	for _, bad := range statusReadsRegistration(f) {
		t.Errorf("internal/wire/status.go: the MCP server's status uses %s (it may read no registration)", bad)
	}
}

// statusReadsRegistration are the uses of workspace or xdg in RepoStatus and oneRepo's
// methods.
func statusReadsRegistration(f *ast.File) []string {
	var bad []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		mine := fn.Name.Name == "RepoStatus"
		if fn.Recv != nil && len(fn.Recv.List) == 1 {
			if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok && id.Name == "oneRepo" {
				mine = true
			}
		}
		if !mine {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "workspace" || id.Name == "xdg" || id.Name == "folders" || id.Name == "peeker") {
					bad = append(bad, id.Name+"."+sel.Sel.Name)
				}
			}
			if id, ok := n.(*ast.Ident); ok && (id.Name == "folders" || id.Name == "peeker") {
				bad = append(bad, id.Name)
			}
			return true
		})
	}
	return bad
}

// The rule finds what it should, on a made-up file.
func TestStatusRuleCatchesViolations(t *testing.T) {
	src := `package wire
func RepoStatus(c string) *app.Status { f, _ := workspace.New(xdg.ConfigDir(), c); return app.NewStatus("repo", folders{f}, peeker{f}, nil) }
func (o oneRepo) Load() {}
func other() { workspace.New("", "") }`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := statusReadsRegistration(f); len(got) < 4 {
		t.Errorf("found %v", got)
	}
}
