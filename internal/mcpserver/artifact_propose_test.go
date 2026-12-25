package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// propose_artifact, and the proposals in list_artifacts and get_artifact (openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 3.3). Putting one end to end, on a pull request, is
// internal/wire's test (TestProposeArtifactWritesNothingToGitHub); here are the tool's own
// checks and what it shows of proposals in the store.

// seedDraft writes a proposal to the store's file as the use case would.
func (f *fixture) seedDraft(t *testing.T, change, name, body string, by actor.Actor) {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, store.Path(filepath.Join(f.repo.Dir, ".git")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	if err := s.Update(ctx, func(tx *store.Tx) error {
		return tx.PutArtifactDraft(review.ArtifactDraft{ChangeID: review.ChangeID(change), Name: name, Body: body, ProposedBy: by, CreatedAt: at, UpdatedAt: at})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProposeArtifactTool(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	change := f.start(t)

	// A change with no pull request takes none, and says so.
	res := call(t, f.cs, "propose_artifact", map[string]any{"change": change, "name": "notes", "body": "# n\n"}, nil)
	if !res.IsError || !strings.Contains(text(res), "まだ PR を出していません") {
		t.Fatalf("on a change with no pull request: %s", text(res))
	}
	// What cannot be a proposal is refused (by the schema or by the use case).
	for name, args := range map[string]map[string]any{
		"no name":            {"change": change, "body": "b"},
		"a name of digits":   {"change": change, "name": "2031", "body": "b"},
		"a path":             {"change": change, "name": "../x", "body": "b"},
		"control characters": {"change": change, "name": "a\x1b[2Jb", "body": "b"},
		"a long name":        {"change": change, "name": strings.Repeat("n", review.MaxArtifactDraftName+1), "body": "b"},
		"no body":            {"change": change, "name": "notes"},
		"a long body":        {"change": change, "name": "notes", "body": strings.Repeat("a", review.MaxArtifactDraftBody+1)},
		"an unsafe body":     {"change": change, "name": "notes", "body": "a\x1b]52;c;aGk=\x07"},
		"withdraw and body":  {"change": change, "name": "notes", "body": "b", "withdraw": true},
		"an unknown field":   {"change": change, "name": "notes", "body": "b", "by": "user:tui"},
	} {
		res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "propose_artifact", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%s: taken: %s", name, text(res))
		}
		if err == nil && strings.Contains(text(res), "\x1b") {
			t.Errorf("%s: the refusal has a control character: %.200q", name, text(res))
		}
	}

	// Proposals in the store: the list has them without their bodies, one read has its body,
	// and they are not marked as an outsider's text.
	f.seedDraft(t, change, "test-report", "# Report\n\nall green\n", actor.AgentMCP("claude-code"))
	f.seedDraft(t, change, "notes", "the user's notes", actor.UserTUI)
	var list readmodel.Artifacts
	res = call(t, f.cs, "list_artifacts", map[string]any{"change": change}, &list)
	if res.IsError || len(list.Drafts) != 2 || list.Drafts[0].Name != "notes" || !list.Drafts[0].ByUser || list.Drafts[1].Name != "test-report" ||
		list.Drafts[1].ByUser || list.Drafts[1].ProposedBy != "agent:mcp:claude-code" || list.Drafts[1].Type != review.ArtifactMarkdown {
		t.Fatalf("list = %s", text(res))
	}
	if s := text(res); strings.Contains(s, "all green") || strings.Contains(s, "the user's notes") || strings.Contains(s, "can_propose") {
		t.Errorf("the list has a body: %s", s)
	}
	var one readmodel.ArtifactOne
	res = call(t, f.cs, "get_artifact", map[string]any{"change": change, "draft": "test-report"}, &one)
	if res.IsError || one.Draft == nil || one.Draft.Body != "# Report\n\nall green\n" || one.Artifact != nil {
		t.Fatalf("get by draft = %s", text(res))
	}
	// A number and a name together, neither, and a name there is none of.
	for name, args := range map[string]map[string]any{
		"both":    {"change": change, "number": 1, "draft": "test-report"},
		"neither": {"change": change},
		"no such": {"change": change, "draft": "Test-Report"},
		"a path":  {"change": change, "draft": "../../etc/passwd"},
	} {
		if res := call(t, f.cs, "get_artifact", args, nil); !res.IsError {
			t.Errorf("get_artifact %s: %s", name, text(res))
		}
	}
	// The agent withdraws its own; the user's is not the agent's to withdraw or replace.
	var gone readmodel.ArtifactProposed
	res = call(t, f.cs, "propose_artifact", map[string]any{"change": change, "name": "test-report", "withdraw": true}, &gone)
	if res.IsError || gone.Withdrawn != "test-report" || gone.NextAction == "" {
		t.Fatalf("withdraw = %s", text(res))
	}
	res = call(t, f.cs, "propose_artifact", map[string]any{"change": change, "name": "notes", "withdraw": true}, nil)
	if !res.IsError || !strings.Contains(text(res), "ユーザー") {
		t.Errorf("withdrawing the user's = %s", text(res))
	}
	mustCall(t, f.cs, "list_artifacts", map[string]any{"change": change}, &list)
	if len(list.Drafts) != 1 || list.Drafts[0].Name != "notes" {
		t.Errorf("left: %+v", list.Drafts)
	}
	// get_review counts them.
	res = call(t, f.cs, "get_review", map[string]any{"change": change}, nil)
	if res.IsError || strings.Contains(text(res), "the user's notes") {
		t.Errorf("get_review = %s", text(res))
	}
}

// propose_artifact is of the group artifact, and counted among the writes: with the hour's
// writes used up it is refused, while the readings are still answered.
func TestProposeArtifactGroupAndLimit(t *testing.T) {
	t.Parallel()
	if !slices.Contains(groupTools("artifact"), "propose_artifact") || slices.Contains(groupTools("core"), "propose_artifact") {
		t.Errorf("the group artifact = %v", groupTools("artifact"))
	}
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedDraft(t, change, "test-report", "# r\n", actor.AgentMCP("claude-code"))
	for f.srv.writes.take(f.srv.Now(), writesPerHour) {
	}
	res := call(t, f.cs, "propose_artifact", map[string]any{"change": change, "name": "test-report", "withdraw": true}, nil)
	if !res.IsError {
		t.Fatalf("with the writes used up: %s", text(res))
	}
	var list readmodel.Artifacts
	mustCall(t, f.cs, "list_artifacts", map[string]any{"change": change}, &list)
	if len(list.Drafts) != 1 {
		t.Errorf("the proposal was withdrawn past the limit: %+v", list.Drafts)
	}
}
