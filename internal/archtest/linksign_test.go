package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Sync.link signs a change's link to a pull request (internal/app/sync_link.go): the link
// a sync, a fast-forward and the replies trust. It is called by the user's L (LinkPR), N
// and the cross-repo view's start (startFromPR), and the approval of an agent's proposal
// on link_pr (approveLink), and by no other function: an agent's way never reaches it
// (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 6 章).
var linkSigners = []string{"Sync.LinkPR", "Sync.startFromPR", "Sync.approveLink"}

func TestOnlyTheTableSignsLinks(t *testing.T) {
	dir := filepath.Join("..", "app")
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range es {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, linkCalls(f)...)
	}
	slices.Sort(got)
	got = slices.Compact(got)
	want := slices.Sorted(slices.Values(linkSigners))
	if !slices.Equal(got, want) {
		t.Errorf("the functions that call Sync.link = %v, want %v (a new caller signs links: check it is the user's)", got, want)
	}
}

func TestLinkCallsFinds(t *testing.T) {
	for src, want := range map[string][]string{
		`func (s *Sync) LinkPR() { s.link(tx, c, m, pr) }`:                       {"Sync.LinkPR"},
		`func (s *Sync) other() { f := func() error { return s.link(1) }; f() }`: {"Sync.other"},
		`func (p *Publish) sneak() { p.sync.link(tx, c, m, pr) }`:                {"Publish.sneak"},
		`func sneak(s *Sync) { s.link(tx, c, m, pr) }`:                           {"sneak"},
		`func (a *ApprovalShow) screens() { a.link(tx, c, m, s) }`:               nil, // its own method
		`func (s *Sync) LinkPR() { link := 1; _ = link }`:                        nil,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package app\n"+src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := linkCalls(f); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", src, got, want)
		}
	}
}

// linkCalls are the functions of f (Type.Method, or a function's name) that call a method
// link, but a type's (not Sync's) call of its own link on its receiver.
func linkCalls(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		name, recvType, recvName := fd.Name.Name, "", ""
		if fd.Recv != nil && len(fd.Recv.List) == 1 {
			t := fd.Recv.List[0].Type
			if s, ok := t.(*ast.StarExpr); ok {
				t = s.X
			}
			if id, ok := t.(*ast.Ident); ok {
				recvType = id.Name
				name = recvType + "." + name
			}
			if len(fd.Recv.List[0].Names) == 1 {
				recvName = fd.Recv.List[0].Names[0].Name
			}
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "link" {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && recvType != "" && recvType != "Sync" && x.Name == recvName {
				return true
			}
			out = append(out, name)
			return true
		})
	}
	return out
}
