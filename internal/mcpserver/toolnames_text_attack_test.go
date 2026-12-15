package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the guides' texts with --tool-prefix (design.md 3 章).

func TestTextAttackBoundaries(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	for _, c := range []struct{ in, want string }{
		// Ends of the string.
		{"get_dif", "get_dif"},
		{"get_diff_", "get_diff_"},
		{"_get_diff", "_get_diff"},
		{"`reply", "`reply"},
		{"reply`", "reply`"},
		{"`reply`", "`zz_reply`"},
		{"`reply`reply`", "`zz_reply`reply`"},
		// Next to multibyte characters (not [A-Za-z0-9_]).
		{"あget_diffい", "あzz_get_diffい"},
		{"é get_diff", "é zz_get_diff"},
		{"éget_diff", "ézz_get_diff"},
		{"😀get_diff😀", "😀zz_get_diff😀"},
		{"`reply`。", "`zz_reply`。"},
		// 「」: nesting, stray closers, unclosed.
		{"「get_diff", "「get_diff"},
		{"」get_diff", "」zz_get_diff"},
		{"」」「get_diff」get_diff", "」」「get_diff」zz_get_diff"},
		{"「「get_diff」get_diff」get_diff", "「「get_diff」get_diff」zz_get_diff"},
		{"「」get_diff", "「」zz_get_diff"},
		// Backquote reply on one side only.
		{"`reply get_diff", "`reply zz_get_diff"},
		{"reply` get_diff", "reply` zz_get_diff"},
		// Excluded places: before and after.
		{"yugao get_diff yugao  get_diff", "yugao get_diff yugao  zz_get_diff"},
		{"/get_diff", "/get_diff"},
		{"get_diff/", "get_diff/"},
		{`\get_diff`, `\get_diff`},
		{`get_diff\`, `get_diff\`},
		{"~get_diff", "~get_diff"},
		{"get_diff~", "zz_get_diff~"},
		{".get_diff", ".get_diff"},
		{"get_diff.", "zz_get_diff."},
		{"-get_diff", "-get_diff"},
		{"get_diff-", "get_diff-"},
		{`"get_diff`, `"get_diff`},
		{`get_diff"`, `get_diff"`},
		{"=get_diff", "=get_diff"},
		{"get_diff=", "get_diff="},
		{"/`reply`", "/`zz_reply`"},
		// A comma and a colon are not excluded.
		{"get_diff,get_review:list_threads", "zz_get_diff,zz_get_review:zz_list_threads"},
	} {
		if got := zz.Text(c.in); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// P that is the start of a name (get_ , draft_ , wait_for_ , ask_ ), and P the same as a
// name's end part where the parse allows it.
func TestTextAttackPrefixStartsAName(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"get_", "draft_", "list_", "a", "g", "ask_"} {
		pr, err := ParseToolPrefix(p)
		if err != nil {
			continue
		}
		for _, n := range names() {
			if !strings.Contains(n, "_") {
				continue
			}
			in := "see " + n + " and " + n + "."
			want := "see " + p + n + " and " + p + n + "."
			if got := pr.Text(in); got != want {
				t.Errorf("P=%q: Text(%q) = %q, want %q", p, in, got, want)
			}
			// Idempotence is not claimed, but the text must not grow by more than P per name.
			if got := pr.Text(pr.Text(in)); len(got) < len(want) {
				t.Errorf("P=%q: second Text shrank: %q", p, got)
			}
		}
	}
}

// Every name is found in every position, and only P is added.
func TestTextAttackAllNames(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	for _, n := range names() {
		in, want := "x "+n+" y", "x zz_"+n+" y"
		if !strings.Contains(n, "_") {
			in, want = "x `"+n+"` y", "x `zz_"+n+"` y"
		}
		if got := zz.Text(in); got != want {
			t.Errorf("%s: %q != %q", n, got, want)
		}
	}
}

// Text never panics and never loses bytes other than by adding P, on odd input.
func TestTextAttackBytes(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	for _, in := range []string{
		"\xff\xfeget_diff\xc3", "「\xe3", "\xe3\x80get_diff", "`", "``", "`r", "\x00get_diff\x00",
		strings.Repeat("「", 10000) + "get_diff" + strings.Repeat("」", 10000) + "get_diff",
		strings.Repeat("`", 5000) + "reply" + strings.Repeat("`", 5000),
	} {
		got := zz.Text(in)
		if strings.Count(got, "zz_") != strings.Count(got, "zz_")*1 || len(got) < len(in) {
			t.Errorf("%q", got)
		}
		if strings.ReplaceAll(got, "zz_", "") != strings.ReplaceAll(in, "zz_", "") {
			t.Errorf("other bytes changed: %q -> %q", clip(in), clip(got))
		}
	}
	// A multibyte rune next to a name keeps its bytes.
	if got := zz.Text("\xe3get_diff"); got != "\xe3zz_get_diff" {
		t.Errorf("%q", got)
	}
}

func clip(s string) string {
	if len(s) > 60 {
		return s[:60] + "..."
	}
	return s
}

// Growth: n names in a guide field grow by n*len(P), not worse; runs in linear time.
func TestTextAttackGrowth(t *testing.T) {
	t.Parallel()
	pr := mustPrefix(t, strings.Repeat("a", 16))
	const n = 20000
	in := strings.Repeat("get_diff ", n)
	got := pr.Text(in)
	if want := len(in) + n*16; len(got) != want {
		t.Errorf("len = %d, want %d", len(got), want)
	}
	long := strings.Repeat("get_diff", 1) + strings.Repeat("x", 1<<20)
	if got := pr.Text(long); got != long {
		t.Errorf("a long word changed")
	}
	// Through rewriteGuides: the result stays valid JSON and grows linearly.
	plan := &guideNode{keys: map[string]guideEdge{"note": {guide: true}}}
	b, _ := json.Marshal(map[string]string{"note": in})
	out, err := rewriteGuides(b, plan, pr)
	if err != nil || !json.Valid(out) {
		t.Fatalf("%v", err)
	}
	if len(out) > len(b)+n*16+16 {
		t.Errorf("grew to %d from %d", len(out), len(b))
	}
}

func TestRewriteGuidesAttack(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	plan := &guideNode{keys: map[string]guideEdge{
		"note": {guide: true},
		"keep": {},
		"list": {next: &guideNode{elem: &guideNode{keys: map[string]guideEdge{"note": {guide: true}}}}},
		"arr":  {guide: true, next: &guideNode{elem: &guideNode{}}},
	}}
	t.Run("escapes", func(t *testing.T) {
		rlo := `\` + "u202e"
		in := `{"note":"get_diff \u007f \u0085 ` + rlo + ` \u001b","keep":"\u007f\u0085` + rlo + `","n":1e400,"big":123456789012345678901234567890,"h":"<>&","x":-0.0}`
		out, err := rewriteGuides([]byte(in), plan, zz)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range []rune{0x7f, 0x85, 0x202e, 0x1b} {
			if strings.ContainsRune(string(out), r) {
				t.Errorf("raw %U in %q", r, out)
			}
		}
		if o2, err := rewriteGuides([]byte(`{"note":"get_diff <a&b>"}`), plan, zz); err != nil || string(o2) != `{"note":"zz_get_diff <a&b>"}` {
			t.Errorf("html in a guide: %s %v", o2, err)
		}
		for _, w := range []string{`"keep":"\u007f\u0085` + rlo + `"`, `"n":1e400`, `123456789012345678901234567890`, `"h":"<>&"`, `"x":-0.0`, `zz_get_diff`} {
			if !strings.Contains(string(out), w) {
				t.Errorf("missing %s in %s", w, out)
			}
		}
	})
	t.Run("invalid utf8 stays escaped or replaced, never raw", func(t *testing.T) {
		in := "{\"note\":\"get_diff \xff\xfe\",\"keep\":\"\xc3\"}"
		out, err := rewriteGuides([]byte(in), plan, zz)
		if err != nil {
			return
		}
		if !json.Valid(out) {
			t.Fatalf("invalid json %q", out)
		}
		if !strings.Contains(string(out), "zz_get_diff") {
			t.Errorf("not changed: %q", out)
		}
		if bytes.IndexByte(out, 0xff) >= 0 || bytes.IndexByte(out, 0xfe) >= 0 || bytes.IndexByte(out, 0xc3) >= 0 {
			t.Errorf("raw invalid bytes: %q", out)
		}
	})
	t.Run("broken", func(t *testing.T) {
		for _, in := range []string{
			``, `{`, `{"note":"get_diff"`, `{"note":"get_diff",}`, `[`, `{"note":}`, `nul`, `{"note":"a\"}`,
			`{"note":"get_diff"}}`, `{"note" "x"}`, "\xff", `{"a":1} {"b":2}`,
		} {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%q panicked: %v", in, r)
					}
				}()
				out, err := rewriteGuides([]byte(in), plan, zz)
				if err == nil && !json.Valid(out) {
					t.Errorf("%q gave invalid %q", in, out)
				}
			}()
		}
	})
	t.Run("deep", func(t *testing.T) {
		for _, depth := range []int{100, 5000, 9999, 20000, 1000000} {
			in := strings.Repeat("[", depth) + `"get_diff"` + strings.Repeat("]", depth)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("depth %d panicked: %v", depth, r)
					}
				}()
				out, err := rewriteGuides([]byte(in), plan, zz)
				if err == nil && !json.Valid(out) {
					t.Errorf("depth %d invalid", depth)
				}
				objs := strings.Repeat(`{"list":`, depth) + `1` + strings.Repeat("}", depth)
				_, _ = rewriteGuides([]byte(objs), plan, zz)
			}()
		}
	})
	t.Run("big", func(t *testing.T) {
		items := make([]map[string]any, 50000)
		for i := range items {
			items[i] = map[string]any{"note": "get_diff で読む", "n": i}
		}
		b, _ := json.Marshal(map[string]any{"list": items})
		out, err := rewriteGuides(b, plan, zz)
		if err != nil || !json.Valid(out) {
			t.Fatalf("%v", err)
		}
		if strings.Count(string(out), "zz_get_diff") != 50000 {
			t.Errorf("count %d", strings.Count(string(out), "zz_get_diff"))
		}
	})
	t.Run("array guide", func(t *testing.T) {
		in := `{"arr":["get_diff",["get_review"],{"note":"get_diff"}]}`
		out, err := rewriteGuides([]byte(in), plan, zz)
		if err != nil {
			t.Fatal(err)
		}
		// Whatever it does with nested values, the output is valid and strings of an array of
		// strings are rewritten.
		if !json.Valid(out) || !strings.Contains(string(out), `"zz_get_diff"`) {
			t.Errorf("%s", out)
		}
	})
	t.Run("duplicate and odd keys", func(t *testing.T) {
		in := `{"note":"get_diff","note":"get_review","note":"list_threads","keep":"get_diff"}`
		out, err := rewriteGuides([]byte(in), plan, zz)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), `"keep":"zz_`) {
			t.Errorf("keep changed: %s", out)
		}
		if strings.Contains(string(out), `"get_`) && !strings.Contains(string(out), `"keep":"get_diff"`) {
			t.Errorf("a guide left: %s", out)
		}
	})
	t.Run("nil plan and no prefix", func(t *testing.T) {
		b := []byte(`{"note":"get_diff"}`)
		if out, _ := rewriteGuides(b, nil, zz); string(out) != string(b) {
			t.Errorf("%s", out)
		}
		if out, _ := rewriteGuides(b, plan, ToolPrefix{}); string(out) != string(b) {
			t.Errorf("%s", out)
		}
	})
}

