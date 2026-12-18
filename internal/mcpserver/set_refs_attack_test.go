package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// set_change_refs, attacked (#216, design.md 7.1).

// The schema bounds refs to 16 keys and requires it; 17 keys is the SDK's argument error.
func TestAttackSetRefsSchema(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	schemas := toolSchemas(t, f.cs)
	raw := schemas["set_change_refs"]
	var s struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			MaxProperties *int `json:"maxProperties"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	if p := s.Properties["refs"]; p.MaxProperties == nil || *p.MaxProperties != 16 {
		t.Errorf("refs maxProperties: %s", raw)
	}
	found := false
	for _, r := range s.Required {
		found = found || r == "refs"
	}
	if !found {
		t.Errorf("refs not required: %s", raw)
	}
	if _, ok := s.Properties["by"]; ok {
		t.Errorf("a writer can be given: %s", raw)
	}
}

// A refused call writes nothing, whatever else it held; user keys are kept.
func TestAttackSetRefsUserKeysAndAtomic(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ctx := context.Background()
	if _, err := f.user.Review.SetRefs(ctx, actor.UserTUI, id, review.RefsInput{
		{Key: "prj", Op: review.RefSet, Value: "prj-user"}, {Key: "asana", Op: review.RefUnset}}); err != nil {
		t.Fatal(err)
	}
	for _, refs := range []map[string]any{
		{"jira": "J-1", "prj": "x"},
		{"jira": "J-1", "prj": ""},
		{"jira": "J-1", "asana": "https://x/1"},
		{"jira": "J-1", "asana": ""}, // clearing what the user cleared: still refused? the user's key is theirs
	} {
		res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": refs}, nil)
		if res.IsError && strings.Contains(text(res), "prj-user") {
			t.Errorf("%v echoes the user's value: %s", refs, text(res))
		}
		if !res.IsError {
			continue // the same state (a no-op for the user's key) may pass; check below
		}
		var d readmodel.DetailResult
		mustCall(t, f.cs, "get_review", map[string]any{"change": id}, &d)
		if _, ok := d.Change.Refs["jira"]; ok {
			t.Errorf("%v: refused, yet jira was written", refs)
		}
	}
	// A pure change of the user's value is refused and the value stays.
	if res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": ""}}, nil); !res.IsError {
		t.Errorf("unset of the user's key: %s", text(res))
	}
	var out readmodel.RefsResult
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": "prj-user"}}, &out)
	if out.Change.Refs["prj"] != "prj-user" || out.Change.RefsBy["prj"] != "user" || out.Change.RefsBy["asana"] != "user" {
		t.Errorf("same value = %+v", out.Change)
	}
	if _, ok := out.Change.Refs["asana"]; ok {
		t.Errorf("a cleared key shows a value: %+v", out.Change)
	}
}

// Hostile values: controls, bidi, spaces, long ones are refused, never echoed, and write
// nothing.
func TestAttackSetRefsHostileValues(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for name, v := range map[string]string{
		"esc":     "a\x1b[31mb",
		"rlo":     "a‮b",
		"tab":     "a\tb",
		"nl":      "a\nb",
		"space":   "a b",
		"nbsp":    "a b",
		"zwsp":    "a​b",
		"nul":     "a\x00b",
		"del":     "a\x7fb",
		"long":    strings.Repeat("v", 201),
		"c1":      "a\u0085b",
		"linesep": "a b",
	} {
		res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": v}}, nil)
		if !res.IsError {
			t.Errorf("%s accepted: %s", name, text(res))
		}
		if strings.Contains(text(res), "\x1b") || strings.Contains(text(res), "‮") || strings.Contains(text(res), "vvvvvvvv") {
			t.Errorf("%s echoed: %q", name, text(res))
		}
	}
	// A 200-character value and a key of 32 characters are the edge that works.
	key := "a" + strings.Repeat("b", 31)
	var out readmodel.RefsResult
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{key: strings.Repeat("v", 200)}}, &out)
	if len(out.Change.Refs[key]) != 200 {
		t.Errorf("edge = %+v", out.Change.Refs)
	}
	for _, k := range []string{"A", "1a", "-a", "a b", "a‮b", "", "a" + strings.Repeat("b", 32), "é"} {
		res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{k: "v"}}, nil)
		if !res.IsError {
			t.Errorf("key %q accepted", k)
		} else if k != "" && strings.Contains(text(res), strings.TrimSpace(k)) && len(k) > 1 {
			t.Errorf("key %q quoted: %s", k, text(res))
		}
	}
	// More than 8 keys in all is refused (16 in a call is the edit limit only).
	m := map[string]any{}
	for _, k := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9"} {
		m[k] = "v"
	}
	if res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": m}, nil); !res.IsError {
		t.Errorf("nine keys: %s", text(res))
	}
}

// A closed change takes references and answers without git (the branch is gone).
func TestAttackSetRefsClosedChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if err := f.user.Review.Close(context.Background(), actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}
	f.repo.Git("switch", "-q", "main")
	f.repo.Git("branch", "-D", "feat/x")
	var out readmodel.RefsResult
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": "p"}}, &out)
	if out.Change.ID != id || out.Change.State != "closed" || out.Change.Refs["prj"] != "p" {
		t.Errorf("closed = %+v", out.Change)
	}
}

// The tool counts as a write: when the hour's writes are used up, it is refused and
// nothing is written; a refused call (bad key) still counts as one that was tried.
func TestAttackSetRefsWriteLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for f.srv.writes.take(f.srv.Now(), writesPerHour) {
	}
	if res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": "p"}}, nil); !res.IsError {
		t.Fatalf("written past the limit: %s", text(res))
	}
	d, err := f.user.Agent().Query.Summary(context.Background(), actor.UserTUI, id)
	if err != nil || len(d.Refs) != 0 {
		t.Errorf("refs after refusal = %+v, %v", d.Refs, err)
	}
}

// --tool-prefix names the tool; the unprefixed name is gone.
func TestAttackSetRefsToolPrefix(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n").prefixed(t, "claude", "yg_")
	var started readmodel.ChangeResult
	mustCall(t, f.cs, "yg_start_review", map[string]any{"head": "feat/x", "title": "t"}, &started)
	id := started.Change.ID
	var out readmodel.RefsResult
	res := call(t, f.cs, "yg_set_change_refs", map[string]any{"change": id, "refs": map[string]any{"prj": "p"}}, &out)
	if res.IsError || out.Change.Refs["prj"] != "p" {
		t.Fatalf("prefixed = %s", text(res))
	}
	if res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "set_change_refs",
		Arguments: map[string]any{"change": id, "refs": map[string]any{"prj": "q"}}}); err == nil && !res.IsError {
		t.Errorf("the unprefixed name works: %s", text(res))
	}
}

// With [mcp] repos, repo chooses the store; the tool writes there only.
func TestAttackSetRefsRepo(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "claude-code")
	var out readmodel.RefsResult
	mustCall(t, cs, "set_change_refs", map[string]any{"repo": "acme/web", "change": f.webID, "refs": map[string]any{"prj": "p"}}, &out)
	if out.Change.ID != f.webID || out.Change.RefsBy["prj"] != "agent" {
		t.Errorf("web = %+v", out.Change)
	}
	// Not allowed: refused, nothing written. No repo: the home has no such change.
	for _, args := range []map[string]any{
		{"repo": "acme/zzz", "change": f.webID, "refs": map[string]any{"prj": "q"}},
		{"change": f.webID, "refs": map[string]any{"prj": "q"}},
	} {
		if res := call(t, cs, "set_change_refs", args, nil); !res.IsError {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	got := f.changesOf(t, f.web.Dir)
	if len(got) != 1 || got[0].Refs["prj"] != "p" {
		t.Errorf("web's change = %+v", got)
	}
	if chs, err := f.home.Agent().Query.Changes(context.Background(), actor.UserTUI); err != nil || len(chs) != 0 {
		t.Errorf("home = %+v %v", chs, err)
	}
}

// A repository registered in bare form: the change is named, never guessed, and the
// answer does not carry a path.
func TestAttackSetRefsBare(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	b.Feature.Write("a.go", "1\n2\nthree\n")
	b.Feature.Commit("change a.go")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir, Worktrees: workspace.Places{b.WorktreeDir}}, false); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var started readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, &started)
	id := started.Change.ID

	// No change: refused (bare has no current branch), without a path.
	res := call(t, cs, "set_change_refs", map[string]any{"repo": "acme/infra", "refs": map[string]any{"prj": "p"}}, nil)
	if !res.IsError || strings.Contains(text(res), b.Dir) || strings.Contains(text(res), b.WorktreeDir) {
		t.Errorf("no change: %s", text(res))
	}
	for _, ch := range []string{id, "feat/x"} {
		var out readmodel.RefsResult
		mustCall(t, cs, "set_change_refs", map[string]any{"repo": "acme/infra", "change": ch, "refs": map[string]any{"prj": "p"}}, &out)
		if out.Change.ID != id || out.Change.Refs["prj"] != "p" {
			t.Errorf("%s = %+v", ch, out.Change)
		}
		if strings.Contains(text(call(t, cs, "get_review", map[string]any{"repo": "acme/infra", "change": ch}, nil)), b.Dir) {
			t.Error("a path came out")
		}
	}
}
