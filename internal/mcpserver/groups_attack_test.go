package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
)

// Attack tests of the groups (Issue #240 stage 1; openspec/changes/archive/2026-12-21-mcp-tool-groups
// design.md 2・3・7 章).

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// attackMessage is err's text in English.
func attackMessage(err error) string { return i18n.Message(i18n.En, err) }

// 32 names are taken (empty pieces are not counted), 33 are not, across values too.
func TestAttackParseToolSetCount(t *testing.T) {
	t.Parallel()
	if _, err := ParseToolSet([]string{strings.Repeat("core,", 32)}, ToolPrefix{}); err != nil {
		t.Errorf("32 names: %v", err)
	}
	if _, err := ParseToolSet([]string{strings.Repeat(",", 50) + strings.Repeat("core,,", 32)}, ToolPrefix{}); err != nil {
		t.Errorf("32 names among empty pieces: %v", err)
	}
	if _, err := ParseToolSet([]string{strings.Repeat("core,", 33)}, ToolPrefix{}); err == nil || !errors.Is(err, errTooManyToolNames) && attackMessage(err) != attackMessage(errTooManyToolNames) {
		t.Errorf("33 names: %v", err)
	}
	// 16 + 17 over two values.
	if _, err := ParseToolSet([]string{strings.Repeat("core,", 16), strings.Repeat("core,", 17)}, ToolPrefix{}); err == nil {
		t.Error("33 names over two values: accepted")
	}
	if _, err := ParseToolSet([]string{strings.Repeat("core,", 16), strings.Repeat("core,", 16)}, ToolPrefix{}); err != nil {
		t.Errorf("32 names over two values: %v", err)
	}
	// 32 values of one name each.
	many := slices.Repeat([]string{"core"}, 33)
	if _, err := ParseToolSet(many, ToolPrefix{}); err == nil {
		t.Error("33 values: accepted")
	}
	// The count is stopped early: a huge list is refused without reading its names.
	if _, err := ParseToolSet([]string{strings.Repeat("a,", 1_000_000)}, ToolPrefix{}); err == nil {
		t.Error("1M names: accepted")
	}
}

// What is empty is empty; what is not a name is not taken as one.
func TestAttackParseToolSetForms(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		values []string
		empty  bool
		ok     bool
	}{
		{"no value", nil, true, false},
		{"empty", []string{""}, true, false},
		{"commas", []string{",,,"}, true, false},
		{"spaces", []string{"  \t\n "}, true, false},
		{"no-break space", []string{" "}, true, false},
		{"ideographic space", []string{"　,　"}, true, false},
		{"two empty values", []string{"", ""}, true, false},
		{"spaces around", []string{" \tcore\n "}, false, true},
		{"ideographic space around", []string{"　core　"}, false, true},
		{"inner space", []string{"core review"}, false, false},
		{"inner tab", []string{"core\treview"}, false, false},
		{"newline separated", []string{"core\nreview"}, false, false},
		{"semicolon", []string{"core;review"}, false, false},
		{"capital", []string{"Core"}, false, false},
		{"ALL", []string{"ALL"}, false, false},
		{"Default", []string{"Default"}, false, false},
		{"capital tool", []string{"Get_Status"}, false, false},
		{"dash", []string{"get-status"}, false, false},
		{"NUL", []string{"core\x00"}, false, false},
		{"NUL inside", []string{"co\x00re"}, false, false},
		{"trailing dot", []string{"core."}, false, false},
		{"star", []string{"*"}, false, false},
		{"group and its tool", []string{"core,get_diff"}, false, true},
		{"a tool twice", []string{"get_status,get_status"}, false, true},
		{"all and default", []string{"all,default"}, false, true},
		{"default and a tool", []string{"default,get_status"}, false, true},
		{"one bad among good", []string{"core,review,nope"}, false, false},
	} {
		set, err := ParseToolSet(c.values, ToolPrefix{})
		if c.ok != (err == nil) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if c.empty && (err == nil || attackMessage(err) != attackMessage(ErrToolsEmpty)) {
			t.Errorf("%s: not ErrToolsEmpty: %v", c.name, err)
		}
		if !c.empty && err != nil && attackMessage(err) == attackMessage(ErrToolsEmpty) {
			t.Errorf("%s: said empty: %v", c.name, err)
		}
		if err != nil && set != nil {
			t.Errorf("%s: a set with an error", c.name)
		}
	}
	// The sum.
	s := mustSet(t, "core,get_status")
	if !s.Has("get_status") || !s.Has("reply") || s.Has("get_openspec") || s.Has("propose_review") {
		t.Errorf("core,get_status: %v", s.sorted())
	}
	all := mustSet(t, "all")
	for _, n := range ToolNamesFor(true) {
		if !all.Has(n) {
			t.Errorf("all lacks %s", n)
		}
	}
	// all and default, in either order, give all.
	if !slices.Equal(mustSet(t, "default,all").sorted(), all.sorted()) || !slices.Equal(mustSet(t, "all,default").sorted(), all.sorted()) {
		t.Error("default,all")
	}
	// A tool only: the others are not in.
	one := mustSet(t, "get_openspec")
	if !one.Has("get_openspec") || one.Has("get_status") || one.Has("reply") {
		t.Errorf("one tool: %v", one.sorted())
	}
	// A nil set has every tool.
	var nilSet *ToolSet
	if !nilSet.Has("get_openspec") || !nilSet.Has("reply") {
		t.Error("nil set")
	}
}

