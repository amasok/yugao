package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The texts a client sees are in the language the server was started in
// (openspec/changes/archive/2026-12-20-i18n/design.md 4.2, tasks.md 14.2): in English, the instructions, the
// title, the tools' descriptions and their arguments' schemas, the prompt and the results
// have no Japanese; in Japanese they are as before (testdata/names_off.golden.json's ja
// parts, testdata/repos_off.golden.json); the names of the tools, of the prompt's
// arguments and the schemas' keys are the same in both.

// seenTexts is what a client of a server in l sees before calling anything: the
// instructions, the title, tools/list and prompts/list.
type seenTexts struct {
	instructions string
	title        string
	tools        []*mcp.Tool
	prompts      []*mcp.Prompt
}

func seenIn(t *testing.T, l i18n.Lang, repos RepoBook) seenTexts {
	t.Helper()
	s := &Server{Version: "test", Lang: l, Repos: repos}
	cs := connect(t, s, "c")
	ctx := context.Background()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	init := cs.InitializeResult()
	return seenTexts{instructions: init.Instructions, title: init.ServerInfo.Title, tools: tools.Tools, prompts: prompts.Prompts}
}

// descriptions are every description in s and its schemas, nested ones included.
func descriptions(s *jsonschema.Schema) []string {
	if s == nil {
		return nil
	}
	var out []string
	if s.Description != "" {
		out = append(out, s.Description)
	}
	for _, p := range s.Properties {
		out = append(out, descriptions(p)...)
	}
	for _, d := range s.Defs {
		out = append(out, descriptions(d)...)
	}
	out = append(out, descriptions(s.Items)...)
	out = append(out, descriptions(s.AdditionalProperties)...)
	return out
}

// keys are the paths of every property in s (a.b for a nested one, a[] for items).
func keys(s *jsonschema.Schema, at string) []string {
	if s == nil {
		return nil
	}
	var out []string
	for k, p := range s.Properties {
		out = append(out, at+k)
		out = append(out, keys(p, at+k+".")...)
	}
	out = append(out, keys(s.Items, strings.TrimSuffix(at, ".")+"[].")...)
	sort.Strings(out)
	return out
}

