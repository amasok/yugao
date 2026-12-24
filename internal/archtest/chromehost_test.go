package archtest

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// The Chrome extension's host (openspec/changes/chrome-ask design-bridge.md 3 章) asks
// nothing of GitHub, runs no [agent] command, and reaches the repositories through its port
// (chromehost.Repos) only. chromeinstall is the command's own.
func TestChromeHostImports(t *testing.T) {
	banned := map[string][]string{
		"internal/chromehost": {"internal/github", "internal/ghsync", "internal/agentask", "internal/approvalkey",
			"internal/gitrepo", "internal/store", "internal/workspace", "internal/browser", "internal/localsock", "os/exec", "net", "net/http", "os"},
		"internal/chromeinstall": {"internal/github", "internal/approvalkey", "internal/gitrepo", "internal/store", "internal/workspace", "os/exec", "net", "net/http"},
	}
	var bad []string
	seen := map[string]bool{}
	productionFiles(t, func(_ *token.FileSet, f *ast.File, pkg, rel string) {
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			for dir, list := range banned {
				if !strings.HasPrefix(rel, dir+"/") {
					continue
				}
				seen[dir] = true
				for _, b := range list {
					if p == b || strings.HasSuffix(p, "/"+b) && strings.HasPrefix(b, "internal/") {
						bad = append(bad, rel+": "+p)
					}
				}
			}
			if strings.HasSuffix(p, "/internal/chromeinstall") && !strings.HasPrefix(rel, "cmd/yugao/") {
				bad = append(bad, rel+": "+p)
			}
		}
	})
	if len(seen) != len(banned) {
		t.Fatalf("the packages looked at: %v", seen)
	}
	report(t, bad, "imports the Chrome host and its install may not have")
}
