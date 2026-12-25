package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// JSON handed in by another process or a file is read by internal/strictjson, in one way
// (Issue #354). encoding/json's own Decoder reads one value and says nothing of what follows
// it, so only these make one.

// decoderFiles are the files that may use json.NewDecoder or json.Decoder, with why.
var decoderFiles = map[string]string{
	"internal/strictjson/strictjson.go": "the one reading",
	"internal/webauthn/webauthn.go":     "clientDataJSON key by key: other keys are allowed, one twice or in other cases is not",
	"internal/mcpserver/toolnames.go":   "yugao's own schema, just written, read with UseNumber",
	"internal/github/artifacts.go":      "GitHub's list of artifacts token by token: other keys are dropped, one twice at any depth is not",
}

func TestOnlyStrictJSONMakesADecoder(t *testing.T) {
	var bad []string
	used := map[string]bool{}
	productionFiles(t, func(fset *token.FileSet, f *ast.File, _, rel string) {
		for _, at := range decoderUses(f) {
			if decoderFiles[rel] != "" {
				used[rel] = true
				continue
			}
			bad = append(bad, rel+":"+strconv.Itoa(fset.Position(at).Line))
		}
	})
	report(t, bad, "json.NewDecoder outside internal/strictjson (use strictjson.Decode or Bytes)")
	for rel := range decoderFiles {
		if !used[rel] {
			t.Errorf("%s uses no json.Decoder: take it out of decoderFiles", rel)
		}
	}
}

// decoderUses are where f names NewDecoder or Decoder of encoding/json.
func decoderUses(f *ast.File) []token.Pos {
	name, dot := "", false
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "encoding/json" {
			name = "json"
			if imp.Name != nil {
				name, dot = imp.Name.Name, imp.Name.Name == "."
			}
		}
	}
	if name == "" {
		return nil
	}
	var out []token.Pos
	if dot { // its names could not be told from the package's own
		out = append(out, f.Package)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "NewDecoder" || s.Sel.Name == "Decoder") {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == name {
				out = append(out, s.Pos())
			}
		}
		return true
	})
	return out
}

func TestDecoderUses(t *testing.T) {
	for src, want := range map[string]int{
		`import "encoding/json"; var d = json.NewDecoder(nil)`:   1,
		`import "encoding/json"; var d json.Decoder`:             1,
		`import j "encoding/json"; var d = j.NewDecoder`:         1,
		`import . "encoding/json"; var d = NewDecoder(nil)`:      1,
		`import "encoding/json"; var d = json.NewEncoder(nil)`:   0,
		`import json "encoding/xml"; var d = json.NewDecoder(0)`: 0,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x; "+src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(decoderUses(f)); got != want {
			t.Errorf("%s: %d, want %d", src, got, want)
		}
	}
}