// What a name says in the error is terminal-safe and bounded, whatever it holds.
func TestAttackParseToolSetQuotedName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"\x1b[31mred\x1b[0m",
		"core‮",
		"‮gro",
		"a⁦b⁩",
		"a\x07b",
		"a\x7fb",
		"a\x9bb",
		"a\rb\nc",
		"a​b",
		"a b",
	} {
		_, err := ParseToolSet([]string{name}, ToolPrefix{})
		if err == nil {
			t.Errorf("%q: accepted", name)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			for _, r := range msg {
				if r < 0x20 && r != '\n' || r == 0x7f || r >= 0x80 && r < 0xa0 || r == 0x202e || r == 0x2066 || r == 0x2069 || r == 0x2028 {
					t.Errorf("%q: the message holds %U: %q", name, r, msg)
					break
				}
			}
		}
	}
	// A very long name is not echoed whole.
	_, err := ParseToolSet([]string{strings.Repeat("x", 1<<20)}, ToolPrefix{})
	if err == nil {
		t.Fatal("accepted")
	}
	if n := len(i18n.Message(i18n.En, err)); n > 64<<10 {
		t.Errorf("the message of a 1 MiB name is %d bytes", n)
	}
	// A prefixed name that is a long junk is not taken as a tool's either.
	p := mustPrefix(t, "zz_")
	if _, err := ParseToolSet([]string{"zz_" + strings.Repeat("x", 1<<16)}, p); err == nil {
		t.Error("long prefixed junk accepted")
	}
}

// With a prefix on, the tool's name with it is refused naming the inner one; the inner
// name and the groups are taken; the prefix with a group's name, with no prefix on, with
// another prefix are not known.
func TestAttackParseToolSetPrefix(t *testing.T) {
	t.Parallel()
	p := mustPrefix(t, "zz_")
	for _, n := range []string{"zz_reply", "zz_get_status", "zz_get_openspec", "zz_list_repos"} {
		_, err := ParseToolSet([]string{"core," + n}, p)
		inner := strings.TrimPrefix(n, "zz_")
		if err == nil || !strings.Contains(attackMessage(err), "--tools takes the name without --tool-prefix: "+inner) {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"zz_core", "zz_all", "zz_default", "zz_", "zz_zz_reply", "yy_reply", "ZZ_reply", "zz_nope"} {
		_, err := ParseToolSet([]string{n}, p)
		if err == nil || strings.Contains(attackMessage(err), "takes the name without") {
			t.Errorf("%s: %v", n, err)
		}
	}
	if _, err := ParseToolSet([]string{"reply,core,get_status,all"}, p); err != nil {
		t.Errorf("inner names with a prefix on: %v", err)
	}
	// With no prefix, zz_reply is just unknown.
	if _, err := ParseToolSet([]string{"zz_reply"}, ToolPrefix{}); err == nil || strings.Contains(attackMessage(err), "takes the name without") {
		t.Errorf("no prefix: %v", err)
	}
}

// --tools list_repos alone: the line of the start never names nothing.
func TestAttackToolSetNamesOfOneTool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		values []string
		repos  bool
		n      int
	}{
		{[]string{"list_repos"}, true, 1},
		{[]string{"list_repos"}, false, 0},
		{[]string{"list_repos,get_status"}, true, 2},
		{[]string{"get_status"}, false, 1},
	} {
		s := mustSet(t, c.values...)
		if got := len(s.Listed(c.repos)); got != c.n {
			t.Errorf("%v repos %v: listed %d, want %d", c.values, c.repos, got, c.n)
		}
		if notice := s.Notice(i18n.En, c.repos); notice != "" && (strings.Contains(notice, "tools:  (") || strings.Contains(notice, "tools: (")) {
			t.Errorf("%v repos %v: the line names nothing: %q", c.values, c.repos, notice)
		}
	}
}

