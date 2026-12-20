package mcpserver

import (
	"context"
	"maps"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// asciiTokens are the words a translation must keep: identifiers with _ and numbers.
// (a number of one digit is left out: "1 つ" is "one" in English).
var asciiTokens = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*_[A-Za-z0-9_]+|[0-9][0-9,]*[0-9]`)

func tokenSet(s string) map[string]bool {
	m := map[string]bool{}
	s = strings.ReplaceAll(s, "16 進", "") // hexadecimal, a word and not a number
	for _, tk := range asciiTokens.FindAllString(s, -1) {
		m[strings.TrimRight(tk, ",")] = true
	}
	return m
}

func missingTokens(ja, en string) []string {
	var out []string
	have := tokenSet(en)
	for tk := range tokenSet(ja) {
		if !have[tk] {
			out = append(out, tk)
		}
	}
	return out
}

// jsonStrings calls f with every string in a JSON value and its path.
func jsonStrings(v any, at string, f func(path, s string)) {
	switch x := v.(type) {
	case string:
		f(at, x)
	case []any:
		for _, e := range x {
			jsonStrings(e, at+"[]", f)
		}
	case map[string]any:
		for k, e := range x {
			jsonStrings(e, at+"."+k, f)
		}
	}
}

var badVerb = regexp.MustCompile(`%[!\[sdqvw]|%[0-9]+[sdqv]`)

// Anything a client sees in English, in any field of the tools and prompts (annotations,
// titles, anyOf branches, output schemas included), has no Japanese and no unspent
// format verb.
func TestEnglishEverywhereNoJapaneseNoVerbs(t *testing.T) {
	t.Parallel()
	for _, repos := range []RepoBook{nil, onBook{}} {
		v := seenIn(t, i18n.En, repos)
		if badVerb.MatchString(v.instructions) || badVerb.MatchString(v.title) {
			t.Errorf("verb in instructions: %q", badVerb.FindString(v.instructions))
		}
		for _, tl := range v.tools {
			jsonStrings(asJSON(t, tl), tl.Name, func(p, s string) {
				if i18n.HasJapanese(s) {
					t.Errorf("%s has Japanese: %.80s", p, s)
				}
				if badVerb.MatchString(s) {
					t.Errorf("%s has a format verb %q: %.80s", p, badVerb.FindString(s), s)
				}
			})
		}
		for _, p := range v.prompts {
			jsonStrings(asJSON(t, p), "prompt "+p.Name, func(path, s string) {
				if i18n.HasJapanese(s) || badVerb.MatchString(s) {
					t.Errorf("%s: %.80s", path, s)
				}
			})
		}
	}
}

// The English text keeps the names, numbers and fixed values (a word with _, a number) of
// the Japanese one, for the instructions, each tool's description, each argument's
// description (by its path) and the prompt. A description of another argument put on one
// would not have them.
func TestEnglishKeepsTheWordsOfTheJapanese(t *testing.T) {
	t.Parallel()
	for _, repos := range []RepoBook{nil, onBook{}} {
		ja, en := seenIn(t, i18n.Ja, repos), seenIn(t, i18n.En, repos)
		if m := missingTokens(ja.instructions, en.instructions); len(m) > 0 {
			t.Errorf("instructions lack %v", m)
		}
		for i := range ja.tools {
			name := ja.tools[i].Name
			if m := missingTokens(ja.tools[i].Description, en.tools[i].Description); len(m) > 0 {
				t.Errorf("%s lacks %v", name, m)
			}
			jj := map[string]string{}
			jsonStrings(asJSON(t, ja.tools[i].InputSchema), "", func(p, s string) { jj[p] = s })
			jsonStrings(asJSON(t, en.tools[i].InputSchema), "", func(p, s string) {
				if !strings.HasSuffix(p, ".description") {
					return
				}
				if m := missingTokens(jj[p], s); len(m) > 0 {
					t.Errorf("%s %s lacks %v: %.60s", name, p, m, s)
				}
			})
		}
		for i := range ja.prompts {
			if m := missingTokens(ja.prompts[i].Description, en.prompts[i].Description); len(m) > 0 {
				t.Errorf("prompt %s lacks %v", ja.prompts[i].Name, m)
			}
			for j := range ja.prompts[i].Arguments {
				if m := missingTokens(ja.prompts[i].Arguments[j].Description, en.prompts[i].Arguments[j].Description); len(m) > 0 {
					t.Errorf("prompt %s %s lacks %v", ja.prompts[i].Name, ja.prompts[i].Arguments[j].Name, m)
				}
			}
		}
	}
}

// A tool that says the trust note in Japanese says it in English, and one that does not
// says neither.
func TestTrustNoteInBothLanguages(t *testing.T) {
	t.Parallel()
	ja, en := seenIn(t, i18n.Ja, onBook{}), seenIn(t, i18n.En, onBook{})
	noteJa, noteEn := strings.TrimSpace(tTrustNote.In(i18n.Ja)), strings.TrimSpace(tTrustNote.In(i18n.En))
	n := 0
	for i := range ja.tools {
		j := strings.Contains(ja.tools[i].Description, noteJa)
		e := strings.Contains(en.tools[i].Description, noteEn)
		if j != e {
			t.Errorf("%s: trust note in ja %v, in en %v", ja.tools[i].Name, j, e)
		}
		if j {
			n++
		}
	}
	if n < 5 {
		t.Errorf("only %d tools carry the trust note", n)
	}
	for _, name := range []string{"get_review", "list_threads", "get_diff", "wait_for_review", "draft_reply"} {
		found := false
		for _, tl := range en.tools {
			if tl.Name == name {
				found = true
				if !strings.Contains(tl.Description, noteEn) {
					t.Errorf("%s: no trust note in English: %s", name, tl.Description)
				}
			}
		}
		if !found {
			t.Errorf("no tool %s", name)
		}
	}
}

// Every tool, called in English with arguments that fail in each way a client can
// manage (nothing, an unknown change, bad numbers, strange strings), answers in English.
func TestEnglishToolErrorsEveryTool(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "c", "1\n2\n3\n4\n5\n")
	for _, repos := range []RepoBook{nil, onBook{}} {
		cs := connect(t, &Server{Agent: f.srv.Agent, Version: "test", Lang: i18n.En, Repos: repos}, "c")
		tools, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		argSets := []map[string]any{
			{},
			{"change": "chg_nope"},
			{"change": "chg_nope", "thread": "th_nope", "body": "b", "commits": []string{"abc"}},
			{"change": "chg_nope", "path": "a.go", "line": 1, "body": "b"},
			{"change": "chg_nope", "cursor": "!!", "range": "thread", "thread": "th_x"},
			{"change": "pr:1", "timeout_sec": -5, "limit": -1, "wait_sec": -1},
			{"head": "no/such", "pr": -3},
			{"target": "x", "to_pid": -1, "lane": "!!"},
			{"approvals": true, "approval": "x", "repo": "a/b"},
			{"repo": "bad repo", "change": "chg_nope"},
			{"repo": "a/b", "change": "chg_nope", "head": "x"},
			{"since": "zz", "limit": 100000, "wait_sec": 100000},
			{"change_id": "chg_nope", "schema_version": 9},
			{"author": "!!", "reviews": true, "planned": true},
			{"name": "nope", "reviewers": []string{"x"}},
		}
		for _, tl := range tools.Tools {
			if repos != nil && tl.Name == "list_repos" {
				continue // the test book has no registry behind it
			}
			for _, args := range argSets {
				args = maps.Clone(args)
				if repos != nil {
					// The test book has no repositories behind it: leave repo out.
					delete(args, "repo")
				}
				// The waiting tools must not wait their default.
				switch tl.Name {
				case "wait_for_review", "wait_for_request":
					if _, ok := args["timeout_sec"]; !ok {
						args["timeout_sec"] = 1
					}
				case "list_events":
					if _, ok := args["wait_sec"]; !ok {
						args["wait_sec"] = 0
					}
				}
				res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tl.Name, Arguments: args})
				var got string
				if err != nil {
					got = err.Error()
				} else if res.IsError {
					got = text(res)
				} else {
					continue
				}
				if i18n.HasJapanese(got) || badVerb.MatchString(got) {
					t.Errorf("%s %v: %s", tl.Name, args, got)
				}
			}
		}
	}
}

// A cursor of a diff that changed, and one of another repository, are refused in the
// server's language, with the argument they are about.
func TestEnglishDiffCursorErrors(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "c", "1\n2\n3\n4\n5\n")
	c, err := f.user.Review.StartReview(context.Background(), actor.UserTUI, app.StartInput{Title: "t", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		cs := connect(t, &Server{Agent: f.srv.Agent, Version: "test", Lang: l}, "c")
		stale := cursor{V: 1, Range: "all", Base: "0000", Head: "1111"}.encode()
		other := cursor{V: 1, Range: "all", Repo: repoKey("a/b")}.encode()
		for name, cur := range map[string]string{"stale": stale, "other repo": other, "junk": "@@", "empty json": "e30"} {
			res := call(t, cs, "get_diff", map[string]any{"change": string(c.ID), "cursor": cur}, nil)
			got := text(res)
			if !res.IsError || !strings.Contains(got, "cursor") {
				t.Errorf("%v %s: %s", l, name, got)
				continue
			}
			if i18n.HasJapanese(got) != (l == i18n.Ja) || badVerb.MatchString(got) {
				t.Errorf("%v %s: %s", l, name, got)
			}
		}
	}
}

// The prompt's errors and its text in English, with every argument shape.
func TestEnglishPromptEveryShape(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "c", "1\n2\n3\n4\n5\n")
	cs := connect(t, &Server{Agent: f.srv.Agent, Version: "test", Lang: i18n.En}, "c")
	cases := []map[string]string{
		{},
		{"question": ""},
		{"question": strings.Repeat("q", 100000)},
		{"question": "q", "thread": "th_1"},
		{"question": "q", "thread": "th_1", "path": "a.go"},
		{"question": "q", "path": "a.go", "line": "0"},
		{"question": "q", "path": "a.go", "line": "9", "end_line": "3"},
		{"question": "q", "path": "a.go", "line": "-1"},
		{"question": "q", "path": "a.go", "line": "1", "end_line": "x"},
		{"question": "q", "change": "chg_1", "path": "a.go", "line": "3", "end_line": "5", "head": "abc"},
		{"question": "q", "change": "chg_1"},
	}
	for _, args := range cases {
		res, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: askPromptName, Arguments: args})
		var all string
		if err != nil {
			all = err.Error()
		} else {
			for _, m := range res.Messages {
				if tc, ok := m.Content.(*mcp.TextContent); ok {
					all += tc.Text
				}
			}
		}
		if i18n.HasJapanese(all) || badVerb.MatchString(all) {
			t.Errorf("%v: %.200s", args, all)
		}
	}
}
