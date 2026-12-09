package archtest

// Attacks on the text checks (texts_test.go): the checkers must find the mistakes they are
// there for, in the shapes a careless change would take.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func parseSample(t *testing.T, path, src string) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return fset, f
}

// New is found outside a package variable in every shape: in a closure called from a var,
// as an argument of another call, taken as a value, in init, in a local var, in a method.
func TestTextsOutsideVarsShapes(t *testing.T) {
	const src = `package x

import "github.com/amasok/yugao/internal/i18n"

var ok1 = i18n.New("あ", "a")
var ok2, ok3 = i18n.New("い", "i"), i18n.NewN("う", "u", "us")
var _ = i18n.New("え", "e")
var (
	ok4 = i18n.NewN("お", "o", "os")
)

var closure = func() i18n.Text { return i18n.New("か", "k") }() // line 12
var wrapped = wrap(i18n.New("き", "k"))                        // line 13
var asValue = i18n.New                                          // line 14

func wrap(t i18n.Text) i18n.Text { return t }

func init() { _ = i18n.NewN("く", "k", "ks") } // line 18

type T struct{}

func (T) m() {
	var local = i18n.New("け", "k") // line 23
	_ = local
	defer func() { _ = i18n.New("こ", "k") }() // line 25
}
`
	fset, f := parseSample(t, "/m/internal/x/x.go", src)
	got := textsOutsideVars(fset, f)
	want := []string{
		"internal/x/x.go:12: i18n.New",
		"internal/x/x.go:13: i18n.New",
		"internal/x/x.go:14: i18n.New",
		"internal/x/x.go:18: i18n.NewN",
		"internal/x/x.go:23: i18n.New",
		"internal/x/x.go:25: i18n.New",
	}
	if !slices.Equal(got, want) {
		t.Errorf("textsOutsideVars =\n%q\nwant\n%q", got, want)
	}
}

// The count of arguments is checked in both directions, for the four calls, with an
// alias for the package, and a pair of another package is not mistaken.
func TestTextCallProblemsBothDirections(t *testing.T) {
	const src = `package x

import l "github.com/amasok/yugao/internal/i18n"

var (
	tNone = l.New("なし", "none")
	tOne  = l.New("%s", "%s")
	tTwo  = l.NewN("%d 件の %s", "%d of %s", "%d of %s")
	tPct  = l.New("100%% です", "100%% done")
	tIdx  = l.New("%[2]s %[1]s", "%[2]s %[1]s")
	tStar = l.New("%*d", "%*d")
)

func f(lang l.Lang, err error) {
	_ = tNone.F(lang, 1)         // line 16: too many
	_ = tOne.F(lang, 1, 2)       // line 17: too many
	_ = tTwo.N(lang, 2, 1)       // line 18: too few
	_ = tTwo.N(lang, 2, 1, "a", "b") // line 19: too many
	_ = l.Errorf(tOne, 1, 2)     // line 20: too many
	_ = l.ErrorfN(tTwo, 2, 1)    // line 21: too few
	_ = l.Errorf(tNone)
	_ = tPct.F(lang)
	_ = tPct.F(lang, 1)          // line 24: too many (%% takes nothing)
	_ = tIdx.F(lang, "a", "b")
	_ = tIdx.F(lang, "a")        // line 26: too few
	_ = tStar.F(lang, 3, 4)
	_ = tStar.F(lang, 3)         // line 28: too few
}
`
	fset, f := parseSample(t, "/m/internal/x/x.go", src)
	got := textCallProblems(fset, f, textDecls(f))
	var lines []string
	for _, g := range got {
		lines = append(lines, strings.SplitN(g, ": ", 2)[0])
	}
	want := []int{15, 16, 17, 18, 19, 20, 23, 25, 27}
	var wantLines []string
	for _, n := range want {
		wantLines = append(wantLines, "internal/x/x.go:"+strconv.Itoa(n))
	}
	if !slices.Equal(lines, wantLines) {
		t.Errorf("textCallProblems found %q\nwant %q", got, wantLines)
	}
}

// SetDefault is found in every shape: aliased import, a function literal, a method value
// stored in a struct, a dot import; and a blank import is not a use.
func TestSetDefaultCallsShapes(t *testing.T) {
	const src = `package x

import (
	i "github.com/amasok/yugao/internal/i18n"
)

var set = i.SetDefault // line 7

func f() {
	go func() { i.SetDefault(i.En) }() // line 10
	_ = struct{ f func(i.Lang) }{i.SetDefault} // line 11
}
`
	fset, f := parseSample(t, "/m/internal/x/x.go", src)
	got := setDefaultCalls(fset, f)
	want := []string{"internal/x/x.go:7: i.SetDefault", "internal/x/x.go:10: i.SetDefault", "internal/x/x.go:11: i.SetDefault"}
	if !slices.Equal(got, want) {
		t.Errorf("setDefaultCalls = %q, want %q", got, want)
	}
	const blank = `package x

import _ "github.com/amasok/yugao/internal/i18n"
`
	fset, f = parseSample(t, "/m/internal/x/y.go", blank)
	if got := setDefaultCalls(fset, f); got != nil {
		t.Errorf("blank import: %q", got)
	}
}

