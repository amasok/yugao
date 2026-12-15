package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// What a client sees of a server started without --tool-prefix (openspec/changes/
// archive/2026-12-15-mcp-tool-prefix design.md 3.4-7): tools/list, prompts/list and the instructions, in
// Japanese and English, with [mcp] repos empty and not. testdata/names_off.golden.json was
// written by the server before --tool-prefix was added (go test -run TestNamesOffGolden
// -update).

// onBook is a RepoBook whose [mcp] repos was not empty at the start; its tools are never
// called here.
type onBook struct{ offBook }

func (onBook) Enabled() bool { return true }

// namesShape writes to b what a client of s sees of its names and texts, under the key
// name: one line for the instructions and each tool and prompt, so that a change shows
// as the lines of what changed.
func namesShape(t *testing.T, b *bytes.Buffer, name string, s *Server) {
	t.Helper()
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
	line := func(v any) string {
		j, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(j)
	}
	fmt.Fprintf(b, "%s: {\n  \"instructions\": %s,\n  \"tools\": [\n", line(name), line(cs.InitializeResult().Instructions))
	for i, tl := range tools.Tools {
		fmt.Fprintf(b, "    %s%s\n", line(tl), comma(i, len(tools.Tools)))
	}
	b.WriteString("  ],\n  \"prompts\": [\n")
	for i, p := range prompts.Prompts {
		fmt.Fprintf(b, "    %s%s\n", line(p), comma(i, len(prompts.Prompts)))
	}
	b.WriteString("  ]\n}")
}

func comma(i, n int) string {
	if i < n-1 {
		return ","
	}
	return ""
}

// namesOff is namesShape of every language and [mcp] repos, without a prefix, as one
// JSON object.
func namesOff(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("{\n")
	first := true
	for _, l := range []struct {
		name string
		lang i18n.Lang
	}{{"ja", i18n.Ja}, {"en", i18n.En}} {
		for _, on := range []bool{false, true} {
			if !first {
				b.WriteString(",\n")
			}
			first = false
			s := &Server{Version: "test", Lang: l.lang}
			name := l.name + "/repos_off"
			if on {
				s.Repos = onBook{}
				name = l.name + "/repos_on"
			}
			namesShape(t, &b, name, s)
		}
	}
	b.WriteString("\n}\n")
	if !json.Valid(b.Bytes()) {
		t.Fatalf("not JSON:\n%s", b.Bytes())
	}
	return b.Bytes()
}

func TestNamesOffGolden(t *testing.T) {
	t.Parallel()
	got := namesOff(t)
	path := filepath.Join("testdata", "names_off.golden.json")
	if *updateGolden {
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
		t.Errorf("what a client sees without --tool-prefix changed:\n%s", got)
	}
}
