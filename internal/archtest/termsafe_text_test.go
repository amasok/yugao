package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"testing"
)

// Text that is shown on a terminal has its own type, termsafe.Text (C14, #155), and a value
// of it is made only by the functions of internal/termsafe/text.go (TextOf, VisibleText,
// PathText, TextsOf, ErrorText, Clip, CutBytes), which take the control, bidi and tag characters out. The
// production code is type checked here so that none of it makes one another way: the same
// back doors as the review ids (ids_test.go: a conversion, also to a pointer or through a
// type parameter, a constant other than "", a part, the address or new of one), except
// that two Texts joined (a + b, a += b) are still a Text: neither has a character String
// takes out, so neither has one joined.
//
// Not found here: a decoder (reflect) writing into a struct that holds a Text; the
// production code decodes no readmodel shape (only the tests do).

const termsafePkgPath = modulePath + "/internal/termsafe"

// textMakers are the production files allowed to make a Text from a string, and how many
// places of each do.
var textMakers = map[string]int{
	"internal/termsafe/text.go": 5, // TextOf, VisibleText, PathText, CutBytes, Clip
}

// textType reports whether t is termsafe.Text.
func textType(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	o := n.Obj()
	return o.Pkg() != nil && o.Pkg().Path() == termsafePkgPath && o.Name() == "Text"
}

// textBackDoors are the places of f (type checked into info) that make a termsafe.Text
// without the functions of text.go.
func textBackDoors(fset *token.FileSet, f *ast.File, info *types.Info) []string {
	return madeBackDoors(fset, f, info, textType, true)
}

func TestTextIsMadeOnlyByTermsafe(t *testing.T) {
	l := loadTypedModule(t)
	var bad []string
	made := map[string]int{}
	for _, p := range l.pkgs {
		for _, f := range p.files {
			rel, err := filepath.Rel(l.root, l.fset.Position(f.Pos()).Filename)
			if err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			for _, u := range textBackDoors(l.fset, f, p.info) {
				if _, ok := textMakers[rel]; ok {
					made[rel]++
					continue
				}
				bad = append(bad, rel+": "+u)
			}
		}
	}
	sort.Strings(bad)
	report(t, bad, "a termsafe.Text is made without the functions of internal/termsafe/text.go")
	for rel, want := range textMakers {
		if made[rel] != want {
			t.Errorf("%s makes %d Texts, want %d: the check looks at the wrong thing", rel, made[rel], want)
		}
	}
}

