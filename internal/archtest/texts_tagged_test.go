package archtest

import (
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeTextGraph makes, in a temporary folder, a package internal/x with a file every system
// builds (x.go), a file none of linux, darwin and windows builds (x_plan9.go, in tagged) and a
// test file, each making a pair outside a package variable.
func fakeTextGraph(t *testing.T) *graph {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "internal", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := func(tag string) string {
		return tag + `package x

import "github.com/amasok/yugao/internal/i18n"

func f() { _ = i18n.New("あ", "a") }
`
	}
	for name, body := range map[string]string{
		"x.go":       src(""),
		"x_plan9.go": src("//go:build plan9\n\n"),
		"x_test.go":  src(""),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &graph{
		imports: map[string]map[string]bool{"internal/x": {}},
		pkgs:    map[string]*pkgInfo{"internal/x": {dir: dir, files: []string{"x.go"}, tagged: []string{"x_plan9.go"}}},
	}
}

// TestTextChecksReadTaggedFiles: the text checks read the files that none of linux, darwin
// and windows builds, and the tests (asagao's #201).
func TestTextChecksReadTaggedFiles(t *testing.T) {
	g := fakeTextGraph(t)
	fset := token.NewFileSet()
	var names []string
	var bad []string
	for _, f := range parsePackage(t, fset, g, "internal/x") {
		names = append(names, filepath.Base(fset.Position(f.Package).Filename))
		bad = append(bad, textsOutsideVars(fset, f)...)
	}
	if want := []string{"x.go", "x_plan9.go"}; !slices.Equal(names, want) {
		t.Errorf("parsePackage read %q, want %q", names, want)
	}
	if len(bad) != 2 {
		t.Errorf("textsOutsideVars over the package = %q, want 2 (x.go and x_plan9.go)", bad)
	}
	tests := parseTests(t, fset, g, "internal/x")
	if len(tests) != 1 || len(textsOutsideVars(fset, tests[0])) != 1 {
		t.Errorf("parseTests did not read x_test.go, or its pair was not found")
	}
}

// TestMissingTextImportsFound: a package that makes pairs and is not imported blank in
// texts_test.go is reported; once imported, it is not.
func TestMissingTextImportsFound(t *testing.T) {
	g := fakeTextGraph(t)
	fset := token.NewFileSet()
	if got := missingTextImports(t, fset, g, map[string]bool{}); !slices.Equal(got, []string{"internal/x"}) {
		t.Errorf("missingTextImports = %q, want [internal/x]", got)
	}
	if got := missingTextImports(t, fset, g, map[string]bool{"internal/x": true}); len(got) != 0 {
		t.Errorf("missingTextImports with the import = %q, want none", got)
	}
}

// TestTaggedFilesAreNotInFiles: a file one system of linux, darwin and windows builds is in
// files only, and test files are in neither.
func TestTaggedFilesAreNotInFiles(t *testing.T) {
	g := loadModule(t)
	for name, p := range g.pkgs {
		for _, f := range p.tagged {
			if filepath.Ext(f) != ".go" || strings.HasSuffix(f, "_test.go") {
				t.Errorf("%s: tagged has %s", name, f)
			}
			if slices.Contains(p.files, f) {
				t.Errorf("%s: %s is in files and tagged", name, f)
			}
		}
	}
	s := g.pkgs["internal/filelock"]
	if s == nil || len(s.tagged) != 0 || !slices.Contains(s.files, "lock_unix.go") || !slices.Contains(s.files, "lock_windows.go") {
		t.Errorf("internal/filelock = %+v, want lock_unix.go and lock_windows.go in files and nothing tagged", s)
	}
}
