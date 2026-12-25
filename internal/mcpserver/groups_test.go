package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The groups of the tools (openspec/changes/archive/2026-12-21-mcp-tool-groups design.md 1・2 章, 9 章の 1・2・3・6).

// Every tool registered is in exactly one group, and the groups have no other name; no
// group's name is a tool's; the default is the groups the design names.
func TestToolGroupsTable(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, g := range toolGroups {
		if g.name == "" || strings.Trim(g.name, "abcdefghijklmnopqrstuvwxyz") != "" {
			t.Errorf("group name %q", g.name)
		}
		for _, n := range g.tools {
			if prev, ok := seen[n]; ok {
				t.Errorf("%s is in %s and %s", n, prev, g.name)
			}
			seen[n] = g.name
		}
	}
	all := ToolNamesFor(true)
	for _, n := range all {
		if _, ok := seen[n]; !ok {
			t.Errorf("%s is in no group", n)
		}
	}
	for n := range seen {
		if !slices.Contains(all, n) {
			t.Errorf("%s of a group is not registered", n)
		}
	}
	for _, g := range groupOrder {
		if slices.Contains(allNames(), g) || g == toolsAll || g == toolsDefault {
			t.Errorf("group %s is also a tool's or a word's name", g)
		}
	}
	if !slices.Equal(DefaultGroups, []string{"core", "review", "approval", "request", "conversation"}) {
		t.Errorf("default %v", DefaultGroups)
	}
	if g, ok := GroupOf("get_status"); !ok || g != "watch" {
		t.Errorf("get_status: %q %v", g, ok)
	}
	if _, ok := GroupOf("no_such_tool"); ok {
		t.Error("an unknown tool has a group")
	}
}