// TestTextBackDoorsFinds checks the check.
func TestTextBackDoorsFinds(t *testing.T) {
	l := loadTypedModule(t)
	head := "package x\n\nimport (\n\t\"encoding/json\"\n\t\"unsafe\"\n\t\"github.com/amasok/yugao/internal/readmodel\"\n\t\"github.com/amasok/yugao/internal/termsafe\"\n\tts \"github.com/amasok/yugao/internal/termsafe\"\n)\n\nvar _ = json.Marshal\nvar _ unsafe.Pointer\nvar _ readmodel.Comment\nvar _ termsafe.Text\nvar _ ts.Text\n\n"
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"a conversion", `func f(s string) termsafe.Text { return termsafe.Text(s) }`, 1},
		{"a conversion through another import name", `func f(s string) ts.Text { return ts.Text(s) }`, 1},
		{"a parenthesised conversion", `func f(s string) termsafe.Text { return (termsafe.Text)(s) }`, 1},
		{"a conversion through an alias", `type A = termsafe.Text
func f(s string) A { return A(s) }`, 1},
		{"a conversion of a byte slice", `func f(b []byte) termsafe.Text { return termsafe.Text(b) }`, 1},
		{"a conversion of a string constant", `func f() termsafe.Text { return termsafe.Text("\x1b[2J") }`, 1},
		{"the empty conversion is the zero value", `func f() termsafe.Text { return termsafe.Text("") }`, 0},
		{"a conversion to a pointer", `func f(s *string) *termsafe.Text { return (*termsafe.Text)(s) }`, 1},
		{"a conversion to a pointer through unsafe", `func f(s *string) *termsafe.Text { return (*termsafe.Text)(unsafe.Pointer(s)) }`, 1},
		{"a conversion through a type parameter", `func mk[T ~string](s string) T { return T(s) }
func f() termsafe.Text { return mk[termsafe.Text]("x") }`, 1},
		{"a constant given to a field", `func f() readmodel.Comment { return readmodel.Comment{Body: "\x1b[2J"} }`, 1},
		{"a constant assigned", `func f(c *readmodel.Comment) { c.Body = "x" }`, 1},
		{"an empty constant assigned", `func f(c *readmodel.Comment) { c.Body = "" }`, 0},
		{"a constant in a slice literal", `var m = []termsafe.Text{"x"}`, 1},
		{"a typed constant in a const block", `const (
	a termsafe.Text = "x"
)`, 1},
		{"a constant joined to a Text", `func f(t termsafe.Text) termsafe.Text { return "\x1b" + t }`, 1},
		{"a constant joined and assigned", `func f(t termsafe.Text) termsafe.Text { t += "\x1b"; return t }`, 1},
		{"a part of a Text", `func f(t termsafe.Text) termsafe.Text { return t[:4] }`, 1},
		{"the address of a Text", `func f(c *readmodel.Comment) *termsafe.Text { return &c.Body }`, 1},
		{"new of a Text", `func f() *termsafe.Text { return new(termsafe.Text) }`, 1},
		{"a decoder into a Text", `func f(b []byte) (t termsafe.Text, err error) { err = json.Unmarshal(b, &t); return }`, 1},
		// Not found (reflect): the type's comment says so.
		{"a decoder into a struct holding a Text is not found", `func f(b []byte) (c readmodel.Comment, err error) { err = json.Unmarshal(b, &c); return }`, 0},
		{"two Texts joined", `func f(a, b termsafe.Text) termsafe.Text { return a + b }`, 0},
		{"two Texts joined and assigned", `func f(a, b termsafe.Text) termsafe.Text { a += b; return a }`, 0},
		{"the same type converts", `func f(t termsafe.Text) termsafe.Text { return termsafe.Text(t) }`, 0},
		{"made by TextOf", `func f(s string) readmodel.Comment { return readmodel.Comment{Body: termsafe.TextOf(s), Author: ts.VisibleText(s)} }`, 0},
		{"a Text as a string", `func f(t termsafe.Text) string { return string(t)[:4] + "x" }`, 0},
		{"a constant of a type parameter", `func mk[T ~string]() T { return "x" }`, 1},
		{"a named constant of a type parameter", `const k = "\x1b"
func add[T ~string](t T) T { return t + k }`, 1},
		{"a constant expression of a type parameter", `func mk[T ~string]() T { return "a" + "\x1b" }`, 1},
		{"constants joined to a type parameter", `const c = "x"
func add[T ~string](t T) T { return t + (c + "y") }`, 1},
		{"a constant expression in a var of a type parameter", `func mk[T ~string]() T { var z T = "a" + "b"; return z }`, 1},
		{"an empty constant expression of a type parameter", `func mk[T ~string]() T { return "" + "" }`, 0},
		{"an empty constant of a type parameter", `func mk[T ~string]() T { return "" }`, 0},
		{"a struct holding a Text through unsafe", `type raw struct{ Body string }
func f(r *raw) *readmodel.Comment { return (*readmodel.Comment)(unsafe.Pointer(r)) }`, 1},
		{"a string through unsafe is not a Text", `func f(p *[]byte) *string { return (*string)(unsafe.Pointer(p)) }`, 0},
		{"the zero value", `func f() (t termsafe.Text) { var z termsafe.Text; t = z; return }`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := parser.ParseFile(l.fset, "x.go", head+c.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			info := newInfo()
			if _, err := (&types.Config{Importer: l.imp}).Check("example.com/x", l.fset, []*ast.File{f}, info); err != nil {
				t.Fatal(err)
			}
			if got := textBackDoors(l.fset, f, info); len(got) != c.want {
				t.Errorf("found %q, want %d", got, c.want)
			}
		})
	}
}
