package mcpserver

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// toolLike are the words that read as a tool's name to an agent: get_… and list_… are used
// for nothing else in the texts.
var toolLike = regexp.MustCompile(`\b(?:get|list)_[a-z_]+\b`)

// linkTarget is where a link of a document goes: a heading's anchor runs its words together.
var linkTarget = regexp.MustCompile(`\]\([^)]*\)`)

// The texts name no tool there is not (#280: list_events sent agents to get_thread, which
// was never a tool): the instructions, the descriptions and the schemas in both languages,
// and the documents.
func TestTextsNameOnlyTools(t *testing.T) {
	t.Parallel()
	known := append(slices.Clone(ToolNames), "list_repos")
	check := func(where, text string) {
		t.Helper()
		for _, w := range toolLike.FindAllString(text, -1) {
			if !slices.Contains(known, w) {
				t.Errorf("%s names %s, which is no tool", where, w)
			}
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		seen := seenIn(t, l, onBook{})
		check("the instructions", seen.instructions)
		for _, tl := range seen.tools {
			check(tl.Name, tl.Description)
			for _, d := range descriptions(inputSchema(t, tl)) {
				check(tl.Name+"'s input", d)
			}
		}
	}
	for _, name := range []string{"mcp.md", "cli.md", "agents.md", "usecases.md"} {
		for _, dir := range []string{"docs", filepath.Join("docs", "en")} {
			b, err := os.ReadFile(filepath.Join("..", "..", dir, name))
			if err != nil {
				t.Fatal(err)
			}
			check(filepath.Join(dir, name), linkTarget.ReplaceAllString(string(b), "]"))
		}
	}
}