// A call of a tool not listed is refused whatever its arguments are, without ever
// reading them, at once (no wait), and never counts the seen time; many at once the same.
func TestAttackNotListedCalls(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	writes := len(f.srv.writes.calls)
	var mu sync.Mutex
	seen := 0
	f.srv.seen.last = time.Time{}
	f.srv.Seen = func(time.Time) error { mu.Lock(); seen++; mu.Unlock(); return nil }
	f.srv.Tools = mustSet(t, "watch")
	cs := connect(t, f.srv, "a")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bad := []map[string]any{
		nil,
		{},
		{"change": id, "body": "x"},
		{"change": 12345, "body": []int{1}},
		{"change": strings.Repeat("x", 1<<20)},
		{"unknown": true, "wait": 600, "timeout": 600},
	}
	var wg sync.WaitGroup
	errs := make(chan string, 400)
	for _, tool := range []string{"add_comment", "reply", "mark_addressed", "wait_for_review", "request_review", "start_review", "sync_reviews", "draft_reply", "propose_review", "take_request", "wait_for_request", "post_message", "open_in_tui", "update_description"} {
		for i, args := range bad {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
				if err != nil {
					errs <- tool + ": " + err.Error()
					return
				}
				if !res.IsError || !strings.Contains(text(res), "はこのサーバーにありません") {
					errs <- tool + " " + string(rune('0'+i)) + ": " + text(res)
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if len(f.srv.writes.calls) != writes {
		t.Errorf("writes %d, were %d", len(f.srv.writes.calls), writes)
	}
	mu.Lock()
	if seen != 0 {
		t.Errorf("the seen time was counted %d times", seen)
	}
	mu.Unlock()
	// Nothing is in the store: no change was started more, no thread, no message.
	f.srv.Tools, f.srv.Seen = nil, nil
	all := connect(t, f.srv, "a")
	var ths struct {
		Threads []any `json:"threads"`
	}
	mustCall(t, all, "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	if len(ths.Threads) != 0 {
		t.Errorf("threads %d", len(ths.Threads))
	}
}

// Names that are not the tool's are the SDK's unknown tool, not a refusal; the group's
// name is no tool.
func TestAttackNotListedNames(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", Lang: i18n.En, Tools: mustSet(t, "watch")}
	cs := connect(t, s, "a")
	for _, name := range []string{"ADD_COMMENT", " add_comment", "add_comment ", "add_comment\x00", "core", "all", "", "add-comment", "add_comment/../x", "zz_add_comment"} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
		if err == nil {
			t.Errorf("%q: answered %q (error %v)", name, text(res), res.IsError)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x00\x1b") {
			t.Errorf("%q: %q", name, err)
		}
	}
	// The one listed is called as before.
	if res := call(t, cs, "get_status", nil, nil); strings.Contains(text(res), "not on this server") {
		t.Errorf("get_status refused: %q", text(res))
	}
}

// The prefix: every tool not listed is refused under the name with the prefix, whether
// or not it has a _ in it; the name is not doubled; nothing is called.
func TestAttackNotListedPrefixAll(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", Lang: i18n.En, ToolPrefix: mustPrefix(t, "zz_"), Tools: mustSet(t, "conversation")}
	cs := connect(t, s, "a")
	listed := toolNamesOf(t, cs)
	for _, n := range ToolNamesFor(false) {
		g, _ := GroupOf(n)
		inList := slices.Contains(listed, "zz_"+n)
		if inList != (g == "conversation") {
			t.Errorf("%s listed %v", n, inList)
		}
		if inList {
			continue
		}
		res := call(t, cs, "zz_"+n, nil, nil)
		if !res.IsError || !strings.HasPrefix(text(res), "zz_"+n+" is not on this server: its group \""+g+"\"") || strings.Contains(text(res), "zz_zz_") {
			t.Errorf("%s: %q", n, text(res))
		}
		// The inner name is unknown with the prefix on.
		if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: n}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
			t.Errorf("%s without the prefix: %v", n, err)
		}
	}
}

