package archtest

import (
	"go/parser"
	"go/token"
	"testing"
)

// Ways to reach repopath's constructors of a Common that the check must still find
// (Issue #154 段 c), and shapes that are not one.
func TestAttackRepoPathCallsFinds(t *testing.T) {
	const imp = `import "github.com/amasok/yugao/internal/repopath"` + "\n"
	for name, c := range map[string]struct {
		src  string
		want int
	}{
		"aliased, as a value": {`package x
import rp "github.com/amasok/yugao/internal/repopath"
var f = rp.ResolveCommon`, 1},
		"aliased, passed as an argument": {`package x
import rp "github.com/amasok/yugao/internal/repopath"
func g() { use(rp.FoundCommon) }`, 1},
		"aliased, in a struct field": {`package x
import rp "github.com/amasok/yugao/internal/repopath"
var s = struct{ f func(string) (rp.Common, error) }{rp.ResolveCommon}`, 1},
		"in a closure": {`package x
` + imp + `func g() { func() { _, _ = repopath.FoundCommon("") }() }`, 1},
		"in a go statement": {`package x
` + imp + `func g() { go repopath.ResolveCommon("") }`, 1},
		"in a defer": {`package x
` + imp + `func g() { defer repopath.FoundCommon("") }`, 1},
		"raw string import path, aliased": {"package x\nimport rp `github.com/amasok/yugao/internal/repopath`\nvar f = rp.ResolveCommon", 1},
		"two aliases": {`package x
import a "github.com/amasok/yugao/internal/repopath"
import b "github.com/amasok/yugao/internal/repopath"
var f, g = a.ResolveCommon, b.FoundCommon`, 2},
		"both constructors in one call chain": {`package x
` + imp + `var f = []any{repopath.ResolveCommon, repopath.FoundCommon}`, 2},
		"ResolveTop is not a Common maker": {`package x
` + imp + `var f = repopath.ResolveTop`, 0},
		"a method of the same name on another value": {`package x
func g(o other) { o.ResolveCommon("") }`, 0},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", c.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := len(repoPathCalls(f)); got != c.want {
			t.Errorf("%s: %d found, want %d", name, got, c.want)
		}
	}
}

// What the table allows is exactly the two production packages: another package listed
// there would let it make a Common.
func TestAttackRepoPathMakersTable(t *testing.T) {
	want := map[string]string{"ResolveCommon": "internal/gitrepo", "FoundCommon": "internal/workspace"}
	if len(repoPathMakers) != len(want) {
		t.Fatalf("repoPathMakers = %v", repoPathMakers)
	}
	for k, v := range want {
		if repoPathMakers[k] != v {
			t.Errorf("repoPathMakers[%s] = %q, want %q", k, repoPathMakers[k], v)
		}
	}
}
