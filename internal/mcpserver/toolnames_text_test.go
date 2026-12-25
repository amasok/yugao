package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The guides' texts with --tool-prefix (openspec/changes/archive/2026-12-15-mcp-tool-prefix design.md 3 章,
// 3.4 の 2〜6).

func TestText(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	for _, c := range []struct{ in, want string }{
		{"get_diff で読む", "zz_get_diff で読む"},
		{"list_repos で選べます", "zz_list_repos で選べます"},
		{"(get_review・list_threads・get_diff)", "(zz_get_review・zz_list_threads・zz_get_diff)"},
		{"get_diff", "zz_get_diff"},
		{"call get_diff.", "call zz_get_diff."},
		// A word with more around it is not the name.
		{"get_diffs xget_diff get_diff2 _get_diff", "get_diffs xget_diff get_diff2 _get_diff"},
		// The CLI's commands, paths, quoted values, fields and 「」.
		{"yugao thread draft-reply", "yugao thread draft-reply"},
		{"yugao get_diff", "yugao get_diff"},
		{"/tmp/get_diff/x", "/tmp/get_diff/x"},
		{`a\get_diff\b`, `a\get_diff\b`},
		{"~get_diff", "~get_diff"},
		{"x.get_diff", "x.get_diff"},
		{"get_diff-x", "get_diff-x"},
		{`branch "get_diff" is`, `branch "get_diff" is`},
		{"get_diff=1", "get_diff=1"},
		{"「get_diff を読む」の後に get_diff", "「get_diff を読む」の後に zz_get_diff"},
		{"「a「get_diff」b」get_diff", "「a「get_diff」b」zz_get_diff"},
		// reply is the tool in backquotes only.
		{"draft reply", "draft reply"},
		{"Do not push or reply on GitHub", "Do not push or reply on GitHub"},
		{"`reply` で伝える", "`zz_reply` で伝える"},
		{"reply と `reply`", "reply と `zz_reply`"},
		{"`replyx` `reply", "`replyx` `reply"},
		{"draft_reply と `reply` と reply", "zz_draft_reply と `zz_reply` と reply"},
		{"`draft_reply`", "`zz_draft_reply`"},
		{"ask_review", "zz_ask_review"},
		{"", ""},
	} {
		if got := zz.Text(c.in); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// P is not put twice, even when P is the start of a name.
	get := mustPrefix(t, "get_")
	if got := get.Text("get_diff と get_review と `reply`"); got != "get_get_diff と get_get_review と `get_reply`" {
		t.Errorf("get_: %q", got)
	}
	if got := get.Text(get.Text("get_diff")); got != "get_get_diff" {
		// get_diff of get_get_diff is not a word of its own.
		t.Errorf("twice: %q", got)
	}
	// No prefix: as it is.
	if got := (ToolPrefix{}).Text("get_diff と `reply`"); got != "get_diff と `reply`" {
		t.Errorf("no prefix: %q", got)
	}
}

// innerWord matches an inner name with _ that has no P before it.
var innerWord = func() *regexp.Regexp {
	var alts []string
	for _, n := range names() {
		if strings.Contains(n, "_") {
			alts = append(alts, regexp.QuoteMeta(n))
		}
	}
	return regexp.MustCompile(`(^|[^A-Za-z0-9_])(` + strings.Join(alts, "|") + `)([^A-Za-z0-9_]|$)`)
}()

// bareReply matches the word reply.
var bareReply = regexp.MustCompile("(^|[^A-Za-z0-9_`])reply([^A-Za-z0-9_`]|$)")

// replyWords are the uses of the word reply that are not the tool, one per text.
var replyWords = []string{
	"Do not push or reply on GitHub",
	// The value of [agent] auto_request in the help of yugao status (#257).
	`("off" か "reply")`,
	`"off" or "reply"`,
	"the user has written a draft reply;",
	"draft reply",
	"yugao thread reply",
	"yugao thread draft-reply",
	"add a reply",
	"the reply is",
	"the reply links to",
	"the reply has no content",
	"reply body",
	"a reply sent before",
	"%d reply or resolve",
	"When asked for a reply, write only the reply's body",
	// The English of the texts moved to pairs by the stages of #46 (the CLI's help, the
	// TUI's and the CLI's words), and the command draft-reply wherever it is wrapped.
	"A done reply, comment",
	"new (a reply came in",
	"Draft a reply to a GitHub thread",
	"a reply to a GitHub thread",
	"draft the reply with thread",
	"the reply (required)",
	"reply stacked on the pending GitHub",
	"reply gone from the pending GitHub",
	"Drafted a reply:",
	"awaiting reply %d",
	"draft-reply",
}

// replyLabels are the texts that are the word reply alone: a label (the kind of an
// operation or a result), never the tool.
var replyLabels = []string{"reply"}

// publicMentions matches a name with zz_.
var publicMentions = regexp.MustCompile(`zz_[a-z_]+`)

// checkNames reports the inner names left in s, `reply` without P, and the word reply
// outside replyWords (3.4-2 の (a)・(b)・(b2)). seen counts the replyWords found.
func checkNames(t *testing.T, where, s string, seen map[string]int) {
	t.Helper()
	if m := innerWord.FindStringSubmatch(s); m != nil {
		t.Errorf("%s: %q without the prefix: %s", where, m[2], clipAround(s, m[2]))
	}
	if strings.Contains(s, "`reply`") {
		t.Errorf("%s: `reply` without the prefix: %s", where, clipAround(s, "`reply`"))
	}
	rest := s
	if slices.Contains(replyLabels, s) {
		rest = ""
	}
	for _, w := range replyWords {
		if n := strings.Count(rest, w); n > 0 {
			seen[w] += n
			rest = strings.ReplaceAll(rest, w, "")
		}
	}
	if bareReply.MatchString(rest) {
		t.Errorf("%s: the word reply: %s", where, clipAround(rest, "reply"))
	}
}

func clipAround(s, w string) string {
	i := strings.Index(s, w)
	if i < 0 {
		return ""
	}
	return s[max(i-60, 0):min(i+len(w)+60, len(s))]
}

// visible is what a client of s sees of its texts: the instructions, tools/list and
// prompts/list as JSON.
func visible(t *testing.T, s *Server) (texts []string, listed map[string]bool) {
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
	listed = map[string]bool{}
	texts = []string{cs.InitializeResult().Instructions}
	for _, tl := range tools.Tools {
		listed[tl.Name] = true
		b, _ := json.Marshal(tl)
		texts = append(texts, string(b))
	}
	for _, p := range prompts.Prompts {
		listed[p.Name] = true
		b, _ := json.Marshal(p)
		texts = append(texts, string(b))
	}
	return texts, listed
}

// askPoints are the shapes of ask_review's text.
var askPoints = []app.AskPoint{
	{Change: "chg_1"},
	{Change: "chg_1", Thread: "th_1"},
	{Change: "chg_1", Range: &app.AskRange{Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 3, HeadOID: "abc"}},
}

// 3.4-2: everything a client sees names the tools as it sees them, in each language, with
// [mcp] repos and without, with OpenPage and without.
func TestPrefixedVisibleTexts(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	seen := map[string]int{}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, repos := range []RepoBook{nil, onBook{}} {
			for _, open := range []bool{false, true} {
				s := &Server{Version: "test", Lang: l, Repos: repos, ToolPrefix: zz}
				if open {
					s.OpenPage = func(context.Context, string) error { return nil }
				}
				where := fmt.Sprintf("%v/repos=%v/open=%v", l, repos != nil, open)
				texts, listed := visible(t, s)
				for _, p := range askPoints {
					texts = append(texts, askPromptTextIn(l, zz, "q", "", p), askPromptTextIn(l, zz, "q", "o/r", p))
				}
				for _, x := range texts {
					checkNames(t, where, x, seen)
					for _, m := range publicMentions.FindAllString(x, -1) {
						if !listed[m] {
							t.Errorf("%s: %s is named but not listed", where, m)
						}
					}
				}
			}
		}
	}
}

