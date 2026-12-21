package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// T4 (openspec key-hints design.md 4 章): the keys a screen's key function takes — the
// strings of its cases and of the comparisons with the key (s == "R"), through the helpers
// in this package it hands the key to (3 deep) — are each in that screen's key list (?).
// A key left out of the keys' line is found there.

// keyRoots are the screens' key functions to start from, by "Receiver.Name", with the
// screen whose key list they are looked for in.
var keyRoots = []struct {
	fn string
	v  view
	// own are keys of anywhereKeys that mean another thing on this screen (design.md 4
	// 章): looked for in the screen's part only.
	own []string
}{
	{"diffView.key", &diffView{}, []string{"H"}}, // H: back to sending
	{"filesView.key", &filesView{}, nil},
	{"previewView.key", &previewView{}, nil},
	{"commentsTab.key", &commentsTab{}, nil},
	{"responseView.key", &responseView{}, []string{"n"}}, // n: do not hand
	{"threadView.key", &threadView{}, nil},
	{"agentTab.key", &agentTab{}, nil},
	// Stage 2 adds the other screens' (the list, the overview, the confirmation screens,
	// the dashboard's pages, …).
}

// keyAliases are the names a key function takes for the key the list calls otherwise.
var keyAliases = map[string]string{
	"down": "j", "up": "k", "pgdown": "ctrl+d", "pgup": "ctrl+u", "home": "gg", "end": "G",
	"ctrl+w h": "h", "ctrl+w l": "l", "shift+tab": "tab",
}

// keyAllow are the keys taken without being in the list, with why.
var keyAllow = map[string]string{
	"ctrl+r": "read again: in the anywhere part (the screens hand it on)",
	"]p":     "the agent tab's next proposal: told with j/k in its list (]p/[p)",
	"[p":     "the agent tab's previous proposal: told with j/k in its list (]p/[p)",
}

// anywhereKeys mean the same on every screen (K3): looked for in the whole key list (the
// anywhere and vim parts), not only the screen's part.
var anywhereKeys = map[string]bool{
	"j": true, "k": true, "gg": true, "G": true, "ctrl+d": true, "ctrl+u": true, "ctrl+f": true, "ctrl+b": true,
	"n": true, "N": true, "}": true, "{": true, "]u": true, "[u": true, "]r": true, "[r": true,
	"q": true, "esc": true, "?": true, "H": true, "L": true, "A": true,
}

// helpListHasKey is helpHasKey on the whole key list of v (helpLines).
func helpListHasKey(m *Model, v view, key string) bool {
	ja := *m
	ja.lang = i18n.Ja
	return headsHave(helpLines(&ja, v, ja.askKey()), key)
}

func TestKeysTakenAreInHelp(t *testing.T) {
	t.Parallel()
	funcs := parseTUIFuncs(t)
	m := &Model{lang: i18n.Ja}
	for _, root := range keyRoots {
		fd := funcs[root.fn]
		if len(fd) != 1 {
			t.Fatalf("%s: %d functions", root.fn, len(fd))
		}
		keys := map[string]bool{}
		collectKeys(funcs, fd[0], keyParam(fd[0]), 0, keys, map[*ast.FuncDecl]bool{})
		if len(keys) < 3 {
			t.Fatalf("%s: only %v found", root.fn, keys)
		}
		if root.fn == "diffView.key" {
			// Through the helpers it hands the key to: paneKey (i), treeKey (enter on the tree).
			for _, k := range []string{"R", "i", "a", "x", "Z", "ctrl+w h"} {
				if !keys[k] {
					t.Errorf("diffView.key: %q not found among %v", k, keys)
				}
			}
		}
		var missing []string
		for k := range keys {
			if _, ok := keyAllow[k]; ok {
				continue
			}
			if a, ok := keyAliases[k]; ok {
				k = a
			}
			anywhere := anywhereKeys[k] && !slices.Contains(root.own, k)
			if !helpHasKey(m, root.v, k) && !(anywhere && helpListHasKey(m, root.v, k)) {
				missing = append(missing, k)
			}
		}
		sort.Strings(missing)
		for _, k := range missing {
			t.Errorf("%s takes %q, not in its key list", root.fn, k)
		}
	}
}

// parseTUIFuncs are the package's functions (not the tests'), by "Receiver.Name" and by
// "Name" (methods are under both, for the calls through another receiver's name).
func parseTUIFuncs(t *testing.T) map[string][]*ast.FuncDecl {
	t.Helper()
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	out := map[string][]*ast.FuncDecl{}
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			name := fd.Name.Name
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				typ := fd.Recv.List[0].Type
				if s, ok := typ.(*ast.StarExpr); ok {
					typ = s.X
				}
				if id, ok := typ.(*ast.Ident); ok {
					out[id.Name+"."+name] = append(out[id.Name+"."+name], fd)
				}
				out["."+name] = append(out["."+name], fd)
				continue
			}
			out[name] = append(out[name], fd)
		}
	}
	return out
}

// keyParam is the name of fd's parameter that is the key: the string one named s or k.
func keyParam(fd *ast.FuncDecl) string {
	for _, f := range fd.Type.Params.List {
		for _, n := range f.Names {
			if n.Name == "s" || n.Name == "k" || n.Name == "key" {
				return n.Name
			}
		}
	}
	return ""
}

// collectKeys puts in keys the string literals fd compares its key variable with (case
// clauses of a switch on it, ==), following the calls that hand it on, depth deep at most.
func collectKeys(funcs map[string][]*ast.FuncDecl, fd *ast.FuncDecl, kv string, depth int, keys map[string]bool, seen map[*ast.FuncDecl]bool) {
	if kv == "" || depth > 3 || seen[fd] {
		return
	}
	seen[fd] = true
	isKey := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == kv
	}
	lit := func(e ast.Expr) (string, bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok || b.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(b.Value)
		return s, err == nil && s != ""
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SwitchStmt:
			if x.Tag != nil && isKey(x.Tag) {
				for _, c := range x.Body.List {
					for _, e := range c.(*ast.CaseClause).List {
						if s, ok := lit(e); ok {
							keys[s] = true
						}
					}
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL {
				if s, ok := lit(x.Y); ok && isKey(x.X) {
					keys[s] = true
				}
				if s, ok := lit(x.X); ok && isKey(x.Y) {
					keys[s] = true
				}
			}
		case *ast.CallExpr:
			for i, a := range x.Args {
				if !isKey(a) {
					continue
				}
				var name string
				switch f := x.Fun.(type) {
				case *ast.Ident:
					name = f.Name
				case *ast.SelectorExpr:
					name = "." + f.Sel.Name
				}
				for _, callee := range funcs[name] {
					collectKeys(funcs, callee, paramAt(callee, i), depth+1, keys, seen)
				}
			}
		}
		return true
	})
}

// paramAt is the name of fd's i-th parameter.
func paramAt(fd *ast.FuncDecl, i int) string {
	n := 0
	for _, f := range fd.Type.Params.List {
		for _, nm := range f.Names {
			if n == i {
				return nm.Name
			}
			n++
		}
		if len(f.Names) == 0 {
			n++
		}
	}
	return ""
}
