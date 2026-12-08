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

// The status's reviews (openspec/changes/status-reviews design.md 6・9 章): the building of
// their reader opens no store and uses no key that signs approvals; of approvalkey, only
// the gap's file.
func TestStatusReviewsUseNoStoreNorKey(t *testing.T) {
	path := filepath.Join("..", "wire", "status_reviews.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range statusReviewsViolations(f) {
		t.Errorf("internal/wire/status_reviews.go: %s", bad)
	}
}

// othersGateNames are what of approvalkey the reviews may use: the gap's file only.
var othersGateNames = map[string]bool{"NewOthersGate": true, "OthersReadFile": true, "OthersGate": true,
	"OthersRecord": true, "OthersRate": true}

// storeOpeners are wire's own ways to a store or to the approval key, which the reviews
// may not take either.
var storeOpeners = map[string]bool{"Open": true, "OpenMCP": true, "OpenCross": true, "OpenApproval": true,
	"OpenStatus": true, "RepoApproval": true, "peekStore": true, "peeker": true, "readOnly": true,
	"syncers": true, "storeAdapter": true, "approvalKey": true, "keyAdapter": true, "linkVerifier": true,
	"verifiedLinks": true, "approvalSettings": true}

// statusReviewsViolations are f's imports of store (or gitrepo) and its uses of approvalkey
// beyond the gap's file and of wire's openers of a store or of the key. approvalkey is
// found under whatever name f imports it as; a dot import of it is refused.
func statusReviewsViolations(f *ast.File) []string {
	var bad []string
	keyName := ""
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		for _, b := range []string{"/internal/store", "/internal/gitrepo"} {
			if strings.HasSuffix(p, b) {
				bad = append(bad, "imports "+p)
			}
		}
		if strings.HasSuffix(p, "/internal/approvalkey") {
			keyName = "approvalkey"
			if imp.Name != nil {
				keyName = imp.Name.Name
			}
			if keyName == "." {
				bad = append(bad, "imports "+p+" with a dot")
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := n.X.(*ast.Ident); ok && keyName != "" && id.Name == keyName && !othersGateNames[n.Sel.Name] {
				bad = append(bad, "uses approvalkey."+n.Sel.Name)
			}
			if storeOpeners[n.Sel.Name] {
				bad = append(bad, "uses ."+n.Sel.Name)
			}
		case *ast.Ident:
			if storeOpeners[n.Name] {
				bad = append(bad, "uses "+n.Name)
			}
		}
		return true
	})
	return bad
}

// The reviews' rule finds what it should, on a made-up file.
func TestStatusReviewsRuleCatchesViolations(t *testing.T) {
	src := `package wire
import "github.com/amasok/yugao/internal/store"
import "github.com/amasok/yugao/internal/approvalkey"
func a() { approvalkey.New("") ; approvalkey.NewOthersGate("") }
func b(s *Services) { _ = s.approvalKey; peekStore(); Open() }`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := statusReviewsViolations(f)
	for _, want := range []string{"imports github.com/amasok/yugao/internal/store", "uses approvalkey.New", "uses .approvalKey", "uses peekStore", "uses Open"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("%q not found in %v", want, got)
		}
	}
	for _, g := range got {
		if strings.Contains(g, "NewOthersGate") {
			t.Errorf("the gap's file is allowed: %v", got)
		}
	}

	// approvalkey under another name, a dot import, and wire's other ways to a store or
	// to the key are found too.
	for _, tc := range []struct{ src, want string }{
		{`package wire
import ak "github.com/amasok/yugao/internal/approvalkey"
func a() { ak.New(""); ak.NewOthersGate("") }`, "uses approvalkey.New"},
		{`package wire
import . "github.com/amasok/yugao/internal/approvalkey"
func a() { New("") }`, "imports github.com/amasok/yugao/internal/approvalkey with a dot"},
		{`package wire
func a(f *workspace.Folder) { _ = peeker{f} }`, "uses peeker"},
		{`package wire
func a() { _ = readOnly{""} }`, "uses readOnly"},
		{`package wire
func a(f *workspace.Folder) { _ = syncers{f: f} }`, "uses syncers"},
		{`package wire
func a() { _ = keyAdapter{nil}; _ = linkVerifier{nil} }`, "uses keyAdapter"},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		got := statusReviewsViolations(f)
		found := false
		for _, g := range got {
			found = found || g == tc.want
			if strings.Contains(g, "NewOthersGate") {
				t.Errorf("the gap's file is allowed: %v", got)
			}
		}
		if !found {
			t.Errorf("%q not found in %v", tc.want, got)
		}
	}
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
