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

// registrationNames are wire's names that read the registration (the adapters of
// workspace.Book), and the old ones of folders.toml.
var registrationNames = map[string]bool{
	"registryAdapter": true, "registryPeeker": true, "registrySyncers": true, "folders": true, "peeker": true,
}

// statusReadsRegistration are the uses of workspace or xdg, or of registrationNames, in
// RepoStatus and oneRepo's methods.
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
				if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "workspace" || id.Name == "xdg" || registrationNames[id.Name]) {
					bad = append(bad, id.Name+"."+sel.Sel.Name)
				}
			}
			if id, ok := n.(*ast.Ident); ok && registrationNames[id.Name] {
				bad = append(bad, id.Name)
			}
			return true
		})
	}
	return bad
}

// The status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 6・9 章): the building of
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
	for _, bad := range statusReviewsViolations(f, wireNames(t)) {
		t.Errorf("internal/wire/status_reviews.go: %s", bad)
	}
}

// othersGateNames are what of approvalkey the reviews may use: the state-folder gate and
// hourly agent read counter only (no approval.key), and the repositories they must not be
// inside (Inside, NoRepo: #128).
var othersGateNames = map[string]bool{
	"NewOthersGate": true, "OthersReadFile": true, "OthersGate": true, "OthersRecord": true, "OthersRate": true,
	"AgentSyncs": true, "NewAgentSyncs": true, "AgentSyncFile": true, "ErrAgentSyncLimit": true,
	"AgentSyncsPerHour": true, "Inside": true, "NoRepo": true,
}

// reviewsMayUse are the names of wire's other files the reviews may use: the options, the
// registration (to read the owner/name and paths), the GitHub reader and the repository's
// name. Any other of wire's names (its openers of a store, of the key, peekers, syncers,
// and any added later) is refused.
var reviewsMayUse = map[string]bool{
	"Option": true, "options": true, "othersReader": true, "registeredRepo": true,
	"registryAdapter": true,
}

// storeFields are the fields and methods of wire's values that lead to a store or to the
// approval key, refused after a dot too.
var storeFields = map[string]bool{"store": true, "approvalKey": true, "WebCredentials": true, "Peek": true,
	"OpenRead": true, "Open": true}

// wireNames are the package-level names of wire's files but the reviews' own and the tests.
func wireNames(t *testing.T) map[string]bool {
	t.Helper()
	dir := filepath.Join("..", "wire")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == "status_reviews.go" {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					names[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						names[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, id := range s.Names {
							names[id.Name] = true
						}
					}
				}
			}
		}
	}
	delete(names, "_")
	if !names["peekStore"] || !names["OpenMCP"] {
		t.Fatalf("wire's names are not found: %d", len(names))
	}
	return names
}

// statusReviewsViolations are f's imports of store (or gitrepo), its uses of approvalkey
// beyond the gap's file (under whatever names f imports it as; a dot import is refused),
// its uses of wire's names (wire) but reviewsMayUse, and of storeFields after a dot.
func statusReviewsViolations(f *ast.File, wire map[string]bool) []string {
	var bad []string
	keyNames := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		for _, b := range []string{"/internal/store", "/internal/gitrepo"} {
			if strings.HasSuffix(p, b) {
				bad = append(bad, "imports "+p)
			}
		}
		if strings.HasSuffix(p, "/internal/approvalkey") {
			name := "approvalkey"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "." {
				bad = append(bad, "imports "+p+" with a dot")
			}
			keyNames[name] = true
		}
	}
	sels := map[*ast.Ident]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			sels[sel.Sel] = true
			if id, ok := sel.X.(*ast.Ident); ok && keyNames[id.Name] && !othersGateNames[sel.Sel.Name] {
				bad = append(bad, "uses approvalkey."+sel.Sel.Name)
			}
			if storeFields[sel.Sel.Name] {
				bad = append(bad, "uses ."+sel.Sel.Name)
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !sels[id] && wire[id.Name] && !reviewsMayUse[id.Name] {
			bad = append(bad, "uses "+id.Name)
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
	wire := wireNames(t)
	got := statusReviewsViolations(f, wire)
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
func a() { _ = storeFailed }`, "uses storeFailed"},
		{`package wire
func a() { _ = registryPeeker{} }`, "uses registryPeeker"},
		{`package wire
func a() { _ = registrySyncers{} }`, "uses registrySyncers"},
		{`package wire
func a() { _ = readOnly{""} }`, "uses readOnly"},
		{`package wire
func a() { _ = keyAdapter{nil}; _ = linkVerifier{nil} }`, "uses keyAdapter"},
		{`package wire
import (
	"github.com/amasok/yugao/internal/approvalkey"
	ak "github.com/amasok/yugao/internal/approvalkey"
)
func a() { approvalkey.New(""); ak.NewOthersGate("") }`, "uses approvalkey.New"},
		{`package wire
func a() { RepoStatus("") }`, "uses RepoStatus"},
		{`package wire
func a() { _ = oneRepo{} }`, "uses oneRepo"},
		{`package wire
func a() { OpenWeb() }`, "uses OpenWeb"},
		{`package wire
func a() { _ = (&CrossServices{}).WebCredentials() }`, "uses CrossServices"},
		{`package wire
func a() { _ = (&CrossServices{}).WebCredentials() }`, "uses .WebCredentials"},
		{`package wire
func a(s *Services) { _ = s.store }`, "uses .store"},
		{`package wire
func a(s *Services) { _ = s }`, "uses Services"},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		got := statusReviewsViolations(f, wire)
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
func (o oneRepo) Load() { _ = registryAdapter{}; _ = registryPeeker{} }
func other() { workspace.New("", "") }`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := statusReadsRegistration(f)
	if len(got) < 6 {
		t.Errorf("found %v", got)
	}
	for _, want := range []string{"registryAdapter", "registryPeeker"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("%q not found in %v", want, got)
		}
	}
}
