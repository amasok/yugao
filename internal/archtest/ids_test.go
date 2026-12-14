package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The ids of a change, a thread and a comment have their own types (review.ChangeID,
// ThreadID, CommentID; C13, #154), and a value of them is made only by the Parse functions
// of internal/domain/review/ids.go, which check the id's form. The production code is type
// checked here so that none of it makes one another way:
//   - a conversion to one of them (review.ChangeID(s)), whatever the name of the import,
//     from anything but the same type (a thread's id is not a change's), and a conversion
//     to a pointer of one ((*review.ChangeID)(p), from a pointer of a string);
//   - a conversion to a type parameter (T(s) made a ChangeID when T is one);
//   - a part of one (id[:4]) or a joining of them (a + b, a += b), still of an id type;
//   - a constant of one of them other than "" (the zero value, "no id"): an untyped string
//     constant given where one is wanted converts without a conversion;
//   - the address of one of them (&c.ID): a pointer handed to Scan or to a decoder writes a
//     value nothing checked.
//
// Not found here: a decoder (reflect) writing into a struct that holds an id (&change);
// the production code decodes only into types of plain strings.

// idTypes are the id types, in reviewPkgPath.
var idTypes = map[string]bool{"ChangeID": true, "ThreadID": true, "CommentID": true}

const reviewPkgPath = modulePath + "/internal/domain/review"

// idMakers are the production files allowed to make an id from a string.
var idMakers = map[string]bool{
	"internal/domain/review/ids.go": true,
}

func TestIDsAreMadeOnlyByTheirParse(t *testing.T) {
	l := loadTypedModule(t)
	var bad []string
	made := 0
	for _, p := range l.pkgs {
		for _, f := range p.files {
			rel, err := filepath.Rel(l.root, l.fset.Position(f.Pos()).Filename)
			if err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			for _, u := range idBackDoors(l.fset, f, p.info) {
				if idMakers[rel] {
					made++
					continue
				}
				bad = append(bad, rel+": "+u)
			}
		}
	}
	sort.Strings(bad)
	report(t, bad, "a review id is made without its Parse function")
	if made != len(idTypes) {
		t.Errorf("ids.go makes %d ids, want %d (one per Parse): the check looks at the wrong thing", made, len(idTypes))
	}
}

// TestIDBackDoorsFinds checks the check.
func TestIDBackDoorsFinds(t *testing.T) {
	l := loadTypedModule(t)
	head := "package x\n\nimport (\n\t\"fmt\"\n\t\"github.com/amasok/yugao/internal/domain/review\"\n\trv \"github.com/amasok/yugao/internal/domain/review\"\n)\n\nvar _ = fmt.Sprint\nvar _ rv.ChangeID\nvar _ review.ChangeID\n\n"
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"a conversion", `func f(s string) review.ChangeID { return review.ChangeID(s) }`, 1},
		{"a conversion under another name", `func f(s string) rv.ThreadID { return rv.ThreadID(s) }`, 1},
		{"a conversion of a comment id", `func f(s string) review.CommentID { return review.CommentID(s) }`, 1},
		{"a conversion inside an expression", `func f(s string) bool { return review.ChangeID(s+"x") == "" }`, 1},
		{"an untyped constant given", `func f() review.ChangeID { return "chg_01J00000000000000000000001" }`, 1},
		{"an untyped constant in a field", `func f() review.Change { return review.Change{ID: "chg_x"} }`, 1},
		{"a constant declared of the type", `const c review.ThreadID = "th_x"
func f() review.ThreadID { return c }`, 2},
		{"the address handed out", `func f(c *review.Change) any { return &c.ID }`, 1},
		{"a new id", `func f() any { return new(review.CommentID) }`, 1},
		{"the zero value compared", `func f(c review.Change) bool { return c.ID == "" }`, 0},
		{"the zero value returned", `func f() review.ChangeID { return "" }`, 0},
		{"the parse function", `func f(s string) (review.ChangeID, error) { return review.ParseChangeID(s) }`, 0},
		{"an id to text", `func f(c review.Change) string { return string(c.ID) + c.ID.String() }`, 0},
		{"an id copied", `func f(c review.Change) review.ChangeID { id := c.ID; return review.ChangeID(id) }`, 0},
		{"a map keyed by an id", `func f(c review.Change) map[review.ChangeID]bool { return map[review.ChangeID]bool{c.ID: true} }`, 0},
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
			got := idBackDoors(l.fset, f, info)
			if len(got) != c.want {
				t.Errorf("found %q, want %d", got, c.want)
			}
		})
	}
}