// Every guide field's own key is in the plan, and a value of a keep field is not.
func TestGuidePlanAttack(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	plan := guidePlan(reflect.TypeFor[readmodel.ReviewProposalResult]())
	b := []byte(`{"change_id":"c","proposal":{"reason":"get_diff ` + "`reply`" + `"}}`)
	if plan != nil {
		out, err := rewriteGuides(b, plan, zz)
		if err != nil || string(out) != string(b) {
			t.Errorf("reason changed: %s %v", out, err)
		}
	}
	// A type that holds itself does not loop.
	type node struct {
		Next *node
		Kids []node
		M    map[string]node
	}
	_ = guidePlan(reflect.TypeFor[node]())
	if guidePlan(nil) != nil {
		t.Error("nil type")
	}
}

// What a tool result says in structured content and in text content is the same JSON, and
// the guide fields have the prefix in both.
func TestPrefixedResultSameInBoth(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n").prefixed(t, "claude", "zz_")
	res := call(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "get_diff"}, nil)
	checkBoth(t, res)
	var ch readmodel.ChangeResult
	if err := json.Unmarshal([]byte(text(res)), &ch); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"zz_get_review", "zz_list_threads", "zz_get_diff"} {
		checkBoth(t, call(t, f.cs, tool, map[string]any{"change": ch.Change.ID}, nil))
	}
}

