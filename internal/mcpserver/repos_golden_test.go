package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// The tools and the prompt as they were before [mcp] repos (openspec/changes/archive/2026-12-15-mcp-repos
// design.md 4 章): with repos empty, their names and inputs are exactly those of
// testdata/repos_off.golden.json, made by the server before repo was added.

var updateGolden = flag.Bool("update", false, "write testdata/repos_off.golden.json")

// offShape is the tools' names and inputs and the prompts' arguments of a server whose
// tools take no repo.
func offShape(t *testing.T) []byte {
	t.Helper()
	cs := connect(t, &Server{Version: "test"}, "c")
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := cs.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	type tool struct {
		Name  string `json:"name"`
		Input any    `json:"input"`
	}
	type prompt struct {
		Name string `json:"name"`
		Args any    `json:"arguments"`
	}
	var shape struct {
		Tools   []tool   `json:"tools"`
		Prompts []prompt `json:"prompts"`
	}
	for _, tl := range tools.Tools {
		shape.Tools = append(shape.Tools, tool{tl.Name, tl.InputSchema})
	}
	for _, p := range prompts.Prompts {
		shape.Prompts = append(shape.Prompts, prompt{p.Name, p.Arguments})
	}
	b, err := json.MarshalIndent(shape, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func TestReposOffGolden(t *testing.T) {
	t.Parallel()
	got := offShape(t)
	path := filepath.Join("testdata", "repos_off.golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the tools without repo changed:\n%s", got)
	}
}
