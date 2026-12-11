package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// A helper in a serialFiles file that changes the process's environment, or opens wire
// without WithEnv, must not slip through when a parallel test in another file calls it
// (the rules are not checked in the serial file itself).
func TestParallelBreaksSerialFileHelperWithProcessEnv(t *testing.T) {
	serialSrc := `package p

import (
	"testing"

	"github.com/amasok/yugao/internal/wire"
)

func setXDG(t *testing.T) { t.Setenv("XDG_STATE_HOME", t.TempDir()) }

func openBare(t *testing.T) { wire.Open(nil, "") }
`
	otherSrc := `package p

import "testing"

func TestA(t *testing.T) { t.Parallel(); setXDG(t) }
func TestB(t *testing.T) { t.Parallel(); openBare(t) }
`
	fset := token.NewFileSet()
	var files []*ast.File
	for name, src := range map[string]string{"cross_x_test.go": serialSrc, "other_test.go": otherSrc} {
		f, err := parser.ParseFile(fset, "/m/internal/p/"+name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	got := parallelBreaks(fset, files, nil, "cross*_test.go")
	for _, name := range []string{"TestA", "TestB"} {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, name) }) {
			t.Errorf("%s calls a serial-file helper that touches the process's environment, not found: %q", name, got)
		}
	}
}