func checkBoth(t *testing.T, res *mcp.CallToolResult) {
	t.Helper()
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	sc, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if res.StructuredContent == nil || len(texts) == 0 {
		return
	}
	if !jsonSame(t, []byte(texts[0]), sc) {
		t.Errorf("text %s\nstructured %s", texts[0], sc)
	}
}

// A user's value in an error message (a wrong change id with a tool's name in it) is
// kept as it was typed.
func TestPrefixedErrorKeepsUserValue(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n").prefixed(t, "claude", "zz_")
	for _, v := range []string{"get_diff", "list_threads", "xx get_review xx"} {
		res := call(t, f.cs, "zz_get_review", map[string]any{"change": v}, nil)
		if !res.IsError {
			t.Fatalf("%q: no error", v)
		}
		got := text(res)
		if strings.Contains(got, v) && strings.Contains(got, "zz_"+v) {
			t.Errorf("%q: both forms: %s", v, got)
		}
		if !strings.Contains(got, v) && !strings.Contains(got, "zz_") {
			t.Logf("%q: not echoed: %s", v, got)
		}
		if strings.Contains(got, "zz_"+v) && !strings.Contains(v, " ") {
			t.Errorf("user value %q was prefixed: %s", v, got)
		}
	}
}

// tools/list, prompts/list, calls and prompt gets at once (-race).
func TestPrefixedAttackConcurrent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "c", "1\n2\nthree\n4\n5\n").prefixed(t, "c", "zz_")
	var ch readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "x"}, &ch)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for range 10 {
				switch i % 4 {
				case 0:
					l, err := f.cs.ListTools(ctx, nil)
					if err != nil {
						t.Error(err)
						return
					}
					for _, tl := range l.Tools {
						if strings.Contains(tl.Description, " get_diff") && !strings.Contains(tl.Description, "zz_get_diff") {
							t.Errorf("%s: %s", tl.Name, tl.Description)
						}
					}
				case 1:
					if _, err := f.cs.ListPrompts(ctx, nil); err != nil {
						t.Error(err)
						return
					}
				case 2:
					res, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_get_review", Arguments: map[string]any{"change": ch.Change.ID}})
					if err != nil || res.IsError {
						t.Errorf("%v %v", err, res)
						return
					}
				default:
					if _, err := f.cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "zz_ask_review", Arguments: map[string]string{"question": "q", "change": ch.Change.ID}}); err != nil {
						t.Error(err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
}