// The prompt ask_review is listed and works whatever the tools; with the prefix too.
func TestAttackPromptAlwaysListed(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"", "zz_"} {
		for _, v := range []string{"watch", "openspec", "request", "get_status", "all", "default"} {
			s := &Server{Version: "test", Tools: mustSet(t, v)}
			if p != "" {
				s.ToolPrefix = mustPrefix(t, p)
			}
			cs := connect(t, s, "a")
			res, err := cs.ListPrompts(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, pr := range res.Prompts {
				found = found || strings.HasSuffix(pr.Name, "ask_review")
			}
			if !found {
				t.Errorf("prefix %q tools %s: ask_review is not listed", p, v)
			}
		}
	}
}

// With [mcp] repos, list_repos is listed whatever the set, repo is a property of the tools
// listed, and the note on repo is in the instructions; without, none of the three.
func TestAttackReposWithGroups(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"watch", "openspec", "request", "conversation", "get_status", "list_repos", "core", "all", "default"} {
		for _, on := range []bool{true, false} {
			s := &Server{Version: "test", Lang: i18n.En, Tools: mustSet(t, v)}
			if on {
				s.Repos = onBook{}
			}
			cs := connect(t, s, "a")
			res, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tl := range res.Tools {
				names = append(names, tl.Name)
				js := string(mustJSON(t, tl.InputSchema))
				if has := strings.Contains(js, `"repo"`); has != (on && tl.Name != "list_repos") && tl.Name != "list_repos" {
					t.Errorf("%s repos %v: repo in the schema %v", tl.Name, on, has)
				}
			}
			if got := slices.Contains(names, "list_repos"); got != on {
				t.Errorf("%s repos %v: list_repos listed %v", v, on, got)
			}
			if len(names) == 0 && !on && v != "list_repos" {
				t.Errorf("%s: nothing listed", v)
			}
			instr := (&Server{Lang: i18n.En, Tools: mustSet(t, v), Repos: map[bool]RepoBook{true: onBook{}, false: nil}[on]}).instructions()
			if has := strings.Contains(instr, tReposNote.In(i18n.En)); has != on {
				t.Errorf("%s repos %v: the note on repo %v", v, on, has)
			}
		}
	}
}

// The instructions have only the paragraphs of the groups listed, whichever way they are
// listed, and say how to ask for the others.
func TestAttackInstructionsParagraphs(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, g := range []string{"core", "review", "approval", "conversation", "watch"} {
			text, ok := instrGroups[g]
			if !ok {
				t.Fatalf("no paragraph of %s", g)
			}
			for _, other := range []string{"core", "review", "approval", "watch", "request", "conversation", "openspec"} {
				got := (&Server{Lang: l, Tools: mustSet(t, other)}).instructions()
				if has := strings.Contains(got, text.In(l)); has != (g == other) {
					t.Errorf("%v: %s only: the paragraph of %s is in %v", l, other, g, has)
				}
				if !strings.HasPrefix(got, tInstrCommon.In(l)) {
					t.Errorf("%v %s: the common paragraph is not first", l, other)
				}
			}
		}
	}
	// A nil set is every paragraph.
	if (&Server{}).instructions() != instructions {
		t.Error("nil set instructions differ from all")
	}
}
