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
// on link_pr (linkApproval.apply: alone, or with a group of approvals), and by no other
// function: an agent's way never reaches it (#169, openspec/changes/archive/2026-12-15-link-own-pr
// design.md 6 章; #213). AutoLink signs without asking the user, when every condition of
// review.AutoLinkMisses holds: the TUI's alone (#419, openspec/changes/archive/2026-12-26-send-all
// design-link.md 3 章).
var linkSigners = []string{"Sync.AutoLink", "Sync.LinkPR", "Sync.startFromPR", "linkApproval.apply"}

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
		`func (s *Sync) value() { f := s.link; f(tx, c, m, pr) }`:                {"Sync.value"},
		`func expr() { (*Sync).link(s, tx, c, m, pr) }`:                          {"expr"},
		`func pass(s *Sync) { run(s.link) }`:                                     {"pass"},
		`func load() { v.link = &p }`:                                            nil, // a field written
		`var signer = (*Sync).link`:                                              {"var"},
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

// linkCalls are the functions of f (Type.Method, or a function's name) that name a method
// link (a call, a method value such as f := s.link, or a method expression (*Sync).link),
// but a type's (not Sync's) use of its own link on its receiver; a package-level
// declaration that names it is "var" (a variable holding the method value). Every
// selector .link counts, so a caller cannot hide behind a value.
func linkCalls(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			ast.Inspect(d, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "link" {
					out = append(out, "var")
				}
				return true
			})
			continue
		}
		if fd.Body == nil {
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
		// A field link written to (v.link = …) is no method: a method value cannot be.
		written := map[ast.Expr]bool{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok {
				for _, l := range as.Lhs {
					written[l] = true
				}
			}
			return true
		})
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "link" || written[sel] {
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