// tools is the sorted names Has says the set has, of every tool.
func (t *ToolSet) sorted() []string {
	var out []string
	for _, n := range ToolNamesFor(true) {
		if t.Has(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// of are the tools of the groups and the tools named, sorted.
func of(names ...string) []string {
	var out []string
	for _, n := range names {
		if ts := groupTools(n); ts != nil {
			out = append(out, ts...)
		} else {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestParseToolSet(t *testing.T) {
	t.Parallel()
	def := of(DefaultGroups...)
	for _, c := range []struct {
		in   []string
		want []string
	}{
		{[]string{"core,review"}, of("core", "review")},
		{[]string{"default,watch"}, of(append(slices.Clone(DefaultGroups), "watch")...)},
		{[]string{"default,get_status"}, append(slices.Clone(def), "get_status")},
		{[]string{"all"}, of(groupOrder...)},
		{[]string{"all,watch"}, of(groupOrder...)},
		{[]string{"core", "core,core"}, of("core")},
		{[]string{" core ", "\twatch "}, of("core", "watch")},
		{[]string{"core,,", ",watch"}, of("core", "watch")},
		{[]string{"get_diff"}, []string{"get_diff"}},
		{[]string{"list_repos"}, []string{"list_repos"}},
		{[]string{"default"}, def},
	} {
		got, err := ParseToolSet(c.in, ToolPrefix{})
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		want := slices.Clone(c.want)
		slices.Sort(want)
		if g := got.sorted(); !slices.Equal(g, slices.Compact(want)) {
			t.Errorf("%q: %v, want %v", c.in, g, want)
		}
	}
	if got := len(of(DefaultGroups...)); got != 26 { // with list_repos; 25 without [mcp] repos
		t.Errorf("the default has %d tools", got)
	}
	d, _ := ParseToolSet([]string{"default"}, ToolPrefix{})
	if got, gotOn := len(d.Listed(false)), len(d.Listed(true)); got != 25 || gotOn != 26 {
		t.Errorf("default listed %d without repos, %d with", got, gotOn)
	}
}

func TestParseToolSetRefuses(t *testing.T) {
	t.Parallel()
	p := mustPrefix(t, "zz_")
	max32 := strings.Repeat("core,", 32)
	if _, err := ParseToolSet([]string{max32}, ToolPrefix{}); err != nil {
		t.Errorf("32 names: %v", err)
	}
	for _, c := range []struct {
		in     []string
		prefix ToolPrefix
		want   string
	}{
		{[]string{"core,wach"}, ToolPrefix{}, `--tools: "wach" is not known. Groups: core, review, approval, request, conversation, watch, openspec, artifact. all for every tool, default for the default`},
		{[]string{"Core"}, ToolPrefix{}, `--tools: "Core" is not known.`},
		{[]string{"zz_get_openspec"}, p, "--tools takes the name without --tool-prefix: get_openspec"},
		{[]string{"zz_get_openspec"}, ToolPrefix{}, `--tools: "zz_get_openspec" is not known.`},
		{[]string{"zz_watch"}, p, `--tools: "zz_watch" is not known.`},
		{[]string{""}, ToolPrefix{}, "--tools: write the name of a group"},
		{nil, ToolPrefix{}, "--tools: write the name of a group"},
		{[]string{" , ", ","}, ToolPrefix{}, "--tools: write the name of a group"},
		{[]string{max32 + "core"}, ToolPrefix{}, "--tools takes at most 32 names"},
		{[]string{max32, "x"}, ToolPrefix{}, "--tools takes at most 32 names"},
		{[]string{"a\x1b[2Jb"}, ToolPrefix{}, `--tools: "a[2Jb" is not known.`},
		{[]string{"a‮b"}, ToolPrefix{}, `--tools: "ab" is not known.`},
	} {
		_, err := ParseToolSet(c.in, c.prefix)
		if err == nil {
			t.Errorf("%q: no error", c.in)
			continue
		}
		if msg := i18n.Message(i18n.En, err); !strings.HasPrefix(msg, c.want) {
			t.Errorf("%q: %q, want %q", c.in, msg, c.want)
		}
	}
	// Japanese, as asagao words it.
	_, err := ParseToolSet([]string{"wach"}, ToolPrefix{})
	if msg := i18n.Message(i18n.Ja, err); msg != `--tools の "wach" を知りません。組: core, review, approval, request, conversation, watch, openspec, artifact。all で全部、default で既定` {
		t.Errorf("ja: %q", msg)
	}
}

// A retired tool's name is refused with its replacement (stage 2 puts open_approval_page
// in retiredTools; here one of the test's own). Not parallel: it changes retiredTools.
func TestParseToolSetRetired(t *testing.T) {
	withRetired(t)
	_, err := ParseToolSet([]string{"core,old_tool"}, ToolPrefix{})
	if msg := i18n.Message(i18n.En, err); msg != "old_tool was merged into get_review" {
		t.Errorf("%q", msg)
	}
}

// withRetired puts old_tool in retiredTools while the test runs.
func withRetired(t *testing.T) {
	t.Helper()
	retiredTools["old_tool"] = oldTool
	t.Cleanup(func() { delete(retiredTools, "old_tool") })
}

var (
	tOldToolCall  = i18n.New("%[1]s は get_review にまとめました。get_review を呼んでください。", "%[1]s was merged into get_review: call get_review.")
	tOldToolStart = i18n.New("old_tool は get_review にまとめました", "old_tool was merged into get_review")
	oldTool       = retiredTool{call: tOldToolCall, start: tOldToolStart}
)

func TestToolSetNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in    string
		names string
		n     int
	}{
		{"default,watch,get_openspec", "core, review, approval, request, conversation, watch, openspec", 29},
		{"default,get_status", "core, review, approval, request, conversation, get_status", 27},
		{"core", "core", 13},
		{"get_diff,watch", "watch, get_diff", 4},
		{"list_repos", "list_repos", 1},
	} {
		s, err := ParseToolSet([]string{c.in}, ToolPrefix{})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(s.Names(), ", "); got != c.names {
			t.Errorf("%s: names %q, want %q", c.in, got, c.names)
		}
		if got := len(s.Listed(true)); got != c.n {
			t.Errorf("%s: %d listed, want %d", c.in, got, c.n)
		}
		if s.IsDefault() || s.Notice(i18n.Ja, true) == "" {
			t.Errorf("%s is the default", c.in)
		}
	}
	d, _ := ParseToolSet([]string{"core,approval,review,conversation,request"}, ToolPrefix{})
	if !d.IsDefault() || d.Notice(i18n.Ja, true) != "" {
		t.Error("the default's groups are not the default")
	}
	var all *ToolSet
	if !all.Has("get_status") || all.IsDefault() || len(all.Listed(false)) != len(ToolNames) {
		t.Error("nil is not every tool")
	}
}

// toolNamesOf are the names cs's tools/list shows.
func toolNamesOf(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tl := range res.Tools {
		out = append(out, tl.Name)
	}
	return out
}

// mustSet is the set values say.
func mustSet(t *testing.T, values ...string) *ToolSet {
	t.Helper()
	s, err := ParseToolSet(values, ToolPrefix{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A tool not listed is out of tools/list, and its call is a tool error naming its group,
// that reads and writes nothing and counts no write and no seen time (9 章の 3).
func TestNotListedRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	writes := len(f.srv.writes.calls)
	seen := 0
	// A gate never passed: the first call counted would write the time.
	f.srv.seen.last = time.Time{}
	f.srv.Seen = func(time.Time) error { seen++; return nil }
	f.srv.Tools = mustSet(t, "review")
	cs := connect(t, f.srv, "a")
	names := toolNamesOf(t, cs)
	if slices.Contains(names, "add_comment") || slices.Contains(names, "get_status") || !slices.Contains(names, "draft_reply") {
		t.Errorf("tools/list %v", names)
	}
	res := call(t, cs, "add_comment", map[string]any{"change": id, "body": "書かない"}, nil)
	want := `add_comment はこのサーバーにありません (組 "core" を出していません)。何もしていません。必要なら、yugao mcp --tools (か config.toml の [mcp] tools) に "core" を足して (例: --tools default,core) サーバーを起動し直すよう、利用者に頼んでください。設定を自分で変えないでください。`
	if !res.IsError || text(res) != want {
		t.Errorf("add_comment: %v %q", res.IsError, text(res))
	}
	if len(f.srv.writes.calls) != writes {
		t.Errorf("writes %d, were %d", len(f.srv.writes.calls), writes)
	}
	if seen != 0 {
		t.Error("the seen time was counted")
	}
	// Nothing was written: the change has no thread.
	f.srv.Tools, f.srv.Seen = nil, nil
	var ths readmodel.ThreadsResult
	mustCall(t, connect(t, f.srv, "a"), "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	if len(ths.Threads) != 0 {
		t.Errorf("threads %d", len(ths.Threads))
	}
}

// get_status with --tools core is refused naming watch, in English too; a name never
// registered stays the SDK's unknown tool.
func TestNotListedWatch(t *testing.T) {
	t.Parallel()
	called := false
	s := &Server{Version: "test", Lang: i18n.En, Tools: mustSet(t, "core")}
	s.OpenInTUI = func(context.Context, TUIOpenRequest) (readmodel.TUIOpened, error) {
		called = true
		return readmodel.TUIOpened{}, nil
	}
	cs := connect(t, s, "a")
	res := call(t, cs, "get_status", nil, nil)
	want := `get_status is not on this server: its group "watch" is not enabled. Nothing was done. If the user needs it, ask the user to add "watch" to yugao mcp --tools (or [mcp] tools in config.toml; for example --tools default,watch) and restart the server; do not change the settings yourself.`
	if !res.IsError || text(res) != want {
		t.Errorf("get_status: %q", text(res))
	}
	if res := call(t, cs, "open_in_tui", map[string]any{"target": "pr:1"}, nil); !res.IsError || !strings.Contains(text(res), `"approval"`) || called {
		t.Errorf("open_in_tui: %q, called %v", text(res), called)
	}
	if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "no_such_tool"}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Errorf("unknown: %v", err)
	}
}

// With --tool-prefix, the refusal names the tool as the client sees it (a name without
// _ too), and the inner name stays unknown (design.md 7 章).
func TestNotListedPrefixed(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_"), Tools: mustSet(t, "review")}
	cs := connect(t, s, "a")
	names := toolNamesOf(t, cs)
	if slices.Contains(names, "zz_get_status") || !slices.Contains(names, "zz_draft_reply") {
		t.Errorf("tools/list %v", names)
	}
	for tool, group := range map[string]string{"zz_get_status": "watch", "zz_reply": "core", "zz_get_openspec": "openspec"} {
		res := call(t, cs, tool, nil, nil)
		if !res.IsError || !strings.HasPrefix(text(res), tool+" はこのサーバーにありません (組 \""+group+"\"") {
			t.Errorf("%s: %q", tool, text(res))
		}
		if strings.Contains(text(res), "zz_zz_") {
			t.Errorf("%s: the prefix is put twice: %q", tool, text(res))
		}
	}
	if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_status"}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Errorf("get_status without the prefix: %v", err)
	}
}

// A retired tool's call is refused with its guide, with the prefix too (design.md 3.2).
// Not parallel: it changes retiredTools.
func TestRetiredRefused(t *testing.T) {
	withRetired(t)
	for _, p := range []string{"", "zz_"} {
		s := &Server{Version: "test", ToolPrefix: mustPrefix(t, p)}
		if p == "" {
			s.ToolPrefix = ToolPrefix{}
		}
		cs := connect(t, s, "a")
		res := call(t, cs, p+"old_tool", nil, nil)
		if !res.IsError || text(res) != p+"old_tool は "+p+"get_review にまとめました。"+p+"get_review を呼んでください。" {
			t.Errorf("%q: %q", p, text(res))
		}
		if slices.Contains(toolNamesOf(t, cs), p+"old_tool") {
			t.Errorf("%q: old_tool is listed", p)
		}
	}
}

// The instructions have the paragraphs of the groups listed only: list_events' is in
// watch's (9 章の 6).
func TestInstructionsByGroup(t *testing.T) {
	t.Parallel()
	def := (&Server{Tools: mustSet(t, "default")}).instructions()
	all := (&Server{Tools: mustSet(t, "all")}).instructions()
	watch := tInstrWatch.In(i18n.Ja)
	if strings.Contains(def, watch) || !strings.Contains(all, watch) || all != instructions {
		t.Error("the watch paragraph")
	}
	if !strings.HasPrefix(def, tInstrCommon.In(i18n.Ja)) || !strings.Contains(def, "yugao mcp --tools") {
		t.Error("the common paragraph")
	}
	only := (&Server{Tools: mustSet(t, "request")}).instructions()
	// What yugao asks by itself is other people's data (#257).
	if only != tInstrCommon.In(i18n.Ja)+"\n"+tInstrRequest.In(i18n.Ja) || !strings.Contains(only, `origin: "auto"`) {
		t.Errorf("request only: %q", only)
	}
	// A group counts when one of its tools is listed.
	if s := (&Server{Tools: mustSet(t, "get_diff")}).instructions(); !strings.Contains(s, tInstrCore.In(i18n.Ja)) {
		t.Error("core with get_diff")
	}
	// The order is the groups' order.
	if s := (&Server{Tools: mustSet(t, "watch,core")}).instructions(); strings.Index(s, tInstrCore.In(i18n.Ja)) > strings.Index(s, watch) {
		t.Error("the order")
	}
	// list_repos alone, listed whatever the set, brings no core paragraph.
	if s := (&Server{Tools: mustSet(t, "watch"), Repos: onBook{}}).instructions(); strings.Contains(s, tInstrCore.In(i18n.Ja)) || !strings.HasSuffix(s, tReposNote.In(i18n.Ja)) {
		t.Error("watch with repos")
	}
}