// idType reports whether t is one of the id types.
func idType(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	o := n.Obj()
	return o.Pkg() != nil && o.Pkg().Path() == reviewPkgPath && idTypes[o.Name()]
}

// orPointer reports whether t is of a type is reports, or a pointer of one. These are the
// only types holding one that a value of another type converts to: Go converts *string to
// *review.ChangeID (their bases have the same underlying type), but a slice, map or struct
// of ids only from a type whose elements or fields are the same id types.
func orPointer(is func(types.Type) bool, t types.Type) bool {
	t = types.Unalias(t)
	if is(t) {
		return true
	}
	p, ok := t.Underlying().(*types.Pointer)
	return ok && is(types.Unalias(p.Elem()))
}

// idBackDoors are the places of f (type checked into info) that make an id without its
// Parse function: a conversion to an id type (from something that is not one), a constant
// of an id type other than "", and the address of an id (or new of one).
func idBackDoors(fset *token.FileSet, f *ast.File, info *types.Info) []string {
	return madeBackDoors(fset, f, info, idType, false)
}

// madeBackDoors are the places of f (type checked into info) that make a value of a type is
// reports (a string type whose values only its own functions make) another way: a
// conversion to it (from something that is not of it), a conversion to a type parameter, a
// constant of it other than "" (and, in generic code, a string constant other than "" of a
// type parameter's type), a part of one (x[:4]), the address of one (or new of one), a
// conversion of an unsafe.Pointer to a pointer of something holding one, and, unless
// joinOK, a joining of two of them (a + b, a += b).
func madeBackDoors(fset *token.FileSet, f *ast.File, info *types.Info, is func(types.Type) bool, joinOK bool) []string {
	idType := is
	idOrPointer := func(t types.Type) bool { return orPointer(is, t) }
	var out []string
	at := func(n ast.Node, what string) {
		out = append(out, fmt.Sprintf("%d: %s", fset.Position(n.Pos()).Line, what))
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			// In generic code a string constant (or constant expression) has the type
			// parameter's type until the function is called with one of these types:
			// refused whatever it is called with, as a conversion to a type parameter is.
			if tv := info.Types[e]; true {
				if s, ok := typeParamString(e, tv, info); ok && s != `""` {
					at(e, "the constant "+s+" as the type parameter "+tv.Type.String())
					return false
				}
			}
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			fun := info.Types[n.Fun]
			if fun.IsType() && len(n.Args) == 1 {
				arg := info.Types[n.Args[0]]
				if _, ok := types.Unalias(fun.Type).(*types.TypeParam); ok && !types.Identical(fun.Type, arg.Type) {
					at(n, "a conversion to the type parameter "+fun.Type.String())
					return false
				}
				if p, ok := fun.Type.Underlying().(*types.Pointer); ok && isUnsafePointer(arg.Type) && !idOrPointer(fun.Type) && holds(is, p.Elem(), map[types.Type]bool{}) {
					at(n, "a conversion from unsafe.Pointer to "+fun.Type.String())
					return false
				}
				if idOrPointer(fun.Type) && !types.Identical(fun.Type, arg.Type) {
					if arg.Value != nil && arg.Value.ExactString() == `""` {
						return false // the zero value, "no id"
					}
					at(n, "a conversion to "+fun.Type.String())
					return false // its argument, a constant, is the same back door
				}
			}
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 {
				if b, ok := info.Uses[id].(*types.Builtin); ok && b.Name() == "new" && idType(info.Types[n.Args[0]].Type) {
					at(n, "new of "+info.Types[n.Args[0]].Type.String())
				}
			}
		case *ast.BinaryExpr:
			if n.Op == token.ADD && idType(info.Types[n].Type) && !joinOK {
				at(n, "a joining of ids")
				return false
			}
		case *ast.SliceExpr:
			if idType(info.Types[n].Type) {
				at(n, "a part of an id")
				return false
			}
		case *ast.AssignStmt:
			if n.Tok == token.ADD_ASSIGN && len(n.Lhs) == 1 && idType(info.Types[n.Lhs[0]].Type) && !joinOK {
				at(n, "a joining of ids")
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND && idType(info.Types[n.X].Type) {
				at(n, "the address of an id")
			}
		case ast.Expr:
			tv, ok := info.Types[n]
			if ok && tv.Value != nil && idType(tv.Type) && !tv.IsType() {
				if s := tv.Value.ExactString(); s != `""` {
					at(n, "the constant "+s+" as "+tv.Type.String())
				}
				return false
			}
		}
		return true
	})
	return out
}