// The one file that may set the language is told by its path from internal/ or cmd/: a
// main.go of another folder is not it.
func TestSetDefaultFileIsExact(t *testing.T) {
	for _, c := range []struct {
		path string
		is   bool
	}{
		{"/r/cmd/yugao/main.go", true},
		{"/r/.worktrees/i18n-1/cmd/yugao/main.go", true},
		{"/r/internal/x/main.go", false},
		{"/r/cmd/other/main.go", false},
		{"/r/cmd/yugao/web.go", false},
		{"/r/cmd/yugao/sub/main.go", false},
		{"/r/internal/foo/cmd/yugao/main.go", false},
	} {
		if got := relPath(c.path) == setDefaultFile; got != c.is {
			t.Errorf("relPath(%q) = %q: is the file = %v, want %v", c.path, relPath(c.path), got, c.is)
		}
	}
}

// relPath must not depend on the folder the repository is checked out in: a checkout under
// a folder named internal or cmd still finds cmd/yugao/main.go.
func TestRelPathIgnoresTheCheckoutFolder(t *testing.T) {
	saved := moduleRoot
	t.Cleanup(func() { moduleRoot = saved })
	for _, root := range []string{"/home/internal/yugao", "/srv/cmd/yugao", "/home/internal/cmd/yugao"} {
		moduleRoot = filepath.FromSlash(root) // the module checked out there
		if got := relPath(filepath.FromSlash(root + "/cmd/yugao/main.go")); got != setDefaultFile {
			t.Errorf("relPath(%q) = %q, want %q", root+"/cmd/yugao/main.go", got, setDefaultFile)
		}
	}
}

// In the root's file, SetDefault is called only inside decideLang (the file is let through
// whole by TestOnlyTheRootSetsTheLanguage, so this keeps it from spreading in the file).
func TestSetDefaultOnlyInDecideLang(t *testing.T) {
	g := loadModule(t)
	pkg := g.pkgs["cmd/yugao"]
	if pkg == nil {
		t.Fatal("no cmd/yugao")
	}
	fset := token.NewFileSet()
	path := filepath.Join(pkg.dir, "main.go")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	name := i18nName(f)
	inDecide, elsewhere := 0, 0
	for _, d := range f.Decls {
		fd, isFunc := d.(*ast.FuncDecl)
		ast.Inspect(d, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == name && sel.Sel.Name == "SetDefault" {
				if isFunc && fd.Name.Name == "decideLang" {
					inDecide++
				} else {
					elsewhere++
				}
			}
			return true
		})
	}
	if inDecide != 1 || elsewhere != 0 {
		t.Errorf("i18n.SetDefault in cmd/yugao/main.go: %d in decideLang, %d elsewhere; want 1 and 0", inDecide, elsewhere)
	}
}

// The tagged files are parsed too: a SetDefault or a pair outside a var in a file no
// linux, darwin or windows build reads is found (the fake package of texts_tagged_test.go).
func TestTaggedFileHoldsSetDefault(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "internal", "y")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "//go:build plan9\n\npackage y\n\nimport \"github.com/amasok/yugao/internal/i18n\"\n\nfunc f() { i18n.SetDefault(i18n.En) }\n"
	if err := os.WriteFile(filepath.Join(dir, "y_plan9.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &graph{
		imports: map[string]map[string]bool{"internal/y": {}},
		pkgs:    map[string]*pkgInfo{"internal/y": {dir: dir, tagged: []string{"y_plan9.go"}}},
	}
	fset := token.NewFileSet()
	var found []string
	for _, f := range parsePackage(t, fset, g, "internal/y") {
		found = append(found, setDefaultCalls(fset, f)...)
	}
	if len(found) != 1 {
		t.Errorf("found %q, want the SetDefault of y_plan9.go", found)
	}
}

// japaneseLiterals: Japanese in a raw string, in an English pair's second argument, joined
// with +, in a struct tag-like constant, and in a comment (not a literal).
func TestJapaneseLiteralsShapes(t *testing.T) {
	const src = `package x

import "github.com/amasok/yugao/internal/i18n"

// 日本語のコメントは文字列ではない
var tA = i18n.New("あ", "a")
var tB = i18n.New("い", "日本語 in English") // line 7: the English has Japanese
var raw = ` + "`生`" + `                              // line 8
const c = "定" + "数"                       // line 9 (two literals)

func f() string { return "戻り" } // line 11
`
	fset, f := parseSample(t, "/m/internal/x/x.go", src)
	got := japaneseLiterals(fset, f, nil)
	var lines []string
	for _, g := range got {
		lines = append(lines, strings.SplitN(g, ": ", 2)[0])
	}
	for _, want := range []string{"internal/x/x.go:8", "internal/x/x.go:9", "internal/x/x.go:11"} {
		if !slices.Contains(lines, want) {
			t.Errorf("japaneseLiterals missed %s: %q", want, got)
		}
	}
	for _, bad := range []string{"internal/x/x.go:5", "internal/x/x.go:6"} {
		if slices.Contains(lines, bad) {
			t.Errorf("japaneseLiterals flagged %s (the comment or a Japanese side of a pair): %q", bad, got)
		}
	}
}
