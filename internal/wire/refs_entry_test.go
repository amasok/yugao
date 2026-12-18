package wire

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
)

// change-refs (#216, openspec/changes/archive/2026-12-18-change-refs design.md 7 章) through the entry
// points: set_change_refs and `yugao review refs` give the same shape; the CLI's flags
// split at the first "="; its usage errors end with 2 and write nothing; the user's keys
// are kept from both; no error quotes a value.

// callRefsMCP calls set_change_refs and returns its text and whether it worked.
func callRefsMCP(t *testing.T, cs *mcpsdk.ClientSession, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "set_change_refs", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, ct := range res.Content {
		if tc, ok := ct.(*mcpsdk.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), !res.IsError
}

// refsOf are the change's refs and refs_by of a {"change": …} result.
func refsOf(t *testing.T, raw string) (refs, by map[string]any) {
	t.Helper()
	var v struct {
		Change map[string]any `json:"change"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	refs, _ = v.Change["refs"].(map[string]any)
	by, _ = v.Change["refs_by"].(map[string]any)
	return refs, by
}

func TestRefsThroughTheEntries(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})

	url := "https://app.asana.com/0/1/2?a=b,c"
	viaMCP, ok := callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"prj": "prj-a", "asana": url}})
	if !ok {
		t.Fatalf("mcp: %s", viaMCP)
	}
	refs, by := refsOf(t, viaMCP)
	if refs["prj"] != "prj-a" || refs["asana"] != url || by["prj"] != "agent" || by["asana"] != "agent" || len(refs) != 2 {
		t.Fatalf("mcp = %s", viaMCP)
	}

	// The CLI puts the same again: the same answer, key for key (updated_at does not move).
	out, err := f.runReviewCLI(t, "refs", f.change, "--set", "prj=prj-a", "--set", "asana="+url, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal([]byte(viaMCP), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &b); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("cli and mcp differ:\n%s\n%s", ja, jb)
	}

	// "" (MCP) and --unset (CLI) take a key away; keys not given are left.
	viaMCP, ok = callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"asana": ""}})
	if refs, by := refsOf(t, viaMCP); !ok || len(refs) != 1 || refs["prj"] != "prj-a" || by["asana"] != nil {
		t.Fatalf("unset asana = %s", viaMCP)
	}
	out, err = f.runReviewCLI(t, "refs", f.change, "--unset", "prj", "--json")
	if refs, by := refsOf(t, out); err != nil || refs != nil || by != nil || strings.Contains(out, `"refs`) {
		t.Fatalf("unset prj = %v: %s", err, out)
	}

	// The CLI's words: the change and key=value.
	out, err = f.runReviewCLI(t, "refs", f.change, "--set", "jira=J-1=2")
	if err != nil || !strings.Contains(out, f.change) || !strings.Contains(out, "jira=J-1=2") {
		t.Fatalf("words = %v: %s", err, out)
	}
}

// The CLI's usage errors end with 2 and write nothing; its use case errors with 1. No
// error quotes the value given.
func TestRefsCLIUsage(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	for _, args := range [][]string{
		{},
		{"--set", "prj"},
		{"--set", "prj="},
		{"--set", "=x"},
		{"--unset", ""},
		{"--set", "prj=a", "--set", "prj=b"},
		{"--set", "prj=a", "--unset", "prj"},
	} {
		_, err := f.runReviewCLI(t, append([]string{"refs", f.change}, args...)...)
		if cli.ExitCode(err) != cli.ExitUsage {
			t.Errorf("%v: %v (code %d)", args, err, cli.ExitCode(err))
		}
	}
	secret := "SECRET-VALUE\tx"
	_, err := f.runReviewCLI(t, "refs", f.change, "--set", "prj="+secret)
	if err == nil || cli.ExitCode(err) != 1 || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "--set/--unset") {
		t.Errorf("bad value = %v", err)
	}
	_, err = f.runReviewCLI(t, "refs", f.change, "--set", "BAD=SECRET")
	if err == nil || cli.ExitCode(err) != 1 || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "BAD") {
		t.Errorf("bad key = %v", err)
	}
	c, err := f.s.Review.SetRefs(ctx, agent, f.change, review.RefsInput{{Key: "x", Op: review.RefUnset}})
	if err != nil || len(c.Refs) != 0 {
		t.Fatalf("nothing was to be written: %v %v", c.Refs, err)
	}
}

// A key the user put or cleared is kept from the MCP tool and the CLI: the whole call is
// refused and nothing written; the same value does nothing; the cleared key shows in
// refs_by only.
func TestRefsUserKeysKept(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{
		{Key: "prj", Op: review.RefSet, Value: "prj-user"}, {Key: "asana", Op: review.RefUnset}}); err != nil {
		t.Fatal(err)
	}
	raw, ok := callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"prj": "prj-agent", "jira": "J-1"}})
	if ok || !strings.Contains(raw, "prj") || strings.Contains(raw, "prj-agent") || strings.Contains(raw, "prj-user") {
		t.Errorf("user's key: %s", raw)
	}
	raw, ok = callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"asana": "https://x/1"}})
	if ok || !strings.Contains(raw, "asana") || strings.Contains(raw, "https://x/1") {
		t.Errorf("user's cleared key: %s", raw)
	}
	_, err := f.runReviewCLI(t, "refs", f.change, "--set", "asana=https://x/1")
	if err == nil || !errors.Is(err, review.ErrRefUserCleared) {
		t.Errorf("cli on the cleared key = %v", err)
	}
	raw, ok = callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"prj": "prj-user", "asana": ""}})
	refs, by := refsOf(t, raw)
	if !ok || len(refs) != 1 || refs["prj"] != "prj-user" || by["prj"] != "user" || by["asana"] != "user" || by["jira"] != nil {
		t.Errorf("same values = %s", raw)
	}
}

// Another person's pull request's change takes references through the CLI too.
func TestRefsOnTheirs(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.start(t)
	out, err := w.runReviewCLI(t, "refs", "pr:2", "--set", "prj=prj-t", "--json")
	if refs, _ := refsOf(t, out); err != nil || refs["prj"] != "prj-t" {
		t.Fatalf("theirs = %v: %s", err, out)
	}
}