// inputSchema is the tool's input schema as the client got it.
func inputSchema(t *testing.T, tl *mcp.Tool) *jsonschema.Schema {
	t.Helper()
	b, err := json.Marshal(tl.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return &s
}

func TestEnglishServerWritesNoJapanese(t *testing.T) {
	t.Parallel()
	for _, repos := range []RepoBook{nil, onBook{}} {
		v := seenIn(t, i18n.En, repos)
		check := func(where, s string) {
			t.Helper()
			if s == "" {
				t.Errorf("%s is empty", where)
			}
			if i18n.HasJapanese(s) {
				t.Errorf("%s has Japanese: %s", where, s)
			}
		}
		check("instructions", v.instructions)
		check("title", v.title)
		for _, tl := range v.tools {
			check(tl.Name, tl.Description)
			ds := descriptions(inputSchema(t, tl))
			if len(keys(inputSchema(t, tl), "")) > 0 && len(ds) == 0 {
				t.Errorf("%s: the schema has no description", tl.Name)
			}
			for _, d := range ds {
				check(tl.Name+" schema", d)
			}
		}
		for _, p := range v.prompts {
			check(p.Name+" title", p.Title)
			check(p.Name, p.Description)
			for _, a := range p.Arguments {
				check(p.Name+" "+a.Name, a.Description)
			}
		}
	}
}

func TestJapaneseServerWritesJapanese(t *testing.T) {
	t.Parallel()
	v := seenIn(t, i18n.Ja, onBook{})
	if !i18n.HasJapanese(v.instructions) || !i18n.HasJapanese(v.title) {
		t.Errorf("instructions or title not in Japanese: %q %q", v.instructions[:40], v.title)
	}
	for _, tl := range v.tools {
		if !i18n.HasJapanese(tl.Description) {
			t.Errorf("%s: %s", tl.Name, tl.Description)
		}
		for _, d := range descriptions(inputSchema(t, tl)) {
			if !i18n.HasJapanese(d) {
				t.Errorf("%s schema: %s", tl.Name, d)
			}
		}
	}
	// The key of a description never reaches a client.
	for _, tl := range seenIn(t, i18n.En, onBook{}).tools {
		for _, d := range descriptions(inputSchema(t, tl)) {
			if _, ok := schemaTexts[d]; ok {
				t.Errorf("%s: the key %q as a description", tl.Name, d)
			}
		}
	}
}

func TestNamesAndKeysAreTheSameInBothLanguages(t *testing.T) {
	t.Parallel()
	for _, repos := range []RepoBook{nil, onBook{}} {
		ja, en := seenIn(t, i18n.Ja, repos), seenIn(t, i18n.En, repos)
		names := func(v seenTexts) (out []string) {
			for _, tl := range v.tools {
				out = append(out, tl.Name)
			}
			return out
		}
		if !slices.Equal(names(ja), names(en)) {
			t.Fatalf("tools: %v / %v", names(ja), names(en))
		}
		for i := range ja.tools {
			kj, ke := keys(inputSchema(t, ja.tools[i]), ""), keys(inputSchema(t, en.tools[i]), "")
			if !slices.Equal(kj, ke) {
				t.Errorf("%s: %v / %v", ja.tools[i].Name, kj, ke)
			}
			oj, _ := json.Marshal(ja.tools[i].OutputSchema)
			oe, _ := json.Marshal(en.tools[i].OutputSchema)
			if string(oj) != string(oe) {
				t.Errorf("%s: the output schemas differ", ja.tools[i].Name)
			}
		}
		if len(ja.prompts) != len(en.prompts) {
			t.Fatalf("prompts: %d / %d", len(ja.prompts), len(en.prompts))
		}
		for i := range ja.prompts {
			if ja.prompts[i].Name != en.prompts[i].Name {
				t.Errorf("prompt %s / %s", ja.prompts[i].Name, en.prompts[i].Name)
			}
			var aj, ae []string
			for _, a := range ja.prompts[i].Arguments {
				aj = append(aj, a.Name)
			}
			for _, a := range en.prompts[i].Arguments {
				ae = append(ae, a.Name)
			}
			if !slices.Equal(aj, ae) {
				t.Errorf("prompt arguments %v / %v", aj, ae)
			}
		}
	}
}

// Every key of schemaTexts is used by a tool's schema, and every description a tool's
// schema has is a key (a key left without text would panic when the tool is added).
func TestSchemaTextsAreUsed(t *testing.T) {
	t.Parallel()
	used := map[string]bool{}
	for _, tl := range seenIn(t, i18n.En, onBook{}).tools {
		for _, d := range descriptions(inputSchema(t, tl)) {
			for k, txt := range schemaTexts {
				if txt.F(i18n.En) == d {
					used[k] = true
				}
			}
		}
	}
	for k := range schemaTexts {
		if !used[k] {
			t.Errorf("schemaTexts[%q] is used by no tool", k)
		}
	}
}

// The results are in the server's language too: the errors of the tools and of the
// prompt, and the words the server puts in a result itself.
func TestResultsInServerLang(t *testing.T) {
	t.Parallel()
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"start_review", map[string]any{"pr": 1, "head": "x"}},
		{"start_review", map[string]any{}},
		{"get_diff", map[string]any{"cursor": "!!"}},
		{"list_events", map[string]any{"wait_sec": 9999}},
		{"list_events", map[string]any{"limit": 0}},
		{"list_events", map[string]any{"since": "nope"}},
		{"open_in_tui", map[string]any{"web": true, "target": "acme/api#1"}},
		{"open_approval_page", map[string]any{"change": "chg_1"}},
		{"draft_reply", map[string]any{"thread": "th_1", "path": "a.go", "body": "b"}},
		{"update_description", map[string]any{"discard": true, "title": "t"}},
		{"wait_for_review", map[string]any{"timeout_sec": 0}},
		{"wait_for_request", map[string]any{"timeout_sec": 0}},
	}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		cs := connect(t, &Server{Version: "test", Lang: l}, "c")
		for _, c := range calls {
			res := call(t, cs, c.tool, c.args, nil)
			got := text(res)
			if !res.IsError || got == "" {
				t.Errorf("%v %s %v: not an error: %s", l, c.tool, c.args, got)
				continue
			}
			if i18n.HasJapanese(got) != (l == i18n.Ja) {
				t.Errorf("%v %s %v: %s", l, c.tool, c.args, got)
			}
		}
		_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
			Arguments: map[string]string{"question": "q", "line": "3"}})
		if err == nil || i18n.HasJapanese(err.Error()) != (l == i18n.Ja) {
			t.Errorf("%v ask_review: %v", l, err)
		}
		_, err = cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName,
			Arguments: map[string]string{"question": "q", "path": "a.go", "line": "x"}})
		if err == nil || i18n.HasJapanese(err.Error()) != (l == i18n.Ja) || !strings.Contains(err.Error(), "line: ") {
			t.Errorf("%v ask_review line: %v", l, err)
		}
	}
	// The words put in a result: a long line cut, the threads of a wait cut, the prompt.
	long := readmodel.DiffLine{Kind: "add", Text: termsafe.TextOf(strings.Repeat("a", maxLineText+10))}
	if got := cutLineIn(i18n.En, long).Text.String(); !strings.HasSuffix(got, tCutMark.In(i18n.En)) || i18n.HasJapanese(got) {
		t.Errorf("cut line: %.40q", got[maxLineText-10:])
	}
	big := strings.Repeat("x", maxOutput)
	w := fitWaitIn(i18n.En, readmodel.WaitResult{Status: "your_turn", NextAction: "next",
		Threads: []readmodel.Thread{{ID: "th_1", Comments: []readmodel.Comment{{Body: termsafe.TextOf(big)}}}}})
	if !w.Truncated || i18n.HasJapanese(w.NextAction) || !strings.HasSuffix(w.NextAction, "next") {
		t.Errorf("fitWait: %v %q", w.Truncated, w.NextAction)
	}
	for _, p := range askPoints {
		if got := askPromptTextIn(i18n.En, ToolPrefix{}, "q", "o/r", p); i18n.HasJapanese(got) {
			t.Errorf("ask_review text: %s", got)
		}
	}
	if got := tooLargeText(i18n.En, "get_diff"); i18n.HasJapanese(got) {
		t.Errorf("too large: %s", got)
	}
}