// typeParamString is the string constant n is (as its exact Go form), when its type is a
// type parameter: go/types records no value for it then.
func typeParamString(n ast.Expr, tv types.TypeAndValue, info *types.Info) (string, bool) {
	if _, ok := types.Unalias(tv.Type).(*types.TypeParam); !ok || tv.IsType() {
		return "", false
	}
	if tv.Value != nil {
		// a constant expression ("a" + "b") has its value recorded
		return tv.Value.ExactString(), tv.Value.Kind() == constant.String
	}
	switch n := ast.Unparen(n).(type) {
	case *ast.BasicLit:
		if n.Kind != token.STRING {
			return "", false
		}
		v := constant.MakeFromLiteral(n.Value, n.Kind, 0)
		return v.ExactString(), v.Kind() == constant.String
	case *ast.Ident:
		c, ok := info.Uses[n].(*types.Const)
		if !ok || c.Val().Kind() != constant.String {
			return "", false
		}
		return c.Val().ExactString(), true
	case *ast.SelectorExpr:
		c, ok := info.Uses[n.Sel].(*types.Const)
		if !ok || c.Val().Kind() != constant.String {
			return "", false
		}
		return c.Val().ExactString(), true
	}
	return "", false
}

// isUnsafePointer reports whether t is unsafe.Pointer.
func isUnsafePointer(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)
	return ok && b.Kind() == types.UnsafePointer
}

// holds reports whether a value of t holds a value of a type is reports: t is one, or a
// pointer, slice, array, map, channel or struct with one inside.
func holds(is func(types.Type) bool, t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if is(t) {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return holds(is, u.Elem(), seen)
	case *types.Slice:
		return holds(is, u.Elem(), seen)
	case *types.Array:
		return holds(is, u.Elem(), seen)
	case *types.Chan:
		return holds(is, u.Elem(), seen)
	case *types.Map:
		return holds(is, u.Key(), seen) || holds(is, u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if holds(is, u.Field(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

type typedModule struct {
	root string
	fset *token.FileSet
	imp  types.Importer
	pkgs []checkedPkg
}

// loadTypedModule type checks the production files of every package of the module from
// their source, with their imports read from the go command's export data.
func loadTypedModule(t *testing.T) typedModule {
	t.Helper()
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(gocmd, "list", "-deps", "-export", "-json=ImportPath,Dir,GoFiles,Export", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v: %s", err, stderr.String())
	}
	type listed struct {
		ImportPath, Dir, Export string
		GoFiles                 []string
	}
	exports := map[string]string{}
	var own []listed
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listed
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if _, ok := moduleRel(p.ImportPath); ok || strings.HasPrefix(p.ImportPath, modulePath+"/") {
			own = append(own, p)
		}
	}
	if len(own) == 0 {
		t.Fatal("go list found no package of the module")
	}
	l := typedModule{root: root, fset: token.NewFileSet()}
	l.imp = importer.ForCompiler(l.fset, "gc", func(path string) (io.ReadCloser, error) {
		e := exports[path]
		if e == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(e)
	})
	for _, p := range own {
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(l.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := newInfo()
		if _, err := (&types.Config{Importer: l.imp}).Check(p.ImportPath, l.fset, files, info); err != nil {
			t.Fatalf("%s: %v", p.ImportPath, err)
		}
		l.pkgs = append(l.pkgs, checkedPkg{files: files, info: info})
	}
	return l
}
