package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
)

// yugao's own glyphs of ambiguous width come from the set (gl()), from an i18n text (put in
// the set by i18n.SetGlyphFilter) or through own, never from a bare string written in the
// code: such a glyph would stay as it is on a terminal that gets the ASCII set (#208).
// glyph.go holds the table itself.
func TestNoGlyphLiterals(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "glyph.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		texts := map[*ast.BasicLit]bool{} // the arguments of i18n.New, i18n.NewN and own
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); !ok || x.Name != "i18n" || (fn.Sel.Name != "New" && fn.Sel.Name != "NewN") {
					return true
				}
			case *ast.Ident:
				if fn.Name != "own" {
					return true
				}
			default:
				return true
			}
			for _, a := range call.Args {
				ast.Inspect(a, func(n ast.Node) bool {
					if l, ok := n.(*ast.BasicLit); ok {
						texts[l] = true
					}
					return true
				})
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			l, ok := n.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING || texts[l] {
				return true
			}
			s, err := strconv.Unquote(l.Value)
			if err != nil {
				return true
			}
			for _, r := range s {
				if r > 0x7f && runewidth.IsAmbiguousWidth(r) {
					t.Errorf("%s: %q has %q: take it from gl() or an i18n text", fset.Position(l.Pos()), s, r)
					break
				}
			}
			return true
		})
	}
}
