package archtest

import (
	"go/ast"
	"go/parser"
	"go/types"
	"testing"
)

// Back doors of termsafe.Text the check of termsafe_text_test.go has to find (the tester's
// side of #155 stage a): the places a constant, a conversion or a pointer reaches a Text
// without the functions of internal/termsafe/text.go.
func TestTextBackDoorsAttack(t *testing.T) {
	l := loadTypedModule(t)
	head := "package x\n\nimport (\n\t\"encoding/json\"\n\t\"fmt\"\n\t\"unsafe\"\n\t\"github.com/amasok/yugao/internal/readmodel\"\n\t\"github.com/amasok/yugao/internal/termsafe\"\n)\n\nvar _ = json.Marshal\nvar _ = fmt.Sprint\nvar _ unsafe.Pointer\nvar _ readmodel.Comment\nvar _ termsafe.Text\n\n"
	for _, c := range []struct {
		name, src string
		want      int
	}{
		// Constants reaching a Text in the places other than an assignment.
		{"a constant as a map key", `var m = map[termsafe.Text]int{"x": 1}`, 1},
		{"a constant as a map value", `var m = map[string]termsafe.Text{"k": "x"}`, 1},
		{"a constant in an array literal", `var a = [2]termsafe.Text{"x", ""}`, 1},
		{"a constant in a keyed slice literal", `var a = []termsafe.Text{3: "x"}`, 1},
		{"a constant given to a function", `func g(t termsafe.Text) {}
func f() { g("\x1b[2J") }`, 1},
		{"a constant given to a variadic function", `func g(t ...termsafe.Text) {}
func f() { g("a", "") }`, 1},
		{"a constant returned from a function that returns a Text", `func f() termsafe.Text { return "x" }`, 1},
		{"a constant returned beside an error", `func f() (termsafe.Text, error) { return "x", nil }`, 1},
		{"a constant sent on a channel", `func f(c chan termsafe.Text) { c <- "x" }`, 1},
		{"a named constant", `const k = "x"
func f() termsafe.Text { return k }`, 1},
		{"a constant of an expression", `const k = "x" + "y"
var v termsafe.Text = k`, 1},
		{"a constant given to append", `func f(ts []termsafe.Text) []termsafe.Text { return append(ts, "x") }`, 1},
		{"a constant given to min", `func f(t termsafe.Text) termsafe.Text { return min(t, "x") }`, 1},
		{"a constant in a struct with an embedded Text", `type E struct{ termsafe.Text }
var e = E{"x"}`, 1},
		{"a constant in a struct with an embedded Text, keyed", `type E struct{ termsafe.Text }
var e = E{Text: "x"}`, 1},
		{"a constant in a nested composite", `type N struct{ C readmodel.Comment }
var n = N{C: readmodel.Comment{Body: "x"}}`, 1},
		{"a constant in an anonymous struct", `var v = struct{ T termsafe.Text }{T: "x"}`, 1},
		{"a constant assigned to an index", `func f(ts []termsafe.Text) { ts[0] = "x" }`, 1},
		{"a constant assigned to a map entry", `func f(m map[string]termsafe.Text) { m["k"] = "x" }`, 1},
		{"a constant in a multiple assignment", `func f() (a, b termsafe.Text) { a, b = "x", ""; return }`, 1},
		{"a constant in a switch case", `func f(t termsafe.Text) int { switch t { case "x": return 1 }; return 0 }`, 1},
		{"a constant in a comparison", `func f(t termsafe.Text) bool { return t == "x" }`, 1},
		{"a constant in a func literal", `var f = func() termsafe.Text { return "x" }`, 1},
		{"a constant in a closure return", `func f() func() termsafe.Text { return func() termsafe.Text { return "x" } }`, 1},
		{"a constant in a range over a Text slice literal", `func f() { for range []termsafe.Text{"x"} {} }`, 1},
		{"a constant in a struct field default via var", `var c = readmodel.Comment{}
func init() { c.Body = "x" }`, 1},
		{"an empty constant given to a function", `func g(t termsafe.Text) {}
func f() { g("") }`, 0},
		{"a rune made into a Text", `func f(r rune) termsafe.Text { return termsafe.Text(r) }`, 1},
		{"a rune slice made into a Text", `func f(r []rune) termsafe.Text { return termsafe.Text(r) }`, 1},
		{"a Text through a named string type", `type S string
func f(s S) termsafe.Text { return termsafe.Text(s) }`, 1},
		{"a named type of Text converted back", `type M termsafe.Text
func f(m M) termsafe.Text { return termsafe.Text(m) }`, 1},
		{"a Text through a conversion in a generic", `func f[T ~string](t T) termsafe.Text { return termsafe.Text(t) }`, 1},
		{"a Text from a pointer conversion of another named string", `type S string
func f(s *S) *termsafe.Text { return (*termsafe.Text)(s) }`, 1},

		// Generic code: a constant has the type parameter's type, not Text's, until the
		// function is called with termsafe.Text.
		{"a constant returned as a type parameter", `func mk[T ~string]() T { return "x" }
func f() termsafe.Text { return mk[termsafe.Text]() }`, 1},
		{"a constant joined as a type parameter", `func add[T ~string](t T) T { return t + "\x1b[2J" }
func f(t termsafe.Text) termsafe.Text { return add(t) }`, 1},
		{"a constant assigned to a type parameter", `func set[T ~string](p *T) { *p = "x" }
func f(c *readmodel.Comment) { set(&c.Body) }`, 1},
		{"a constant made as a type parameter by var", `func mk[T ~string]() T { var z T = "x"; return z }
func f() termsafe.Text { return mk[termsafe.Text]() }`, 1},

		// Pointers and unsafe.
		{"a struct holding a Text through unsafe", `type raw struct{ Body string }
func f(r *raw) *readmodel.Comment { return (*readmodel.Comment)(unsafe.Pointer(r)) }`, 1},
		{"a slice of Texts through unsafe", `func f(s *[]string) *[]termsafe.Text { return (*[]termsafe.Text)(unsafe.Pointer(s)) }`, 1},
		{"unsafe.Slice of Texts", `func f(p *string) []termsafe.Text { return unsafe.Slice((*termsafe.Text)(unsafe.Pointer(p)), 1) }`, 1},
		{"unsafe.String is a string", `func f(p *byte) string { return unsafe.String(p, 1) }`, 0},
		{"the address of a Text field", `func f(c readmodel.Comment) *termsafe.Text { return &c.Body }`, 1},
		{"the address of a Text slice element", `func f(ts []termsafe.Text) *termsafe.Text { return &ts[0] }`, 1},
		{"a Text written by fmt.Sscan", `func f(s string, c *readmodel.Comment) { fmt.Sscan(s, &c.Body) }`, 1},
		{"a Text decoded by a pointer to a map", `func f(b []byte) (m map[string]termsafe.Text, err error) { err = json.Unmarshal(b, &m); return }`, 0}, // reflect: not found, said in the type's comment

		// What is allowed stays allowed.
		{"a Text compared to a Text", `func f(a, b termsafe.Text) bool { return a == b }`, 0},
		{"a Text as a map key from TextOf", `func f(s string) map[termsafe.Text]int { return map[termsafe.Text]int{termsafe.TextOf(s): 1} }`, 0},
		{"a Text clipped", `func f(t termsafe.Text) termsafe.Text { return t.Clip(3) }`, 0},
		{"a Text ranged", `func f(t termsafe.Text) (n int) { for range t { n++ }; return }`, 0},
		{"a Text indexed", `func f(t termsafe.Text) byte { return t[0] }`, 0},
		{"a Text made by TextsOf", `func f(ss []string) []termsafe.Text { return termsafe.TextsOf(ss) }`, 0},
		{"a Text through a generic that only passes it", `func id[T any](t T) T { return t }
func f(t termsafe.Text) termsafe.Text { return id(t) }`, 0},
		{"the zero value in a literal", `var c = readmodel.Comment{Body: ""}`, 0},
		{"a Text from the empty slice literal", `var ts = []termsafe.Text{}`, 0},
		{"a Text in a var of the zero value", `var t termsafe.Text`, 0},
		{"a Text from make", `func f() []termsafe.Text { return make([]termsafe.Text, 3) }`, 0},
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
			if got := textBackDoors(l.fset, f, info); (len(got) > 0) != (c.want > 0) {
				t.Errorf("found %q, want %d", got, c.want)
			}
		})
	}
}
