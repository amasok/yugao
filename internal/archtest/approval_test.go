package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// approval show and get_approval only read (openspec/changes/archive/2026-12-07-approval-show design.md 6 章):
// the CLI and the MCP server call no approval, no confirmation screen (Prepare*, which
// syncs, refreshes and asks GitHub) and no GitHub stage; wire.OpenApproval builds the
// reader without the store's writing side, GitHub, ghsync or the approval key.

// The agents' entry points hold only the agents' side of the use cases: checked by type
// in agentface_test.go (#143).

// approvalWireFile is where wire.OpenApproval and what it builds live.
const approvalWireFile = "internal/wire/approval.go"

func TestOpenApprovalOnlyReads(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, approvalWireFile), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	report(t, approvalWireProblems(f), "wire.OpenApproval reaches past reading")
}

// approvalWireProblems are the imports and the calls of an approval reader's wiring that
// write or reach GitHub: github, ghsync, approvalkey; a store opened but to read; the
// write transaction (Update) and the adapter that holds one (storeAdapter).
func approvalWireProblems(f *ast.File) []string {
	var bad []string
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if r, ok := moduleRel(p); ok {
			switch r {
			case "internal/github", "internal/ghsync", "internal/approvalkey":
				bad = append(bad, "imports "+r)
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			name := x.Sel.Name
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "store" && strings.HasPrefix(name, "Open") && name != "OpenReadOnly" {
				bad = append(bad, "store."+name)
			}
			if name == "Update" || name == "LockSend" {
				bad = append(bad, "calls "+name)
			}
		case *ast.CallExpr:
			// wire's own Open and OpenMCP open the store to write.
			if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "Open" || id.Name == "OpenMCP") {
				bad = append(bad, "calls "+id.Name)
			}
		case *ast.Ident:
			if x.Name == "storeAdapter" {
				bad = append(bad, "uses "+x.Name)
			}
		}
		return true
	})
	return bad
}

func TestApprovalWireProblemsFinds(t *testing.T) {
	for src, want := range map[string]int{
		`package wire
import "github.com/amasok/yugao/internal/ghsync"
var _ = ghsync.New`: 1,
		`package wire
func f() { store.OpenInRepo(nil, "") }`: 1,
		`package wire
func f() { store.OpenReadOnly(nil, "") }`: 0,
		`package wire
func f(s storeAdapter) { s.Update(nil, nil) }`: 2,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(approvalWireProblems(f)); got != want {
			t.Errorf("%q: %d found (%v), want %d", src, got, approvalWireProblems(f), want)
		}
	}
}
