package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// nudgeNames are the names that reach an agent's terminal (#433, openspec/changes/agent-nudge
// design.md 9 章): what puts a line there, what keeps where, and what makes them.
var nudgeNames = []string{"NudgeDesk", "NewNudgeDesk", "NudgeDeskOptions", "AgentPanes", "NudgeTargets", "NewAgentTargets", "AgentTargets", "NudgeAlone", "herdrPanes"}

// nudgeAllowed are the files (or folders, ending in /) that may name them, or import
// internal/herdr: the TUI and what makes it.
var nudgeAllowed = []string{"internal/app/nudge", "internal/approvalkey/agenttargets.go", "internal/herdr/", "internal/tui/", "internal/wire/agent_notify", "internal/wire/agent_places.go", "internal/wire/wire.go", "cmd/yugao/tui"}

// nudgeUses are the breaks in the file rel: a name of nudgeNames, or an import of
// internal/herdr anywhere but in internal/wire's agent_notify files.
func nudgeUses(fset *token.FileSet, f *ast.File, rel string) []string {
	var bad []string
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == modulePath+"/internal/herdr" && !strings.HasPrefix(rel, "internal/wire/agent_notify") {
			bad = append(bad, rel+" imports internal/herdr")
		}
	}
	if slices.ContainsFunc(nudgeAllowed, func(a string) bool { return strings.HasPrefix(rel, a) }) {
		return bad
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && slices.Contains(nudgeNames, id.Name) {
			bad = append(bad, rel+":"+strconv.Itoa(fset.Position(id.Pos()).Line)+" names "+id.Name)
		}
		return true
	})
	return bad
}

// An agent's terminal is written to by the TUI alone: the MCP server, the CLI, the web,
// Chrome and the TUI's socket have no way to it.
func TestAttackNudgeIsTheTUIsAlone(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	seen := map[string]bool{}
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, a := range nudgeAllowed {
				if strings.HasPrefix(rel, a) {
					seen[a] = true
				}
			}
			bad = append(bad, nudgeUses(fset, f, rel)...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range nudgeAllowed {
		if !seen[a] {
			bad = append(bad, a+": no such file (nudgeAllowed)")
		}
	}
	report(t, bad, "ways to an agent's terminal outside the TUI")
}

func TestNudgeUses(t *testing.T) {
	const src = `package p
import ("` + modulePath + `/internal/herdr"; "` + modulePath + `/internal/app"; "` + modulePath + `/internal/wire")
type T struct { d *app.NudgeDesk }
func f() { wire.NudgeDesk(nil, "", c); _ = herdr.New }`
	for rel, want := range map[string]int{
		"internal/mcpserver/x.go": 3, "internal/cli/x.go": 3, "internal/webui/x.go": 3, "internal/chromehost/x.go": 3, "internal/tuiopen/x.go": 3,
		"cmd/yugao/mcp.go": 3, "cmd/yugao/tui_nudge.go": 1, "internal/tui/x.go": 1, "internal/wire/mcp_repos.go": 3, "internal/wire/agent_notify.go": 0,
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := nudgeUses(fset, f, rel); len(got) != want {
			t.Errorf("%s: %q, want %d", rel, got, want)
		}
	}
}
