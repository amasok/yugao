package archtest

import (
	"go/ast"
	"go/parser"
	"go/types"
	"testing"
)

// Ways to make an id without its Parse function that idBackDoors must find (C13, #154).
// want is the number of places it should report.
func TestIDBackDoorsAttack(t *testing.T) {
	l := loadTypedModule(t)
	head := "package x\n\nimport (\n\t\"encoding/json\"\n\t\"unsafe\"\n\t\"github.com/amasok/yugao/internal/domain/review\"\n)\n\nvar _ = json.Marshal\nvar _ unsafe.Pointer\nvar _ review.ChangeID\n\n"
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"a thread id made a change id", `func f(t review.Thread) review.ChangeID { return review.ChangeID(t.ID) }`, 1},
		{"a comment id made a thread id", `func f(c review.Comment) review.ThreadID { return review.ThreadID(c.ID) }`, 1},
		{"a conversion to a pointer of an id", `func f(s *string) *review.ChangeID { return (*review.ChangeID)(unsafe.Pointer(s)) }`, 1},
		{"a conversion through a type parameter", `func mk[T ~string](s string) T { return T(s) }
func f() review.ChangeID { return mk[review.ChangeID]("chg_x") }`, 1},
		{"a constant in a map literal", `var m = map[string]review.ChangeID{"a": "chg_x"}`, 1},
		{"a constant in a slice literal", `var m = []review.ThreadID{"th_x"}`, 1},
		{"a constant assigned", `func f(c *review.Change) { c.ID = "chg_x" }`, 1},
		{"a typed constant in a const block", `const (
	a review.CommentID = "cm_x"
)`, 1},
		// Not found (reflect): ids_test.go says so; the production code decodes only into
		// types of plain strings.
		{"a decoder into a struct holding ids is not found", `func f(b []byte) (c review.Change, err error) { err = json.Unmarshal(b, &c); return }`, 0},
		{"a conversion to a slice of a type parameter", `func mk[T ~string](s string) []T { return []T{T(s)} }`, 1},
		{"a conversion of a pointer of a string", `func f(s *string) *review.ThreadID { return (*review.ThreadID)(s) }`, 1},
		{"a part of an id", `func f(c review.Change) review.ChangeID { return c.ID[:4] }`, 1},
		{"a joining of ids", `func f(a, b review.ThreadID) review.ThreadID { return a + b }`, 1},
		{"a joining assigned", `func f(a, b review.ThreadID) review.ThreadID { a += b; return a }`, 1},
		{"a part as a string is not an id", `func f(c review.Change) string { return string(c.ID)[:4] }`, 0},
		{"the same id type converts", `func f(c review.Change) review.ChangeID { return review.ChangeID(c.ID) }`, 0},
		{"a decoder into an id", `func f(b []byte) (id review.ChangeID, err error) { err = json.Unmarshal(b, &id); return }`, 1},
		{"a parenthesised conversion", `func f(s string) review.ChangeID { return (review.ChangeID)(s) }`, 1},
		{"a conversion through an alias", `type A = review.ChangeID
func f(s string) A { return A(s) }`, 1},
		{"a conversion of a string constant", `func f() review.ChangeID { return review.ChangeID("chg_x") }`, 1},
		{"the empty conversion is the zero value", `func f() review.ChangeID { return review.ChangeID("") }`, 0},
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
			if got := idBackDoors(l.fset, f, info); len(got) != c.want {
				t.Errorf("found %q, want %d", got, c.want)
			}
		})
	}
}