// 3.4-3: every pair of texts, through Text, names no tool without the prefix: the ones
// written for the agents name them so that they are put on, and the others name none.
func TestPrefixedAllTexts(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	seen := map[string]int{}
	n := 0
	i18n.Each(func(ja string, en ...string) {
		n++
		for _, s := range append([]string{ja}, en...) {
			checkNames(t, "text", zz.Text(s), seen)
		}
	})
	if n < 100 {
		t.Fatalf("only %d texts", n)
	}
	for _, w := range replyWords {
		if seen[w] == 0 {
			t.Errorf("%q is in no text: take it out of replyWords", w)
		}
	}
	// The texts that name reply as the tool say `reply`, which is put through.
	for _, s := range []string{
		readmodel.NextAction(review.StateOpen, review.TurnAgent, ""),
	} {
		if !strings.Contains(zz.Text(s), "`zz_reply`") {
			t.Errorf("no `zz_reply`: %s", zz.Text(s))
		}
	}
}

// 3.4-4 (c): next_action of every state and turn, through Text, has no inner name.
func TestPrefixedNextActions(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	seen := map[string]int{}
	for _, st := range []review.State{review.StateOpen, review.StatePublished, review.StateClosed} {
		for _, turn := range []review.Turn{review.TurnAgent, review.TurnUser} {
			for _, by := range []string{"", review.ClosedByGitHub} {
				s := readmodel.NextAction(st, turn, by)
				checkNames(t, fmt.Sprintf("%s/%s", st, turn), zz.Text(s), seen)
			}
		}
	}
}

