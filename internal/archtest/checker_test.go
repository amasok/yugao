package archtest

import (
	"strings"
	"testing"
)

// The checks fail when they should, on made-up imports.
func TestImportRuleCatchesViolations(t *testing.T) {
	const m = modulePath + "/"
	for _, tc := range []struct {
		from, imp string
		std       bool
		bad       bool
	}{
		{"internal/domain/review", "os", true, true},
		{"internal/domain/review", "net/http", true, true},
		{"internal/domain/review", "math/rand/v2", true, true},
		{"internal/domain/review", "time", true, false},
		{"internal/domain/review", m + "internal/store", false, true},
		{"internal/domain/review", m + "internal/termsafe", false, true},
		{"internal/app", m + "internal/store", false, true},
		{"internal/app", m + "internal/domain/review", false, false},
		{"internal/app", m + "internal/settings", false, false},
		{"internal/app", "modernc.org/sqlite", false, true},
		{"internal/cli", m + "internal/store", false, true},
		{"internal/cli", m + "internal/github", false, true},
		{"internal/cli", m + "internal/tui", false, true},
		{"internal/cli", m + "internal/browser", false, false},
		{"internal/cli", m + "internal/app", false, false},
		{"internal/cli", "os/exec", true, true},
		{"internal/cli", "github.com/spf13/cobra", false, false},
		{"internal/tui", "github.com/spf13/cobra", false, true},
		{"internal/store", m + "internal/github", false, true},
		{"internal/store", m + "internal/termsafe", false, false},
		{"internal/store", "modernc.org/sqlite/lib", false, false},
		{"internal/github", "modernc.org/sqlite", false, true},
		{"internal/github", "example.com/unknown", false, true},
		{"internal/termsafe", m + "internal/xdg", false, true},
		{"internal/settings", m + "internal/xdg", false, false},
		{"internal/settings", m + "internal/config", false, true},
		{"internal/store", m + "internal/testsupport/storefile", false, true},
		{"internal/store", m + "internal/testguard", false, true},
		{"cmd/yugao", m + "internal/archtest", false, true},
		{"cmd/yugao", m + "internal/store", false, false},
		{"internal/testsupport/fakegithub", m + "internal/testsupport/fakehttp", false, false},
		{"internal/testsupport/fakegithub", m + "internal/github", false, true},
	} {
		why := importRule(tc.from, tc.imp, tc.std)
		if (why != "") != tc.bad {
			t.Errorf("%s -> %s: %q, want violation %v", tc.from, tc.imp, why, tc.bad)
		}
	}
}

func TestLayerOf(t *testing.T) {
	for p, want := range map[string]layer{
		"internal/domain/review/sub":    layerDomain,
		"internal/testsupport/fakehttp": layerTestSupport,
		"internal/store":                layerAdapter,
	} {
		if got, ok := layerOf(p); !ok || got != want {
			t.Errorf("layerOf(%s) = %q, %v", p, got, ok)
		}
	}
	if _, ok := layerOf("internal/new"); ok {
		t.Error("an unlisted package has a layer")
	}
}

// The graph checks report unknown packages, indirect external modules and unused entries.
func TestGraphChecks(t *testing.T) {
	g := &graph{
		imports: map[string]map[string]bool{
			"internal/new":      {},
			"internal/settings": {modulePath + "/internal/xdg": true},
			"internal/store":    {"strings": true, "golang.org/x/sys/unix": true},
		},
		deps: map[string]map[string]bool{
			"internal/settings": {"github.com/x/y": true, "strings": true},
		},
		std: map[string]bool{"strings": true},
	}
	if u := unknownPackages(g); len(u) != 1 || u[0] != "internal/new" {
		t.Errorf("unknown = %q", u)
	}
	if ind := indirectExternal(g); len(ind) != 1 || !strings.Contains(ind[0], "github.com/x/y") {
		t.Errorf("indirect = %q", ind)
	}
	if un := unusedExternal(g); len(un) != 1 || !strings.Contains(un[0], "modernc.org/sqlite") {
		t.Errorf("unused = %q", un)
	}
}
