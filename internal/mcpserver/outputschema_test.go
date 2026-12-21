package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// tools/list shows no output schema for any tool, in any language, with or without a
// prefix and [mcp] repos (openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md 3.1).
func TestToolsListHasNoOutputSchema(t *testing.T) {
	t.Parallel()
	prefix, err := ParseToolPrefix("zz_")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, p := range []ToolPrefix{{}, prefix} {
			for _, repos := range []bool{false, true} {
				s := &Server{Version: "test", Lang: l, ToolPrefix: p}
				if repos {
					s.Repos = onBook{}
				}
				res, err := connect(t, s, "c").ListTools(context.Background(), nil)
				if err != nil {
					t.Fatal(err)
				}
				if len(res.Tools) == 0 {
					t.Fatal("no tools")
				}
				if js := string(mustJSON(t, res.Tools)); strings.Contains(js, "outputSchema") {
					t.Errorf("%v prefix %q repos %v: an output schema in tools/list", l, p, repos)
				}
			}
		}
	}
}

// The result is still both structuredContent and the same JSON as text.
func TestResultKeepsStructuredContent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n")
	id := f.start(t)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_review", map[string]any{"change": id}},
		{"list_threads", map[string]any{"change": id}},
		{"get_diff", map[string]any{"change": id}},
	} {
		res := call(t, f.cs, c.tool, c.args, nil)
		if res.IsError {
			t.Fatalf("%s: %s", c.tool, text(res))
		}
		if res.StructuredContent == nil {
			t.Fatalf("%s: no structuredContent", c.tool)
		}
		var fromText any
		if err := json.Unmarshal([]byte(text(res)), &fromText); err != nil {
			t.Fatalf("%s: text is not JSON: %v", c.tool, err)
		}
		if a, b := string(mustJSON(t, res.StructuredContent)), string(mustJSON(t, fromText)); a != b {
			t.Errorf("%s: structuredContent %s, text %s", c.tool, a, b)
		}
	}
}