// 3.4-4: the ways out of a call with zz_: the SDK's argument errors, the tools' errors,
// next_action and the prompt's errors name the tools with zz_.
func TestPrefixedPaths(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n").prefixed(t, "claude", "zz_")
	seen := map[string]int{}
	check := func(where, s string) {
		t.Helper()
		checkNames(t, where, s, seen)
	}
	// (a) the SDK's error of an argument.
	res := call(t, f.cs, "zz_get_diff", map[string]any{"path": 1}, nil)
	if !res.IsError {
		t.Fatal("a bad argument was taken")
	}
	check("argument", text(res))

	// (c) next_action of the results.
	var ch readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "t"}, &ch)
	if !strings.Contains(ch.NextAction, "zz_wait_for_review") {
		t.Errorf("start_review's next_action: %s", ch.NextAction)
	}
	check("start_review", ch.NextAction)
	thID := f.handOff(t, "数字にそろえて")
	var w readmodel.WaitResult
	r := call(t, f.cs, "zz_wait_for_review", map[string]any{"change": ch.Change.ID, "timeout_sec": 5}, &w)
	if !strings.Contains(w.NextAction, "`zz_reply`") || !strings.Contains(w.NextAction, "zz_request_review") {
		t.Errorf("wait's next_action: %s", w.NextAction)
	}
	// The text content is the structured content.
	sc, _ := json.Marshal(r.StructuredContent)
	if !jsonSame(t, sc, []byte(text(r))) {
		t.Errorf("the text and the structured content differ:\n%s\n%s", sc, text(r))
	}
	check("wait", text(r))
	// The comment's body is the user's: as it was.
	if len(w.Threads) != 1 || w.Threads[0].ID != thID {
		t.Fatalf("threads %+v", w.Threads)
	}

	// (b) the tools' errors: repo without [mcp] repos.
	res = call(t, f.cs, "zz_get_status", map[string]any{"repo": "o/r"}, nil)
	if !res.IsError {
		t.Fatal("repo was taken")
	}
	check("repo", text(res))

	// (e) the prompt's errors.
	_, err := f.cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "zz_ask_review", Arguments: map[string]string{"question": "q", "line": "1"}})
	if err == nil {
		t.Fatal("line without path was taken")
	}
	check("prompt", err.Error())
}

// jsonSame reports whether a and b are the same JSON.
func jsonSame(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// 3.4-4 (b): the tools' errors that name a tool, through the middleware's Text.
func TestPrefixedErrorTexts(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	seen := map[string]int{}
	for _, err := range []error{ErrRepoRequired, review.ErrUserReply, review.ErrEditNotRead, errTooManyWaits, errTooManyDiffs} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := toolError(l, err).Error()
			checkNames(t, "error", zz.Text(s), seen)
		}
	}
	// A JSON-RPC error keeps its code; another error is wrapped and still seen by Is.
	e := zz.textError(errTooManyWaits)
	if !errors.Is(e, errTooManyWaits) || !strings.Contains(e.Error(), "zz_wait_for_review") {
		t.Errorf("wrapped: %v", e)
	}
}

// 3.4-4 (d): the words fitWait puts before next_action are put through.
func TestPrefixedFitWait(t *testing.T) {
	t.Parallel()
	big := termsafe.TextOf(strings.Repeat("x", maxOutput))
	res := fitWait(readmodel.WaitResult{Status: "your_turn", NextAction: "a", Threads: []readmodel.Thread{{ID: "th_1", Comments: []readmodel.Comment{{Body: big}}}}})
	b, err := result(res, maxOutput)
	if err != nil {
		t.Fatal(err)
	}
	zz := mustPrefix(t, "zz_")
	out, err := rewriteGuides(b, guidePlan(reflect.TypeFor[readmodel.WaitResult]()), zz)
	if err != nil {
		t.Fatal(err)
	}
	var w readmodel.WaitResult
	if err := json.Unmarshal(out, &w); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.NextAction, "zz_list_threads") {
		t.Errorf("next_action: %s", w.NextAction)
	}
	checkNames(t, "fitWait", w.NextAction, map[string]int{})
}

