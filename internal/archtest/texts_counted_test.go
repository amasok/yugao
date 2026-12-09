package archtest

import (
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// TestTextCallsCheckErrorfN: i18n.ErrorfN takes the pair, the count, then the arguments of
// the text (asagao's #201).
func TestTextCallsCheckErrorfN(t *testing.T) {
	const src = `package x

import "github.com/amasok/yugao/internal/i18n"

var tThreads = i18n.NewN("%s (%d 件)", "%s (%d thread)", "%s (%d threads)")

func f(n int) {
	_ = i18n.ErrorfN(tThreads, n, "a", n)
	_ = i18n.ErrorfN(tThreads, n, "a") // too few
	_ = i18n.ErrorfN(tThreads, n, "a", n, n) // too many
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/x/x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := textCallProblems(fset, f, textDecls(f))
	want := []string{
		"internal/x/x.go:9: tThreads takes 2 arguments, given 1",
		"internal/x/x.go:10: tThreads takes 2 arguments, given 3",
	}
	if !slices.Equal(got, want) {
		t.Errorf("textCallProblems = %q, want %q", got, want)
	}
}
