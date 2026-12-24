package mcpserver

import (
	"context"
	"encoding/json"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
)

// The sizes of the texts a client reads (openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md
// 2.1), in runes, in both languages, with and without [mcp] repos, as tools/list and
// initialize give them.
func TestTextBudget(t *testing.T) {
	t.Parallel()
	descLimits := map[string]int{"get_status": 1200, "list_events": 1000, "list_threads": 1000, "open_in_tui": 1300, "draft_reply": 1000}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, repos := range []bool{false, true} {
			for _, set := range []string{"default", "all"} {
				s := &Server{Version: "test", Lang: l, Tools: mustSet(t, set)}
				if repos {
					s.Repos = onBook{}
				}
				cs := connect(t, s, "c")
				instr := utf8.RuneCountInString(cs.InitializeResult().Instructions)
				limit := 4000
				if set == "default" && !repos {
					limit = 3000
				}
				t.Logf("%v %s repos %v: instructions %d runes", l, set, repos, instr)
				if instr > limit {
					t.Errorf("%v %s repos %v: instructions are %d runes, over %d", l, set, repos, instr, limit)
				}
				res, err := cs.ListTools(context.Background(), nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, tl := range res.Tools {
					if max, ok := descLimits[tl.Name]; ok {
						if n := utf8.RuneCountInString(tl.Description); n > max {
							t.Errorf("%v repos %v: %s's description is %d runes, over %d", l, repos, tl.Name, n, max)
						}
					}
				}
			}
		}
	}
}

// The texts of the default groups (the instructions, the tools' descriptions and their
// input schemas' descriptions) do not name, as a word the way ToolPrefix reads one, the
// tools the default leaves out (design.md 5.2).
func TestDefaultTextsNameNoToolLeftOut(t *testing.T) {
	t.Parallel()
	out := map[string]bool{}
	for _, n := range ToolNames {
		if !mustSet(t, "default").Has(n) {
			out[n] = true
		}
	}
	for _, n := range []string{"get_status", "list_events", "get_openspec"} {
		if !out[n] {
			t.Fatalf("%s is listed by default", n)
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, repos := range []bool{false, true} {
			s := &Server{Version: "test", Lang: l, Tools: mustSet(t, "default")}
			if repos {
				s.Repos = onBook{}
			}
			cs := connect(t, s, "c")
			texts := map[string]string{"instructions": cs.InitializeResult().Instructions}
			res, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, tl := range res.Tools {
				texts[tl.Name] = tl.Description
				js, err := json.Marshal(tl.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				texts[tl.Name+" input schema"] = string(js)
			}
			for where, text := range texts {
				for i := 0; i < len(text); i++ {
					start, end, ok := nameAt(text, i)
					if !ok {
						continue
					}
					if out[text[start:end]] {
						t.Errorf("%v repos %v: %s names %s", l, repos, where, text[start:end])
					}
					i = end - 1
				}
			}
		}
	}
}