// keepFields are the fields whose JSON name looks like a guide's but that hold the
// agent's, the user's or GitHub's words, or a fixed value, or that hold objects whose
// own fields are in the tables: not in guideFields, so never through Text.
var keepFields = map[fieldKey]bool{
	// The agent's words.
	field[readmodel.ReviewProposalItem]("Reason"):   true,
	field[readmodel.ApprovalSend]("ProposedReason"): true,
	// The conversation (the user's and the agents' words).
	field[readmodel.Messages]("Messages"):     true,
	field[readmodel.MessageResult]("Message"): true,
	field[readmodel.Thread]("Messages"):       true, // a count
	// The user's note on a request and the agent's own word on how it went.
	field[readmodel.Request]("Note"):       true,
	field[readmodel.Request]("ResultNote"): true,
	// What is sent to GitHub, the code, the round's message.
	field[readmodel.ApprovalSend]("Text"):             true,
	field[readmodel.DiffLine]("Text"):                 true,
	field[readmodel.OpenspecContent]("Text"):          true, // a file of the repository
	field[readmodel.ChangeDetail]("LastRoundMessage"): true,
	// What the sending recorded (GitHub's answers among them).
	field[readmodel.ApprovalRecordedOp]("Message"): true,
	field[readmodel.ApprovalRecordedOp]("Warning"): true,
	// An approval's summary (of the change, its title among it).
	field[readmodel.ApprovalItem]("Summary"): true,
	// Fixed values.
	field[readmodel.EventLine]("Reason"):             true, // failed or held
	field[readmodel.EventLine]("Message"):            true, // a message's id
	field[readmodel.StatusReviews]("DirectNoteKind"): true,
	field[readmodel.StatusReviews]("TeamNoteKind"):   true,
	field[readmodel.TUIOpened]("Reason"):             true, // open_in_tui: not_running and the like
	field[readmodel.TUIOpened]("HeldReason"):         true, // a word of the CLI's; always empty here
	field[readmodel.GroupCreated]("ReasonKept"):      true, // whether the agent's reason was kept
	field[readmodel.MergedStep]("Reason"):            true, // the kind of why a cleanup left something: dirty and the like
	field[readmodel.StackRestack]("Reason"):          true, // why layers are to be stacked again: lower_added and the like
	// Arrays of objects, whose fields are above.
	field[readmodel.StatusPlanned]("Notes"):     true,
	field[readmodel.StatusReviews]("MineNotes"): true,
	field[readmodel.StatusReviews]("Notes"):     true,
	field[readmodel.CrossRepo]("Summary"):       true, // counts only
	field[readmodel.Stack]("Next"):              true, // a kind and numbers (stack.go): the words are the entrance's
}

// 3.4-5: every field of a result whose JSON name looks like a guide's is in guideFields
// or keepFields, and in only one of them.
func TestGuideFieldsCovered(t *testing.T) {
	t.Parallel()
	guideLike := regexp.MustCompile(`note|warning|reason|hint|message|advice|error|next|guide|text|summary`)
	found := map[fieldKey]bool{}
	outFields(t, func(k fieldKey, name string) {
		if !guideLike.MatchString(name) {
			return
		}
		found[k] = true
		switch {
		case guideFields[k] && keepFields[k]:
			t.Errorf("%v.%s (%s) is in both tables", k.t, k.f, name)
		case !guideFields[k] && !keepFields[k]:
			t.Errorf("%v.%s (%s) is in neither table", k.t, k.f, name)
		}
	})
	// No row of the tables is a field no result has.
	for _, tab := range []map[fieldKey]bool{guideFields, keepFields} {
		for k := range tab {
			if !found[k] {
				t.Errorf("%v.%s is in a table but in no result", k.t, k.f)
			}
		}
	}
}

