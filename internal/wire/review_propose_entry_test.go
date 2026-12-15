package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/store"
)

// runReviewCLI runs `yugao review <args>` on f's services as agent:cli.
func (f *pubFixture) runReviewCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Review: f.s.Review, Query: f.s.Query, Close: func() error { return nil }}, nil
	})...)
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(io.Discard)
	root.SetArgs(append([]string{"review"}, args...))
	err := root.ExecuteContext(ctx)
	return buf.String(), err
}

// propose_review and review propose (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
// design.md 5.3・7 章, 11 章「何も届かない」「入り口」「信用しない」): the proposal on
// another person's pull request asks GitHub nothing and sends nothing; the MCP tool and the
// CLI give the same keys and values but the writer and the time; the writer is the entry
// point's; the reason's terminal controls do not come out; discard with the others is
// refused, and discard alone gives a null proposal.
func TestProposeReviewThroughTheEntries(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	callMCP := func(args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "propose_review", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		for _, ct := range res.Content {
			if tc, ok := ct.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		if res.IsError {
			return nil, sb.String(), false
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(sb.String()), &v); err != nil {
			t.Fatalf("%v: %s", err, sb.String())
		}
		return v, sb.String(), true
	}
	from := len(w.fake.Queries())

	reason := "境界の値で落ちる\x1b[31m‮"
	got, raw, ok := callMCP(map[string]any{"change": "pr:2", "event": "REQUEST_CHANGES", "send_mode": "pending", "reason": reason})
	if !ok {
		t.Fatalf("propose_review: %s", raw)
	}
	if strings.Contains(raw, "\x1b") || strings.Contains(raw, "‮") || strings.Contains(raw, "\\u001b") || strings.Contains(raw, "\\u202e") {
		t.Errorf("controls came out: %s", raw)
	}
	p, _ := got["proposal"].(map[string]any)
	if got["change_id"] != string(c.ID) || p == nil || p["proposed_by"] != "agent:mcp:claude-code" || p["event"] != "REQUEST_CHANGES" ||
		p["send_mode"] != "pending" || !strings.HasPrefix(p["reason"].(string), "境界の値で落ちる") || p["head_oid"] != c.HeadOID {
		t.Fatalf("mcp = %s", raw)
	}

	out, err := w.runReviewCLI(t, "propose", "pr:2", "--event", "REQUEST_CHANGES", "--send-mode", "pending", "--reason", reason, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var viaCLI map[string]any
	if err := json.Unmarshal([]byte(out), &viaCLI); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cp, _ := viaCLI["proposal"].(map[string]any)
	if cp == nil || cp["proposed_by"] != "agent:cli" {
		t.Fatalf("cli = %s", out)
	}
	// The same keys and values but who and when.
	for _, k := range []string{"proposed_by", "proposed_at"} {
		delete(p, k)
		delete(cp, k)
	}
	if !maps.Equal(stringMap(p), stringMap(cp)) || viaCLI["change_id"] != got["change_id"] {
		t.Errorf("mcp %v, cli %v", got, viaCLI)
	}

	// discard with the others is refused, writing nothing.
	if _, raw, ok := callMCP(map[string]any{"change": "pr:2", "discard": true, "event": "COMMENT"}); ok {
		t.Errorf("discard with event: %s", raw)
	}
	if _, err := w.runReviewCLI(t, "propose", "pr:2", "--discard", "--reason", "x"); err == nil {
		t.Error("cli: --discard with --reason")
	}
	if p, ok, err := reviewProposalOf(w, c); err != nil || !ok || p.Event != "REQUEST_CHANGES" {
		t.Errorf("after the refused discards: %+v %v %v", p, ok, err)
	}
	got, raw, ok = callMCP(map[string]any{"change": "pr:2", "discard": true})
	if !ok || got["change_id"] != string(c.ID) || got["proposal"] != nil || !strings.Contains(raw, `"proposal":null`) {
		t.Errorf("discard = %s", raw)
	}
	if _, ok, _ := reviewProposalOf(w, c); ok {
		t.Error("still there after discard")
	}
	out, err = w.runReviewCLI(t, "propose", "pr:2", "--discard", "--json")
	if err != nil || !strings.Contains(out, `"proposal": null`) && !strings.Contains(out, `"proposal":null`) {
		t.Errorf("cli discard = %q %v", out, err)
	}

	ops, mutations := queriesOf(w.pubFixture, from)
	if len(ops) != 0 || mutations != 0 {
		t.Errorf("GitHub was asked: %v (%d mutations)", ops, mutations)
	}
}

// reviewProposalOf is change c's review proposal row.
func reviewProposalOf(w *theirsFixture, c review.Change) (review.ReviewProposal, bool, error) {
	var p review.ReviewProposal
	var ok bool
	err := w.s.store.View(ctx, func(tx *store.Tx) error {
		var err error
		p, ok, err = tx.ReviewProposal(c.ID)
		return err
	})
	return p, ok, err
}

func stringMap(m map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		b, _ := json.Marshal(v)
		out[k] = string(b)
	}
	return out
}
