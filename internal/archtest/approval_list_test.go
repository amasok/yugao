package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// approval list and list_approvals only read the stores (openspec/changes/archive/2026-12-14-approval-list
// design.md 3 章): wire's list (approval_list.go) builds them without the store's writing
// side, GitHub, ghsync, the approval key, and without git (the repository's own part,
// Locate's, is approval.go's).

// approvalListWireFile is where wire.OpenApprovalList and what it builds live.
const approvalListWireFile = "internal/wire/approval_list.go"

func TestOpenApprovalListOnlyReads(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, approvalListWireFile), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	report(t, approvalListWireProblems(f), "wire.OpenApprovalList reaches past reading the stores")
}

// eventsWireFile is where wire.OpenEvents and what it builds live (#197): read as the
// list's.
const eventsWireFile = "internal/wire/events.go"

func TestOpenEventsOnlyReads(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, eventsWireFile), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	report(t, approvalListWireProblems(f), "wire.OpenEvents reaches past reading the stores")
}

// approvalListWireProblems are approvalWireProblems and an import of gitrepo.
func approvalListWireProblems(f *ast.File) []string {
	bad := approvalWireProblems(f)
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if r, ok := moduleRel(p); ok && r == "internal/gitrepo" {
			bad = append(bad, "imports "+r)
		}
	}
	return bad
}

func TestApprovalListWireProblemsFinds(t *testing.T) {
	for src, want := range map[string]int{
		`package wire
import "github.com/amasok/yugao/internal/gitrepo"
var _ = gitrepo.Open`: 1,
		`package wire
import "github.com/amasok/yugao/internal/approvalkey"
var _ = approvalkey.Load`: 1,
		`package wire
func f() { store.OpenReadOnly(nil, "") }`: 0,
		`package wire
func f() { store.OpenInRepo(nil, "") }`: 1,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(approvalListWireProblems(f)); got != want {
			t.Errorf("%q: %d found (%v), want %d", src, got, approvalListWireProblems(f), want)
		}
	}
}