// outFields calls f with each field of the struct types reached from the result types of
// every tool, with its JSON name.
func outFields(t *testing.T, f func(k fieldKey, name string)) {
	t.Helper()
	s := &Server{Version: "test", Repos: onBook{}, ToolPrefix: mustPrefix(t, "zz_")}
	s.New()
	if len(s.outTypes) != len(ToolNamesFor(true)) {
		t.Fatalf("%d result types for %d tools", len(s.outTypes), len(ToolNamesFor(true)))
	}
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(ty reflect.Type) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice || ty.Kind() == reflect.Array || ty.Kind() == reflect.Map {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || seen[ty] {
			return
		}
		seen[ty] = true
		jsonFields(ty, func(owner reflect.Type, sf reflect.StructField, name string) {
			f(fieldKey{owner, sf.Name}, name)
			walk(sf.Type)
		})
	}
	names := make([]string, 0, len(s.outTypes))
	for n := range s.outTypes {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		walk(s.outTypes[n])
	}
}

// 3.4-5b: the result written again keeps termsafe's escapes, the numbers and <>&.
func TestRewriteGuidesKeepsEscapes(t *testing.T) {
	t.Parallel()
	in := []byte(`{"note":"\u009b get_diff","text":"\u202e","n":9007199254740993,"h":"<a&b>","a":[{"note":"get_diff"}],"m":{"k":"get_diff"}}`)
	plan := &guideNode{keys: map[string]guideEdge{"note": {guide: true}, "text": {}, "n": {}, "h": {}}}
	out, err := rewriteGuides(in, plan, mustPrefix(t, "zz_"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"note":"\u009b zz_get_diff","text":"\u202e","n":9007199254740993,"h":"<a&b>","a":[{"note":"get_diff"}],"m":{"k":"get_diff"}}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	if strings.ContainsRune(string(out), '\u009b') || strings.ContainsRune(string(out), '\u202e') {
		t.Errorf("raw controls: %q", out)
	}
	// Nothing to change: the same bytes.
	same := []byte(`{"note":"none","x":"\u202e"}`)
	if out, err := rewriteGuides(same, plan, mustPrefix(t, "zz_")); err != nil || string(out) != string(same) {
		t.Errorf("unchanged: %s %v", out, err)
	}
}

// 3.4-6: what the agent, the user and GitHub wrote is not changed: the question and repo
// of ask_review, a comment's body, an agent's reason.
func TestPrefixedKeepsValues(t *testing.T) {
	t.Parallel()
	zz := mustPrefix(t, "zz_")
	// ask_review: only the fixed words are put through.
	p := app.AskPoint{Change: "chg_1", Range: &app.AskRange{Path: "get_diff/a.go", Side: "RIGHT", StartLine: 3, Line: 3, HeadOID: "abc"}}
	got := askPromptTextIn(i18n.Ja, zz, "get_diff を読んで", "o/get_diff", p)
	for _, w := range []string{"## 質問\nget_diff を読んで\n", "o/get_diff", `"get_diff/a.go"`, "zz_get_review・zz_list_threads・zz_get_diff"} {
		if !strings.Contains(got, w) {
			t.Errorf("ask_review has no %q:\n%s", w, got)
		}
	}

	// Through a server: the question and a comment's body.
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n").prefixed(t, "claude", "zz_")
	var ch readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "get_diff"}, &ch)
	if ch.Change.Title != "get_diff" {
		t.Errorf("title %q", ch.Change.Title)
	}
	body := "get_diff と `reply` を使って draft_reply して"
	f.handOff(t, body)
	var lt readmodel.ThreadsResult
	mustCall(t, f.cs, "zz_list_threads", map[string]any{"change": ch.Change.ID}, &lt)
	if len(lt.Threads) != 1 || len(lt.Threads[0].Comments) != 1 || string(lt.Threads[0].Comments[0].Body) != body {
		t.Errorf("threads %+v", lt.Threads)
	}
	res, err := f.cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "zz_ask_review", Arguments: map[string]string{"question": "get_diff を読んで", "change": ch.Change.ID}})
	if err != nil {
		t.Fatal(err)
	}
	tc := res.Messages[0].Content.(*mcp.TextContent)
	if !strings.Contains(tc.Text, "## 質問\nget_diff を読んで\n") || !strings.Contains(tc.Text, "zz_list_threads") {
		t.Errorf("prompt:\n%s", tc.Text)
	}

	// The agent's reason of a review proposal is kept.
	b := []byte(`{"change_id":"c","proposal":{"reason":"get_diff を見た"}}`)
	if plan := guidePlan(reflect.TypeFor[readmodel.ReviewProposalResult]()); plan != nil {
		out, err := rewriteGuides(b, plan, zz)
		if err != nil || string(out) != string(b) {
			t.Errorf("the agent's reason was changed: %s %v", out, err)
		}
	}
}
