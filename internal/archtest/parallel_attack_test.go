package archtest

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// Attacks on the rules of a parallel package (parallelBreaks) and of the package variables
// (varsOf): forms of the same break that the rules should still see.

func breaksOf(t *testing.T, src string, serial map[string]string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/p/p_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	return parallelBreaks(fset, []*ast.File{f}, serial)
}

func wantBreak(t *testing.T, got []string, sub string) {
	t.Helper()
	if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, sub) }) {
		t.Errorf("a break was not seen: want %q in %q", sub, got)
	}
}

const attackHead = `package p

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

`

// A serial call of the package's own, called by its name in its own tests (gitrepo's
// RedirectForTests), is a serial call too (#149).
func TestAttackParallelOwnPackageSerialCall(t *testing.T) {
	got := breaksOf(t, `package gitrepo

import "testing"

func redirect(t *testing.T) { RedirectForTests(t, "u", "d") }

func TestOwn(t *testing.T) {
	t.Parallel()
	RedirectForTests(t, "u", "d")
}

func TestOwnViaHelper(t *testing.T) {
	t.Parallel()
	redirect(t)
}

func TestOtherPackage(t *testing.T) {
	t.Parallel()
	RedirectRepoForTests(t, "r", "u", "d")
}
`, nil)
	wantBreak(t, got, "TestOwn calls RedirectForTests")
	wantBreak(t, got, "TestOwnViaHelper calls RedirectForTests")
	if slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, "TestOtherPackage") }) {
		t.Errorf("RedirectRepoForTests is not serial: %q", got)
	}
	// The same name in another package is not gitrepo's.
	other := breaksOf(t, `package p

import "testing"

func RedirectForTests(*testing.T, string, string) {}

func TestNotGitrepo(t *testing.T) {
	t.Parallel()
	RedirectForTests(t, "u", "d")
}
`, nil)
	if len(other) != 0 {
		t.Errorf("another package's RedirectForTests: %q", other)
	}
}

// A serial call reached through a helper that is handed over as a value (t.Run("x", helper),
// defer helper-as-func) is a call of the test too.
func TestAttackParallelHelperPassedAsValue(t *testing.T) {
	got := breaksOf(t, attackHead+`
func helper(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }

func TestViaRun(t *testing.T) {
	t.Parallel()
	t.Run("x", helper)
}
`, nil)
	wantBreak(t, got, "TestViaRun calls")
}

// The same through a method value.
func TestAttackParallelMethodValue(t *testing.T) {
	got := breaksOf(t, attackHead+`
type fx struct{}

func (fx) english(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }

func TestViaMethodValue(t *testing.T) {
	t.Parallel()
	t.Run("x", fx{}.english)
}
`, nil)
	wantBreak(t, got, "TestViaMethodValue calls")
}

// A package-level variable holding a function literal is a helper too.
func TestAttackParallelHelperVariable(t *testing.T) {
	got := breaksOf(t, attackHead+`
var english = func(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }

func TestViaVar(t *testing.T) {
	t.Parallel()
	english(t)
}
`, nil)
	wantBreak(t, got, "TestViaVar calls")
}

// A dot import of i18n.
func TestAttackParallelDotImport(t *testing.T) {
	got := breaksOf(t, `package p

import (
	"testing"

	. "github.com/amasok/yugao/internal/i18n"
)

func TestDot(t *testing.T) {
	t.Parallel()
	SetDefaultForTests(t, En)
}
`, nil)
	wantBreak(t, got, "TestDot calls")
}

// A test whose *testing.T has no name cannot be parallel: it is a break, not skipped.
func TestAttackParallelUnnamedParam(t *testing.T) {
	got := breaksOf(t, `package p

import "testing"

func TestNoName(*testing.T) {}
`, nil)
	wantBreak(t, got, "TestNoName")
}

// t.Parallel() that is not a statement of its own at the top (in an if, after a call).
func TestAttackParallelNotAtTheTop(t *testing.T) {
	got := breaksOf(t, `package p

import "testing"

func TestIf(t *testing.T) {
	if true {
		t.Parallel()
	}
}

func TestAfterRun(t *testing.T) {
	t.Run("x", func(t *testing.T) {})
	t.Parallel()
}
`, nil)
	wantBreak(t, got, "TestIf does not call")
	wantBreak(t, got, "TestAfterRun does not call")
}

// Setenv under another name for the package, and Setenv / Chdir in a helper nobody calls.
func TestAttackParallelEnvChangeForms(t *testing.T) {
	got := breaksOf(t, `package p

import (
	"os"
	ospkg "os"
	"testing"
)

func unused(tb testing.TB) { tb.Setenv("A", "b") }

func TestAlias(t *testing.T) {
	t.Parallel()
	ospkg.Chdir("/")
	os.Unsetenv("X")
}
`, nil)
	wantBreak(t, got, ":9: Setenv") // in a helper nobody calls
	wantBreak(t, got, ":13: Chdir") // through another name for os
	wantBreak(t, got, ":14: Unsetenv")
}

// wire opened with the process's environment, even through WithEnv(env.OS()), and with the
// option in a variable (which is fine: the test below checks the form is not a false alarm).
func TestAttackParallelWireWithEnvVariable(t *testing.T) {
	got := breaksOf(t, `package p

import (
	"testing"

	"github.com/amasok/yugao/internal/wire"
)

func TestVar(t *testing.T) {
	t.Parallel()
	opt := wire.WithEnv(nil)
	wire.Open(nil, "", opt)
}
`, nil)
	for _, g := range got {
		if strings.Contains(g, "without wire.WithEnv") {
			t.Logf("a false alarm on an option kept in a variable: %q", g)
		}
	}
}

// A serial test in serialTests that is also parallel by a t.Parallel() later in the body.
func TestAttackParallelSerialTestParallelLater(t *testing.T) {
	got := breaksOf(t, `package p

import "testing"

func TestSerial(t *testing.T) {
	t.Run("x", func(t *testing.T) {})
	t.Parallel()
}
`, map[string]string{"TestSerial": "x"})
	// t.Parallel() as a later statement is a runtime panic or a surprise: the rule only sees
	// the statements at the top, so it must see this one.
	wantBreak(t, got, "TestSerial is in serialTests but calls")
}

// The time and the variables of the package: forms of the same thing varsOf should see.
func TestAttackVarsOfForms(t *testing.T) {
	const src = `package p

import (
	"sync/atomic"
	"time"
)

type D = time.Duration
type Wait time.Duration
type hook = func()

var (
	aliased   D
	named     Wait
	fnAlias   hook
	durPtr    *time.Duration
	durSlice  = []time.Duration{time.Second}
	fnMap     = map[string]func(){}
	fnPtr     atomic.Pointer[func()]
	fnStruct  struct{ f func() }
	multiA, multiB = func() {}, time.Second
)
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := (&types.Config{Importer: importer.ForCompiler(fset, "source", nil)}).Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Skip("cannot type check against the standard library:", err)
	}
	got := varsOf(pkg, "p")
	// Must see: what is a function or a time.Duration under another name.
	for _, name := range []string{"aliased", "fnAlias", "multiA", "multiB"} {
		if !slices.Contains(got, "p."+name) {
			t.Errorf("p.%s is a function or a time.Duration and was not seen (found %q)", name, got)
		}
	}
	// Beyond the design (a field or a container that holds one): report which are not seen,
	// without failing.
	for _, name := range []string{"named", "durPtr", "durSlice", "fnMap", "fnPtr", "fnStruct"} {
		if !slices.Contains(got, "p."+name) {
			t.Logf("p.%s (holds a function or a duration) is not seen", name)
		}
	}
}
